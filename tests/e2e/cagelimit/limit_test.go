// Package cagelimit tests the process limit of the Landlock cage. It has no TestMain on purpose: the
// caged child is this test binary run again, and must not build anything first.
package cagelimit

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// TestForkLoopChild is the caged half of TestCageStopsACommandThatForksWithoutEnd: the test binary,
// run inside the cage, starts up to T12_FORK_LOOP sleeping processes, from several goroutines to
// be quick, and says how many it got. It does nothing unless that variable is set, and it never
// starts the test binary.
func TestForkLoopChild(t *testing.T) {
	limit, _ := strconv.Atoi(os.Getenv("T12_FORK_LOOP"))
	var mu sync.Mutex
	var started []*exec.Cmd
	var failure error
	var wanted atomic.Int64
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for wanted.Add(1) <= int64(limit) {
				cmd := exec.Command("sleep", "30")
				err := cmd.Start()
				mu.Lock()
				if err != nil {
					failure = err
				} else {
					started = append(started, cmd)
				}
				mu.Unlock()
				if err != nil {
					return
				}
			}
		})
	}
	wg.Wait()
	for _, cmd := range started {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	if limit > 0 {
		fmt.Printf("started=%d of %d: %v\n", len(started), limit, failure)
	}
}

// RLIMIT_NPROC is counted over every task of the user, so the cage sets it relative to what the
// user already runs. The loop asks for a fixed number of processes, a little above the headroom: a
// cage with no limit starts them all, and the test ends there, not in a runaway.
func TestCageStopsACommandThatForksWithoutEnd(t *testing.T) {
	if !sandbox.LandlockAvailable() {
		t.Skip("Landlock unavailable on this kernel")
	}
	root := t.TempDir()
	worktree, verifyHome := filepath.Join(root, "wt"), filepath.Join(root, "vh")
	for _, dir := range []string{worktree, verifyHome} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	asked := sandbox.ProcessHeadroom + 256
	argv := []string{self, "-test.run=^TestForkLoopChild$"}
	if testing.CoverMode() != "" {
		argv = append(argv, "-test.gocoverdir="+verifyHome)
	}
	obs, err := runner.Run(runner.Spec{Argv: argv, Dir: worktree, Env: map[string]string{"T12_FORK_LOOP": strconv.Itoa(asked)},
		Timeout: 120 * time.Second, Sandbox: &runner.Sandbox{Worktree: worktree, VerifyHome: verifyHome, ReadOnly: []string{filepath.Dir(self)}}})
	if err != nil || obs.TimedOut || obs.ExitCode != 0 {
		t.Fatalf("the fork loop did not finish: %+v (%v)", obs, err)
	}
	var started, of int
	var failure string
	if _, err := fmt.Sscanf(obs.Stdout, "started=%d of %d: %s", &started, &of, &failure); err != nil || of != asked {
		t.Fatalf("output %q: %v", obs.Stdout, err)
	}
	if started == 0 || started >= asked || !strings.Contains(obs.Stdout, "resource temporarily unavailable") {
		t.Errorf("the cage let %d of %d processes start; output %q, want some, not all, then EAGAIN", started, asked, obs.Stdout)
	}
}
