//go:build linux

package cage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"sync/atomic"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// initName is argv[0] of the first process of the command's PID namespace.
// t12-cage starts its own executable under this name in a new user and PID
// namespace; the init below (run from this package's init function, so any
// binary that imports cage can be the cage) starts the command under the
// Landlock helper and reaps until the command is done.
const initName = "t12-cage-init"

type namespaced struct{}

type initSpec struct {
	Argv   []string       `json:"argv"`
	Policy sandbox.Policy `json:"policy"`
}

func init() {
	// Started as the init helper means acting as it, whatever the argument count (see sandbox's helper).
	if os.Args[0] == initName {
		if len(os.Args) != 2 {
			fmt.Fprintf(os.Stderr, "t12-cage: refusing to start: %s takes one cage plan\n", initName)
			os.Exit(1)
		}
		os.Exit(runInit(os.Args[1]))
	}
}

// exitCode is the exit status of a finished process, 128 plus the signal when
// a signal ended it.
func exitCode(ws syscall.WaitStatus) int {
	if ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ws.ExitStatus()
}

// runInit is PID 1 of the namespace. It starts the command in a new session
// (no controlling terminal to push input into), waits for it while reaping any
// orphan that reparents to it, and exits with the command's code. When it
// exits, the kernel kills everything left in the namespace. It dies with
// t12-cage (PR_SET_PDEATHSIG was set by the parent's clone).
func runInit(spec string) int {
	var s initSpec
	if err := json.Unmarshal([]byte(spec), &s); err != nil || len(s.Argv) == 0 {
		fmt.Fprintf(os.Stderr, "t12-cage: refusing to start: bad cage plan: %v\n", err)
		return 1
	}
	fail := func(err error) int {
		fmt.Fprintf(os.Stderr, "t12-cage: refusing to start: cannot cage %s: %v\n", s.Argv[0], err)
		return 1
	}
	self, err := sandbox.Self()
	if err != nil {
		return fail(err)
	}
	helper, err := sandbox.CagedArgv(s.Policy, s.Argv)
	if err != nil {
		return fail(err)
	}
	errRead, errWrite, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	pid, err := syscall.ForkExec(self, helper, &syscall.ProcAttr{
		Env:   os.Environ(),
		Files: []uintptr{0, 1, 2, errWrite.Fd()},
		Sys:   &syscall.SysProcAttr{Setsid: true},
	})
	errWrite.Close()
	if err != nil {
		return fail(err)
	}
	// The helper holds the write end until it execs the command or fails.
	msg, _ := io.ReadAll(errRead)
	for {
		var ws syscall.WaitStatus
		got, err := syscall.Wait4(-1, &ws, 0, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil:
			return fail(err)
		case got == pid && len(msg) > 0:
			return fail(errors.New(string(msg)))
		case got == pid:
			return exitCode(ws)
		}
	}
}

// Launch runs the plan in a new user and PID namespace under a Landlock cage
// and returns the command's exit code. The namespace's first process dies with
// this process, so nothing the command started outlives Launch, whether it
// returns or the process is killed. INT, TERM and HUP end the run with
// 128 plus the signal, after the namespace is killed.
func (namespaced) Launch(p Plan) (int, error) {
	// Go delivers PR_SET_PDEATHSIG when the parent thread exits, not the
	// process: keep this thread for the whole run.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	self, err := sandbox.Self()
	if err != nil {
		return 0, err
	}
	spec, err := json.Marshal(initSpec{Argv: p.Argv, Policy: p.Policy})
	if err != nil {
		return 0, err
	}
	stops := make(chan os.Signal, 3)
	signal.Notify(stops, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(stops)

	start := func(mapped bool) (*exec.Cmd, error) {
		cmd := exec.Command(self)
		cmd.Args = []string{initName, string(spec)}
		cmd.Dir, cmd.Env = p.Dir, p.Env
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags: syscall.CLONE_NEWUSER | syscall.CLONE_NEWPID,
			Pdeathsig:  syscall.SIGKILL,
		}
		if mapped {
			uid, gid := os.Getuid(), os.Getgid()
			cmd.SysProcAttr.UidMappings = []syscall.SysProcIDMap{{ContainerID: uid, HostID: uid, Size: 1}}
			cmd.SysProcAttr.GidMappings = []syscall.SysProcIDMap{{ContainerID: gid, HostID: gid, Size: 1}}
		}
		return cmd, cmd.Start()
	}
	cmd, err := start(true)
	if errors.Is(err, syscall.EACCES) {
		// An outer Landlock cage with a read-only /proc, like the one the
		// factory's own gates run in. File access is unchanged.
		fmt.Fprintln(os.Stderr, "t12-cage: cannot write /proc/self/uid_map; "+
			"the command sees its uid and every file owner as 65534")
		cmd, err = start(false)
	}
	if err != nil {
		return 0, fmt.Errorf("refusing to start: cannot create a PID namespace to hold the command's "+
			"processes (%v); this host must allow unprivileged user namespaces", err)
	}

	var stopped atomic.Int32
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case sig := <-stops:
			stopped.Store(int32(sig.(syscall.Signal)))
			_ = cmd.Process.Kill()
		case <-done:
		}
	}()
	_ = cmd.Wait()
	if sig := stopped.Load(); sig != 0 {
		return 128 + int(sig), nil
	}
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()), nil
	}
	return cmd.ProcessState.ExitCode(), nil
}
