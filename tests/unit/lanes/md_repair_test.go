package lanes

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// mdOverflowRun is a run in phase tdd, at the lanes step, after a merge: the state a tier overflow
// starts from. Its attempts are not zero, as a repair must reset them.
func mdOverflowRun(repairsUsed int) model.Run {
	return model.Run{
		"task_id": "demo-1", "phase": "tdd", "prior_phase": nil, "escalations": []any{},
		"budgets": map[string]any{"repairs_used": repairsUsed, "repair_cap": 3},
		"tdd": map[string]any{"step": "lanes", "mode": "initial", "findings": nil,
			"attempts": map[string]any{"analyzer": 1, "red": 2, "green": 3, "refactor": 0}},
	}
}

func TestMdATierOverflowSendsTheRunToTheAnalyzerInTierFixModeAsOneRepair(t *testing.T) {
	t.Parallel()
	run := mdOverflowRun(0)
	ref := map[string]any{"name": "tier-overflow-2.json", "sha256": "x"}
	phase, err := model.RepairOrPause(run, "tier-overflow", ref)
	if err != nil || phase != "tdd" || run["phase"] != "tdd" {
		t.Fatalf("RepairOrPause = %q, %v; run phase %v; want tdd", phase, err, run["phase"])
	}
	if used := model.Int(model.Obj(run["budgets"])["repairs_used"]); used != 1 {
		t.Errorf("repairs_used %d, want 1", used)
	}
	loop := model.Obj(run["tdd"])
	if loop["step"] != "analyzer" || loop["mode"] != "tier-fix" {
		t.Errorf("step %v mode %v, want analyzer tier-fix", loop["step"], loop["mode"])
	}
	findings := model.Obj(loop["findings"])
	if findings["source"] != "tier-overflow" || model.Obj(findings["report"])["name"] != "tier-overflow-2.json" {
		t.Errorf("findings %v, want the tier-overflow report", findings)
	}
	for step, n := range model.Obj(loop["attempts"]) {
		if model.Int(n) != 0 {
			t.Errorf("attempts[%s] = %v, a repair starts with fresh attempts", step, n)
		}
	}
	if got := model.NextStep(run); got != "analyzer: analyze" {
		t.Errorf("next step %q, want the analyzer", got)
	}
	if len(model.List(run["escalations"])) != 0 {
		t.Errorf("a repair under the cap asked a human: %v", run["escalations"])
	}
}

func TestMdTheLastTierOverflowRepairUnderTheCapStillRepairsAndOnePastItPauses(t *testing.T) {
	t.Parallel()
	under := mdOverflowRun(2)
	if phase, err := model.RepairOrPause(under, "tier-overflow", map[string]any{"name": "r.json"}); err != nil || phase != "tdd" {
		t.Fatalf("the third repair of three: %q, %v; want tdd", phase, err)
	}

	run := mdOverflowRun(3)
	phase, err := model.RepairOrPause(run, "tier-overflow", map[string]any{"name": "tier-overflow-4.json"})
	if err != nil || phase != "paused" || run["phase"] != "paused" || run["prior_phase"] != "tdd" {
		t.Fatalf("past the cap: %q, %v; run phase %v prior %v; want paused from tdd", phase, err, run["phase"], run["prior_phase"])
	}
	if _, stopped := run["stop_reason"]; stopped {
		t.Error("a run past the repair cap is paused for a human, not stopped")
	}
	escalations := model.List(run["escalations"])
	if len(escalations) != 1 {
		t.Fatalf("%d escalations, want one", len(escalations))
	}
	esc := model.Obj(escalations[0])
	if esc["kind"] != "repair-cap" || esc["answer"] != nil || !strings.Contains(model.Str(esc["question"]), "tier-overflow-4.json") ||
		!strings.Contains(model.Str(esc["question"]), "tier-overflow") {
		t.Errorf("escalation %v, want an open repair-cap question naming the source and its report", esc)
	}
	if model.OpenEscalation(run) == nil || !strings.HasPrefix(model.NextStep(run), "human: answer") {
		t.Errorf("next step %q, want a human to answer", model.NextStep(run))
	}
	loop := model.Obj(run["tdd"])
	if loop["step"] != "analyzer" || loop["mode"] != "tier-fix" {
		t.Errorf("paused at step %v mode %v: the answer resumes into the tier fix", loop["step"], loop["mode"])
	}
}

func TestMdAnUnknownRepairSourceNamesTierOverflowAmongTheValidOnes(t *testing.T) {
	t.Parallel()
	run := mdOverflowRun(0)
	_, err := model.RepairOrPause(run, "lint", map[string]any{"name": "r"})
	if err == nil || !strings.Contains(err.Error(), "'tier-overflow'") {
		t.Errorf("RepairOrPause(lint) = %v, want a refusal that lists 'tier-overflow'", err)
	}
	if run["phase"] != "tdd" || model.Int(model.Obj(run["budgets"])["repairs_used"]) != 0 {
		t.Errorf("a refused source changed the run: %v", run)
	}
}
