package omprpc

import (
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/procgroup"
)

// RealClock is the wall clock.
type RealClock struct{}

func (RealClock) Now() time.Time                         { return time.Now() }
func (RealClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// OSStarter starts a real process in its own process group, so Kill reaches everything it started.
// A nil env inherits the environment of this process.
type OSStarter struct{}

type osProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.Reader
	stderr io.Reader
}

// Start runs argv with three os pipes. The driver reads them until the end, so they are plain
// pipes (not StdoutPipe, which Wait would close under a reader that has not finished).
func (OSStarter) Start(argv []string, dir string, env []string) (Proc, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		return nil, err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	// The child holds its own copies; ours must go so the readers see the end of output.
	inR.Close()
	outW.Close()
	errW.Close()
	if err != nil {
		inW.Close()
		outR.Close()
		errR.Close()
		return nil, err
	}
	procgroup.Track(cmd.Process.Pid)
	return &osProc{cmd: cmd, stdin: inW, stdout: outR, stderr: errR}, nil
}

func (p *osProc) Stdin() io.WriteCloser { return p.stdin }
func (p *osProc) Stdout() io.Reader     { return p.stdout }
func (p *osProc) Stderr() io.Reader     { return p.stderr }

// Wait returns the exit code, or minus the signal number when a signal ended the process.
func (p *osProc) Wait() int {
	_ = p.cmd.Wait()
	procgroup.Untrack(p.cmd.Process.Pid)
	state := p.cmd.ProcessState
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return -int(status.Signal())
	}
	return state.ExitCode()
}

// Kill sends SIGKILL to the process group, and to the process alone if the group is gone.
func (p *osProc) Kill() {
	if syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL) != nil {
		_ = p.cmd.Process.Kill()
	}
}
