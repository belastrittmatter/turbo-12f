package unit

import (
	"os"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The review command and what a review does to the run: the last required approval passes QC (the
// run stays in phase qc, check next), changes-requested sends it back, human-gated pauses it, and
// a new candidate voids what was said about the old one.

func TestRvTheLastRequiredApprovalPassesQC(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	r := a.review("reviewer-bugs", "approve").ok(t)
	if strings.Contains(r.out, "check next") || a.phase() != "qc" || a.qcStep() != "review" {
		t.Errorf("out %q, phase %s, QC step %s: one of two roles must not finish QC", r.out, a.phase(), a.qcStep())
	}
	if next := model.NextStep(a.record()); next != "reviewer-quality: review" {
		t.Errorf("next step %q", next)
	}
	r = a.review("reviewer-quality", "approve").ok(t)
	if !strings.HasSuffix(r.out, " — every required review approves, check next\n") || a.phase() != "qc" || a.qcStep() != "passed" {
		t.Errorf("out %q, phase %s, QC step %s", r.out, a.phase(), a.qcStep())
	}
	if next := model.NextStep(a.record()); next != "check" {
		t.Errorf("next step %q", next)
	}
	review := a.rvReviews()[0]
	if review["verdict"] != "approve" || review["commit"] != a.candidate() || review["voided"] != false || review["session"] != "sess-reviewer-bugs" {
		t.Errorf("review %v", review)
	}
	if a.lastEvent("reviewed")["detail"].(map[string]any)["verdict"] != "approve" || a.budget("ops_used") == 0 {
		t.Errorf("events %v", a.eventTypes())
	}
}

func TestRvAnApprovalOfOneOfTwoRequiredRolesLeavesQCInReview(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvUXReviewer)
	a.toReview()
	r := a.rvRoleReview("reviewer-bugs", "approve").ok(t)
	if strings.Contains(r.out, "check next") || a.qcStep() != "review" {
		t.Errorf("out %q, QC step %s: one of two roles must not finish QC", r.out, a.qcStep())
	}
	r = a.rvRoleReview("ux-copy", "approve").ok(t)
	if !strings.Contains(r.out, "check next") || a.qcStep() != "passed" {
		t.Errorf("out %q, QC step %s, want passed once both approve", r.out, a.qcStep())
	}
}

func TestRvAProjectReviewRoleBlocksCheckUntilItApproves(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvUXReviewer)
	a.toReview()
	a.rvRoleReview("reviewer-bugs", "approve").ok(t)
	a.check().refused(t, "check requires every QC step passed on the candidate; QC is at 'review'")
	a.rvRoleReview("ux-copy", "approve").ok(t)
	a.check().ok(t)
	if a.phase() != "local-verified" {
		t.Errorf("phase %s, want local-verified", a.phase())
	}
}

func TestRvAChangesRequestedAfterAnotherRolesApprovalSendsTheRunBackAndVoidsBoth(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvUXReviewer)
	a.toReview()
	a.rvRoleReview("reviewer-bugs", "approve").ok(t)
	a.rvRoleReview("ux-copy", "changes-requested").ok(t)
	if a.phase() != "tdd" || a.step() != "analyzer" || a.budget("repairs_used") != 1 {
		t.Fatalf("phase %s, step %s, repairs %d", a.phase(), a.step(), a.budget("repairs_used"))
	}
	a.answerReview("tidy greet")
	a.rvRunQC()
	for i, review := range a.rvReviews() {
		if review["voided"] != true {
			t.Errorf("review %d (%v) of the old candidate stands: %v", i, review["role"], review)
		}
	}
	a.rvRoleReview("reviewer-bugs", "approve").ok(t)
	if a.qcStep() != "review" {
		t.Errorf("QC step %s: the bug reviewer's new approval alone must not pass QC", a.qcStep())
	}
	a.check().refused(t, "QC is at 'review'")
}

func TestRvChangesRequestedSendsTheRunBackToTheAnalyzer(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	r := a.review("reviewer-quality", "changes-requested").ok(t)
	if !strings.Contains(r.out, "back to tdd at the analyzer") {
		t.Errorf("out %q", r.out)
	}
	record := a.tddRecord()
	if a.phase() != "tdd" || record["step"] != "analyzer" || record["mode"] != "review-fix" {
		t.Errorf("phase %s, step %v, mode %v", a.phase(), record["step"], record["mode"])
	}
	if model.Obj(record["findings"])["source"] != "review" || a.budget("repairs_used") != 1 {
		t.Errorf("findings %v, repairs %d", record["findings"], a.budget("repairs_used"))
	}
	if count(a.eventTypes(), "tdd-repair") != 1 {
		t.Errorf("events %v", a.eventTypes())
	}
	a.check().refused(t, "check requires phase 'qc', run is 'tdd'")
}

func TestRvChangesRequestedPastTheRepairCapPausesForAHuman(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.rvEdit(func(run model.Run) { model.Obj(run["budgets"])["repair_cap"] = 0 })
	r := a.review("reviewer-bugs", "changes-requested").ok(t)
	if !strings.Contains(r.out, "the repair cap (0) is exceeded, run paused for a human") || a.phase() != "paused" {
		t.Errorf("out %q, phase %s", r.out, a.phase())
	}
	if esc := model.Obj(model.List(a.record()["escalations"])[0]); esc["kind"] != "repair-cap" {
		t.Errorf("escalation %v", esc)
	}
}

func TestRvAHumanGatedReviewPausesForAHuman(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.review("reviewer-bugs", "human-gated").ok(t)
	if a.phase() != "paused" {
		t.Fatalf("phase %s, want paused", a.phase())
	}
	record := a.record()
	escalations := model.List(record["escalations"])
	if last := model.Obj(escalations[len(escalations)-1]); last["kind"] != "human-gated" || last["answer"] != nil {
		t.Errorf("escalation %v", last)
	}
	if a.budget("repairs_used") != 0 {
		t.Errorf("repairs used %d: a human gate is not a repair", a.budget("repairs_used"))
	}
	a.t12(a.base("resume", "--answer", "yes, ship the migration")...).ok(t)
	if a.phase() != "qc" || a.qcStep() != "review" {
		t.Fatalf("phase %s, QC step %s after the answer, want qc, review", a.phase(), a.qcStep())
	}
	a.approveAll()
	a.check().ok(t)
	if a.phase() != "local-verified" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestRvANewCandidateVoidsTheReview(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.review("reviewer-bugs", "changes-requested").ok(t)
	a.answerReview("tidy greet")
	a.rvRunQC()
	reviews := a.rvReviews()
	if reviews[0]["voided"] != true || reviews[0]["voided_reason"] == nil {
		t.Fatalf("the old review stands: %v", reviews[0])
	}
	a.check().refused(t, "QC is at 'review'")
	a.approveAll()
	reviews = a.rvReviews()
	if reviews[1]["prior_review"] != model.Obj(reviews[0]["report"])["name"] {
		t.Errorf("prior_review %v, want %v", reviews[1]["prior_review"], model.Obj(reviews[0]["report"])["name"])
	}
	a.check().ok(t)
	if a.phase() != "local-verified" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestRvReviewReportStoredAndVerified(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.review("reviewer-bugs", "approve").ok(t)
	report := model.Obj(a.rvReviews()[0]["report"])
	if report["name"] != "review-reviewer-bugs-1.md" || rvReadEvidence(t, report) != "reviewed the candidate\n" {
		t.Fatalf("report %v", report)
	}
	a.t12(a.base("verify")...).ok(t)
	f, err := os.OpenFile(model.Str(report["path"]), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("forged\n")
	f.Close()
	if r := a.t12(a.base("verify")...); r.code != 1 || !strings.Contains(r.out+r.err, "FAIL evidence-refs") {
		t.Errorf("exit %d: %q %q", r.code, r.out, r.err)
	}
}

func TestRvEachReviewOfARoleIsItsOwnNumberedReport(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.review("reviewer-bugs", "changes-requested").ok(t)
	a.answerReview("tidy greet")
	a.rvRunQC()
	a.review("reviewer-bugs", "approve").ok(t)
	var names []string
	for _, r := range a.rvReviews() {
		names = append(names, model.Str(model.Obj(r["report"])["name"]))
	}
	if strings.Join(names, ",") != "review-reviewer-bugs-1.md,review-reviewer-bugs-2.md" {
		t.Errorf("report names %v", names)
	}
}

// rvRefused makes a review at the point a test has set up and wants it refused with nothing recorded.
func (a *actEnv) rvRefused(want string, args ...string) {
	a.t.Helper()
	ops, reviews, events := a.budget("ops_used"), len(a.rvReviews()), count(a.eventTypes(), "reviewed")
	phase := a.phase()
	a.t12(append([]string{"review"}, args...)...).refused(a.t, want)
	if len(a.rvReviews()) != reviews || a.phase() != phase || a.budget("ops_used") != ops || count(a.eventTypes(), "reviewed") != events {
		a.t.Errorf("a refused review changed the run: reviews %v, phase %s (was %s), ops %d (was %d)",
			a.rvReviews(), a.phase(), phase, a.budget("ops_used"), ops)
	}
}

func (a *actEnv) rvReviewArgs(role, session, report string) []string {
	return []string{"--home", a.home, "--task-id", actTaskID, "--role", role, "--session", session, "--verdict", "approve", "--report", report}
}

func TestRvAReviewIsRefusedForARoleThatIsNotAReviewRole(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	report := a.actFile("Verdict: approve\n", ".md")
	a.rvRefused("'green' is a green role; only review roles record reviews", a.rvReviewArgs("green", "sess-green", report)...)
	for _, gone := range []string{"reviewer", "ux-copy", "builder", "qa", "test-writer", "security"} {
		a.rvRefused("role '"+gone+"' is not in this run", a.rvReviewArgs(gone, "sess-x", report)...)
	}
}

func TestRvAReviewOutsideTheQCStepReviewIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toFinal()
	report := a.actFile("Verdict: approve\n", ".md")
	a.rvRefused("review requires phase 'qc', run is 'tdd'", a.rvReviewArgs("reviewer-bugs", "sess-reviewer-bugs", report)...)
	a.tddStep().ok(t)
	a.rvRefused("review requires the QC step 'review', QC is at 'static'", a.rvReviewArgs("reviewer-bugs", "sess-reviewer-bugs", report)...)
	a.qc().ok(t)
	a.rvRefused("review requires the QC step 'review', QC is at 'verification'", a.rvReviewArgs("reviewer-bugs", "sess-reviewer-bugs", report)...)
	a.rvRunQC()
	a.approveAll()
	a.rvRefused("review requires the QC step 'review', QC is at 'passed'", a.rvReviewArgs("reviewer-bugs", "sess-reviewer-bugs", report)...)
}

func TestRvAReviewerCannotUseASessionAnotherRoleHas(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.rvRefused("session 'sess-green' is already bound to the green role", a.rvReviewArgs("reviewer-bugs", "sess-green", a.actFile("ok\n", ".md"))...)
	a.rvRefused("--session is required for the reviewer-bugs role", a.rvReviewArgs("reviewer-bugs", " ", a.actFile("ok\n", ".md"))...)
}

func TestRvAReviewIsRefusedWhenTheHeadMovedOrTheWorktreeIsGone(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	report := a.actFile("ok\n", ".md")
	moved := a.w.head
	a.w.head = strings.Repeat("b", 40)
	a.rvRefused("refusing review: HEAD moved since the final step", a.rvReviewArgs("reviewer-bugs", "sess-reviewer-bugs", report)...)
	a.w.head = moved
	delete(a.git.repos, a.worktree)
	a.rvRefused("worktree missing or not a git repo", a.rvReviewArgs("reviewer-bugs", "sess-reviewer-bugs", report)...)
}

func TestRvAReviewNeedsAReportThatExistsAndSaysSomething(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	missing := a.actFile("x", ".md") + ".gone"
	a.rvRefused("review report not found: "+missing, a.rvReviewArgs("reviewer-bugs", "sess-reviewer-bugs", missing)...)
	a.rvRefused("review report is empty", a.rvReviewArgs("reviewer-bugs", "sess-reviewer-bugs", a.actFile(" \n\t\n", ".md"))...)
}

func TestRvAReviewVerdictOutsideTheThreeIsAUsageError(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	r := a.t12(a.base("review", "--role", "reviewer-bugs", "--session", "sess-reviewer-bugs", "--verdict", "lgtm", "--report", a.actFile("ok\n", ".md"))...)
	if r.code != 2 || !strings.Contains(r.err, "--verdict must be one of") || len(a.rvReviews()) != 0 {
		t.Errorf("exit %d, stderr %q", r.code, r.err)
	}
}

func TestRvCheckBeforeEveryReviewIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.check().refused(t, "check requires every QC step passed on the candidate; QC is at 'review'")
	a.review("reviewer-bugs", "approve").ok(t)
	a.check().refused(t, "QC is at 'review'")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}
