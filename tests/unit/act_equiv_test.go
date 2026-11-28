package unit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// mutant_equivalent through `act`, the reviewers' context, and `t12 verify`. The run is put in the
// state a surviving mutant leaves (the mutation check itself needs a real worktree), then the worker
// answers with the tool.

// withSurvivor sets the run as the final step leaves it after a survivor: the fix step in mutant mode.
func (a *actEnv) withSurvivor(step string) {
	a.t.Helper()
	run := a.record()
	tdd := model.Obj(run["tdd"])
	tdd["step"], tdd["mode"] = step, "mutant"
	tdd["mutant"] = map[string]any{"description": "app.py:2 in greet: operator gt-to-ge: `n > 0` became `n >= 0`",
		"fingerprint": "fp-act", "file": "app.py", "line": 2, "function": "greet", "operator": "gt-to-ge",
		"original": "n > 0", "mutated": "n >= 0"}
	tdd["findings"] = map[string]any{"source": "mutation", "report": map[string]any{"name": "mutation-survived-1.txt"}}
	model.Obj(run["budgets"])["repairs_used"] = 1
	a.save(run, "mutation-survived", map[string]any{"fingerprint": "fp-act"})
}

func (a *actEnv) claim(role, reason string) res {
	return a.call(role, "mutant_equivalent", map[string]any{"reason": reason}, nil)
}

func TestActRedClaimsAMutantEquivalentAndTheFinalPinsTheCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toFinal()
	a.withSurvivor("red")
	a.claim("red", "zero never reaches the comparison: the caller rejects it first").ok(t)
	if a.step() != "final" || a.phase() != "tdd" || a.tddRecord()["mutant"] != nil || a.tddRecord()["mode"] != "initial" {
		t.Fatalf("step %s phase %s mode %v mutant %v", a.step(), a.phase(), a.tddRecord()["mode"], a.tddRecord()["mutant"])
	}
	if used := a.budget("repairs_used"); used != 0 {
		t.Errorf("repairs used %d, want the survivor's send-back refunded", used)
	}
	if got := model.NextStep(a.record()); got != "tdd-step" {
		t.Errorf("next = %q, want tdd-step", got)
	}
	event := a.lastEvent("mutant-equivalent")
	detail := model.Obj(event["detail"])
	if detail["fingerprint"] != "fp-act" || detail["role"] != "red" || !strings.Contains(model.Str(detail["reason"]), "zero never reaches") {
		t.Errorf("mutant-equivalent detail %v", detail)
	}
	a.tddStep().ok(t)
	if a.phase() != "qc" {
		t.Fatalf("phase %s after the final, want qc", a.phase())
	}
	if code, out, stderr := t12deps(a.live(), "verify", "--home", a.home, "--task-id", actTaskID); code != 0 || out != verifyAllPass {
		t.Errorf("verify: %d %q %q", code, out, stderr)
	}
	out := filepath.Join(t.TempDir(), "manifest.txt")
	a.t12(a.base("manifest", "--out", out)...).ok(t)
	manifest, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "claimed equivalent by red: app.py:2 in greet") ||
		!strings.Contains(string(manifest), "zero never reaches the comparison") {
		t.Errorf("the manifest does not list the claim:\n%s", manifest)
	}
	context := a.reviewerContext()
	claims, _ := context["equivalent_claims"].([]any)
	if len(claims) != 1 {
		t.Fatalf("the reviewer sees %v", context["equivalent_claims"])
	}
	claim := model.Obj(claims[0])
	if claim["fingerprint"] != "fp-act" || claim["role"] != "red" || !strings.Contains(model.Str(claim["mutant"]), "n >= 0") ||
		!strings.Contains(model.Str(claim["reason"]), "caller rejects it first") {
		t.Errorf("claim %v", claim)
	}
	_, quality := a.context("reviewer-quality")
	if q, _ := quality["equivalent_claims"].([]any); len(q) != 1 {
		t.Errorf("the quality reviewer sees %v", quality["equivalent_claims"])
	}
}

func TestActReviewerContextHasNoClaimsWhenNoneWereMade(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	if got := toJSON(t, a.reviewerContext()["equivalent_claims"]); got != "[]" {
		t.Errorf("equivalent_claims = %s, want []", got)
	}
}

func TestActDeepEngineerClaimsAMutantEquivalent(t *testing.T) {
	t.Parallel()
	a := newAct(t, deepSetup())
	a.engineerDone(deepFiles()).ok(t)
	a.withSurvivor("engineer")
	a.w.write("scratch.py", "# an attempt at a killing test\n")
	a.claim("engineer", "the type rules out the value").ok(t)
	if a.step() != "final" || a.phase() != "tdd" {
		t.Fatalf("step %s phase %s", a.step(), a.phase())
	}
	claims := model.List(a.tddRecord()["mutation_equivalent"])
	if len(claims) != 1 || model.Obj(claims[0])["role"] != "engineer" {
		t.Errorf("claims %v", claims)
	}
	if clean, _ := a.w.IsClean(); !clean {
		t.Error("the engineer's scratch file was kept")
	}
	a.tddStep().ok(t)
	if a.phase() != "qc" {
		t.Errorf("phase %s, want qc", a.phase())
	}
	_, context := a.context("engineer")
	if !slices.Contains(toolNames(context), "mutant_equivalent") {
		t.Errorf("the engineer's tools %v", toolNames(context))
	}
}

func TestActMutantEquivalentWithoutAReasonIsRejected(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toFinal()
	a.withSurvivor("red")
	a.claim("red", "  ").refused(t, "reason must be a non-empty string")
	if a.step() != "red" || a.tddRecord()["mutant"] == nil || len(model.List(a.tddRecord()["mutation_equivalent"])) != 0 {
		t.Errorf("a rejected claim moved the run: step %s", a.step())
	}
}

func TestActMutantEquivalentOutsideMutantModeIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.claim("red", "nothing differs").refused(t, "no mutant is pending")
	if a.lastCheck() != "mutant-equivalent" || len(model.List(a.tddRecord()["mutation_equivalent"])) != 0 {
		t.Errorf("check %q", a.lastCheck())
	}
}
