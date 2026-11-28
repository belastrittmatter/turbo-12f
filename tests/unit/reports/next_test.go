package reports_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func tddRun(phase string, step string) model.Run {
	return model.Run{"phase": phase, "prior_phase": nil,
		"static": []any{map[string]any{"name": "unit", "command": []any{"true"}}},
		"tdd":    map[string]any{"step": step}, "required_reviews": []any{"reviewer-bugs", "reviewer-quality"},
		"candidate": nil, "reviews": []any{}, "escalations": []any{}}
}

// qcRun is a run in phase qc whose candidate c1 is at the given QC step.
func qcRun(step string) model.Run {
	run := tddRun("qc", "done")
	run["candidate"] = map[string]any{"commit": "c1"}
	qc := model.NewQC(run, "c1")
	qc["step"] = step
	run["qc"] = qc
	return run
}

func approval(role, commit string) map[string]any {
	return map[string]any{"role": role, "commit": commit, "voided": false, "verdict": "approve", "session": "s-" + role}
}

func TestReadyStartsWithTheAnalyzer(t *testing.T) {
	t.Parallel()
	if got := model.NextStep(tddRun("ready", "analyzer")); got != "analyzer: analyze" {
		t.Errorf("next = %q", got)
	}
}

func TestEveryTddStepNamesItsActor(t *testing.T) {
	t.Parallel()
	expected := map[string]string{
		"analyzer": "analyzer: analyze", "lanes": "lanes: in flight", "red": "red: red", "green": "green: green",
		"refactor": "refactor: refactor", "integration-green": "green: green", "engineer": "engineer: engineer", "final": "tdd-step", "done": "tdd-step",
	}
	if len(expected) != len(model.TDDSteps) {
		t.Fatalf("the table names %d steps, the loop has %d: %v", len(expected), len(model.TDDSteps), model.TDDSteps)
	}
	for _, step := range model.TDDSteps {
		if got := model.NextStep(tddRun("tdd", step)); got != expected[step] {
			t.Errorf("step %s: next = %q, want %q", step, got, expected[step])
		}
	}
}

func TestATddRunWithoutAStepStartsWithTheAnalyzer(t *testing.T) {
	t.Parallel()
	run := tddRun("tdd", "")
	run["tdd"] = map[string]any{}
	if got := model.NextStep(run); got != "analyzer: analyze" {
		t.Errorf("next = %q", got)
	}
}

func TestTheStaticAndVerificationStepsRunAsTheQCScriptStep(t *testing.T) {
	t.Parallel()
	for _, step := range []string{model.QCStatic, model.QCVerification} {
		if got := model.NextStep(qcRun(step)); got != "qc" {
			t.Errorf("QC step %s: next = %q, want qc", step, got)
		}
	}
	run := qcRun(model.QCStatic)
	run["qc"].(map[string]any)["static"].([]any)[0].(map[string]any)["status"] = "passed"
	if got := model.NextStep(run); got != "qc" {
		t.Errorf("with a static check passed next = %q, want qc", got)
	}
}

func TestAQCRecordWithNoStepIsAQCStep(t *testing.T) {
	t.Parallel()
	if got := model.NextStep(tddRun("qc", "done")); got != "qc" {
		t.Errorf("next = %q", got)
	}
}

func TestTheReviewStepAsksEachRequiredRoleInOrderThenCheck(t *testing.T) {
	t.Parallel()
	run := qcRun(model.QCReview)
	run["required_reviews"] = []any{"reviewer-bugs", "reviewer-quality", "ux-copy"}
	if got := model.NextStep(run); got != "reviewer-bugs: review" {
		t.Errorf("next = %q", got)
	}
	run["reviews"] = []any{approval("reviewer-bugs", "c1")}
	if got := model.NextStep(run); got != "reviewer-quality: review" {
		t.Errorf("after reviewer-bugs next = %q", got)
	}
	run["reviews"] = []any{approval("reviewer-bugs", "c1"), approval("reviewer-quality", "c1")}
	if got := model.NextStep(run); got != "ux-copy: review" {
		t.Errorf("after both built-in reviews next = %q", got)
	}
	run["reviews"] = []any{approval("reviewer-bugs", "c1"), approval("reviewer-quality", "c1"), approval("ux-copy", "c1")}
	run["qc"].(map[string]any)["step"] = model.QCPassedStep
	if got := model.NextStep(run); got != "check" {
		t.Errorf("after every review next = %q, want check", got)
	}
}

func TestADefaultRunNeedsBothBuiltInReviewRoles(t *testing.T) {
	t.Parallel()
	if got := model.DefaultReviews; len(got) != 2 || got[0] != "reviewer-bugs" || got[1] != "reviewer-quality" {
		t.Errorf("DefaultReviews = %v", got)
	}
}

func TestAChangesRequestedReviewIsNotAnApproval(t *testing.T) {
	t.Parallel()
	run := qcRun(model.QCReview)
	blocked := approval("reviewer-bugs", "c1")
	blocked["verdict"] = "changes-requested"
	run["reviews"] = []any{blocked}
	if got := model.NextStep(run); got != "reviewer-bugs: review" {
		t.Errorf("next = %q", got)
	}
}

func TestAReviewOfAnotherCandidateDoesNotCount(t *testing.T) {
	t.Parallel()
	run := qcRun(model.QCReview)
	run["candidate"] = map[string]any{"commit": "c2"}
	run["reviews"] = []any{approval("reviewer-bugs", "c1")}
	if got := model.NextStep(run); got != "reviewer-bugs: review" {
		t.Errorf("next = %q", got)
	}
}

func TestAVoidedReviewDoesNotCount(t *testing.T) {
	t.Parallel()
	run := qcRun(model.QCReview)
	voided := approval("reviewer-bugs", "c1")
	voided["voided"] = true
	run["reviews"] = []any{voided}
	if got := model.NextStep(run); got != "reviewer-bugs: review" {
		t.Errorf("next = %q", got)
	}
}

func TestAPassedQCNamesCheckNotQCAgain(t *testing.T) {
	t.Parallel()
	if got := model.NextStep(qcRun(model.QCPassedStep)); got != "check" {
		t.Errorf("next = %q, want check (naming qc again would stop the runner before check)", got)
	}
}

func TestTerminalAndPausedLines(t *testing.T) {
	t.Parallel()
	if got := model.NextStep(tddRun("local-verified", "done")); got != "human: merge" {
		t.Errorf("verified: %q", got)
	}
	stopped := tddRun("stopped", "done")
	stopped["stop_reason"] = "abandoned"
	if got := model.NextStep(stopped); got != "stopped: abandoned" {
		t.Errorf("stopped: %q", got)
	}
	paused := tddRun("paused", "done")
	paused["prior_phase"] = "tdd"
	if got := model.NextStep(paused); got != "human: resume (was tdd)" {
		t.Errorf("paused: %q", got)
	}
	paused["escalations"] = []any{map[string]any{"question": "which?", "answer": nil}}
	if got := model.NextStep(paused); got != "human: answer 'which?'" {
		t.Errorf("asked: %q", got)
	}
	paused["escalations"] = []any{map[string]any{"question": "which?", "answer": "this"}}
	if got := model.NextStep(paused); got != "human: resume (was tdd)" {
		t.Errorf("answered: %q", got)
	}
	if got := model.NextStep(model.Run{"phase": "unadmitted"}); got != "prepare" {
		t.Errorf("unadmitted: %q", got)
	}
}

func TestTheLanesStepWaitsUntilEveryLaneIsMerged(t *testing.T) {
	t.Parallel()
	run := tddRun("tdd", "lanes")
	if got := model.NextStep(run); got != "lanes: in flight" {
		t.Errorf("no lane table: %q", got)
	}
	run["lanes"] = []any{map[string]any{"unit": "U1", "status": "merged"}, map[string]any{"unit": "U2", "status": "active"}}
	if got := model.NextStep(run); got != "lanes: in flight" {
		t.Errorf("one lane active: %q", got)
	}
	run["lanes"] = []any{map[string]any{"unit": "U1", "status": "merged"}, map[string]any{"unit": "U2", "status": "merged"}}
	if got := model.NextStep(run); got != "tdd-step" {
		t.Errorf("all merged: %q", got)
	}
}
