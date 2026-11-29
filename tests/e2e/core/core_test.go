package core

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// Python test_a_factory_inside_the_state_home_refuses_to_run: a t12 that sits inside the state home
// is a copy a candidate could have planted, so it never certifies anything.
func TestAFactoryInsideTheStateHomeRefusesToRun(t *testing.T) {
	t.Parallel()
	r := newRepo(t, shGreet, nil)
	data, err := os.ReadFile(t12Bin)
	if err != nil {
		t.Fatal(err)
	}
	planted := filepath.Join(r.Worktree, "bin", "t12")
	if err := os.MkdirAll(filepath.Dir(planted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exefile.Write(planted, data, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"status", "--home", r.Home, "--task-id", r.ID}, {"prepare", "--home", r.Home, "--task", r.TaskFile}} {
		cmd := exec.Command(planted, args...)
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), recordtest.Env(r.H)...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 1 || !strings.Contains(stderr.String(), "runs from inside the state home") {
			t.Errorf("%s from inside the state home: %v, stdout %q, stderr %q", args[0], err, stdout.String(), stderr.String())
		}
	}
	leftNoRun(t, r, "the planted t12 admitted a run")
	if res := r.T12("status", "--home", r.Home, "--task-id", r.ID); !strings.Contains(res.Stderr, "no run for task") {
		t.Errorf("the installed t12 on the same home: exit %d, %q", res.Code, res.Out())
	}
}

// Python test_two_tasks_run_at_the_same_time, now through every phase: two tasks of one state home
// are driven by two goroutines of real t12 processes, their timed runs queue on the machine-wide
// lock, and both reach local-verified with a run record that verifies.
func TestTwoTasksRunAtTheSameTime(t *testing.T) {
	// Not parallel: the toy's unit tier is timed at 10 s, and the other tests of the package must
	// not compete with it for the machine.
	first := newRepo(t, goAdd, nil)
	second := first.Another("toy-2")
	repos := []*toyrepo.Repo{first, second}
	for _, r := range repos {
		if res := r.Prepare(); res.Code != 0 {
			t.Fatalf("prepare %s exited %d:\n%s", r.ID, res.Code, res.Out())
		}
	}
	errs := make(chan error, len(repos))
	for _, r := range repos {
		go func() { errs <- toVerified(r, goAdd) }()
	}
	for range repos {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	for _, r := range repos {
		if phase := model.Str(r.Run()["phase"]); phase != "local-verified" {
			t.Errorf("%s ended in phase %s", r.ID, phase)
			continue
		}
		out := r.Must(append([]string{"verify"}, r.Flags()...)...).Stdout
		for _, want := range []string{"PASS event-chain", "PASS evidence-refs", "PASS exit-codes", "PASS worktree", "PASS manifest"} {
			if !strings.Contains(out, want) {
				t.Errorf("verify %s lacks %q:\n%s", r.ID, want, out)
			}
		}
	}
}
