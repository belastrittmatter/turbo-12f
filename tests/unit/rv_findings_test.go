package unit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// Python test_review_findings.ChangesRequestedLoop: a reviewer who blocks the candidate sends the
// run back to the analyzer; the findings come to nobody else first; a new commit answers them.

// rvBlocked is a run at the analyzer in review-fix mode: the reviewer blocked the candidate with F1.
func rvBlocked(t *testing.T) (*actEnv, string) {
	t.Helper()
	a := newAct(t, actSetup{})
	a.ts.tests = rvTests
	a.toReview()
	commit := a.candidate()
	a.rvReviewCall("blocked", rvFindings).ok(t)
	return a, commit
}

func (a *actEnv) rvDirectiveOnly() res {
	a.t.Helper()
	a.call("analyzer", "test_list_ready", map[string]any{"items": []any{}, "gaps": []any{}, "directives": []any{"F1: tidy greet"}}, nil).ok(a.t)
	a.refactor(nil).ok(a.t)
	a.noCheat().ok(a.t)
	return a.tddStep()
}

func TestRvTheRunGoesBackToTheAnalyzerInReviewFixMode(t *testing.T) {
	t.Parallel()
	a, commit := rvBlocked(t)
	if a.phase() != "tdd" || a.step() != "analyzer" || model.Str(a.tddRecord()["mode"]) != "review-fix" {
		t.Errorf("phase %s, step %s, mode %v", a.phase(), a.step(), a.tddRecord()["mode"])
	}
	if a.budget("repairs_used") != 1 {
		t.Errorf("repairs used %d, want 1", a.budget("repairs_used"))
	}
	if a.candidate() != commit {
		t.Errorf("candidate %s, want the reviewed %s", a.candidate(), commit)
	}
}

func TestRvAnalyzerContextCarriesTheChangesRequestedReview(t *testing.T) {
	t.Parallel()
	a, _ := rvBlocked(t)
	_, context := a.context("analyzer")
	if context["mode"] != "review-fix" {
		t.Errorf("mode %v", context["mode"])
	}
	var ids []string
	for _, f := range context["findings"].([]any) {
		ids = append(ids, model.Str(model.Obj(f)["id"]))
	}
	if strings.Join(ids, ",") != "F1" || !strings.Contains(toJSON(t, context["findings"]), rvFinding) {
		t.Errorf("findings %v", context["findings"])
	}
	var statuses []string
	for _, i := range context["items"].([]any) {
		statuses = append(statuses, model.Str(model.Obj(i)["status"]))
	}
	if strings.Join(statuses, ",") != "done" {
		t.Errorf("item statuses %v", statuses)
	}
}

func TestRvTheFindingsNeverReachGreenBeforeTheAnalyzerHasAnswered(t *testing.T) {
	t.Parallel()
	a, _ := rvBlocked(t)
	r := a.t12(a.base("context", "--role", "green", "--phase", "tdd")...).ok(t)
	_, data, _ := strings.Cut(r.out, contextMarker)
	var context map[string]any
	if err := json.Unmarshal([]byte(data), &context); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(data, rvFinding) || context["findings"] != nil {
		t.Errorf("green was handed the findings: %v", context["findings"])
	}
}

func TestRvFinishingWithoutANewCommitIsRefused(t *testing.T) {
	t.Parallel()
	a, _ := rvBlocked(t)
	before := a.candidate()
	r := a.rvDirectiveOnly()
	if r.code != 1 || !strings.Contains(strings.ToLower(r.err), "changes") || !strings.Contains(strings.ToLower(r.err), "no new commit") {
		t.Fatalf("exit %d, stderr %q; want a refusal naming the changes and the missing commit", r.code, r.err)
	}
	if a.candidate() != before || a.phase() != "paused" || a.step() != "green" {
		t.Errorf("candidate %s (was %s), phase %s, step %s", a.candidate(), before, a.phase(), a.step())
	}
}

func TestRvASecondCycleAnswersTheFindingAndReachesLocalVerified(t *testing.T) {
	t.Parallel()
	a, commit := rvBlocked(t)
	a.analyze(map[string]any{"text": "greet('') falls back to the default name", "kind": "edge", "tier": "unit",
		"source": "F1: " + rvFinding, "needed": "greet that formats an empty name", "criteria": []any{1}}).ok(t)
	if a.step() != "red" {
		t.Fatalf("step %s, want red", a.step())
	}
	a.w.write("tests/test_greet_empty.py", rvEmpty)
	a.call("red", "red_test_ready", map[string]any{"item_id": "T2", "test_file": "tests/test_greet_empty.py", "test_name": "test_empty",
		"last_assertion_line": 7, "defeats": "greet that formats an empty name", "add_items": []any{}}, nil).ok(t)
	a.green(map[string]string{"app.py": rvApp3}).ok(t)
	a.refactor(nil).ok(t)
	a.noCheat().ok(t)
	a.tddStep().ok(t)
	if a.phase() != "qc" || a.qcStep() != "static" || model.Int(a.tddRecord()["cycle"]) != 2 || a.candidate() == commit {
		t.Fatalf("phase %s, cycle %v, candidate %s (was %s)", a.phase(), a.tddRecord()["cycle"], a.candidate(), commit)
	}
	if reviews := a.rvReviews(); len(reviews) != 1 || reviews[0]["voided"] != true {
		t.Errorf("the new candidate did not void the review: %v", reviews)
	}
	if status := a.staticRecord("unit")["status"]; status != "pending" {
		t.Errorf("static check status %v, want pending again", status)
	}
	a.rvRunQC()
	a.rvReviewCall("merge-ready", []any{}).ok(t)
	a.review("reviewer-quality", "approve").ok(t)
	a.check().ok(t)
	if a.phase() != "local-verified" {
		t.Fatalf("phase %s, want local-verified", a.phase())
	}
	a.t12(a.base("verify")...).ok(t)
	reviews := a.rvReviews()
	if len(reviews) != 3 || reviews[0]["verdict"] != "changes-requested" || reviews[1]["verdict"] != "approve" || reviews[2]["role"] != "reviewer-quality" {
		t.Fatalf("reviews %v", reviews)
	}
	if reviews[1]["prior_review"] != model.Obj(reviews[0]["report"])["name"] {
		t.Errorf("prior_review %v, want the first report %v", reviews[1]["prior_review"], model.Obj(reviews[0]["report"])["name"])
	}
}

func TestRvFinishingWithoutANewCommitPausesWithTheReportInTheQuestion(t *testing.T) {
	t.Parallel()
	a, _ := rvBlocked(t)
	a.rvDirectiveOnly()
	record := a.record()
	if record["phase"] != "paused" {
		t.Fatalf("phase %v", record["phase"])
	}
	text := rvReadEvidence(t, a.h, a.rvReviews()[0]["report"])
	if !strings.Contains(text, rvFinding) {
		t.Fatalf("the report does not hold the finding: %q", text)
	}
	var open []map[string]any
	for _, e := range model.List(record["escalations"]) {
		if model.Obj(e)["answer"] == nil {
			open = append(open, model.Obj(e))
		}
	}
	if len(open) != 1 || !strings.Contains(model.Str(open[0]["question"]), text) || open[0]["kind"] != "no-new-commit" {
		t.Fatalf("open questions %v", open)
	}
	types := a.eventTypes()
	if indexOf(types, "tdd-final-failed") > indexOf(types, "human-contact") || indexOf(types, "tdd-final-failed") < 0 {
		t.Errorf("events %v: the refusal must be logged before the human is asked", types)
	}
}

func indexOf(list []string, want string) int {
	for i, s := range list {
		if s == want {
			return i
		}
	}
	return -1
}

func TestRvAnUncleanWorktreeRefusalLeavesPhaseAndEscalationsAlone(t *testing.T) {
	t.Parallel()
	a, _ := rvBlocked(t)
	a.call("analyzer", "test_list_ready", map[string]any{"items": []any{}, "gaps": []any{}, "directives": []any{"F1: tidy greet"}}, nil).ok(t)
	a.refactor(nil).ok(t)
	a.noCheat().ok(t)
	a.w.write("scratch.txt", "dirty\n")
	phase := a.phase()
	a.tddStep().refused(t, "uncommitted")
	if record := a.record(); record["phase"] != phase || len(model.List(record["escalations"])) != 0 {
		t.Errorf("phase %v (was %s), escalations %v", record["phase"], phase, record["escalations"])
	}
	delete(a.w.files, "scratch.txt")
	a.tddStep().refused(t, "no new commit")
	if a.phase() != "paused" {
		t.Errorf("phase %s, want paused", a.phase())
	}
}

func TestRvAnAnsweredEscalationThenANewCommitFinishes(t *testing.T) {
	t.Parallel()
	a, commit := rvBlocked(t)
	a.rvDirectiveOnly()
	a.t12(a.base("resume", "--answer", "fix the empty-name contract")...).ok(t)
	if a.phase() != "tdd" || a.step() != "green" {
		t.Fatalf("phase %s, step %s after the answer", a.phase(), a.step())
	}
	a.green(map[string]string{"app.py": rvApp3}).ok(t)
	a.refactor(nil).ok(t)
	a.tddStep().ok(t)
	if a.phase() != "qc" || a.candidate() == commit {
		t.Errorf("phase %s, candidate %s (was %s)", a.phase(), a.candidate(), commit)
	}
}
