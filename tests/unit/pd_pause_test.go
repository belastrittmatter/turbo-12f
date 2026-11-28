package unit

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// pause, resume, stop and escalate over the greet() task: a fake git, an in-memory worktree.

func (a *actEnv) pause(reason string) res {
	return a.t12(a.base("pause", "--reason", reason)...)
}

func (a *actEnv) resume(extra ...string) res { return a.t12(a.base("resume", extra...)...) }

func (a *actEnv) stop(reason string) res {
	return a.t12(a.base("stop", "--reason", reason)...)
}

func (a *actEnv) escalate(question string) res {
	return a.t12(a.base("escalate", "--question", question)...)
}

// pdToRedVerified is the Python to_red_verified: the analyzer and the red role are done.
func (a *actEnv) pdToRedVerified() {
	a.t.Helper()
	a.analyze().ok(a.t)
	a.redOK().ok(a.t)
}

// pdMoveHead is a commit of the worktree's own that the run did not make.
func (a *actEnv) pdMoveHead(files map[string]string) {
	for path, text := range files {
		if text == deleted {
			delete(a.w.files, path)
		} else {
			a.w.files[path] = text
		}
	}
	a.w.head = a.w.snapshot()
}

func pdOpenQuestion(run model.Run) map[string]any { return model.OpenEscalation(run) }

func TestPdPauseResumeAndResumeDrift(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	red := a.w.head

	out := a.pause("lunch").ok(t).out
	if out != "paused: task=demo-1 (was tdd) — lunch\n" || a.phase() != "paused" || a.record()["prior_phase"] != "tdd" {
		t.Errorf("pause: %q, phase %s, prior %v", out, a.phase(), a.record()["prior_phase"])
	}
	if a.record()["paused_at"] == nil {
		t.Error("pausing did not start the paused clock")
	}
	if got := model.Obj(a.lastEvent("paused")["detail"]); got["reason"] != "lunch" || got["prior_phase"] != "tdd" {
		t.Errorf("paused event detail %v", got)
	}
	out = a.resume().ok(t).out
	if out != "resumed: task=demo-1 phase=tdd\n" || a.phase() != "tdd" || a.record()["prior_phase"] != nil || a.record()["paused_at"] != nil {
		t.Errorf("resume: %q, phase %s, prior %v, paused_at %v", out, a.phase(), a.record()["prior_phase"], a.record()["paused_at"])
	}
	if a.w.head != red {
		t.Fatal("the head moved by itself")
	}

	a.pause("again").ok(t)
	a.pdMoveHead(map[string]string{"app.py": actApp2})
	a.resume().refused(t, "HEAD moved while paused")
	if a.phase() != "paused" {
		t.Errorf("a refused resume left the phase %s", a.phase())
	}
}

func TestPdResumeRefusesChangedTestsWhilePaused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pause("lunch").ok(t)
	a.pdMoveHead(map[string]string{actTestPath: deleted})
	a.resume().refused(t, "HEAD moved while paused")
	if a.phase() != "paused" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdResumeRefusesTamperedEvidence(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pause("lunch").ok(t)
	path := model.Str(model.Obj(model.Obj(a.tddRecord()["red"])["output"])["path"])
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("tampered while paused\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	a.resume().refused(t, "evidence changed")
	if a.phase() != "paused" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdResumeRefusesABrokenEventLog(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pause("lunch").ok(t)
	run := a.record()
	run["title"] = "edited by hand"
	if err := model.SaveRun(a.home, run); err != nil {
		t.Fatal(err)
	}
	a.resume().refused(t, "event log failed verification")
	if a.phase() != "paused" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdStopFromPaused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pause("lunch").ok(t)
	out := a.stop("abandoned").ok(t).out
	if out != "stopped: task=demo-1 — abandoned\n" || a.phase() != "stopped" || a.record()["stop_reason"] != "abandoned" {
		t.Errorf("stop: %q, phase %s, reason %v", out, a.phase(), a.record()["stop_reason"])
	}
	m := model.Obj(a.record()["measurements"])
	if m == nil || model.Int(m["ops_used"]) != a.opsUsed() || m["finished_at"] == nil {
		t.Errorf("a stopped run recorded no measurements: %v", m)
	}
	a.tddStep().refused(t, "stopped")
	a.green(map[string]string{"app.py": actApp2}).refused(t, "stopped")
	a.resume().refused(t, "resume requires phase 'paused'")
}

func TestPdPauseStopAndEscalateRefuseTheWrongPhases(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.resume().refused(t, "resume requires phase 'paused', run is 'ready'")
	a.pause("x").ok(t)
	a.pause("again").refused(t, "cannot pause from phase 'paused'")
	a.escalate("q?").refused(t, "cannot escalate from phase 'paused'")
	a.stop("done").ok(t)
	a.pause("x").refused(t, "cannot pause from phase 'stopped'")
	a.stop("again").refused(t, "cannot stop from phase 'stopped'")
	a.escalate("q?").refused(t, "cannot escalate from phase 'stopped'")

	v := newAct(t, actSetup{})
	v.toVerified()
	v.pause("x").refused(t, "cannot pause from phase 'local-verified'")
	v.stop("x").refused(t, "cannot stop from phase 'local-verified'")
	v.escalate("q?").refused(t, "cannot escalate from phase 'local-verified'")
	if v.phase() != "local-verified" {
		t.Errorf("a refusal moved the phase to %s", v.phase())
	}
}

func TestPdPauseStopAndEscalateNeedTheirText(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	for _, cmd := range []string{"pause", "stop", "escalate"} {
		if r := a.t12(a.base(cmd)...); r.code == 0 || !strings.Contains(r.err, "--") {
			t.Errorf("%s with no text: exit %d, stderr %q", cmd, r.code, r.err)
		}
	}
	if a.phase() != "ready" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdEscalationWaitsForAndRecordsTheHumanAnswer(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.call("analyzer", "escalate", map[string]any{"question": "Should greet() strip whitespace?"}, nil).ok(t)
	if a.phase() != "paused" {
		t.Fatalf("phase %s", a.phase())
	}
	a.resume().refused(t, "Should greet() strip whitespace?")
	a.resume("--answer", "No, keep it as given.").ok(t)
	if a.phase() != "ready" {
		t.Errorf("phase %s, want ready", a.phase())
	}
	if !contains(a.eventTypes(), "human-response") {
		t.Errorf("events %v", a.eventTypes())
	}
	_, context := a.context("analyzer")
	if got := toJSON(t, context["human_responses"]); got != toJSON(t, []map[string]any{
		{"question": "Should greet() strip whitespace?", "answer": "No, keep it as given."}}) {
		t.Errorf("human_responses %s", got)
	}
	if !contains(toolNames(context), "test_list_ready") {
		t.Errorf("tools %v", toolNames(context))
	}
	if pdOpenQuestion(a.record()) != nil {
		t.Error("the answered question is still open")
	}
}

func TestPdABlindRoleCanEscalate(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.call("green", "escalate", map[string]any{"question": "which greeting?"}, nil).ok(t)
	if a.phase() != "paused" {
		t.Fatalf("phase %s", a.phase())
	}
	a.resume("--answer", "plain").ok(t)
	if a.step() != "green" {
		t.Errorf("step %s", a.step())
	}
	_, context := a.context("green")
	if got := toJSON(t, context["human_responses"]); got != toJSON(t, []map[string]any{{"question": "which greeting?", "answer": "plain"}}) {
		t.Errorf("human_responses %s", got)
	}
}

func TestPdEscalateCommandPausesWithAnOpenQuestion(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	out := a.escalate("is this the right approach?").ok(t).out
	if out != "escalated to human (run paused): is this the right approach?\n" || a.phase() != "paused" {
		t.Errorf("escalate: %q, phase %s", out, a.phase())
	}
	q := pdOpenQuestion(a.record())
	if q == nil || q["question"] != "is this the right approach?" || q["kind"] != nil {
		t.Errorf("open question %v", q)
	}
	if got := model.Obj(a.lastEvent("human-contact")["detail"]); got["question"] != "is this the right approach?" {
		t.Errorf("event detail %v", got)
	}
	a.resume("--answer", "yes").ok(t)
	if a.phase() != "ready" || pdOpenQuestion(a.record()) != nil {
		t.Errorf("phase %s, open %v", a.phase(), pdOpenQuestion(a.record()))
	}
	if got := model.Obj(a.lastEvent("human-response")["detail"]); got["answer"] != "yes" {
		t.Errorf("human-response detail %v", got)
	}
}

func TestPdBlankAnswerIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.escalate("Which locale?").ok(t)
	a.resume("--answer", "   ").refused(t, "Which locale?")
	if a.phase() != "paused" || pdOpenQuestion(a.record()) == nil {
		t.Errorf("a blank answer closed the question: phase %s", a.phase())
	}
}

func TestPdAnswerWithoutAnOpenQuestionIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pause("lunch").ok(t)
	a.resume("--answer", "unprompted").refused(t, "no open question")
	if a.phase() != "paused" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdTheAttemptLimitPausesAndResumeClearsTheAttempts(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"attempt_limit": 1}})
	a.pdToRedVerified()
	wrong := map[string]string{"app.py": actAppWrong}
	a.green(wrong).refused(t, "tests failed")
	a.green(wrong).ok(t)
	if a.phase() != "paused" {
		t.Fatalf("phase %s", a.phase())
	}
	escalations := model.List(a.record()["escalations"])
	if kind := model.Obj(escalations[len(escalations)-1])["kind"]; kind != "attempt-limit" {
		t.Errorf("escalation kind %v", kind)
	}
	a.resume("--answer", "once more").ok(t)
	if got := model.Int(model.Obj(a.tddRecord()["attempts"])["green"]); got != 0 || a.phase() != "tdd" {
		t.Errorf("green attempts %d, phase %s", got, a.phase())
	}
	a.greenOK().ok(t)
}

func TestPdTheCycleLimitPausesAndResumeNeedsAHigherLimit(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"cycle_limit": 1}})
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.greenOK().ok(t)
	a.refactor(nil).ok(t)
	if a.phase() != "paused" {
		t.Fatalf("phase %s", a.phase())
	}
	escalations := model.List(a.record()["escalations"])
	if kind := model.Obj(escalations[len(escalations)-1])["kind"]; kind != "cycle-limit" {
		t.Errorf("escalation kind %v", kind)
	}
	a.resume("--answer", "go on").refused(t, "--cycle-limit")
	a.resume("--answer", "go on", "--cycle-limit", "1").refused(t, "--cycle-limit")
	if a.phase() != "paused" {
		t.Fatalf("a refused resume moved the phase to %s", a.phase())
	}
	a.resume("--answer", "go on", "--cycle-limit", "2").ok(t)
	if a.phase() != "tdd" || a.step() != "red" || a.budget("cycle_limit") != 2 {
		t.Errorf("phase %s, step %s, cycle_limit %d", a.phase(), a.step(), a.budget("cycle_limit"))
	}
	a.noCheat().ok(t)
	a.tddStep().ok(t)
}

func TestPdTheRepairCapPausesAndResumeRaisesItOnly(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"repair_cap": 0, "static": []any{cmdStatic("lint", "false")}}})
	a.runFn = exits(1)
	a.toQC()
	a.qc().refused(t, "the repair cap (0) is exceeded; run paused for a human")
	if a.phase() != "paused" {
		t.Fatalf("phase %s", a.phase())
	}
	escalations := model.List(a.record()["escalations"])
	if kind := model.Obj(escalations[len(escalations)-1])["kind"]; kind != "repair-cap" {
		t.Errorf("escalation kind %v", kind)
	}
	if a.budget("repairs_used") != 1 {
		t.Fatalf("repairs_used %d", a.budget("repairs_used"))
	}
	a.resume("--answer", "try again").refused(t, "--repair-cap")
	a.resume("--answer", "try again", "--repair-cap", "0").refused(t, "--repair-cap")
	a.resume("--answer", "try again", "--repair-cap", "-1").refused(t, "can only raise")
	if a.phase() != "paused" || a.budget("repair_cap") != 0 || pdOpenQuestion(a.record()) == nil {
		t.Fatalf("a refused resume changed the run: phase %s, cap %d", a.phase(), a.budget("repair_cap"))
	}
	a.resume("--answer", "try again", "--repair-cap", "1").ok(t)
	if a.phase() != "tdd" || a.step() != "green" || a.budget("repair_cap") != 1 {
		t.Errorf("phase %s, step %s, cap %d", a.phase(), a.step(), a.budget("repair_cap"))
	}
	if got := model.Obj(a.lastEvent("resumed")["detail"]); model.Int(got["repair_cap"]) != 1 || got["phase"] != "tdd" {
		t.Errorf("resumed detail %v", got)
	}
	a.green(map[string]string{"app.py": actApp2 + "# repaired\n"}).ok(t)
}

func TestPdResumeRefusesWhenRepairsUsedExceedTheCap(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pause("lunch").ok(t)
	run := a.record()
	model.Obj(run["budgets"])["repairs_used"] = 5
	a.save(run, "pd-edit", nil)
	a.resume().refused(t, "5 repairs are used and the repair cap is 3")
	a.resume("--repair-cap", "5").ok(t)
	if a.phase() != "tdd" || a.budget("repair_cap") != 5 {
		t.Errorf("phase %s, cap %d", a.phase(), a.budget("repair_cap"))
	}
}

func TestPdResumeRaisesTheCycleLimitWithoutAQuestion(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pause("lunch").ok(t)
	a.resume("--cycle-limit", "60", "--repair-cap", "9").ok(t)
	if a.budget("cycle_limit") != 60 || a.budget("repair_cap") != 9 {
		t.Errorf("cycle_limit %d, repair_cap %d", a.budget("cycle_limit"), a.budget("repair_cap"))
	}
	a.pause("again").ok(t)
	a.resume("--cycle-limit", "59").refused(t, "can only raise a limit (now 9 and 60)")
	if r := a.resume("--repair-cap", "x"); r.code != 2 || !strings.Contains(r.err, "must be an integer") {
		t.Errorf("a non-integer limit: exit %d, %q", r.code, r.err)
	}
}

// Paused time is not charged to the run (test_escalate_resume.PausedTimeCase). A pause that began
// 100000 s ago is made by moving the run's clock and its pause mark back by that much.

const pdAway = 100000.0

// pdAwayFor pauses (or escalates) and resumes a day later; the run itself used a moment.
func (a *actEnv) pdAwayFor(command ...string) {
	a.t.Helper()
	a.t12(a.base(command[0], command[1:]...)...).ok(a.t)
	if a.phase() != "paused" {
		a.t.Fatalf("phase %s, want paused", a.phase())
	}
	run := a.record()
	b := model.Obj(run["budgets"])
	b["started_at"] = pdNum(b["started_at"]) - pdAway
	run["paused_at"] = pdNum(run["paused_at"]) - pdAway
	a.save(run, "pd-edit", nil)
	args := []string{}
	if pdOpenQuestion(a.record()) != nil {
		args = append(args, "--answer", "yes")
	}
	a.resume(args...).ok(a.t)
}

func TestPdPausedTimeDoesNotCountAgainstTheTimeBudget(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pdAwayFor("pause", "--reason", "away")
	run := a.record()
	if err := model.CheckBudgets(run); err != nil {
		t.Errorf("a day of pause was charged: %v", err)
	}
	if left := model.TimeLeftS(run); left < 400 {
		t.Errorf("time left %.0f s", left)
	}
	if paused := pdNum(model.Obj(run["budgets"])["paused_s"]); paused < pdAway || paused > pdAway+60 {
		t.Errorf("paused_s %.0f, want about %.0f", paused, pdAway)
	}
}

func TestPdTimeWaitingOnAnEscalationDoesNotCountEither(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pdAwayFor("escalate", "--question", "is this the right approach?")
	run := a.record()
	if err := model.CheckBudgets(run); err != nil {
		t.Errorf("a day of waiting was charged: %v", err)
	}
	if left := model.TimeLeftS(run); left < 400 {
		t.Errorf("time left %.0f s", left)
	}
}

func TestPdTimeUsedOutsideThePauseStillCounts(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToRedVerified()
	a.pdAwayFor("pause", "--reason", "away")
	run := a.record()
	b := model.Obj(run["budgets"])
	b["started_at"] = pdNum(b["started_at"]) - pdNum(b["time_limit_s"])
	err := model.CheckBudgets(run)
	if err == nil || !strings.Contains(err.Error(), "time budget exhausted") {
		t.Errorf("err = %v", err)
	}
}

func pdNum(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	case int:
		return float64(x)
	}
	return 0
}
