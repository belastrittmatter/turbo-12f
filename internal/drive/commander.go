package drive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

type Result struct {
	Stdout, Stderr string
	Code           int
}

type Commander interface {
	Run(argv []string, dir string, timeout time.Duration) (Result, error)
}

type OSCommander struct{}

func (OSCommander) Run(argv []string, dir string, timeout time.Duration) (Result, error) {
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	if argv[0] == "git" {
		// Git here runs in a run's worktree, which the worker wrote: no hook of its may run on the host.
		cmd.Env = os.Environ()
		for k, v := range gitio.HardenedEnv {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := Result{Stdout: stdout.String(), Stderr: stderr.String(), Code: cmd.ProcessState.ExitCode()}
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		err = nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		err = errors.New("timed out after " + timeout.String())
	}
	return res, err
}
