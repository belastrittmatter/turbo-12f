package unit

import (
	"maps"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// rvTDD is a fresh tdd record, the way prepare builds it.
func rvTDD(t *testing.T) map[string]any {
	t.Helper()
	record, err := model.NewTDD(profile.Profile{}, map[string]any{"tiers": map[string]any{
		"unit": map[string]any{"command": []any{"t"}, "globs": []any{"tests/**"}}}}, "base", 3)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

// rvRun is a run in a phase with a tdd record, one static check, one required reviewer and no candidate.
func rvRun(t *testing.T, phase string, fields map[string]any) model.Run {
	t.Helper()
	record := rvTDD(t)
	maps.Copy(record, fields)
	return model.Run{"phase": phase, "task_id": "spec", "tdd": record, "required_reviews": []any{"reviewer-bugs"},
		"static": []any{map[string]any{"name": "unit", "command": []any{"true"}}}, "reviews": []any{}, "candidate": nil,
		"budgets": map[string]any{"time_limit_s": 3600, "op_limit": 100, "repair_cap": 3, "started_at": model.NowS(), "ops_used": 0, "repairs_used": 0}}
}

func TestRvTddSummaryCountsCyclesItemsAndTheFinalRun(t *testing.T) {
	t.Parallel()
	record := rvTDD(t)
	for _, status := range []string{"done", "done", "todo"} {
		model.NewItem(record, map[string]any{"text": "x", "kind": "edge", "source": "s", "needed": "", "criteria": []any{}})["status"] = status
	}
	record["step"], record["cycle"] = "final", 2
	record["final"] = map[string]any{"commit": "abc", "tests": "ref:t", "lint": nil}
	summary := model.TDDSummary(model.Run{"tdd": record})
	if summary["cycles"] != 2 || summary["items_done"] != 2 || summary["items_total"] != 3 {
		t.Errorf("summary %v", summary)
	}
	if summary["final"] != "ref:t" || summary["final_commit"] != "abc" || summary["final_lint"] != nil {
		t.Errorf("final in the summary: %v", summary)
	}
}

func TestRvTddSummaryBeforeAnyFinalRun(t *testing.T) {
	t.Parallel()
	summary := model.TDDSummary(rvRun(t, "tdd", nil))
	if summary["cycles"] != 0 || summary["items_total"] != 0 || summary["final"] != nil {
		t.Errorf("summary %v", summary)
	}
}

func TestRvMeasurementsRecordCyclesAttemptsAndLintRuns(t *testing.T) {
	t.Parallel()
	run := rvRun(t, "qc", map[string]any{"step": "done", "cycle": 3, "attempts_peak": 2,
		"history": []any{map[string]any{"green_lint": "r1", "refactor_lint": nil},
			map[string]any{"green_lint": "r2", "refactor_lint": "r3"}},
		"final": map[string]any{"commit": "c", "tests": "t", "lint": "r4"}})
	measured := model.RecordMeasurements(run)
	if measured["cycles"] != 3 || measured["tdd_attempts"] != 2 || measured["lint_runs"] != 4 {
		t.Errorf("measurements %v", measured)
	}
	if got := model.Obj(run["measurements"]); got["lint_runs"] != 4 {
		t.Errorf("the run record holds %v", run["measurements"])
	}
}

func TestRvMeasurementsRecordWhatTheRunUsed(t *testing.T) {
	t.Parallel()
	run := rvRun(t, "qc", map[string]any{"cycle": 1, "integrations": 2, "integration_failures": []any{"a", "b", "c"}})
	b := model.Obj(run["budgets"])
	b["started_at"], b["ops_used"], b["repairs_used"] = model.NowS()-12.34, 8, 1
	m := model.RecordMeasurements(run)
	if wall := model.Float(m["wall_used_s"]); wall < 12.3 || wall > 12.5 {
		t.Errorf("wall_used_s %v, want about 12.3 (one decimal)", m["wall_used_s"])
	}
	if m["ops_used"] != 8 || m["repairs_used"] != 1 || m["static"] != 1 || m["integrations"] != 2 || m["integration_failures"] != 3 {
		t.Errorf("measurements %v", m)
	}
	if m["finished_at"] == nil {
		t.Error("no finished_at")
	}
}

func TestRvMeasurementsDoNotCountTimeSpentPaused(t *testing.T) {
	t.Parallel()
	run := rvRun(t, "paused", nil)
	now := model.NowS()
	b := model.Obj(run["budgets"])
	b["started_at"], b["paused_s"] = now-1000, 400.0
	run["paused_at"] = now - 100
	if wall := model.Float(model.RecordMeasurements(run)["wall_used_s"]); wall < 499 || wall > 501 {
		t.Errorf("wall_used_s %v, want 500: the clock stopped when the run paused", wall)
	}
}

func rvReview(role, verdict, commit string, voided bool) map[string]any {
	return map[string]any{"role": role, "verdict": verdict, "commit": commit, "voided": voided}
}

const rvCommit = "abcdef0123456789abcdef0123456789abcdef01"

func rvReviewed(t *testing.T, reviews ...any) model.Run {
	t.Helper()
	run := rvRun(t, "qc", nil)
	run["candidate"] = map[string]any{"commit": rvCommit}
	run["reviews"] = reviews
	return run
}

func TestRvCheckReviewsNeedsAPinnedCandidate(t *testing.T) {
	t.Parallel()
	run := rvRun(t, "qc", nil)
	if err := model.CheckReviews(run); err == nil || err.Error() != "check requires a pinned candidate" {
		t.Errorf("err = %v", err)
	}
}

func TestRvCheckReviewsNamesTheRoleWithNoReview(t *testing.T) {
	t.Parallel()
	err := model.CheckReviews(rvReviewed(t))
	want := "check requires an approving reviewer-bugs review on " + rvCommit[:12] + "; none recorded"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestRvCheckReviewsAcceptsAnApprovalOnTheCandidate(t *testing.T) {
	t.Parallel()
	if err := model.CheckReviews(rvReviewed(t, rvReview("reviewer-bugs", "approve", rvCommit, false))); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestRvCheckReviewsLetsTheLatestReviewDecide(t *testing.T) {
	t.Parallel()
	blocked := rvReviewed(t, rvReview("reviewer-bugs", "approve", rvCommit, false), rvReview("reviewer-bugs", "changes-requested", rvCommit, false))
	if err := model.CheckReviews(blocked); err == nil || !strings.Contains(err.Error(), "the latest reviewer-bugs review on "+rvCommit[:12]+" is 'changes-requested'") {
		t.Errorf("an approval followed by a change request: err = %v", err)
	}
	cleared := rvReviewed(t, rvReview("reviewer-bugs", "changes-requested", rvCommit, false), rvReview("reviewer-bugs", "approve", rvCommit, false))
	if err := model.CheckReviews(cleared); err != nil {
		t.Errorf("a change request followed by an approval: err = %v", err)
	}
	human := rvReviewed(t, rvReview("reviewer-bugs", "human-gated", rvCommit, false))
	if err := model.CheckReviews(human); err == nil || !strings.Contains(err.Error(), "is 'human-gated'") {
		t.Errorf("a human-gated review: err = %v", err)
	}
}

func TestRvCheckReviewsIgnoresAVoidedReviewAndAReviewOfAnotherCommit(t *testing.T) {
	t.Parallel()
	voided := rvReviewed(t, rvReview("reviewer-bugs", "approve", rvCommit, true))
	if err := model.CheckReviews(voided); err == nil || !strings.Contains(err.Error(), "none recorded") {
		t.Errorf("a voided approval counted: err = %v", err)
	}
	other := rvReviewed(t, rvReview("reviewer-bugs", "approve", strings.Repeat("1", 40), false))
	if err := model.CheckReviews(other); err == nil || !strings.Contains(err.Error(), "none recorded") {
		t.Errorf("an approval of another candidate counted: err = %v", err)
	}
}

func TestRvCheckReviewsNeedsEveryRequiredRole(t *testing.T) {
	t.Parallel()
	run := rvReviewed(t, rvReview("reviewer-bugs", "approve", rvCommit, false), rvReview("security", "approve", rvCommit, false))
	run["required_reviews"] = []any{"reviewer-bugs", "ux-copy"}
	if err := model.CheckReviews(run); err == nil || !strings.Contains(err.Error(), "approving ux-copy review") {
		t.Errorf("err = %v: a review by a role the run does not require must not stand in for ux-copy", err)
	}
	run["reviews"] = append(model.List(run["reviews"]), rvReview("ux-copy", "approve", rvCommit, false))
	if err := model.CheckReviews(run); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestRvQCPassedMeansEveryStepPassedOnTheCandidate(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		qc   any
		want bool
	}{
		{"passed on the candidate", map[string]any{"step": "passed", "commit": rvCommit}, true},
		{"still at review", map[string]any{"step": "review", "commit": rvCommit}, false},
		{"still at verification", map[string]any{"step": "verification", "commit": rvCommit}, false},
		{"still at static", map[string]any{"step": "static", "commit": rvCommit}, false},
		{"passed on another commit", map[string]any{"step": "passed", "commit": strings.Repeat("1", 40)}, false},
		{"never run", nil, false},
	} {
		run := rvReviewed(t)
		run["qc"] = c.qc
		if got := model.QCPassed(run); got != c.want {
			t.Errorf("%s: QCPassed = %v", c.name, got)
		}
	}
	noCandidate := rvRun(t, "qc", nil)
	noCandidate["qc"] = map[string]any{"step": "passed", "commit": ""}
	if model.QCPassed(noCandidate) {
		t.Error("QC counted with no candidate pinned")
	}
}
