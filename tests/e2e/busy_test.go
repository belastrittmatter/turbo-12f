package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cage"
	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagefix"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// A command that cannot get a run's lock waits two seconds and then says so. Each test here holds
// the lock itself and takes the whole wait, which is why they live in this tier.

func TestVerifyGivesUpAfterTwoSecondsOnABusyRun(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	held, release := make(chan struct{}), make(chan struct{})
	go model.WithRunLock(h, "demo-1", func() error {
		close(held)
		<-release
		return nil
	})
	<-held
	defer close(release)
	start := time.Now()
	var stderr bytes.Buffer
	deps := cli.Real()
	deps.DB = h.DB
	code := cli.Main([]string{"verify", "--home", h.Dir, "--task-id", "demo-1"}, &bytes.Buffer{}, &stderr, deps)
	if code != 1 || !strings.Contains(stderr.String(), `run "demo-1" is busy`) {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
	if waited := time.Since(start); waited < 2*time.Second {
		t.Errorf("gave up after %v, want the 2 s wait", waited)
	}
}

// A command that cannot get the run's lock within two seconds says so and changes nothing.
func TestACommandOnABusyRunSaysSoAfterTwoSeconds(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- model.WithRunLock(r.H, toyrepo.TaskID, func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	input := filepath.Join(t.TempDir(), "call.json")
	if err := os.WriteFile(input, []byte(`{"tool":"escalate","args":{"question":"x"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res := r.T12(append([]string{"act"}, append(r.Flags(), "--role", "analyzer", "--session", "s", "--input", input)...)...)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if res.Code != 1 || !strings.Contains(res.Stderr, `run "toy-1" is busy: another t12 command holds`) {
		t.Errorf("exit %d:\n%s", res.Code, res.Out())
	}
	if res.Took < 1900*time.Millisecond || res.Took > 3500*time.Millisecond {
		t.Errorf("gave up after %v, want about 2 s", res.Took)
	}
}

func TestCageCommitTakesTheRunLock(t *testing.T) {
	t.Parallel()
	f := cagefix.New(t)
	f.WriteWorktree("app.py", "BUILDER_EDIT = True\n")
	before := cagefix.Git(t, f.Repo, "rev-parse", cagefix.Branch)
	var code int
	var stderr bytes.Buffer
	deps := cage.Real()
	deps.DB = f.H.DB
	err := model.WithRunLock(f.H, cagefix.TaskID, func() error {
		code = cage.Main([]string{"commit", "--home", f.Home, "--task-id", cagefix.TaskID, "--message", "m"}, &bytes.Buffer{}, &stderr, deps)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if code != 1 || !strings.Contains(stderr.String(), "is busy") {
		t.Errorf("exit %d, stderr %q: commit ran while another command held the run", code, stderr.String())
	}
	if got := cagefix.Git(t, f.Repo, "rev-parse", cagefix.Branch); got != before {
		t.Error("the branch moved without the lock")
	}
}
