package unit

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The qc command's static step on the greet() task (the Python CliCase): refusals before a check
// runs, a failure that goes back to green, and a failure past the repair cap.

const gtAppTodo = actApp2 + "# TODO: tidy\n"

// gtNoTodo is a check that fails when app.py of the commit under test has a TODO.
func gtNoTodo(r gtRun) runnerObs {
	if strings.Contains(r.Files["app.py"], "TODO") {
		return gtFail(1, "app.py still has a TODO\n")
	}
	return gtPass()
}

// toTodoQC runs the loop with a green that leaves a TODO, so the no-todo check fails.
func (a *actEnv) toTodoQC() {
	a.t.Helper()
	a.analyze().ok(a.t)
	a.redOK().ok(a.t)
	a.green(map[string]string{"app.py": gtAppTodo}).ok(a.t)
	a.refactor(nil).ok(a.t)
	a.noCheat().ok(a.t)
	a.tddStep().ok(a.t)
}

func TestGtAStaticFailureGoesBackToGreenAndCountsARepair(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("no-todo")))
	a.gtRuns(gtBehave{"no-todo": gtNoTodo})
	a.toTodoQC()
	a.qc().refused(t, "failed")
	if a.phase() != "tdd" || a.budget("repairs_used") != 1 || a.step() != "green" || a.tddRecord()["mode"] != "repair" {
		t.Errorf("phase %s repairs %d step %s mode %v", a.phase(), a.budget("repairs_used"), a.step(), a.tddRecord()["mode"])
	}
	if findings := model.Obj(a.tddRecord()["findings"]); findings["source"] != "static" {
		t.Errorf("findings %v", findings)
	}
	if g := a.staticRecord("no-todo"); g["status"] != "failed" {
		t.Errorf("static check %v", g)
	}
	if types := a.eventTypes(); count(types, "tdd-repair") != 1 || count(types, "static-failed") != 1 {
		t.Errorf("events %v", types)
	}
	prompt, context := a.context("green")
	if _, ok := context["findings"].([]any); !ok {
		t.Errorf("the green context has findings %T, want a list", context["findings"])
	}
	if data, _ := json.Marshal(context); strings.Contains(string(data), "test_greet") || strings.Contains(prompt, "test_greet") {
		t.Error("the blind green's context names a test")
	}
	// the repair: a green without the TODO, then through QC, review and certification
	a.green(map[string]string{"app.py": actApp2}).ok(t)
	a.refactor(nil).ok(t)
	a.tddStep().ok(t)
	if got := a.gtStatuses(); len(got) != 1 || got[0] != "pending" {
		t.Errorf("a new candidate must reset the static checks, statuses %v", got)
	}
	a.toVerifiedFromQC()
	// the failed check's evidence, the repair and the second run all verify
	if out := a.t12(a.base("verify")...).ok(t).out; !strings.Contains(out, "PASS evidence-refs") || strings.Contains(out, "FAIL") {
		t.Errorf("verify:\n%s", out)
	}
}

// toVerifiedFromQC runs QC, the reviews and check from a run already in phase qc.
func (a *actEnv) toVerifiedFromQC() {
	a.t.Helper()
	a.qcUntilReview()
	a.approveAll()
	a.check().ok(a.t)
	if a.phase() != "local-verified" {
		a.t.Fatalf("phase %s, want local-verified", a.phase())
	}
}

func TestGtAStaticFailureNamesTheFailureEvidenceAndTheRepairCount(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("no-todo")))
	a.gtRuns(gtBehave{"no-todo": gtNoTodo})
	a.toTodoQC()
	a.qc().refused(t, "static check 'no-todo' failed (exit=1); back to tdd at green, repairs used 1/")
	if text := a.gtEvidence("static-no-todo-failed-1.txt"); !strings.Contains(text, "app.py still has a TODO") {
		t.Errorf("failure evidence %q", text)
	}
	detail := gtDetail(a.lastEvent("tdd-repair"))
	if detail["static"] != "no-todo" || detail["source"] != "static" || detail["step"] != "green" || detail["mode"] != "repair" {
		t.Errorf("tdd-repair detail %v", detail)
	}
}

func TestGtAStaticFailurePastTheRepairCapPausesForAHuman(t *testing.T) {
	t.Parallel()
	setup := staticTask(gtStatic("no-todo"))
	setup.task["repair_cap"] = 0
	a := newAct(t, setup)
	a.gtRuns(gtBehave{"no-todo": gtNoTodo})
	a.toTodoQC()
	a.qc().refused(t, "repair cap")
	if a.phase() != "paused" {
		t.Fatalf("phase %s, want paused (never stopped)", a.phase())
	}
	if last := a.gtLastEscalation(); last["kind"] != "repair-cap" {
		t.Errorf("escalation %v", last)
	}
	if count(a.eventTypes(), "repair-cap") != 1 {
		t.Errorf("events %v", a.eventTypes())
	}
	a.t12(a.base("resume", "--answer", "try again")...).refused(t, "--repair-cap")
	if a.phase() != "paused" {
		t.Errorf("phase %s after a refused resume", a.phase())
	}
	a.t12(a.base("resume", "--answer", "try again", "--repair-cap", "0")...).refused(t, "--repair-cap")
	a.t12(a.base("resume", "--answer", "try again", "--repair-cap", "1")...).ok(t)
	if a.phase() != "tdd" || a.step() != "green" || a.budget("repair_cap") != 1 {
		t.Errorf("phase %s step %s cap %d, want tdd green 1", a.phase(), a.step(), a.budget("repair_cap"))
	}
	a.green(map[string]string{"app.py": actApp2}).ok(t)
}

func TestGtAStaticFailurePastTheRepairCapNamesTheFindingsEvidenceInItsQuestion(t *testing.T) {
	t.Parallel()
	setup := staticTask(gtStatic("no-todo"))
	setup.task["repair_cap"] = 0
	a := newAct(t, setup)
	a.gtRuns(gtBehave{"no-todo": gtNoTodo})
	a.toTodoQC()
	a.qc().refused(t, "the failing output is static-no-todo-failed-1.txt")
	if q := model.Str(a.gtLastEscalation()["question"]); !strings.Contains(q, "static-no-todo-failed-1.txt") {
		t.Errorf("question %q", q)
	}
}

func TestGtAFailingStaticCheckEndsTheStepSoTheLaterOnesDoNotRun(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("first"), gtStatic("second"), gtStatic("third")))
	a.gtRuns(gtBehave{"second": gtAlways(1)})
	a.toQC()
	a.qc().refused(t, "static check 'second' failed")
	if got := strings.Join(a.ranArgv(), ","); got != "first,second" {
		t.Errorf("commands run %s, want first,second", got)
	}
}

func TestGtStaticChecksRunInDeclaredOrder(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("first"), gtStatic("second")))
	a.toQC()
	a.qc().ok(t)
	if got := strings.Join(a.ranArgv(), ","); got != "first,second" || a.qcStep() != "verification" {
		t.Errorf("runs %v, step %s, want first,second then verification", a.ranArgv(), a.qcStep())
	}
}

func TestGtAStaticCheckThatPassedIsNotRunAgainOnTheSameCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("first"), gtStatic("second")))
	a.toQC()
	// the first check passed on an earlier qc call that was cut short
	run := a.record()
	first := model.Obj(model.List(model.Obj(run["qc"])["static"])[0])
	first["status"], first["commit"] = "passed", a.candidate()
	a.gtEdit(run)
	a.qc().ok(t)
	if got := strings.Join(a.ranArgv(), ","); got != "second" {
		t.Errorf("commands run %s, want only second", got)
	}
}

func TestGtQCRefusesUncommittedChanges(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("unit")))
	a.toQC()
	a.w.write("app.py", actApp2+"# edited\n")
	a.qc().refused(t, "uncommitted changes")
	if got := a.ranArgv(); len(got) != 0 {
		t.Errorf("the check ran on a dirty worktree: %v", got)
	}
}

func TestGtQCRefusesMovedHead(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("unit")))
	a.toQC()
	a.w.write("app.py", actApp2+"# edited\n")
	a.w.head = a.w.snapshot()
	a.qc().refused(t, "HEAD moved since the final step")
	if got := a.ranArgv(); len(got) != 0 {
		t.Errorf("the check ran with a moved HEAD: %v", got)
	}
}

func TestGtAStaticCheckIsRefusedWhenTheOperationBudgetIsSpent(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("unit")))
	a.toQC()
	run := a.record()
	b := model.Obj(run["budgets"])
	b["ops_used"] = b["op_limit"]
	a.gtEdit(run)
	a.qc().refused(t, "operation budget exhausted")
	if got := a.ranArgv(); len(got) != 0 {
		t.Errorf("a spent budget still ran %v", got)
	}
}

func TestGtAStaticCheckIsRefusedWhenTheTimeBudgetIsSpent(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("unit")))
	a.toQC()
	run := a.record()
	model.Obj(run["budgets"])["started_at"] = float64(time.Now().Unix() - 100000)
	a.gtEdit(run)
	a.qc().refused(t, "time budget exhausted")
	if got := a.ranArgv(); len(got) != 0 {
		t.Errorf("a spent budget still ran %v", got)
	}
}
