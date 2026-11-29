// Package runner runs commands safely: argv arrays only, never shell strings;
// a timeout that kills the whole process group; stdout and stderr captured;
// duration and exit code recorded; credentials stripped from the environment.
// A launch failure is an explicit error, never a silent empty result.
package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/procgroup"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// Observation is what a command did: data, never an exception.
type Observation struct {
	Argv          []string `json:"argv"`
	ExitCode      int      `json:"exit_code"`
	TimedOut      bool     `json:"timed_out"`
	DurationS     float64  `json:"duration_s"`
	CageS         float64  `json:"cage_s,omitempty"`
	Stdout        string   `json:"stdout"`
	Stderr        string   `json:"stderr"`
	Sandbox       string   `json:"sandbox"`
	ToolchainDirs []string `json:"toolchain_dirs,omitempty"`
}

// Sandbox says how a verification command is isolated. Adapter "" means
// landlock where the kernel can, else none; Image is for docker. Worktree,
// VerifyHome and TempDir (when not empty) are what the command may write.
// GoCache is the product's shared Go build cache (sandbox.GoCache). When set it is writable too
// and is the command's GOCACHE; when empty the command cannot see the shared cache at all (a
// read-only Go cache does not work: Go opens its entries for writing to mark them used). The
// caller sets it only for the core's untimed build step: anything that can write the cache can
// plant what the next build reads.
type Sandbox struct {
	Worktree   string
	VerifyHome string
	TempDir    string
	GoCache    string
	Adapter    string
	Image      string
	ReadOnly   []string
	Network    bool
}

// Spec is one command to run. Timeout 0 means no limit.
type Spec struct {
	Argv    []string
	Dir     string
	Timeout time.Duration
	// Env is added over the sanitized host environment.
	Env map[string]string
	// OnlyEnv, when not nil, cuts the host environment down to the named variables before Env
	// goes on top. A docker run keeps the whole sanitized environment for the docker client.
	OnlyEnv []string
	Sandbox *Sandbox
	// Stdin is what the command reads on standard input; empty means nothing (/dev/null).
	Stdin string
	// GoJSON says the command's standard output is `go test -json` events: the output events of
	// tests that passed or were skipped are dropped as they stream, so that the head-and-tail cap
	// does not cut the events of a failing test out of the middle. Standard error is kept as is.
	GoJSON bool
	// Combined sends standard error down the same pipe as standard output, so the two keep their
	// order as `go test` records a test binary's output. Stderr of the observation is then empty.
	Combined   bool
	TimeInCage bool
}

const CageAllowance = 30 * time.Second

const (
	cageClock       = `s=$(date +%s%N); "$@"; rc=$?; e=$(date +%s%N); echo "t12-command-ns $((e - s))" >&2; exit $rc`
	cageClockMarker = "t12-command-ns "
)

// SanitizedEnv is the host environment without credentials and git-redirecting
// variables, with `extra` on top.
func SanitizedEnv(extra map[string]string) []string { return FilterEnv(os.Environ(), extra) }

// FilterEnv is SanitizedEnv over any environment list ("KEY=value" entries).
func FilterEnv(environ []string, extra map[string]string) []string {
	values := map[string]string{}
	var order []string
	set := func(k, v string) {
		if _, ok := values[k]; !ok {
			order = append(order, k)
		}
		values[k] = v
	}
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		if !sandbox.IsForbiddenEnvKey(k) {
			set(k, v)
		}
	}
	set("GIT_ALLOW_PROTOCOL", "none")
	for k, v := range extra {
		set(k, v)
	}
	out := make([]string, 0, len(order))
	for _, k := range order {
		out = append(out, k+"="+values[k])
	}
	return out
}

// ContainerEnv is what a docker container sees: the factory's two fixed
// variables and the verification env, never the host's environment.
func ContainerEnv(verification map[string]string) map[string]string {
	env := map[string]string{"GIT_ALLOW_PROTOCOL": "none", "PYTHONDONTWRITEBYTECODE": "1"}
	for k, v := range verification {
		env[k] = v
	}
	return env
}

// Run runs spec and returns an observation. A non-zero exit is data; the error is
// only for a command that cannot be launched at all. Forbidden bypass flags are
// rejected before launch. With a Sandbox, the command runs under that adapter and
// the observation records which one applied ("landlock", "docker" or "none").
func Run(spec Spec) (Observation, error) {
	argv := spec.Argv
	if len(argv) == 0 {
		return Observation{}, errors.New("argv must not be empty")
	}
	if err := sandbox.CheckCommand(argv); err != nil {
		return Observation{}, err
	}
	obs := Observation{Argv: append([]string(nil), argv...), Sandbox: "none"}
	cmd := &exec.Cmd{Dir: spec.Dir, SysProcAttr: &syscall.SysProcAttr{Setsid: true}}
	var cageRead, cageWrite *os.File
	var container string
	if sb := spec.Sandbox; sb != nil {
		if sb.GoCache != "" {
			// GOENV=off: the go env file (`go env -w`) lives in HOME, which the cage's earlier commands
			// wrote, and could set GOFLAGS=-toolexec=... to run a worker's program with the shared cache.
			env := map[string]string{"GOCACHE": sb.GoCache, "GOENV": "off"}
			for k, v := range spec.Env {
				if k != "GOCACHE" && k != "GOENV" {
					env[k] = v
				}
			}
			spec.Env = env
		}
		adapter := sb.Adapter
		if adapter == "" && sandbox.LandlockAvailable() {
			adapter = "landlock"
		}
		switch {
		case adapter == "docker":
			image := sb.Image
			if image == "" {
				image = sandbox.DefaultDockerImage
			}
			container = containerName()
			command := argv
			if spec.TimeInCage {
				command = append([]string{"sh", "-c", cageClock, "sh"}, argv...)
			}
			argv = sandbox.DockerRunArgvIn(container, image, sb.Worktree, spec.Dir, sb.VerifyHome, sb.TempDir, sb.GoCache, sb.Network, ContainerEnv(spec.Env), command, sb.ReadOnly)
			obs.Sandbox = "docker"
			if spec.Stdin != "" {
				argv = append([]string{argv[0], argv[1], "-i"}, argv[2:]...)
			}
		case sb.Network:
			return obs, errors.New("a networked command runs only in a docker container")
		case adapter == "landlock" && sandbox.LandlockAvailable():
			toolchain, err := sandbox.HostToolchainDirs()
			if err != nil {
				return obs, err
			}
			writable := []string{sb.Worktree, sb.VerifyHome}
			if sb.TempDir != "" {
				writable = append(writable, sb.TempDir)
			}
			if sb.GoCache != "" {
				writable = append(writable, sb.GoCache)
			}
			caged, err := sandbox.CagedArgv(sandbox.Policy{
				Writable: writable,
				ReadOnly: append(append([]string{}, sb.ReadOnly...), toolchain...),
			}, argv)
			if err != nil {
				return obs, err
			}
			self, err := sandbox.Self()
			if err != nil {
				return obs, err
			}
			if cageRead, cageWrite, err = os.Pipe(); err != nil {
				return obs, err
			}
			defer cageRead.Close()
			cmd.ExtraFiles = []*os.File{cageWrite}
			cmd.Path, cmd.Args = self, caged
			obs.Sandbox = "landlock"
			obs.ToolchainDirs = toolchain
		}
	}
	if obs.Sandbox == "docker" {
		// spec.Env already went into the container's `-e` flags via ContainerEnv; overwriting the
		// host `docker` client's HOME/XDG_CONFIG_HOME with verifyHome hides ~/.docker/contexts on
		// macOS Docker Desktop / OrbStack / Colima.
		cmd.Env = sandbox.DockerClientEnv(SanitizedEnv(nil))
	} else {
		cmd.Env = SanitizedEnv(spec.Env)
	}
	if spec.OnlyEnv != nil && obs.Sandbox != "docker" {
		var kept []string
		for _, kv := range os.Environ() {
			if k, _, _ := strings.Cut(kv, "="); slices.Contains(spec.OnlyEnv, k) {
				kept = append(kept, kv)
			}
		}
		cmd.Env = FilterEnv(kept, spec.Env)
	}
	if cmd.Path == "" {
		path, err := exec.LookPath(argv[0])
		if err != nil {
			return obs, fmt.Errorf("cannot launch %s: %v", strings.Join(argv, " "), err)
		}
		cmd.Path, cmd.Args = path, argv
	}
	// The command's output goes through our own pipes, so cmd.Wait returns when the process
	// exits and not when every holder of the pipe has. Whatever the process left running in its
	// group is killed then; it could otherwise hold the pipes open for the whole WaitDelay.
	out, err := newDrain(spec.GoJSON)
	if err != nil {
		return obs, err
	}
	errs, err := newDrain(false)
	if err != nil {
		out.read.Close()
		out.write.Close()
		return obs, err
	}
	drains := []*drain{out, errs}
	closeDrains := func() {
		for _, d := range drains {
			d.read.Close()
			d.write.Close()
		}
	}
	defer closeDrains()
	cmd.Stdout, cmd.Stderr = out.write, errs.write
	if spec.Combined {
		cmd.Stderr = out.write
	}
	if spec.Stdin != "" {
		cmd.Stdin = strings.NewReader(spec.Stdin)
	}
	cmd.WaitDelay = 2 * time.Second
	started := time.Now()
	err = cmd.Start()
	if cageWrite != nil {
		cageWrite.Close()
	}
	for _, d := range drains {
		d.write.Close()
	}
	if err != nil {
		return obs, fmt.Errorf("cannot launch %s: %v", strings.Join(argv, " "), err)
	}
	procgroup.Track(cmd.Process.Pid)
	out.start()
	errs.start()
	var timedOut atomic.Bool
	if spec.Timeout > 0 {
		limit := spec.Timeout
		if spec.TimeInCage && obs.Sandbox == "docker" {
			limit += CageAllowance
		}
		timer := time.AfterFunc(limit, func() {
			timedOut.Store(true)
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		})
		defer timer.Stop()
	}
	if cageRead != nil {
		// The helper holds the write end until it execs the command (the pipe closes on exec) or fails.
		if msg, _ := io.ReadAll(cageRead); len(msg) > 0 {
			_ = cmd.Wait()
			procgroup.Untrack(cmd.Process.Pid)
			return obs, fmt.Errorf("cannot launch %s: %s", strings.Join(spec.Argv, " "), msg)
		}
	}
	_ = cmd.Wait()
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	procgroup.Untrack(cmd.Process.Pid)
	obs.DurationS = math.Round(time.Since(started).Seconds()*1000) / 1000
	obs.TimedOut = timedOut.Load()
	obs.ExitCode = exitCode(cmd.ProcessState)
	if container != "" && obs.TimedOut {
		killContainer(container, cmd.Env)
	}
	// A holder that left the group (its own setsid) still has the pipes open: stop waiting for it.
	grace := time.AfterFunc(cmd.WaitDelay, func() {
		for _, d := range drains {
			d.read.Close()
		}
	})
	<-out.done
	<-errs.done
	grace.Stop()
	obs.Stdout, obs.Stderr = Scrub(out.buf.String()), Scrub(errs.buf.String())
	if spec.TimeInCage && obs.Sandbox == "docker" {
		readCageClock(&obs)
	}
	return obs, nil
}

func readCageClock(obs *Observation) {
	for _, stream := range []*string{&obs.Stderr, &obs.Stdout} {
		i := strings.LastIndex(*stream, cageClockMarker)
		if i < 0 {
			continue
		}
		line, rest, _ := strings.Cut((*stream)[i+len(cageClockMarker):], "\n")
		ns, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
		if err != nil || ns < 0 {
			return
		}
		*stream = (*stream)[:i] + rest
		wall := obs.DurationS
		obs.DurationS = math.Round(float64(ns)/1e6) / 1000
		obs.CageS = math.Round((wall-obs.DurationS)*1000) / 1000
		return
	}
}

// killContainer removes a container left running after its docker client was killed on a timeout.
func killContainer(name string, env []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rm := exec.CommandContext(ctx, "docker", "rm", "-f", name)
	if len(env) == 0 {
		env = os.Environ()
	}
	rm.Env = sandbox.DockerClientEnv(env)
	_ = rm.Run()
}

// containerName is a unique name for one verification container, so a timeout can find it.
func containerName() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "t12-verify-" + hex.EncodeToString(b[:])
}

// exitCode is the exit status, or minus the signal number when a signal ended the process, as Python reports it.
func exitCode(state *os.ProcessState) int {
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return -int(status.Signal())
	}
	return state.ExitCode()
}
