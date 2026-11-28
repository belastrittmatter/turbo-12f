package lanes

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// IntegrateTest of the Python lane tests, on the in-memory repository.

func TestACleanMergeRecordsTheLaneOnTheIntegrationBranch(t *testing.T) {
	t.Parallel()
	sim := newSim(t)
	mustAnalyze(t, sim)
	finish(t, sim, "U1", "a")
	before := str(sim.TDD()["last_good_commit"])
	laneOps := model.Int(sim.Lane("U1")["ops_used"])

	msg, err := integrate(sim, "U1")
	igMust(t, msg, err)

	lane := sim.Lane("U1")
	merged := str(lane["merged_commit"])
	tddRec := sim.TDD()
	igEq(t, "lane status", lane["status"], "merged")
	igEq(t, "lane table", igRows(sim), "U1:merged U2:active U3:waiting")
	igEq(t, "integration branch head", igHead(sim), merged)
	igEq(t, "last good commit", tddRec["last_good_commit"], merged)
	parents := sim.Main.Parents(merged)
	if len(parents) != 2 || parents[0] != before {
		t.Fatalf("merge commit parents %v, want two with %s first", parents, before)
	}
	igEq(t, "a.py on the integration branch", sim.Main.Read("a.py"), moduleSource("a", 1))
	if _, ok := model.Obj(tddRec["locked"])["tests/test_a.py"]; !ok {
		t.Fatalf("the lane's test is not locked: %v", tddRec["locked"])
	}
	var items []string
	for _, i := range model.List(tddRec["items"]) {
		items = append(items, str(model.Obj(i)["id"])+":"+str(model.Obj(i)["status"]))
	}
	igEq(t, "items", items, "[U1-T1:done]")
	igEq(t, "cycle", tddRec["cycle"], 1)
	igEq(t, "merge order", tddRec["merge_order"], "[U1]")
	igEq(t, "integrations", tddRec["integrations"], 1)
	igEq(t, "integration failures", len(model.List(tddRec["integration_failures"])), 0)
	if used := model.Int(model.Obj(sim.Run["budgets"])["ops_used"]); used < laneOps {
		t.Fatalf("the run's operations %d do not hold the lane's %d", used, laneOps)
	}
	igEq(t, "step", tddRec["step"], "lanes")
	igEq(t, "pending merge", tddRec["pending_merge"], "<nil>")
	merges := model.List(tddRec["merges"])
	igEq(t, "merges", len(merges), 1)
	igEq(t, "merge entry", str(model.Obj(merges[0])["unit"])+" "+str(model.Obj(merges[0])["via"]), "U1 merge")
	history := model.List(tddRec["history"])
	igEq(t, "history", len(history), 1)
	igEq(t, "history entry", str(model.Obj(history[0])["kind"])+" "+str(model.Obj(history[0])["item_id"]), "cycle U1-T1")
	detail := sim.Details("tdd-integrated")
	igEq(t, "tdd-integrated events", len(detail), 1)
	igEq(t, "event unit and via", str(detail[0]["unit"])+" "+str(detail[0]["via"]), "U1 merge")
	igEq(t, "event order", detail[0]["order"], "[U1]")
	igEq(t, "event next", detail[0]["next"], "lanes")
	last := sim.Saves[len(sim.Saves)-1]
	if last.Event != "tdd-integrated" || last.Unit != "" {
		t.Fatalf("the merge is saved as the run's last event, got %s for %q", last.Event, last.Unit)
	}
	igEq(t, "next of the run's other lane", igNext(sim, "U2"), "red: red")
	var onMerge []string
	for _, r := range sim.Runs {
		if r.Commit == merged {
			onMerge = append(onMerge, r.Tier+":"+r.Unit+":"+strings.TrimPrefix(strings.TrimSuffix(r.Name, ".txt"), "tdd-"))
		}
	}
	if len(onMerge) != 1 || !strings.HasSuffix(onMerge[0], "-integrate-tests") || !strings.HasPrefix(onMerge[0], "unit::") {
		t.Fatalf("runs on the merge commit: %v, want one run of the unit tier for the run, labelled integrate", onMerge)
	}
}

func TestAWaitingLaneStartsOnceEveryUnitItFollowsIsMerged(t *testing.T) {
	t.Parallel()
	sim := newSim(t, igTestsOf(igTimed(pyTests, 4, 0.5)), func(o *lanesim.Options) { o.SuiteS = 4 })
	mustAnalyze(t, sim)
	finish(t, sim, "U1", "a")
	msg, err := integrate(sim, "U1")
	igMust(t, msg, err)
	igEq(t, "U3 after the first merge", sim.Lane("U3")["status"], "waiting")
	if sim.Worlds["U3"] != nil {
		t.Fatal("a waiting lane has a worktree")
	}
	igEq(t, "U3's next", igNext(sim, "U3"), "waiting: after U1, U2")
	finish(t, sim, "U2", "b")
	msg, err = integrate(sim, "U2")
	igMust(t, msg, err)

	tip := str(sim.TDD()["last_good_commit"])
	lane := sim.Lane("U3")
	igEq(t, "U3 status", lane["status"], "active")
	igEq(t, "U3 fork commit", lane["fork_commit"], tip)
	igEq(t, "U3 last good commit", lane["last_good_commit"], tip)
	head, _ := sim.Worlds["U3"].Head()
	igEq(t, "U3 worktree head", head, tip)
	for _, name := range []string{"a", "b"} {
		igEq(t, name+".py in U3", sim.Worlds["U3"].Read(name+".py"), sim.Main.Read(name+".py"))
		if !strings.Contains(sim.Worlds["U3"].Read(name+".py"), "return 1") {
			t.Fatalf("%s.py in U3 is the base's", name)
		}
	}
	igEq(t, "U3's next", igNext(sim, "U3"), "red: red")
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged U3:active")
	igEq(t, "started", sim.Detail("tdd-integrated")["started"], "[U3]")
	// the lane forks on the time the unit tier takes on the merged branch: its base for the time share
	igEq(t, "U3's time base", model.Obj(lane["budget"])["time_base_s"], 5)
}

func TestTwoLanesFinishingTogetherMergeInUnitIDOrder(t *testing.T) {
	t.Parallel()
	sim := newSim(t)
	mustAnalyze(t, sim)
	finish(t, sim, "U2", "b")
	finish(t, sim, "U1", "a")
	for _, unit := range []string{"U1", "U2"} {
		sim.Lane(unit)["finished_at"] = 1000.0
	}
	igEq(t, "integrate head", model.IntegrateHead(igLaneList(sim)), "U1")
	igEq(t, "next of U1 and U2", igNext(sim, "U1")+" | "+igNext(sim, "U2"), "tdd-step: integrate | waiting: after U1")

	_, err := integrate(sim, "U2")
	igRefused(t, err, "U1")
	igEq(t, "U2 after the refusal", sim.Lane("U2")["status"], "done")
	igEq(t, "integrations after the refusal", sim.TDD()["integrations"], 0)
	for _, unit := range []string{"U1", "U2"} {
		msg, err := integrate(sim, unit)
		igMust(t, msg, err)
	}
	var orders []any
	for _, d := range sim.Details("tdd-integrated") {
		orders = append(orders, d["order"])
	}
	igEq(t, "orders", orders, "[[U1] [U1 U2]]")
}

func TestTheLaneThatFinishedFirstMergesFirst(t *testing.T) {
	t.Parallel()
	sim := newSim(t)
	mustAnalyze(t, sim)
	finish(t, sim, "U2", "b")
	finish(t, sim, "U1", "a")
	sim.Lane("U2")["finished_at"] = 1000.0
	sim.Lane("U1")["finished_at"] = 2000.0
	igEq(t, "next of U2 and U1", igNext(sim, "U2")+" | "+igNext(sim, "U1"), "tdd-step: integrate | waiting: after U2")

	_, err := integrate(sim, "U1")
	igRefused(t, err, "lane U2 finished first")
	for _, unit := range []string{"U2", "U1"} {
		msg, err := integrate(sim, unit)
		igMust(t, msg, err)
	}
	igEq(t, "merge order", sim.TDD()["merge_order"], "[U2 U1]")
}

func TestATextualConflictAbortsTheMergeAndPausesTheRun(t *testing.T) {
	t.Parallel()
	sim := newSim(t)
	mustAnalyze(t, sim)
	finish(t, sim, "U2", "b")
	sim.Main.Write("b.py", moduleSource("b", 2))
	injected, _ := sim.Main.CommitAll("an edit the lanes did not see")
	_ = sim.Main.MoveBranchTo(injected)
	sim.TDD()["last_good_commit"] = injected

	msg, err := integrate(sim, "U2")
	igMust(t, msg, err)
	if !strings.Contains(msg, "paused") {
		t.Fatalf("message %q does not say the run paused", msg)
	}
	igEq(t, "phase", sim.Run["phase"], "paused")
	escalations := model.List(sim.Run["escalations"])
	igEq(t, "escalation kind", model.Obj(escalations[len(escalations)-1])["kind"], "integration-conflict")
	igEq(t, "integration branch head", igHead(sim), injected)
	if clean, _ := sim.Main.IsClean(); !clean {
		t.Fatal("the integration worktree is dirty after the aborted merge")
	}
	igEq(t, "integration branch files", sim.Main.Read("b.py"), moduleSource("b", 2))
	conflict := sim.Detail("tdd-integration-conflict")
	igEq(t, "conflict unit", conflict["unit"], "U2")
	igEq(t, "conflict files", conflict["files"], "[b.py]")
	igEq(t, "conflict pre-merge", conflict["pre_merge"], injected)
	var routes []string
	for _, f := range model.List(sim.TDD()["integration_failures"]) {
		routes = append(routes, str(model.Obj(f)["route"]))
	}
	igEq(t, "routes", routes, "[conflict]")
	igEq(t, "lane status", sim.Lane("U2")["status"], "done")
	igEq(t, "merge order", sim.TDD()["merge_order"], nil)
	_, err = sim.Engine("").Green("")
	igRefused(t, err, "phase")
}

// A worktree that drifted from the last good commit (a crashed step left it so) is put back
// before the lane merges: the merge is made on the last good commit.
func TestAMergeOntoAnIntegrationBranchThatMovedIsDoneFromTheLastGoodCommit(t *testing.T) {
	t.Parallel()
	sim := newSim(t)
	mustAnalyze(t, sim)
	finish(t, sim, "U1", "a")
	sim.Main.Write("c.py", moduleSource("c", 7))
	last := str(sim.TDD()["last_good_commit"])
	drifted, _ := sim.Main.CommitAll("drift")
	_ = sim.Main.MoveBranchTo(drifted)

	msg, err := integrate(sim, "U1")
	igMust(t, msg, err)
	parents := sim.Main.Parents(str(sim.Lane("U1")["merged_commit"]))
	if parents[0] != last {
		t.Fatalf("the merge was made on %s, want the last good commit %s", parents[0], last)
	}
	igEq(t, "c.py", sim.Main.Read("c.py"), moduleSource("c", 0))
}
