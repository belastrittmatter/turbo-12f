package lanes

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// A waiting lane is not started by a merge that left the unit tier over its limit: it would fork
// from the slow tip and never see the repair. It starts from the repaired tip when tier-fix ends.

// igHeldSim is the three units where U1 merged, then U2's merge was slow: the run is at the analyzer
// in tier-fix mode and U3, which follows both, is still waiting.
func igHeldSim(t *testing.T) *lanesim.Sim {
	t.Helper()
	sw := &igSwitch{output: igSlowOutput}
	sim := newSim(t, igTestsOf(sw.wrap(igTests)))
	mustAnalyze(t, sim)
	igFinish(t, sim, "U1", "a", "", "")
	igFinish(t, sim, "U2", "b", "", "")
	igIntegrate(t, sim, "U1")
	msg, err := igSlowMerge(sim, sw, "U2")
	igMust(t, msg, err)
	return sim
}

func TestAWaitingLaneIsHeldBackByAMergeThatOverflowsTheUnitTier(t *testing.T) {
	t.Parallel()
	sim := igHeldSim(t)
	igEq(t, "mode", sim.TDD()["mode"], tdd.TierFixMode)
	igEq(t, "resume step", sim.TDD()["resume_step"], "lanes")
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged U3:waiting")
	igEq(t, "U3 status", sim.Lane("U3")["status"], "waiting")
	igEq(t, "U3 fork commit", sim.Lane("U3")["fork_commit"], nil)
	if sim.Worlds["U3"] != nil {
		t.Fatal("the waiting lane got a worktree on the slow tip")
	}
	igEq(t, "started by the merge", len(model.List(sim.Detail("tdd-integrated")["started"])), 0)
	igEq(t, "U3's next", igNext(sim, "U3"), "waiting: after U1, U2")
}

func TestTheHeldLaneStartsFromTheRepairedTipWhenTheLastItemIsDone(t *testing.T) {
	t.Parallel()
	sim := igHeldSim(t)
	last := igFixReady(t, sim, igFixItem("tests/test_b.py"), igFixItem("tests/test_a.py"))
	igEq(t, "last item", last, "T4")

	igSpeedUp(sim)
	msg, err := igFixRed(sim, "T3", "tests/test_b.py")
	igMust(t, msg, err)
	igEq(t, "step after the first item", sim.TDD()["step"], "red")
	igEq(t, "U3 after the first item", sim.Lane("U3")["status"], "waiting")
	igEq(t, "started by the first item", len(model.List(sim.Detail("tdd-tier-fix")["started"])), 0)

	sim.Main.Write("tests/test_a.py", moduleTest("a")+"# a faster test\n")
	msg, err = igFixRed(sim, "T4", "tests/test_a.py")
	igMust(t, msg, err)
	tip := igHead(sim)
	igEq(t, "step", sim.TDD()["step"], "lanes")
	igEq(t, "started by the last item", sim.Detail("tdd-tier-fix")["started"], "[U3]")
	lane := sim.Lane("U3")
	igEq(t, "U3 status", lane["status"], "active")
	igEq(t, "U3 fork commit", lane["fork_commit"], tip)
	igEq(t, "U3 last good commit", lane["last_good_commit"], tip)
	head, _ := sim.Worlds["U3"].Head()
	igEq(t, "U3 worktree head", head, tip)
	if !strings.Contains(sim.Worlds["U3"].Read("tests/test_b.py"), "a faster test") ||
		!strings.Contains(sim.Worlds["U3"].Read("tests/test_a.py"), "a faster test") {
		t.Fatal("the lane did not fork from the repaired tests")
	}
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged U3:active")
	igEq(t, "U3's time base", model.Obj(lane["budget"])["time_base_s"], tdd.SuiteSeconds(sim.Run))
	igEq(t, "U3 saved with the event", sim.Lanes["U3"]["status"], "active")

	// and it works on the fast tip
	if msg, err := red(sim, "U3", "c"); err != nil {
		t.Fatal(err, msg)
	}
	igEq(t, "U3 step", sim.Lane("U3")["step"], "green")
}

func TestTheHeldLaneStartsWhenNoCheatLeftEndsTierFix(t *testing.T) {
	t.Parallel()
	sim := igHeldSim(t)
	id := igFixReady(t, sim, igFixItem("tests/test_b.py"))
	igEq(t, "U3 while an item is left", sim.Lane("U3")["status"], "waiting")
	for _, i := range model.List(sim.TDD()["items"]) {
		if item := model.Obj(i); item["id"] == id {
			item["status"] = "done"
		}
	}
	msg, err := sim.Engine("").NoCheatLeft(map[string]any{"reason": "nothing left"})
	igMust(t, msg, err)
	tip := igHead(sim)
	igEq(t, "step", sim.TDD()["step"], "lanes")
	igEq(t, "started", sim.Detail("tdd-no-cheat")["started"], "[U3]")
	igEq(t, "U3 status", sim.Lane("U3")["status"], "active")
	igEq(t, "U3 fork commit", sim.Lane("U3")["fork_commit"], tip)
	head, _ := sim.Worlds["U3"].Head()
	igEq(t, "U3 worktree head", head, tip)
}

func TestALaneStillWaitsAfterTierFixForAUnitThatIsNotMerged(t *testing.T) {
	t.Parallel()
	sw := &igSwitch{output: igSlowOutput}
	sim := newSim(t, igTestsOf(sw.wrap(igTests)))
	mustAnalyze(t, sim)
	igFinish(t, sim, "U1", "a", "", "")
	msg, err := igSlowMerge(sim, sw, "U1")
	igMust(t, msg, err)
	id := igFixReady(t, sim, igFixItem("tests/test_a.py"))
	sim.Main.Write("tests/test_a.py", moduleTest("a")+"# a faster test\n")
	msg, err = igFixRed(sim, id, "tests/test_a.py")
	igMust(t, msg, err)
	igEq(t, "step", sim.TDD()["step"], "lanes")
	igEq(t, "started", len(model.List(sim.Detail("tdd-tier-fix")["started"])), 0)
	igEq(t, "lane table", igRows(sim), "U1:merged U2:active U3:waiting")
}
