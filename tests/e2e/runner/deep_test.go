package runner

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

var deepTask = runnerfix.Options{Task: map[string]any{"engineer": "deep"}}

var deepRoles = []string{"engineer", "verifier", "reviewer-bugs", "reviewer-quality"}

func TestADeepTaskReachesLocalVerifiedThroughOneEngineerSessionInTheRunWorktree(t *testing.T) {
	t.Parallel()
	f := driven(t, deepTask, runnerfix.Drive{})
	wantPhase(t, f, "local-verified")
	if got := reviewersTogether(freshRoles(f)); !slices.Equal(got, deepRoles) {
		t.Fatalf("roles = %v, want %v: one engineer session, no analyzer, red, green or refactor", got, deepRoles)
	}
	run := f.Run("demo-1")
	if run["engineer"] != "deep" {
		t.Errorf("run engineer = %v, want deep", run["engineer"])
	}
	c := f.RoleCalls("engineer")[0]
	if c.Cwd != run["worktree"] {
		t.Errorf("the engineer ran in %s, want the run worktree %s (not a blind one)", c.Cwd, run["worktree"])
	}
	if strings.HasPrefix(filepath.Base(c.Cwd), "blind-") {
		t.Errorf("the engineer ran in a blind worktree %s", c.Cwd)
	}
	for _, key := range []string{"criteria", "tiers", "changed_files", "mode", "touches"} {
		if !slices.Contains(c.Keys, key) {
			t.Errorf("the engineer's context keys %v lack %s", c.Keys, key)
		}
	}
	if _, has := c.Guard["no_tests"]; has {
		t.Errorf("the engineer's guard %v refuses test runs; it runs the product's tests itself", c.Guard)
	}
	if c.Guard["confine"] != true {
		t.Errorf("the engineer's guard %v does not confine writes to the worktree", c.Guard)
	}
	tdd := model.Obj(run["tdd"])
	if tdd["step"] != "done" || model.Obj(tdd["final"])["commit"] != model.Obj(run["candidate"])["commit"] {
		t.Errorf("tdd step %v, final %v: final must have pinned the candidate", tdd["step"], tdd["final"])
	}
	events := f.EventTypes("demo-1")
	for _, want := range []string{"tdd-engineer", "tdd-final", "verifier-passed"} {
		if !slices.Contains(events, want) {
			t.Errorf("events %v lack %s", events, want)
		}
	}
	for _, gone := range []string{"tdd-list", "tdd-red", "tdd-green", "tdd-refactor"} {
		if slices.Contains(events, gone) {
			t.Errorf("events %v hold %s: a deep run has no such step", events, gone)
		}
	}
	prepared := f.Events("demo-1")[0]
	if prepared["type"] != "prepared" || model.Obj(prepared["detail"])["engineer"] != "deep" {
		t.Errorf("first event = %v, want prepared with engineer deep", prepared)
	}
}

func TestADeepEngineerCallThatChangesNothingIsRefusedAndTheRetryDelivers(t *testing.T) {
	t.Parallel()
	f := driven(t, deepTask, runnerfix.Drive{Mode: "engineer-nothing"})
	wantPhase(t, f, "local-verified")
	calls := f.RoleCalls("engineer")
	if len(calls) != 2 || !calls[1].Retry || !strings.Contains(calls[1].Error, "no file changed") {
		t.Fatalf("engineer calls = %+v, want the first refused with nothing-changed and retried in its session", calls)
	}
	if !slices.Contains(f.EventTypes("demo-1"), "tdd-engineer-failed") {
		t.Errorf("events %v lack tdd-engineer-failed", f.EventTypes("demo-1"))
	}
}

func TestAReviewThatAsksForChangesGoesBackToTheEngineerWithTheFindings(t *testing.T) {
	t.Parallel()
	f := driven(t, deepTask, runnerfix.Drive{Mode: "review-changes"})
	wantPhase(t, f, "local-verified")
	calls := f.RoleCalls("engineer")
	if len(calls) != 2 {
		t.Fatalf("%d engineer sessions, want 2: the change request goes back to the engineer; roles %v", len(calls), f.Roles())
	}
	if calls[1].Mode != "review-fix" || !slices.Contains(calls[1].Keys, "findings") {
		t.Errorf("second engineer call: mode %q keys %v, want review-fix with findings", calls[1].Mode, calls[1].Keys)
	}
	for _, role := range []string{"analyzer", "red", "green", "refactor"} {
		if len(f.RoleCalls(role)) != 0 {
			t.Errorf("a %s session ran in a deep run: %v", role, f.Roles())
		}
	}
	if used := model.Int(model.Obj(f.Run("demo-1")["budgets"])["repairs_used"]); used != 1 {
		t.Errorf("repairs_used = %d, want 1", used)
	}
}

func TestAFailingVerifierGoesBackToTheEngineer(t *testing.T) {
	t.Parallel()
	f := driven(t, deepTask, runnerfix.Drive{Mode: "verifier-fails"})
	wantPhase(t, f, "local-verified")
	if got := len(f.RoleCalls("engineer")); got != 2 {
		t.Fatalf("%d engineer sessions, want 2; roles %v", got, f.Roles())
	}
	if len(f.RoleCalls("green")) != 0 {
		t.Errorf("a green session ran in a deep run: %v", f.Roles())
	}
	if mode := f.RoleCalls("engineer")[1].Mode; mode != "repair" {
		t.Errorf("second engineer call mode = %q, want repair", mode)
	}
}

func TestADeepEngineerEscalationPausesTheRun(t *testing.T) {
	t.Parallel()
	f := driven(t, deepTask, runnerfix.Drive{Mode: "escalate"})
	wantPhase(t, f, "paused")
	if got := f.Roles(); !slices.Equal(got, []string{"engineer"}) {
		t.Errorf("roles = %v, want the engineer alone", got)
	}
}
