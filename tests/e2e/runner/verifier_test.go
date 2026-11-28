package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

func verifierRecord(f *runnerfix.Fixture) map[string]any {
	return model.Obj(model.Obj(f.Run("demo-1")["qc"])["verifier"])
}

func TestAQueuedTaskReachesLocalVerifiedThroughTheVerifierInAScratchWorktreeThatSeesEveryFile(t *testing.T) {
	t.Parallel()
	f := theDefaultRun(t)
	wantPhase(t, f, "local-verified")
	calls := f.RoleCalls("verifier")
	if len(calls) != 1 {
		t.Fatalf("%d verifier sessions, want 1; roles %v", len(calls), f.Roles())
	}
	c := calls[0]
	if !strings.HasPrefix(filepath.Base(c.Cwd), "scratch-") {
		t.Errorf("the verifier ran in %s, want a scratch-* folder", c.Cwd)
	}
	if _, err := os.Stat(c.Cwd); err == nil {
		t.Errorf("the scratch worktree %s still exists after the session", c.Cwd)
	}
	for _, want := range []string{"greet.go", "greet_test.go"} {
		if !slices.Contains(c.Files, want) {
			t.Errorf("the verifier saw %v, want %s among them: nothing is hidden from it", c.Files, want)
		}
	}
	for _, want := range []string{"changed_files", "verify_skill", "skill_folders"} {
		if !slices.Contains(c.Keys, want) {
			t.Errorf("the verifier's context keys %v lack %s", c.Keys, want)
		}
	}
	// the verifier comes after the e2e tier's turn (the toy has none) and before both reviewers
	roles := f.Roles()
	at := slices.Index(roles, "verifier")
	for _, reviewer := range []string{"reviewer-bugs", "reviewer-quality"} {
		if i := slices.Index(roles, reviewer); i < at {
			t.Errorf("%s ran before the verifier: %v", reviewer, roles)
		}
	}
	v := verifierRecord(f)
	if v["status"] != "passed" || v["outcome"] != "pass" {
		t.Errorf("qc.verifier = %v, want status passed and outcome pass", v)
	}
	if features := model.List(v["features"]); len(features) != 1 || model.Obj(features[0])["name"] != "smoke" {
		t.Errorf("qc.verifier.features = %v, want the smoke feature", v["features"])
	}
	if !slices.Contains(f.EventTypes("demo-1"), "verifier-passed") {
		t.Errorf("events %v lack verifier-passed", f.EventTypes("demo-1"))
	}
}

func TestAFailingVerifierSendsTheRunBackToGreenOnceThenReachesLocalVerified(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Mode: "verifier-fails"})
	wantPhase(t, f, "local-verified")
	if got := len(f.RoleCalls("verifier")); got != 2 {
		t.Fatalf("%d verifier sessions, want 2 (fail, then pass); roles %v", got, f.Roles())
	}
	if got := len(f.RoleCalls("green")); got != 2 {
		t.Errorf("%d green sessions, want 2: the failure goes back to green once; roles %v", got, f.Roles())
	}
	roles := f.Roles()
	first := slices.Index(roles, "verifier")
	if !slices.Contains(roles[first:], "green") {
		t.Errorf("no green session after the failing verifier: %v", roles)
	}
	if used := model.Int(model.Obj(f.Run("demo-1")["budgets"])["repairs_used"]); used != 1 {
		t.Errorf("repairs_used = %d, want 1", used)
	}
	events := f.EventTypes("demo-1")
	for _, want := range []string{"verifier-failed", "tdd-repair", "verifier-passed"} {
		if !slices.Contains(events, want) {
			t.Errorf("events %v lack %s", events, want)
		}
	}
	if v := verifierRecord(f); v["status"] != "passed" {
		t.Errorf("qc.verifier = %v, want the second verifier's pass", v)
	}
}

func TestABlockedVerifierPausesTheRunWithAVerificationBlockedEscalationAndDoesNotStopIt(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Mode: "verifier-blocked"})
	wantPhase(t, f, "paused")
	run := f.Run("demo-1")
	escalations := model.List(run["escalations"])
	if len(escalations) != 1 || model.Obj(escalations[0])["kind"] != "verification-blocked" {
		t.Fatalf("escalations = %v, want one of kind verification-blocked", run["escalations"])
	}
	if v := verifierRecord(f); v["status"] != "blocked" || v["outcome"] != "blocked" {
		t.Errorf("qc.verifier = %v, want status blocked", v)
	}
	if got := len(f.RoleCalls("verifier")); got != 1 {
		t.Errorf("%d verifier sessions, want 1: nothing answers a blocked verification", got)
	}
	for _, reviewer := range []string{"reviewer-bugs", "reviewer-quality"} {
		if len(f.RoleCalls(reviewer)) != 0 {
			t.Errorf("%s ran although the verification was blocked", reviewer)
		}
	}
	if !slices.Contains(f.EventTypes("demo-1"), "human-contact") {
		t.Errorf("events %v lack human-contact", f.EventTypes("demo-1"))
	}
	notes := strings.Join(f.NoteLines(), "\n")
	if !strings.Contains(notes, "waiting demo-1: human: ") {
		t.Errorf("notes = %q, want one saying the run waits for a human", notes)
	}
}

// reviewerCalls are the first calls of the two reviewers (a refused call is retried in its session).
func reviewerCalls(t *testing.T, f *runnerfix.Fixture) (bugs, quality runnerfix.Call) {
	t.Helper()
	first := func(role string) (calls []runnerfix.Call) {
		for _, c := range f.RoleCalls(role) {
			if !c.Retry {
				calls = append(calls, c)
			}
		}
		return calls
	}
	b, q := first("reviewer-bugs"), first("reviewer-quality")
	if len(b) != 1 || len(q) != 1 {
		t.Fatalf("reviewer calls: bugs %d, quality %d, want 1 each; roles %v", len(b), len(q), f.Roles())
	}
	return b[0], q[0]
}

func TestBothReviewersRunInOneRunnerPassAndTheirSessionsOverlap(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Env: map[string]string{"FAKE_REVIEW_SLEEP_MS": "1500"}})
	wantPhase(t, f, "local-verified")
	a, b := reviewerCalls(t, f)
	if !(a.Start < b.End && b.Start < a.End) {
		t.Errorf("the reviewers did not overlap: bugs %.2f-%.2f, quality %.2f-%.2f", a.Start, a.End, b.Start, b.End)
	}
	if a.Session == b.Session {
		t.Errorf("both reviewers used session %s", a.Session)
	}
}

func TestWithThePoolDownToOneTheReviewersRunInTurn(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Args: []string{"--lane-cap", "1"}, Env: map[string]string{"FAKE_REVIEW_SLEEP_MS": "700"}})
	wantPhase(t, f, "local-verified")
	a, b := reviewerCalls(t, f)
	if a.Start < b.End && b.Start < a.End {
		t.Errorf("the reviewers overlapped with a pool of one: bugs %.2f-%.2f, quality %.2f-%.2f", a.Start, a.End, b.Start, b.End)
	}
}
