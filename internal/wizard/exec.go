package wizard

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Cmd is one program to run: argv[0] is a program name looked up on PATH or a path.
type Cmd struct {
	Argv []string
	Dir  string
	// Env is added to the process environment (a name set here wins).
	Env map[string]string
	// Stdout and Stderr receive the output of a started process; Run ignores them and captures.
	Stdout, Stderr io.Writer
}

// Result is a finished program: Code is its exit status.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// Out is stderr, or stdout when stderr is empty: the text a failure shows.
func (r Result) Out() string {
	if r.Stderr != "" {
		return r.Stderr
	}
	return r.Stdout
}

// Proc is a started program.
type Proc interface {
	// Wait waits up to timeout and says whether the process has exited.
	Wait(timeout time.Duration) bool
	ExitCode() int
}

// Exec is the wizard's one boundary to other programs. A non-nil error means the program
// could not be started; a program that ran and failed is a Result with a non-zero Code.
type Exec interface {
	Run(Cmd) (Result, error)
	Start(Cmd) (Proc, error)
}

// OSExec runs real programs.
type OSExec struct{}

func (OSExec) command(c Cmd) *exec.Cmd {
	cmd := exec.Command(c.Argv[0], c.Argv[1:]...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range c.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	return cmd
}

func (x OSExec) Run(c Cmd) (Result, error) {
	var out, errOut bytes.Buffer
	cmd := x.command(c)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return Result{}, err
	}
	return Result{Code: cmd.ProcessState.ExitCode(), Stdout: out.String(), Stderr: errOut.String()}, nil
}

type osProc struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (x OSExec) Start(c Cmd) (Proc, error) {
	cmd := x.command(c)
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &osProc{cmd: cmd, done: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *osProc) Wait(timeout time.Duration) bool {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-p.done:
		return true
	case <-t.C:
		return false
	}
}

func (p *osProc) ExitCode() int { return p.cmd.ProcessState.ExitCode() }
