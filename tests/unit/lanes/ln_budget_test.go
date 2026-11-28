package lanes

import (
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// lnShares are a fan-out's lane budgets by unit, and the reserve the run keeps.
func lnShares(sim *lanesim.Sim, key string) (shares map[string]int, reserve int) {
	fanout := sim.Detail("tdd-fanout")
	shares = map[string]int{}
	for _, u := range model.List(fanout["units"]) {
		shares[str(model.Obj(u)["unit"])] = model.Int(model.Obj(model.Obj(u)["budget"])[key])
	}
	return shares, model.Int(model.Obj(fanout["reserve"])[key])
}

func TestTheRemainingLimitsAreCarvedIntoSharesWithARemainderForIntegration(t *testing.T) {
	t.Parallel()
	sim := lnStart(t, lnBudget("op_limit", 24))
	left := model.Int(model.Obj(sim.Run["budgets"])["op_limit"]) - model.Int(model.Obj(sim.Run["budgets"])["ops_used"])
	cycles := model.Int(model.Obj(sim.Run["budgets"])["cycle_limit"])
	ops, opReserve := lnShares(sim, "op_limit")
	cycleShares, cycleReserve := lnShares(sim, "cycle_limit")
	for unit, got := range ops {
		if got != 6 || cycleShares[unit] != 12 {
			t.Errorf("%s: %d ops, %d cycles; want 6 and 12", unit, got, cycleShares[unit])
		}
	}
	if opReserve != left-18 || cycleReserve != cycles-36 {
		t.Fatalf("reserve %d ops, %d cycles; want %d and %d", opReserve, cycleReserve, left-18, cycles-36)
	}
	if got := model.Int(model.Obj(sim.TDD()["reserve"])["op_limit"]); got != opReserve {
		t.Fatalf("the run's reserve is %d, the event says %d", got, opReserve)
	}
	if got := model.Int(lnBudgetOf(sim, "U1")["op_limit"]); got != 6 {
		t.Fatalf("U1's op_limit is %d", got)
	}
	if got := lnSecs(lnBudgetOf(sim, "U1")["cost_share"]); !lnAbout(got, 0.25) {
		t.Fatalf("U1's cost_share is %v, want 0.25", got)
	}
}

// Whatever the limits and the item counts, the shares and the reserve never add up to more than
// what was left of the serial caps.
func TestSharesAndReserveNeverExceedWhatWasLeft(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		opLimit      int
		opsUsed      int
		cycleLimit   int
		perUnitItems [3]int
	}{
		{"one item each", 24, 0, 50, [3]int{1, 1, 1}},
		{"uneven items", 200, 7, 50, [3]int{1, 2, 3}},
		{"a tight budget with a remainder", 23, 1, 10, [3]int{3, 1, 1}},
		{"less than one operation each", 2, 0, 1, [3]int{1, 1, 1}},
		{"already spent", 10, 10, 50, [3]int{1, 1, 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sim := lnSim(t, lnBudget("op_limit", c.opLimit), lnBudget("ops_used", c.opsUsed), lnBudget("cycle_limit", c.cycleLimit))
			units, _ := threeUnits()
			var items []any
			for i, n := range c.perUnitItems {
				for range n {
					items = append(items, item(fmt.Sprintf("U%d", i+1), i))
				}
			}
			if _, err := analyze(sim, units, items); err != nil {
				t.Fatal(err)
			}
			for key, left := range map[string]int{"op_limit": max(0, c.opLimit-c.opsUsed), "cycle_limit": c.cycleLimit} {
				shares, reserve := lnShares(sim, key)
				sum := reserve
				total := c.perUnitItems[0] + c.perUnitItems[1] + c.perUnitItems[2]
				for i, n := range c.perUnitItems {
					unit := fmt.Sprintf("U%d", i+1)
					want := model.Int(tdd.Share(n, total, max(0, c.opLimit-c.opsUsed), c.cycleLimit)[key])
					if shares[unit] != want {
						t.Errorf("%s %s share %d, want %d", unit, key, shares[unit], want)
					}
					if got := model.Int(lnBudgetOf(sim, unit)[key]); got != shares[unit] {
						t.Errorf("%s %s: the lane record says %d, the event %d", unit, key, got, shares[unit])
					}
					sum += shares[unit]
				}
				if sum != left {
					t.Errorf("%s: shares and reserve add up to %d, what was left is %d", key, sum, left)
				}
			}
		})
	}
}

func TestSharesFollowEachUnitsItemCount(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		weight, total, ops, cycles, want int
	}{{2, 3, 23, 50, 11}, {1, 3, 23, 50, 5}, {3, 3, 24, 50, 18}, {1, 1, 0, 0, 0}} {
		if got := model.Int(tdd.Share(c.weight, c.total, c.ops, c.cycles)["op_limit"]); got != c.want {
			t.Errorf("Share(%d, %d, %d, %d) op_limit %d, want %d", c.weight, c.total, c.ops, c.cycles, got, c.want)
		}
	}
	total := 0
	for _, w := range []int{1, 2, 3} {
		total += model.Int(tdd.Share(w, 6, 100, 50)["op_limit"])
	}
	if total > 75 {
		t.Fatalf("the shares add up to %d of the 75 (three quarters of 100) the lanes may have", total)
	}
	share := tdd.Share(2, 3, 23, 50)
	if model.Int(share["cycle_limit"]) != 25 || model.Int(model.Obj(share["share"])["op_limit"]) != 11 {
		t.Fatalf("Share(2, 3, 23, 50) = %v", share)
	}
}

func TestShareFollowsTheItemCountsOfTheFanOut(t *testing.T) {
	t.Parallel()
	sim := lnSim(t, lnBudget("op_limit", 24))
	if _, err := analyze(sim, lnTwo(nil), lnTwoItems()); err != nil {
		t.Fatal(err)
	}
	ops, reserve := lnShares(sim, "op_limit")
	if ops["U1"] != 12 || ops["U2"] != 6 || reserve != 6 {
		t.Fatalf("U1 %d, U2 %d, reserve %d; want 12, 6, 6", ops["U1"], ops["U2"], reserve)
	}
}

// lnSpend spends n operations of a lane the cheap way: a red whose test passes (a tautology) is
// refused, and its test run is an operation.
func lnSpend(t *testing.T, sim *lanesim.Sim, unit string, n int) {
	t.Helper()
	world := sim.Worlds[unit]
	for range n {
		world.Write("tests/test_a.py", moduleTest("a"))
		world.Write("a.py", moduleSource("a", 1))
		if _, err := sim.Engine(unit).Red(map[string]any{"item_id": unit + "-T1", "test_file": "tests/test_a.py",
			"test_name": "test_a", "last_assertion_line": moduleTestLine, "defeats": "x", "add_items": []any{}}); err == nil {
			t.Fatal("a tautology was accepted")
		}
	}
}

func TestALaneThatSpendsItsShareLaterPausesAloneAndNamesItsUnit(t *testing.T) {
	t.Parallel()
	sim := lnStart(t, lnBudget("op_limit", 24))
	share := model.Int(lnBudgetOf(sim, "U1")["op_limit"])
	lnSpend(t, sim, "U1", share-1)
	if msg, err := sim.Engine("U1").LaneBudgetPause(); msg != "" || err != nil || sim.Lane("U1")["status"] != "active" {
		t.Fatalf("one operation under the share: %q, %v, lane %v", msg, err, sim.Lane("U1")["status"])
	}
	lnSpend(t, sim, "U1", 1)
	msg, err := sim.Engine("U1").LaneBudgetPause()
	if err != nil || !strings.HasPrefix(msg, "paused: lane U1") {
		t.Fatalf("at the share: %q, %v", msg, err)
	}
	lane, pause := sim.Lane("U1"), lnPause(sim.Lane("U1"))
	if lane["status"] != "paused" || pause["kind"] != "lane-budget" || pause["dimension"] != "ops" || !strings.Contains(str(pause["question"]), "lane U1") {
		t.Fatalf("lane %v, pause %v", lane["status"], pause)
	}
	if str(sim.Run["phase"]) != "tdd" || len(model.List(sim.Run["escalations"])) != 0 {
		t.Fatalf("the run is %v, escalations %v", sim.Run["phase"], sim.Run["escalations"])
	}
	if got := model.LaneNext(sim.Run, lane, nil); !strings.HasPrefix(got, "human: answer") {
		t.Fatalf("next of the paused lane: %q", got)
	}
	if _, err := noCheat(sim, "U1"); err == nil {
		t.Fatal("a lane paused for its budget took a call")
	}
	finish(t, sim, "U2", "b")
	if sim.Lane("U2")["status"] != "done" {
		t.Fatalf("the sibling is %v", sim.Lane("U2")["status"])
	}
	if last := sim.Saves[len(sim.Saves)-1]; last.Unit != "U2" {
		t.Fatalf("the sibling's saves went to %q", last.Unit)
	}
}

// What does not pause a lane at its share.
func TestALaneBudgetPauseIsOnlyForAnActiveLaneWithWorkLeftAtItsShare(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		change func(lane map[string]any)
		pauses bool
	}{
		{"spent exactly its share", func(l map[string]any) { l["ops_used"] = 6 }, true},
		{"spent more than its share", func(l map[string]any) { l["ops_used"] = 9 }, true},
		{"one under its share", func(l map[string]any) { l["ops_used"] = 5 }, false},
		{"at its share but at its final: it needs only integrate", func(l map[string]any) { l["ops_used"], l["step"] = 6, "final" }, false},
		{"at its share but already paused", func(l map[string]any) { l["ops_used"], l["status"] = 6, "paused" }, false},
		{"at its share but done", func(l map[string]any) { l["ops_used"], l["status"] = 6, "done" }, false},
		{"a lane with no op_limit of its own", func(l map[string]any) { l["ops_used"] = 99; delete(model.Obj(l["budget"]), "op_limit") }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sim := lnStart(t, lnBudget("op_limit", 24))
			c.change(sim.Lane("U1"))
			msg, err := sim.Engine("U1").LaneBudgetPause()
			if err != nil {
				t.Fatal(err)
			}
			if (msg != "") != c.pauses {
				t.Fatalf("message %q, want a pause: %v", msg, c.pauses)
			}
			if c.pauses && sim.Lane("U1")["status"] != "paused" || !c.pauses && len(model.List(sim.Lane("U1")["escalations"])) != 0 {
				t.Fatalf("lane %v, escalations %v", sim.Lane("U1")["status"], sim.Lane("U1")["escalations"])
			}
		})
	}
}

func TestALaneThatSpendsItsCyclesPausesAloneNamingTheCycles(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	budget := lnBudgetOf(sim, "U1")
	budget["cycle_limit"] = 0
	model.Obj(budget["share"])["cycle_limit"] = 0
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	msg, err := green(sim, "U1", greenPatch("a"))
	if err != nil || !strings.HasPrefix(msg, "paused") {
		t.Fatalf("green at the cycle share: %q, %v", msg, err)
	}
	lane, pause := sim.Lane("U1"), lnPause(sim.Lane("U1"))
	if lane["status"] != "paused" || pause["kind"] != "lane-budget" || pause["dimension"] != "cycles" || !strings.Contains(str(pause["question"]), "lane U1") {
		t.Fatalf("lane %v, pause %v", lane["status"], pause)
	}
	if str(sim.Run["phase"]) != "tdd" || sim.Lane("U2")["status"] != "active" {
		t.Fatalf("the run is %v, U2 %v", sim.Run["phase"], sim.Lane("U2")["status"])
	}
	if got := model.Int(lane["cycle"]); got != 1 {
		t.Fatalf("the cycle that used the share is counted: %d", got)
	}
}

// The lane's cycle limit is its own share; the run's limit is not the lane's.
func TestALanesCycleLimitIsItsOwnShareNotTheRuns(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	sim.Run["budgets"].(map[string]any)["cycle_limit"] = 0
	if got := tdd.CycleLimit(sim.Run, sim.Lane("U1")); got != model.Int(lnBudgetOf(sim, "U1")["cycle_limit"]) || got == 0 {
		t.Fatalf("CycleLimit of the lane is %d", got)
	}
	if got := tdd.CycleLimit(sim.Run, sim.TDD()); got != 0 {
		t.Fatalf("CycleLimit of the run is %d, want the run's own 0", got)
	}
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatal(err)
	}
	msg, err := green(sim, "U1", greenPatch("a"))
	if err != nil || strings.HasPrefix(msg, "paused") || sim.Lane("U1")["status"] != "active" {
		t.Fatalf("a lane with cycles left in its share paused at the run's limit of 0: %q, %v", msg, err)
	}
}

// A serial run has no lane share: at the run's cycle limit it pauses the whole run, as before.
func TestTheSerialRunPausesAtTheRunsCycleLimit(t *testing.T) {
	t.Parallel()
	sim := lnSim(t, lnBudget("cycle_limit", 1))
	units := []any{unitSpec("U1", "a")}
	if _, err := analyze(sim, units, []any{item("U1", 0), item("U1", 1), item("U1", 2)}); err != nil {
		t.Fatal(err)
	}
	sim.Main.Write("tests/test_a.py", moduleTest("a"))
	if _, err := sim.Engine("").Red(map[string]any{"item_id": "T1", "test_file": "tests/test_a.py", "test_name": "test_a",
		"last_assertion_line": moduleTestLine, "defeats": "x", "add_items": []any{}}); err != nil {
		t.Fatal(err)
	}
	msg, err := sim.Engine("").Green(greenPatch("a"))
	if err != nil || !strings.HasPrefix(msg, "paused") {
		t.Fatalf("green at the cycle limit: %q, %v", msg, err)
	}
	if str(sim.Run["phase"]) != "paused" || model.Obj(model.List(sim.Run["escalations"])[0])["kind"] != "cycle-limit" {
		t.Fatalf("run %v, escalations %v", sim.Run["phase"], sim.Run["escalations"])
	}
}
