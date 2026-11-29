package lanes

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// lnStart is a run of the three modules that has fanned out: U1 and U2 active, U3 waiting.
func lnStart(t *testing.T, options ...lnOption) *lanesim.Sim {
	t.Helper()
	sim := lnSim(t, options...)
	mustAnalyze(t, sim)
	return sim
}

// lnLaneIs says a refused call left the lane at step/status with the last error under check.
func lnLaneIs(t *testing.T, sim *lanesim.Sim, unit, check string) {
	t.Helper()
	if got := lnLast(sim.Lane(unit)); got != check {
		t.Fatalf("lane %s last error %q (%v), want %q", unit, got, model.Obj(sim.Lane(unit)["last_error"])["message"], check)
	}
}

func TestALaneCycleChangesOnlyTheLane(t *testing.T) {
	t.Parallel()
	sim := lnStart(t, lnNoSkip)
	run, budgets, phase := lnJSON(t, sim.TDD()), lnJSON(t, sim.Run["budgets"]), str(sim.Run["phase"])
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := green(sim, "U1", greenPatch("a")); err != nil {
		t.Fatal(err)
	}
	if got := str(sim.Lane("U1")["step"]); got != "refactor" {
		t.Fatalf("step after green %q, want refactor", got)
	}
	if _, err := sim.Engine("U1").Refactor(map[string]any{"summary": "nothing", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	if lnJSON(t, sim.TDD()) != run || lnJSON(t, sim.Run["budgets"]) != budgets || str(sim.Run["phase"]) != phase {
		t.Fatal("a lane's cycle changed the run's own tdd record, budgets or phase")
	}
	if head, _ := sim.Main.Head(); head != sim.Base || sim.Main.BranchTip("task/demo-1") != sim.Base {
		t.Fatalf("the integration branch moved: %s", sim.Main.BranchTip("task/demo-1"))
	}
	lane := sim.Lane("U1")
	head, _ := sim.Worlds["U1"].Head()
	if head != str(lane["last_good_commit"]) || head == str(lane["fork_commit"]) {
		t.Fatalf("lane head %s, last good %v, fork %v", head, lane["last_good_commit"], lane["fork_commit"])
	}
	if sim.Worlds["U1"].BranchTip("t12/demo-1/U1") != head {
		t.Fatal("the lane's branch did not follow its worktree")
	}
	items := model.List(lane["items"])
	if got := str(model.Obj(items[0])["status"]); got != "done" || model.Int(lane["cycle"]) != 1 || lane["step"] != "red" {
		t.Fatalf("item %q, cycle %v, step %v", got, lane["cycle"], lane["step"])
	}
}

func TestLaneEvidenceNamesCarryTheUnitAndOperationsAreCountedPerLane(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	for _, c := range []struct{ unit, name string }{{"U2", "b"}, {"U1", "a"}} {
		if _, err := red(sim, c.unit, c.name); err != nil {
			t.Fatal(err)
		}
		lane := sim.Lane(c.unit)
		ref := model.Obj(model.Obj(lane["red"])["output"])
		if got, want := str(ref["name"]), c.unit+"/tdd-001-red.txt"; got != want {
			t.Fatalf("evidence name %q, want %q", got, want)
		}
		if got := str(model.Obj(model.List(lane["items"])[0])["id"]); got != c.unit+"-T1" {
			t.Fatalf("item id %q", got)
		}
		if model.Int(lane["ops_used"]) != 1 {
			t.Fatalf("%s spent %v operations", c.unit, lane["ops_used"])
		}
	}
	if _, err := green(sim, "U1", greenPatch("a")); err != nil {
		t.Fatal(err)
	}
	if got := model.Int(sim.Lane("U1")["ops_used"]); got != 2 {
		t.Fatalf("U1 spent %d operations after red and green, want 2", got)
	}
	if got := model.Int(sim.Lane("U2")["ops_used"]); got != 1 {
		t.Fatalf("U2 spent %d operations; U1's work must not count there", got)
	}
	if got := model.Int(model.Obj(sim.Run["budgets"])["ops_used"]); got != 0 {
		t.Fatalf("the run's own count is %d; a lane's operations are in its record", got)
	}
	for _, r := range sim.Runs {
		if r.Unit != "" && !strings.HasPrefix(r.Name, r.Unit+"/") {
			t.Fatalf("lane %s stored a run as %q", r.Unit, r.Name)
		}
	}
}

func TestLaneEventsCarryTheUnitAndTheLaneRow(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	if _, err := red(sim, "U2", "b"); err != nil {
		t.Fatal(err)
	}
	if got := lnSaved(sim, "U2"); len(got) != 1 || got[0] != "tdd-red" {
		t.Fatalf("U2's saves %v, want [tdd-red]", got)
	}
	if got := lnSaved(sim, ""); len(got) != 2 || got[0] != "tdd-list" || got[1] != "tdd-fanout" {
		t.Fatalf("the run's saves %v, want [tdd-list tdd-fanout]", got)
	}
	last := sim.Saves[len(sim.Saves)-1]
	if last.Unit != "U2" || last.Step != "green" {
		t.Fatalf("the red was saved for %q at step %q, want U2 at green", last.Unit, last.Step)
	}
	if got := lnRows(sim); got[1] != "U2:active" {
		t.Fatalf("lane table %v", got)
	}
}

func TestARefusedLaneCallIsOnRecordForTheLane(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	if _, err := red(sim, "U1", "b"); err == nil {
		t.Fatal("red outside the unit's tests was accepted")
	}
	last := sim.Saves[len(sim.Saves)-1]
	if last.Event != "red-failed" || last.Unit != "U1" || str(last.Detail["check"]) != "lane-scope" {
		t.Fatalf("last save %s for %q: %v", last.Event, last.Unit, last.Detail)
	}
}

func TestRedOutsideTheLaneScopeIsRefused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(sim *lanesim.Sim)
		unit  string
		test  string
	}{
		{"a test file of another unit", func(*lanesim.Sim) {}, "U1", "b"},
		{"a test file outside the lane's tests", func(sim *lanesim.Sim) {
			sim.Lane("U1")["tests"] = []any{"tests/test_other.py"}
		}, "U1", "a"},
		{"a stub in another unit's module", func(sim *lanesim.Sim) {
			sim.Worlds["U1"].Write("b.py", "def fb():\n    return 0  # stub\n")
		}, "U1", "a"},
		{"a stub in a file the lane does not own", func(sim *lanesim.Sim) {
			sim.Lane("U1")["owns"] = []any{"other.py"}
			sim.Worlds["U1"].Write("a.py", "def fa():\n    return 1\n")
		}, "U1", "a"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sim := lnStart(t)
			c.setup(sim)
			if _, err := red(sim, c.unit, c.test); err == nil {
				t.Fatal("red was accepted")
			}
			lnLaneIs(t, sim, c.unit, "lane-scope")
			if got := str(sim.Lane(c.unit)["step"]); got != "red" {
				t.Fatalf("step %q after a refused red", got)
			}
			if got := model.Int(model.Obj(sim.Lane(c.unit)["attempts"])["red"]); got != 1 {
				t.Fatalf("the refusal cost %d red attempts, want 1", got)
			}
			if !strings.Contains(str(model.Obj(sim.Lane(c.unit)["last_error"])["message"]), "unit "+c.unit) {
				t.Fatalf("the refusal does not name the unit: %v", sim.Lane(c.unit)["last_error"])
			}
		})
	}
}

func TestAGreenPatchInAnotherUnitsFilesIsRefusedAsLaneScope(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := green(sim, "U1", greenPatch("b")); err == nil {
		t.Fatal("a green patch in b.py was accepted for unit U1")
	}
	lane := sim.Lane("U1")
	lnLaneIs(t, sim, "U1", "lane-scope")
	if lane["step"] != "green" || model.Int(model.Obj(lane["attempts"])["green"]) != 1 {
		t.Fatalf("step %v, attempts %v", lane["step"], lane["attempts"])
	}
	if clean, _ := sim.Worlds["U1"].IsClean(); !clean {
		dirty, _ := sim.Worlds["U1"].DirtyPaths()
		t.Fatalf("the refused patch was not rolled back: %v", dirty)
	}
	failed := sim.Saves[len(sim.Saves)-1]
	if failed.Event != "tdd-green-failed" || failed.Unit != "U1" || str(failed.Detail["check"]) != "lane-scope" {
		t.Fatalf("last save %s for %q: %v", failed.Event, failed.Unit, failed.Detail)
	}
	if _, err := green(sim, "U1", greenPatch("a")); err != nil {
		t.Fatal(err)
	}
	if got := str(model.Obj(model.List(sim.Lane("U1")["items"])[0])["status"]); got != "done" {
		t.Fatalf("item %q after the right patch", got)
	}
}

func TestAGreenPatchOutsideTheLanesOwnsIsRefusedAndRolledBack(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	sim.Lane("U1")["owns"] = []any{"other.py"}
	if _, err := green(sim, "U1", greenPatch("a")); err == nil {
		t.Fatal("a green patch outside the owns was accepted")
	}
	lnLaneIs(t, sim, "U1", "lane-scope")
	if clean, _ := sim.Worlds["U1"].IsClean(); !clean {
		t.Fatal("the refused patch was not rolled back")
	}
	if got := model.Int(model.Obj(sim.Lane("U1")["attempts"])["green"]); got != 1 {
		t.Fatalf("green attempts %d, want 1", got)
	}
}

func TestARefactorPatchOutsideTheLanesOwnsIsLaneScope(t *testing.T) {
	t.Parallel()
	sim := lnStart(t, lnNoSkip)
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := green(sim, "U1", greenPatch("a")); err != nil {
		t.Fatal(err)
	}
	if got := str(sim.Lane("U1")["step"]); got != "refactor" {
		t.Fatalf("step %q, want refactor", got)
	}
	sim.Lane("U1")["owns"] = []any{"other.py"}
	patch := lanesim.PatchOf(map[string]string{"a.py": "def fa():\n    return 1  # tidy\n"})
	if _, err := sim.Engine("U1").Refactor(map[string]any{"summary": "x", "changed": true}, patch); err == nil {
		t.Fatal("a refactor patch outside the owns was accepted")
	}
	lnLaneIs(t, sim, "U1", "lane-scope")
}

func TestNoCheatLeftFinishesTheLaneAndItWaitsForIntegrate(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := green(sim, "U1", greenPatch("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := noCheat(sim, "U1"); err != nil {
		t.Fatal(err)
	}
	lane := sim.Lane("U1")
	if lane["step"] != "final" || lane["status"] != "done" || lane["finished_at"] == nil {
		t.Fatalf("lane: step %v, status %v, finished_at %v", lane["step"], lane["status"], lane["finished_at"])
	}
	if got := str(sim.TDD()["step"]); got != "lanes" {
		t.Fatalf("the run's step is %q; the lane's final is not the run's", got)
	}
	if got := lnRows(sim); got[0] != "U1:done" {
		t.Fatalf("lane table %v", got)
	}
	lanes := []model.Run{sim.Lane("U1"), sim.Lane("U2"), sim.Lane("U3")}
	for unit, want := range map[string]string{"U1": "tdd-step: integrate", "U2": "red: red", "U3": "waiting: after U1, U2"} {
		if got := model.LaneNext(sim.Run, sim.Lane(unit), lanes); got != want {
			t.Errorf("next of %s is %q, want %q", unit, got, want)
		}
	}
	if _, err := sim.Engine("U1").NoCheatLeft(map[string]any{"reason": "again"}); err == nil {
		t.Fatal("no_cheat_left was accepted again after the lane's final")
	}
}

func TestALaneThatHasNotFinishedCannotIntegrate(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	check := func(when string) {
		t.Helper()
		if msg, err := sim.Engine("U1").LaneFinal(); err == nil {
			t.Fatalf("%s: the lane's final ran (%q)", when, msg)
		} else if !strings.Contains(err.Error(), "reaches its final") {
			t.Fatalf("%s: refused for another reason than the unfinished lane: %v", when, err)
		}
		if sim.Lane("U1")["status"] != "active" {
			t.Fatalf("%s: lane is %v", when, sim.Lane("U1")["status"])
		}
		for _, event := range sim.Events() {
			if event == "tdd-lane-final" {
				t.Fatalf("%s: saved a lane final", when)
			}
		}
	}
	check("before red")
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	check("after red")
}

func TestContextsForALaneAreTheLanes(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	context, err := tdd.RedContext(sim.Run, sim.Worlds["U2"], sim.Lane("U2"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, i := range context["items"].([]any) {
		ids = append(ids, str(model.Obj(i)["id"]))
	}
	if strings.Join(ids, ",") != "U2-T1" || context["unit"] != "U2" || lnStrings(context["writable"]) != "b.py,tests/test_b.py" {
		t.Fatalf("red context: items %v, unit %v, writable %v", ids, context["unit"], context["writable"])
	}
	if got := lnSecs(context["time_share_s"]); !lnAbout(got, lnSecs(lnBudgetOf(sim, "U2")["time_s"])) || got == 0 {
		t.Fatalf("red context time_share_s %v, want the lane's share %v", context["time_share_s"], lnBudgetOf(sim, "U2")["time_s"])
	}
	if _, err := red(sim, "U2", "b"); err != nil {
		t.Fatal(err)
	}
	shown, err := tdd.GreenContext(sim.Home(), sim.Run, sim.Lane("U2"))
	if err != nil {
		t.Fatal(err)
	}
	current := model.Obj(shown["current_item"])
	if str(current["id"]) != "U2-T1" || lnStrings(shown["writable"]) != "b.py" || shown["unit"] != "U2" {
		t.Fatalf("green context: item %v, writable %v, unit %v", current, shown["writable"], shown["unit"])
	}
	data, _ := json.Marshal(current)
	if strings.Contains(string(data), "test_b") {
		t.Fatalf("the green role is shown a test name: %s", data)
	}
	if serial, _ := tdd.GreenContext(sim.Home(), sim.Run, nil); serial["unit"] != nil {
		t.Fatalf("the serial green context names the unit %v", serial["unit"])
	}
	if _, err := green(sim, "U2", greenPatch("b")); err != nil {
		t.Fatal(err)
	}
	refactor, err := tdd.RefactorContext(sim.Run, sim.Worlds["U2"], sim.Lane("U2"))
	if err != nil {
		t.Fatal(err)
	}
	if refactor["unit"] != "U2" || lnStrings(refactor["writable"]) != "b.py" || lnStrings(refactor["changed_files"]) != "b.py" {
		t.Fatalf("refactor context: unit %v, writable %v, changed %v", refactor["unit"], refactor["writable"], refactor["changed_files"])
	}
}

func TestTheAnalyzerDoesNotRunInALane(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	args := map[string]any{"items": []any{}, "gaps": []any{}, "directives": []any{}}
	if _, err := sim.Engine("U1").Analyze(args); err == nil {
		t.Fatal("the analyzer ran in a lane")
	}
}

func TestALaneThatIsNotActiveTakesNoCall(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	sim.Lane("U1")["status"] = "paused"
	if _, err := red(sim, "U1", "a"); err == nil {
		t.Fatal("a paused lane took a red")
	}
	sim.Lane("U1")["status"] = "active"
	sim.Run["phase"] = "paused"
	if _, err := red(sim, "U1", "a"); err == nil {
		t.Fatal("a lane took a red while the run was paused")
	}
	sim.Run["phase"] = "tdd"
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatalf("an active lane in a running run refused: %v", err)
	}
}

func TestLanesDoNotShareCommitsOrTheRunWorktree(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := green(sim, "U1", greenPatch("a")); err != nil {
		t.Fatal(err)
	}
	u1, _ := sim.Worlds["U1"].Head()
	u2, _ := sim.Worlds["U2"].Head()
	if u1 == str(sim.Lane("U2")["fork_commit"]) || u2 != str(sim.Lane("U2")["fork_commit"]) {
		t.Fatalf("U1 head %s, U2 head %s, U2 fork %v", u1, u2, sim.Lane("U2")["fork_commit"])
	}
	if sim.Worlds["U2"].FileExists("tests/test_a.py") || sim.Main.FileExists("tests/test_a.py") {
		t.Fatal("U1's test shows in another worktree")
	}
	if head, _ := sim.Main.Head(); head != str(sim.Run["base_commit"]) {
		t.Fatalf("the run's worktree moved to %s", head)
	}
}

// A lane's refusals count against the lane's attempts only; at the limit the lane pauses and the
// run keeps going.
func TestTheAttemptLimitPausesOnlyTheLane(t *testing.T) {
	t.Parallel()
	sim := lnStart(t, lnBudget("attempt_limit", 1))
	args := map[string]any{"item_id": "U1-T1", "test_file": "tests/test_a.py", "test_name": "t",
		"last_assertion_line": 6, "defeats": "x", "add_items": []any{}}
	if _, err := sim.Engine("U1").Red(args); err == nil {
		t.Fatal("a red with no test file was accepted")
	}
	lnLaneIs(t, sim, "U1", "red-test-file")
	message, err := sim.Engine("U1").Red(args)
	if err != nil || !strings.HasPrefix(message, "paused") {
		t.Fatalf("second refusal: %q, %v; want a pause", message, err)
	}
	lane := sim.Lane("U1")
	pause := lnPause(lane)
	if lane["status"] != "paused" || pause == nil || pause["kind"] != "attempt-limit" || pause["answer"] != nil {
		t.Fatalf("lane %v, pause %v", lane["status"], pause)
	}
	if str(sim.Run["phase"]) != "tdd" || len(model.List(sim.Run["escalations"])) != 0 {
		t.Fatalf("the run is %v with escalations %v", sim.Run["phase"], sim.Run["escalations"])
	}
	if got := lnRows(sim); got[0] != "U1:paused" || got[1] != "U2:active" {
		t.Fatalf("lane table %v", got)
	}
	if last := sim.Saves[len(sim.Saves)-1]; last.Event != "human-contact" || last.Unit != "U1" {
		t.Fatalf("last save %s for %q", last.Event, last.Unit)
	}
	if got := model.LaneNext(sim.Run, lane, nil); !strings.HasPrefix(got, "human: answer") {
		t.Fatalf("next of the paused lane is %q", got)
	}
	if _, err := red(sim, "U2", "b"); err != nil {
		t.Fatalf("a sibling of a paused lane cannot work: %v", err)
	}
	if _, err := red(sim, "U1", "a"); err == nil {
		t.Fatal("the paused lane took a call")
	}
}

// A lane's own start: forked from the integration tip, on its own branch.
func TestAWaitingLaneStartsFromTheIntegrationTipAfterTheMerges(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	finish(t, sim, "U1", "a")
	finish(t, sim, "U2", "b")
	for _, unit := range []string{"U1", "U2"} {
		if _, err := integrate(sim, unit); err != nil {
			t.Fatal(err)
		}
	}
	tip := str(sim.TDD()["last_good_commit"])
	if tip == sim.Base {
		t.Fatal("the integration tip did not move")
	}
	lane, world := sim.Lane("U3"), sim.Worlds["U3"]
	if world == nil || lane["status"] != "active" {
		t.Fatalf("U3 is %v with worktree %v", lane["status"], world)
	}
	if head, _ := world.Head(); head != tip || str(lane["fork_commit"]) != tip || str(lane["last_good_commit"]) != tip {
		t.Fatalf("U3 forks at %v (last good %v, head %s), want the integration tip %s", lane["fork_commit"], lane["last_good_commit"], head, tip)
	}
	if world.Branch != "t12/demo-1/U3" || world.Read("a.py") != moduleSource("a", 1) || world.Read("b.py") != moduleSource("b", 1) {
		t.Fatalf("U3 branch %q does not carry the merged modules", world.Branch)
	}
	if lane["step"] != "red" {
		t.Fatalf("U3 step %v", lane["step"])
	}
}

// The unit tier time on the integration branch when the lane forks is the base its red is measured from.
func TestALaneStartedAfterAMergeTakesTheLatestSuiteTimeAsItsBase(t *testing.T) {
	t.Parallel()
	one, two := 0.5, 0.0
	sim := lnStart(t, func(o *lanesim.Options) { o.Tests = lnTimed(&one, &two) })
	finish(t, sim, "U1", "a")
	finish(t, sim, "U2", "b")
	one = 2.5
	for _, unit := range []string{"U1", "U2"} {
		if _, err := integrate(sim, unit); err != nil {
			t.Fatal(err)
		}
	}
	if got := lnSecs(lnBudgetOf(sim, "U3")["time_base_s"]); !lnAbout(got, 2.5) {
		t.Fatalf("U3 time_base_s %v, want the 2.5 s the merge's unit run took", got)
	}
}
