package lanes

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

func TestFanOutMakesTwoLanesAndAWaitingThird(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	mustAnalyze(t, sim)
	record := sim.TDD()
	if str(sim.Run["phase"]) != "tdd" || str(record["step"]) != "lanes" {
		t.Fatalf("phase %v, step %v", sim.Run["phase"], record["step"])
	}
	if got, want := lnRows(sim), []string{"U1:active", "U2:active", "U3:waiting"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("lane table %v, want %v", got, want)
	}
	tip := str(record["last_good_commit"])
	if tip != sim.Base {
		t.Fatalf("the integration tip %s is not the base %s", tip, sim.Base)
	}
	for _, unit := range []string{"U1", "U2"} {
		lane, world := sim.Lane(unit), sim.Worlds[unit]
		if world == nil {
			t.Fatalf("%s has no worktree", unit)
		}
		if world.Branch != "t12/demo-1/"+unit || str(lane["branch"]) != world.Branch {
			t.Fatalf("%s is on branch %q (record %q)", unit, world.Branch, lane["branch"])
		}
		if head, _ := world.Head(); head != tip {
			t.Fatalf("%s worktree is at %s, want the integration tip %s", unit, head, tip)
		}
		if sim.Main.BranchTip(world.Branch) != tip {
			t.Fatalf("%s branch is at %s, want %s", unit, sim.Main.BranchTip(world.Branch), tip)
		}
		if lane["status"] != "active" || str(lane["fork_commit"]) != tip || str(lane["last_good_commit"]) != tip || lane["step"] != "red" {
			t.Fatalf("%s: status %v fork %v step %v", unit, lane["status"], lane["fork_commit"], lane["step"])
		}
	}
	if sim.Worlds["U1"] == sim.Worlds["U2"] || sim.Worlds["U1"] == sim.Main || sim.Worlds["U2"] == sim.Main {
		t.Fatal("two lanes share a worktree")
	}
	waiting := sim.Lane("U3")
	if waiting["status"] != "waiting" || lnStrings(waiting["after"]) != "U1,U2" || waiting["fork_commit"] != nil {
		t.Fatalf("U3: status %v after %v fork %v", waiting["status"], waiting["after"], waiting["fork_commit"])
	}
	if sim.Worlds["U3"] != nil {
		t.Fatal("the waiting lane U3 has a worktree")
	}
	if sim.Main.BranchTip("t12/demo-1/U3") != "" {
		t.Fatal("the waiting lane U3 has a branch")
	}
	for unit, id := range map[string]string{"U1": "U1-T1", "U2": "U2-T1", "U3": "U3-T1"} {
		items := model.List(sim.Lane(unit)["items"])
		if len(items) != 1 || str(model.Obj(items[0])["id"]) != id {
			t.Fatalf("%s items %v, want [%s]", unit, items, id)
		}
	}
	if items := model.List(record["items"]); len(items) != 0 {
		t.Fatalf("the run holds items %v; they live in the lanes", items)
	}
}

func TestFanOutEvents(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	mustAnalyze(t, sim)
	if got := sim.Events(); !reflect.DeepEqual(got, []string{"tdd-list", "tdd-fanout"}) {
		t.Fatalf("events %v", got)
	}
	listed := sim.Detail("tdd-list")
	if got := lnStrings(listed["items"]); got != "U1-T1,U2-T1,U3-T1" {
		t.Fatalf("tdd-list items %q", got)
	}
	var got []string
	for _, u := range model.List(sim.Detail("tdd-fanout")["units"]) {
		got = append(got, str(model.Obj(u)["unit"])+":"+str(model.Obj(u)["status"]))
	}
	if want := []string{"U1:active", "U2:active", "U3:waiting"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("tdd-fanout units %v, want %v", got, want)
	}
	fanout := sim.Detail("tdd-fanout")
	if model.Int(fanout["max_lanes"]) != model.DefaultMaxLanes || str(fanout["fork_commit"]) != sim.Base {
		t.Fatalf("tdd-fanout max_lanes %v, fork_commit %v", fanout["max_lanes"], fanout["fork_commit"])
	}
}

func TestASingleUnitListRunsTheSerialPath(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	units := []any{unitSpec("U1", "a")}
	if _, err := analyze(sim, units, []any{item("U1", 0), item("U1", 1), item("U1", 2)}); err != nil {
		t.Fatal(err)
	}
	record := sim.TDD()
	if str(record["step"]) != "red" || len(model.List(sim.Run["lanes"])) != 0 || len(sim.Lanes) != 0 || len(sim.Worlds) != 0 {
		t.Fatalf("step %v, lanes %v", record["step"], sim.Run["lanes"])
	}
	var ids []string
	for _, i := range model.List(record["items"]) {
		ids = append(ids, str(model.Obj(i)["id"]))
	}
	if !reflect.DeepEqual(ids, []string{"T1", "T2", "T3"}) {
		t.Fatalf("items %v", ids)
	}
	if got := sim.Events(); !reflect.DeepEqual(got, []string{"tdd-list"}) {
		t.Fatalf("events %v", got)
	}
}

func TestNoUnitsRunsTheSerialPath(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	_, items := threeUnits()
	plain := make([]any, len(items))
	for i, it := range items {
		plain[i] = lnWithoutUnit(it.(map[string]any))
	}
	if _, err := analyze(sim, nil, plain); err != nil {
		t.Fatal(err)
	}
	record := sim.TDD()
	if str(record["step"]) != "red" || str(model.Obj(model.List(record["items"])[0])["id"]) != "T1" || len(sim.Lanes) != 0 {
		t.Fatalf("step %v, items %v", record["step"], record["items"])
	}
}

func TestAnItemNamingAUnitNobodyDeclaredIsRefused(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	_, items := threeUnits()
	if _, err := analyze(sim, nil, items); err == nil {
		t.Fatal("items naming undeclared units were accepted")
	}
	if got := lnLast(sim.TDD()); got != "unit-items" {
		t.Fatalf("refused under %q", got)
	}
	if len(sim.Lanes) != 0 {
		t.Fatalf("lanes %s", sim)
	}
}

// max_lanes of the record is the limit: one lane means the units are ignored, two or more fan out.
func TestMaxLanesDecidesWhetherTheUnitsFanOut(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name           string
		calibrated     int
		taskMax        any
		recordMax      int
		step           string
		lanes, runItem int
	}{
		{"a task that says one lane", 3, 1, 1, "red", 0, 3},
		{"a calibrated one lane with no word from the task", 1, nil, 1, "red", 0, 3},
		{"the task's two lanes win over a calibrated one", 1, 2, 2, "lanes", 3, 0},
		{"a calibrated two lanes with no word from the task", 2, nil, 2, "lanes", 3, 0},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			sim := lnCalibrated(t, r.calibrated, r.taskMax)
			if got := model.Int(sim.TDD()["max_lanes"]); got != r.recordMax {
				t.Fatalf("the record says max_lanes %d, want %d", got, r.recordMax)
			}
			mustAnalyze(t, sim)
			step, lanes, items := str(sim.TDD()["step"]), len(sim.Lanes), len(model.List(sim.TDD()["items"]))
			if step != r.step || lanes != r.lanes || items != r.runItem {
				t.Fatalf("step %q, %d lanes, %d run items; want %q, %d, %d", step, lanes, items, r.step, r.lanes, r.runItem)
			}
		})
	}
}

// The Python SerialWhenOneLaneTest: a task of max_lanes 1 through the task option of the Sim.
func TestMaxLanesOneIgnoresTheUnits(t *testing.T) {
	t.Parallel()
	sim := lnSim(t, lnTask("max_lanes", 1))
	mustAnalyze(t, sim)
	record := sim.TDD()
	if str(record["step"]) != "red" || len(model.List(sim.Run["lanes"])) != 0 || len(sim.Lanes) != 0 || len(model.List(record["items"])) != 3 {
		t.Fatalf("step %v, lanes %v, items %d", record["step"], sim.Run["lanes"], len(model.List(record["items"])))
	}
}

func TestReviewFixModeMayDeclareUnitsAgain(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	record := sim.TDD()
	record["mode"], record["findings"] = "review-fix", map[string]any{"ids": []any{"R1"}}
	units, items := threeUnits()
	for _, i := range items {
		m := i.(map[string]any)
		m["text"] = "R1: " + str(m["text"])
	}
	if _, err := analyze(sim, units, items); err != nil {
		t.Fatal(err)
	}
	if str(record["mode"]) != "review-fix" || str(record["step"]) != "lanes" {
		t.Fatalf("mode %v, step %v", record["mode"], record["step"])
	}
	if got, want := lnRows(sim), []string{"U1:active", "U2:active", "U3:waiting"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("lane table %v", got)
	}
}

func TestAUnitIDAnEarlierListUsedIsRefused(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	record := sim.TDD()
	record["mode"], record["findings"] = "review-fix", map[string]any{"ids": []any{"R1"}}
	sim.Run["lanes"] = []any{map[string]any{"unit": "U1", "status": "merged", "branch": "t12/demo-1/U1",
		"fork_commit": nil, "tip": nil, "merged_commit": nil}}
	units, items := threeUnits()
	for _, i := range items {
		m := i.(map[string]any)
		m["text"] = "R1: " + str(m["text"])
	}
	if _, err := analyze(sim, units, items); err == nil {
		t.Fatal("a unit id an earlier list used was accepted")
	}
	if got := lnLast(record); got != "unit-id" {
		t.Fatalf("refused under %q", got)
	}
	if len(sim.Lanes) != 0 {
		t.Fatalf("lanes %s", sim)
	}
}

// Time shares: the room under the unit tier's limit is split by item count at fan-out, and the
// event says how much room there was.
func TestFanOutSplitsTheTimeRoomByItemCount(t *testing.T) {
	t.Parallel()
	limit := float64(tdd.TDDLimitS)
	cases := []struct {
		name  string
		suite float64
		items []any
		room  float64
		// share by unit, in seconds
		shares map[string]float64
	}{
		{"no measured suite: the whole limit", 0,
			[]any{item("U1", 0), item("U2", 1), item("U3", 2)}, limit,
			map[string]float64{"U1": limit / 3, "U2": limit / 3, "U3": limit / 3}},
		{"a measured suite takes its part", 2.5,
			[]any{item("U1", 0), item("U2", 1), item("U1", 2), item("U3", 0)}, limit - 2.5,
			map[string]float64{"U1": (limit - 2.5) / 2, "U2": (limit - 2.5) / 4, "U3": (limit - 2.5) / 4}},
		{"a suite 0.1 s under the limit leaves a sliver", limit - 0.1,
			[]any{lnTier("U1", 0, "e2e"), lnTier("U2", 1, "e2e"), lnTier("U3", 2, "e2e")}, 0.1,
			map[string]float64{"U1": 0.033, "U2": 0.033, "U3": 0.033}},
		{"a suite at the limit leaves no room", limit,
			[]any{lnTier("U1", 0, "e2e"), lnTier("U2", 1, "e2e"), lnTier("U3", 2, "e2e")}, 0,
			map[string]float64{"U1": 0, "U2": 0, "U3": 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sim := lnSim(t, lnTwoTiers, lnSuite(c.suite))
			units, _ := threeUnits()
			if _, err := analyze(sim, units, c.items); err != nil {
				t.Fatal(err)
			}
			if room := lnSecs(sim.Detail("tdd-fanout")["time_room_s"]); !lnAbout(room, c.room) {
				t.Fatalf("time_room_s %v, want %v", room, c.room)
			}
			fanned := map[string]map[string]any{}
			for _, u := range model.List(sim.Detail("tdd-fanout")["units"]) {
				fanned[str(model.Obj(u)["unit"])] = model.Obj(model.Obj(u)["budget"])
			}
			for unit, want := range c.shares {
				budget := lnBudgetOf(sim, unit)
				if got := lnSecs(budget["time_s"]); !lnAbout(got, want) {
					t.Errorf("%s time_s %v, want %v", unit, got, want)
				}
				if got := lnSecs(model.Obj(budget["share"])["time_s"]); !lnAbout(got, want) {
					t.Errorf("%s share.time_s %v, want %v", unit, got, want)
				}
				if got := lnSecs(fanned[unit]["time_s"]); !lnAbout(got, want) {
					t.Errorf("%s event time_s %v, want %v", unit, got, want)
				}
				_, hasBase := budget["time_base_s"]
				if active := sim.Lane(unit)["status"] == "active"; active != hasBase {
					t.Errorf("%s: status %v but time_base_s present %v", unit, sim.Lane(unit)["status"], hasBase)
				} else if active && !lnAbout(lnSecs(budget["time_base_s"]), c.suite) {
					t.Errorf("%s time_base_s %v, want the suite %v", unit, budget["time_base_s"], c.suite)
				}
			}
		})
	}
}

// The shares never add up to more than the room, whatever the split of the items.
func TestTimeSharesNeverAddUpToMoreThanTheRoom(t *testing.T) {
	t.Parallel()
	for _, counts := range [][3]int{{1, 1, 1}, {1, 2, 3}, {4, 1, 1}, {1, 1, 7}} {
		t.Run(fmt.Sprint(counts), func(t *testing.T) {
			t.Parallel()
			sim := lnSim(t, lnTwoTiers, lnSuite(1.7))
			units, _ := threeUnits()
			var items []any
			for i, n := range counts {
				for range n {
					items = append(items, lnTier(fmt.Sprintf("U%d", i+1), i, "e2e"))
				}
			}
			if _, err := analyze(sim, units, items); err != nil {
				t.Fatal(err)
			}
			room, sum := lnSecs(sim.Detail("tdd-fanout")["time_room_s"]), 0.0
			for _, u := range sim.Units() {
				sum += lnSecs(lnBudgetOf(sim, u)["time_s"])
			}
			if sum > room+0.0015 || sum < room-0.0015 {
				t.Fatalf("the shares add up to %v of a room of %v", sum, room)
			}
		})
	}
}

// TimeRoom is what is left under the limit after the unit tier's latest measured time: never
// negative, and a later unit-tier run on the integration branch wins over prepare's measure.
func TestTimeRoomIsTheLimitLessTheLatestSuiteTime(t *testing.T) {
	t.Parallel()
	limit := float64(tdd.TDDLimitS)
	for _, c := range []struct {
		suite, room float64
	}{{0, limit}, {2.5, limit - 2.5}, {limit - 0.1, 0.1}, {limit, 0}, {limit + 2, 0}} {
		sim := lnSim(t, lnSuite(c.suite))
		if got := tdd.TimeRoom(sim.Run); !lnAbout(got, c.room) {
			t.Errorf("suite %v: room %v, want %v", c.suite, got, c.room)
		}
	}
	sim := lnSim(t, lnSuite(2))
	sim.TDD()["unit_suite_s"] = 4.25
	if got := tdd.TimeRoom(sim.Run); !lnAbout(got, limit-4.25) {
		t.Errorf("a later unit run of 4.25 s: room %v, want %v", got, limit-4.25)
	}
}
