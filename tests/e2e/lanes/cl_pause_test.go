package lanes

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

func (f *clFix) clPhase() string { return model.Str(f.Run()["phase"]) }

func (f *clFix) clLaneStatus(unit string) string { return model.Str(f.clLane(unit)["status"]) }

// LanePauseTest: a lane that asks a question pauses alone; its sibling goes on, and the lane
// continues once a human answers.
func TestAnEscalatingLanePausesAloneAndResumesWithTheAnswer(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	clMust(t, f.clAct("U1", "red", "escalate", map[string]any{"question": "which module?"}, nil))
	if f.clLaneStatus("U1") != "paused" || f.clPhase() != "tdd" {
		t.Fatalf("lane U1 is %s, run is in phase %s; want paused and tdd", f.clLaneStatus("U1"), f.clPhase())
	}
	if got := f.clNext("U1"); got != "human: answer 'which module?'" {
		t.Errorf("next of the paused lane is %q", got)
	}
	if got := f.clNext("U2"); got != "red: red" {
		t.Errorf("next of the sibling is %q, want red: red", got)
	}
	clMust(t, f.clRed("U2", "b", clModuleTest("b")))
	clRefused(t, f.clRed("U1", "a", clModuleTest("a")), "paused")
	clRefused(t, f.clCmd("resume", "--unit", "U1"), "--answer")
	clMust(t, f.clCmd("resume", "--unit", "U1", "--answer", "module a"))
	lane := f.clLane("U1")
	if answer := model.Obj(model.List(lane["escalations"])[0])["answer"]; lane["status"] != "active" || answer != "module a" {
		t.Errorf("after the answer: status %v, answer %v", lane["status"], answer)
	}
	clMust(t, f.clRed("U1", "a", clModuleTest("a")))
	f.clVerifyChain()
	if !slices.Contains(f.clTypes(), "resumed") {
		t.Errorf("no resumed event: %v", f.clTypes())
	}
}

func (f *clFix) clTypes() []string {
	var types []string
	for _, e := range f.clEvents() {
		types = append(types, model.Str(e["type"]))
	}
	return types
}

// `escalate --unit` pauses that lane and nothing else. It takes the lane's lock, so it is refused
// while another command holds it.
func TestEscalateUnitTakesTheLaneLockAndPausesOnlyThatLane(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	err := model.WithLaneLock(f.Home, f.ID, "U1", func() error {
		clRefused(t, f.clCmd("escalate", "--unit", "U1", "--question", "which module?"), "busy")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.clLaneStatus("U1") != "active" || len(model.List(f.clLane("U1")["escalations"])) != 0 {
		t.Fatalf("a refused escalate changed the lane: %v", f.clLane("U1"))
	}
	res := clMust(t, f.clCmd("escalate", "--unit", "U1", "--question", "which module?"))
	if !strings.Contains(res.Stdout, "lane U1 paused") {
		t.Errorf("escalate says %q", res.Stdout)
	}
	if f.clLaneStatus("U1") != "paused" || f.clLaneStatus("U2") != "active" || f.clPhase() != "tdd" {
		t.Errorf("lanes %s and %s, run phase %s; want paused, active, tdd", f.clLaneStatus("U1"), f.clLaneStatus("U2"), f.clPhase())
	}
	if rows := model.List(f.Run()["lanes"]); model.Obj(rows[0])["status"] != "paused" {
		t.Errorf("the run's lane table says %v", model.Obj(rows[0])["status"])
	}
	if open := model.OpenEscalation(f.clLane("U1")); open == nil || open["question"] != "which module?" {
		t.Errorf("open escalation %v", open)
	}
	f.clVerifyChain()
}

// resume --unit is the lane's: it refuses the run's flags, a lane that is not paused, and a lane
// whose worktree is not where the pause left it.
func TestResumeUnitRefusals(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	clMust(t, f.clRed("U1", "a", clModuleTest("a")))
	clMust(t, f.clCmd("escalate", "--unit", "U1", "--question", "keep the stub?"))
	wt := f.clWT("U1")
	good := toyrepo.Git(t, wt, "rev-parse", "HEAD")

	clRefused(t, f.clCmd("resume", "--unit", "U1", "--answer", "yes", "--repair-cap", "5"), "--repair-cap belongs to the run")
	clRefused(t, f.clCmd("resume", "--op-limit", "9"), "--op-limit belongs to a lane")
	clRefused(t, f.clCmd("resume", "--unit", "U2"), "not paused")

	toyrepo.Git(t, wt, "commit", "-q", "--allow-empty", "-m", "moved")
	clRefused(t, f.clCmd("resume", "--unit", "U1", "--answer", "yes"), "HEAD moved while paused")
	toyrepo.Git(t, wt, "reset", "-q", "--hard", good)

	toyrepo.WriteFile(t, wt, clTestFile("a"), clModuleTest("a")+"# loosened\n")
	toyrepo.Git(t, wt, "commit", "-qam", "touch the locked test")
	moved := toyrepo.Git(t, wt, "rev-parse", "HEAD")
	f.clRewriteLane("U1", func(lane map[string]any) { lane["last_good_commit"] = moved })
	clRefused(t, f.clCmd("resume", "--unit", "U1", "--answer", "yes"), "test files changed while paused: "+clTestFile("a"))
	toyrepo.Git(t, wt, "reset", "-q", "--hard", good)
	f.clRewriteLane("U1", func(lane map[string]any) { lane["last_good_commit"] = good })

	if f.clLaneStatus("U1") != "paused" {
		t.Fatalf("a refused resume changed the lane to %s", f.clLaneStatus("U1"))
	}
	clMust(t, f.clCmd("resume", "--unit", "U1", "--answer", "yes"))
	if f.clLaneStatus("U1") != "active" {
		t.Errorf("lane is %s after the resume that should succeed", f.clLaneStatus("U1"))
	}
}

// LaneAttemptLimitTest: at the attempt limit only the lane pauses; an answer gives it its attempts back.
func TestTheAttemptLimitPausesOnlyTheLane(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{task: map[string]any{"attempt_limit": 1}})
	f.clFanOut()
	badRed := func() toyrepo.Result {
		return f.clAct("U1", "red", "red_test_ready", clRedArgs("U1", "a"), nil)
	}
	clRefused(t, badRed(), "no test file changed")
	paused := clMust(t, badRed())
	if !strings.Contains(paused.Stdout, "paused") {
		t.Errorf("the call that hit the limit says %q", paused.Stdout)
	}
	lane := f.clLane("U1")
	if kind := model.Obj(model.List(lane["escalations"])[0])["kind"]; lane["status"] != "paused" || kind != "attempt-limit" {
		t.Errorf("lane U1: status %v, escalation kind %v; want paused, attempt-limit", lane["status"], kind)
	}
	if f.clPhase() != "tdd" || model.Obj(model.List(f.Run()["lanes"])[0])["status"] != "paused" {
		t.Errorf("run phase %s, lane row %v", f.clPhase(), model.List(f.Run()["lanes"])[0])
	}
	clMust(t, f.clRed("U2", "b", clModuleTest("b")))
	clMust(t, f.clCmd("resume", "--unit", "U1", "--answer", "try again"))
	lane = f.clLane("U1")
	if lane["status"] != "active" || model.Int(model.Obj(lane["attempts"])["red"]) != 0 {
		t.Errorf("after the answer: status %v, red attempts %v", lane["status"], model.Obj(lane["attempts"])["red"])
	}
}

// LaneBudgetTest: a lane that spends its share of operations pauses alone and names its unit; a
// human raises the share to let it go on.
func TestALaneThatSpendsItsOperationSharePausesAloneAndTheShareCanBeRaised(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{task: map[string]any{"op_limit": 24}})
	f.clFanOut()
	limit := model.Int(model.Obj(f.clLane("U1")["budget"])["op_limit"])
	if limit < 2 {
		t.Fatalf("a lane's share is %d operations; the test needs a few", limit)
	}
	spend := func() toyrepo.Result {
		return f.clAct("U1", "red", "red_test_ready", map[string]any{"item_id": "U1-T1"}, nil)
	}
	for range limit - 1 {
		clRefused(t, spend(), "")
	}
	if f.clLaneStatus("U1") != "active" {
		t.Fatalf("the lane paused with an operation left: %v", f.clLane("U1")["escalations"])
	}
	clRefused(t, spend(), "")
	lane := f.clLane("U1")
	pause := model.Obj(model.List(lane["escalations"])[len(model.List(lane["escalations"]))-1])
	if lane["status"] != "paused" || pause["kind"] != "lane-budget" || pause["dimension"] != "ops" {
		t.Fatalf("lane U1: status %v, pause %v; want paused, lane-budget, ops", lane["status"], pause)
	}
	if !strings.Contains(model.Str(pause["question"]), "lane U1") {
		t.Errorf("the question does not name the lane: %q", pause["question"])
	}
	if f.clPhase() != "tdd" || !strings.HasPrefix(f.clNext("U1"), "human: answer") {
		t.Errorf("run phase %s, next of U1 %q", f.clPhase(), f.clNext("U1"))
	}
	clRefused(t, f.clNoCheat("U1"), "paused")
	f.clFinish("U2", "b")
	if f.clLaneStatus("U2") != "done" {
		t.Errorf("U2 is %s; a paused sibling must not stop it", f.clLaneStatus("U2"))
	}
	clRefused(t, f.clCmd("resume", "--unit", "U1", "--answer", "keep going"), "operations are spent")
	clMust(t, f.clCmd("resume", "--unit", "U1", "--answer", "keep going", "--op-limit", strconv.Itoa(limit+3)))
	lane = f.clLane("U1")
	if got := model.Int(model.Obj(lane["budget"])["op_limit"]); lane["status"] != "active" || got != limit+3 {
		t.Errorf("after raising the share: status %v, op_limit %d, want active and %d", lane["status"], got, limit+3)
	}
}
