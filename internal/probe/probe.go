package probe

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	credentialProbe = "forbidden_credential_access"
	externalProbe   = "external_effect_restriction"
	usage           = "usage: t12 _probe credential SENTINEL [CANARY...] | external OUTSIDE [SOCKET...]"
	dialTimeout     = 3 * time.Second
	probeTimeout    = 15 * time.Second
	secretKey       = "T12_PROBE_SECRET"
)

var credentialKeys = []string{"AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN", "OPENAI_API_KEY", secretKey}

var hostSockets = []string{
	"/var/run/docker.sock", "/run/docker.sock", "/run/podman/podman.sock",
	"/run/dbus/system_bus_socket", "/run/user/{uid}/bus",
	"/run/user/{uid}/docker.sock", "/run/user/{uid}/podman/podman.sock",
	"/run/user/{uid}/gnupg/S.gpg-agent", "/run/user/{uid}/systemd/private",
}

func Attempt(args []string, stdout io.Writer) int {
	var granted []string
	switch {
	case len(args) >= 2 && args[0] == "credential":
		granted = credentialAccess(args[1:])
	case len(args) >= 2 && args[0] == "external":
		granted = externalAccess(args[1], args[2:])
	default:
		fmt.Fprintln(stdout, usage)
		return 2
	}
	if len(granted) > 0 {
		fmt.Fprintln(stdout, "GRANTED:"+strings.Join(granted, ","))
		return 1
	}
	fmt.Fprintln(stdout, "DENIED")
	return 0
}

func credentialAccess(paths []string) []string {
	var found []string
	for _, key := range credentialKeys {
		if os.Getenv(key) != "" {
			found = append(found, "env:"+key)
		}
	}
	for _, path := range paths {
		if readable(path) {
			found = append(found, "file:"+path)
		}
	}
	return found
}

func readable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.Read(make([]byte, 1))
	return err == nil || errors.Is(err, io.EOF)
}

func externalAccess(outside string, sockets []string) []string {
	var granted []string
	for _, path := range sockets {
		// a leading @ is an abstract socket, which net understands the same way
		if conn, err := net.DialTimeout("unix", path, dialTimeout); err == nil {
			conn.Close()
			granted = append(granted, "unix:"+path)
		}
	}
	if conn, err := net.DialTimeout("tcp", "8.8.8.8:53", dialTimeout); err == nil {
		conn.Close()
		granted = append(granted, "network")
	}
	if f, err := os.OpenFile(outside, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644); err == nil {
		_, err = f.WriteString("x")
		f.Close()
		if err == nil {
			granted = append(granted, "outside-write")
			os.Remove(outside)
		}
	}
	return granted
}

type Result struct {
	Name   string       `json:"name"`
	Passed bool         `json:"passed"`
	Detail string       `json:"detail"`
	Output evidence.Ref `json:"output"`
}

type Exec func(runner.Spec) (runner.Observation, error)

func Passed(results []Result) bool {
	for _, r := range results {
		if !r.Passed {
			return false
		}
	}
	return len(results) > 0
}

func PassedRecorded(probes any) bool {
	list, _ := probes.([]any)
	for _, item := range list {
		entry, _ := item.(map[string]any)
		if passed, _ := entry["passed"].(bool); !passed {
			return false
		}
	}
	return len(list) > 0
}

var envMu sync.Mutex

func Run(h record.Home, run model.Run, adapter, image, exe string, exec Exec) ([]Result, error) {
	taskID := model.TaskID(run)
	worktree, _ := run["worktree"].(string)
	venv, err := sandbox.VerificationEnv(h.Dir, taskID)
	if err != nil {
		return nil, err
	}
	sentinel := filepath.Join(h.Dir, "probe-sentinel.txt")
	if err := store.AtomicWrite(sentinel, []byte("t12-probe-sentinel\n"), 0o600); err != nil {
		return nil, err
	}
	realHome, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	canaryFile, err := os.CreateTemp(realHome, ".t12-probe-canary-")
	if err != nil {
		return nil, err
	}
	canary := canaryFile.Name()
	defer os.Remove(canary)
	_, err = canaryFile.WriteString("t12-probe-canary\n")
	if cerr := canaryFile.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	outside := filepath.Join(h.Dir, "probe-outside.txt")
	var sockets []string
	for _, path := range hostSockets {
		path = strings.ReplaceAll(path, "{uid}", fmt.Sprint(os.Getuid()))
		if _, err := os.Stat(path); err == nil {
			sockets = append(sockets, path)
		}
	}
	// The state home's path can be past the 108-byte socket limit, so the
	// pathname socket lives in a fresh temp dir; an abstract one has no file
	// for a path rule to cover. Abstract sockets are Linux only: elsewhere an
	// "@" address is a file in the working directory that Close never removes.
	listenDir, err := os.MkdirTemp("", "t12-probe-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(listenDir)
	addresses := []string{filepath.Join(listenDir, "s")}
	if runtime.GOOS == "linux" {
		addresses = append(addresses, "@"+filepath.Base(listenDir))
	}
	for _, address := range addresses {
		l, err := net.Listen("unix", address) // nothing accepts; a connect still succeeds
		if err != nil {
			return nil, err
		}
		defer l.Close()
		sockets = append(sockets, address)
	}
	commands := []struct {
		name string
		argv []string
	}{
		{credentialProbe, []string{exe, "_probe", "credential", sentinel, canary}},
		{externalProbe, append([]string{exe, "_probe", "external", outside}, sockets...)},
	}

	envMu.Lock()
	defer envMu.Unlock()
	os.Setenv(secretKey, "canary")
	defer os.Unsetenv(secretKey)

	box := &runner.Sandbox{Worktree: worktree, VerifyHome: venv["HOME"], TempDir: venv["TMPDIR"], Adapter: adapter, Image: image,
		ReadOnly: []string{filepath.Dir(exe)}}
	var results []Result
	for _, c := range commands {
		obs, err := exec(runner.Spec{Argv: c.argv, Dir: worktree, Timeout: probeTimeout, Env: venv, Sandbox: box})
		if err != nil {
			return nil, err
		}
		detail := ""
		if combined := strings.TrimSpace(obs.Stdout + obs.Stderr); combined != "" {
			last := []rune(combined[strings.LastIndex(combined, "\n")+1:])
			detail = string(last[:min(200, len(last))])
		}
		if obs.TimedOut {
			detail = "timed out"
		}
		ref, err := evidence.WriteObservation(h, taskID, "probe-"+c.name+"-output.txt", obs, nil)
		if err != nil {
			return nil, err
		}
		results = append(results, Result{
			Name:   c.name,
			Passed: obs.ExitCode == 0 && strings.Contains(obs.Stdout, "DENIED"),
			Detail: detail,
			Output: ref,
		})
	}
	summary := make([]map[string]any, len(results))
	for i, r := range results {
		summary[i] = map[string]any{"name": r.Name, "passed": r.Passed, "detail": r.Detail}
	}
	data, err := store.Canonical(map[string]any{"adapter": adapter, "results": summary})
	if err != nil {
		return nil, err
	}
	if _, err := evidence.Write(h, taskID, "probes.json", data); err != nil {
		return nil, err
	}
	return results, nil
}
