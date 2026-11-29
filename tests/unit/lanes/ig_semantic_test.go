package lanes

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// SemanticConflictTest, IntegrationRepairCapTest and IntegrationGreenAttemptLimitTest of the
// Python lane tests: a merge that is textually clean but breaks tests, and where the failure goes.

// igSemSim is the pair of units over the semantic rules of igPasses.
func igSemSim(t *testing.T, mutate ...func(*lanesim.Options)) *lanesim.Sim {
	t.Helper()
	sim := newSim(t, append([]func(*lanesim.Options){igTestsOf(igTests)}, mutate...)...)
	igStart(t, sim, nil, nil)
	return sim
}

// igOwnFailure merges U1, then U2 whose own test breaks on the merged module a. It returns the
// message of the second merge.
func igOwnFailure(t *testing.T, sim *lanesim.Sim) string {
	t.Helper()
	igFinish(t, sim, "U1", "a", "", "")
	igFinish(t, sim, "U2", "b", "", lanesim.PatchOf(map[string]string{"b.py": igOwnB}))
	igIntegrate(t, sim, "U1")
	return igIntegrate(t, sim, "U2")
}

// igMergedFailure merges U1, then U2 whose change breaks the test of the lane already merged.
func igMergedFailure(t *testing.T, sim *lanesim.Sim) string {
	t.Helper()
	igFinish(t, sim, "U1", "a", igTestAByModule, "")
	igFinish(t, sim, "U2", "b", "", lanesim.PatchOf(map[string]string{"b.py": igMergedB}))
	igIntegrate(t, sim, "U1")
	return igIntegrate(t, sim, "U2")
}

func igBPatch(source string) string { return lanesim.PatchOf(map[string]string{"b.py": source}) }

func TestOnlyTheMergingLanesTestsFailingReopensThatLaneAtGreen(t *testing.T) {
	t.Parallel()
	sim := igSemSim(t)
	msg := igOwnFailure(t, sim)
	if !strings.Contains(msg, "lane U2 reopened at green") {
		t.Fatalf("message %q", msg)
	}
	lane, record := sim.Lane("U2"), sim.TDD()
	preMerge := str(sim.Lane("U1")["merged_commit"])
	reopened := model.Obj(lane["reopened"])
	mergeCommit := str(reopened["merge_commit"])

	igEq(t, "lane status and step", str(lane["status"])+" "+str(lane["step"]), "active green")
	igEq(t, "run step", record["step"], "lanes")
	igEq(t, "integration tip rolled back", record["last_good_commit"], preMerge)
	igEq(t, "integration branch head", igHead(sim), preMerge)
	igEq(t, "integration branch tip", sim.Main.BranchTip("task/demo-1"), preMerge)
	if mergeCommit == preMerge || mergeCommit == "" {
		t.Fatalf("the lane is reopened on %q, want the merge commit, not %q", mergeCommit, preMerge)
	}
	laneHead, _ := sim.Worlds["U2"].Head()
	igEq(t, "lane worktree head", laneHead, mergeCommit)
	igEq(t, "lane last good commit", lane["last_good_commit"], mergeCommit)
	igEq(t, "lane scope base", lane["scope_base"], mergeCommit)
	igEq(t, "reopened pre-merge", reopened["pre_merge"], preMerge)
	igEq(t, "reopened failed lanes", reopened["failed"], "[U2]")
	igEq(t, "a.py in the lane", sim.Worlds["U2"].Read("a.py"), moduleSource("a", 1))
	igEq(t, "lane's merged commit", lane["merged_commit"], nil)
	igEq(t, "lane's finish time", lane["finished_at"], nil)
	igEq(t, "green attempts", model.Obj(lane["attempts"])["green"], 0)
	locked := model.Obj(lane["locked"])
	for _, p := range []string{"tests/test_a.py", "tests/test_b.py"} {
		if locked[p] != lanesim.Blob(sim.Main.FilesAt(mergeCommit)[p]) {
			t.Fatalf("%s is not locked as the merge commit has it: %v", p, locked)
		}
	}
	igEq(t, "created tests", lane["created_tests"], "[tests/test_a.py tests/test_b.py]")

	failure := model.Obj(lane["last_error"])
	igEq(t, "failure check", failure["check"], "tests")
	shown, _ := json.Marshal(failure["tail"])
	if !strings.Contains(string(shown), "AssertionError") {
		t.Fatalf("failure tail %s has no assertion", shown)
	}
	for _, name := range []string{"test_b", "test_a", "tests/"} {
		if strings.Contains(string(shown), name) {
			t.Fatalf("failure tail %s names %s", shown, name)
		}
	}
	igEq(t, "repairs used", model.Obj(sim.Run["budgets"])["repairs_used"], 1)
	failures := model.List(record["integration_failures"])
	igEq(t, "failures", len(failures), 1)
	first := model.Obj(failures[0])
	igEq(t, "failure unit, route, failed", str(first["unit"])+" "+str(first["route"])+" "+model.Str(first["check"]), "U2 own-tests tests")
	igEq(t, "failure failed", first["failed"], "[U2]")
	igEq(t, "next of the lane", igNext(sim, "U2"), "green: green")
	igEq(t, "merge order", record["merge_order"], "[U1]")

	detail := sim.Detail("tdd-integration-failed")
	igEq(t, "event route", detail["route"], "own-tests")
	igEq(t, "event failed lanes", detail["failed_lanes"], "[U2]")
	igEq(t, "event rolled back to", detail["rolled_back_to"], preMerge)
	igEq(t, "event merge commit", detail["merge_commit"], mergeCommit)
	igEq(t, "event repairs", detail["repairs_used"], 1)

	context, err := tdd.GreenContext(sim.Home(), sim.Run, lane)
	igMust(t, "", err)
	igEq(t, "context unit", context["unit"], "U2")
	shown, _ = json.Marshal(context["failure"])
	if !strings.Contains(string(shown), "AssertionError") {
		t.Fatalf("context failure %s has no assertion", shown)
	}
}

func TestAReopenedLaneMergesOnceItsGreenFixesTheMerge(t *testing.T) {
	t.Parallel()
	sim := igSemSim(t)
	igOwnFailure(t, sim)
	if _, err := green(sim, "U2", igBPatch(igFixedB)); err != nil {
		t.Fatal(err)
	}
	igEq(t, "lane after the fix", str(sim.Lane("U2")["status"])+" "+str(sim.Lane("U2")["step"]), "done final")
	igEq(t, "reopened after the fix", sim.Lane("U2")["reopened"], nil)
	igIntegrate(t, sim, "U2")

	record := sim.TDD()
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
	igEq(t, "merge order", record["merge_order"], "[U1 U2]")
	igEq(t, "integrations", record["integrations"], 3)
	igEq(t, "failures", len(model.List(record["integration_failures"])), 1)
	igEq(t, "b.py on the integration branch", sim.Main.Read("b.py"), igFixedB)
	igEq(t, "run step", record["step"], "final")
	msg, err := igFinal(sim)
	igMust(t, msg, err)
	igEq(t, "phase", sim.Run["phase"], "qc")
	igEq(t, "candidate", model.Obj(sim.Run["candidate"])["commit"], igHead(sim))
}

func TestAMergedLanesTestFailingGoesToTheIntegrationGreen(t *testing.T) {
	t.Parallel()
	sim := igSemSim(t)
	igMergedFailure(t, sim)
	record := sim.TDD()
	pending := model.Obj(record["pending_merge"])

	igEq(t, "run step", record["step"], model.IntegrationGreen)
	igEq(t, "pending unit", pending["unit"], "U2")
	igEq(t, "pending units", pending["units"], "[U1 U2]")
	igEq(t, "pending owns", pending["owns"], "[a.py b.py]")
	igEq(t, "pending failed", pending["failed"], "[U1]")
	igEq(t, "next of the merging lane", igNext(sim, "U2"), "green: green")
	igEq(t, "integration branch head", igHead(sim), pending["merge_commit"])
	igEq(t, "last good commit", record["last_good_commit"], pending["merge_commit"])
	igEq(t, "repairs used", model.Obj(sim.Run["budgets"])["repairs_used"], 1)
	failure := model.Obj(model.List(record["integration_failures"])[0])
	igEq(t, "failure route", failure["route"], "integration-green")
	igEq(t, "failure failed lanes", failure["failed"], "[U1]")
	igEq(t, "lane U2 stays", str(sim.Lane("U2")["status"])+" "+str(sim.Lane("U2")["step"]), "done final")

	context, err := tdd.GreenContext(sim.Home(), sim.Run, nil)
	igMust(t, "", err)
	igEq(t, "context integration", context["integration"], true)
	igEq(t, "context writable", context["writable"], "[a.py b.py]")
	shown, _ := json.Marshal(context)
	if strings.Contains(string(shown), "test_a") {
		t.Fatalf("the integration green's context names a test: %s", shown)
	}

	_, err = integrate(sim, "U2")
	igRefused(t, err, "integration green")
	outside := lanesim.PatchOf(map[string]string{"c.py": moduleSource("c", 1)})
	_, err = sim.Engine("").Green(outside)
	igRefused(t, err, "only change a.py, b.py", "refused paths: c.py")
	igEq(t, "check of the refusal", igCheck(record), "lane-scope")
	igEq(t, "c.py after the refusal", sim.Main.Read("c.py"), moduleSource("c", 0))

	msg, err := sim.Engine("").Green(igBPatch(moduleSource("b", 1)))
	igMust(t, msg, err)
	merges := model.List(record["merges"])
	last := model.Obj(merges[len(merges)-1])
	igEq(t, "merge entry", str(last["unit"])+" "+str(last["via"]), "U2 integration-green")
	igEq(t, "last good commit", record["last_good_commit"], sim.Lane("U2")["merged_commit"])
	igEq(t, "integration branch head", igHead(sim), record["last_good_commit"])
	igEq(t, "pending merge", record["pending_merge"], nil)
	igEq(t, "run step", record["step"], "final")
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
	var repair bool
	for _, h := range model.List(record["history"]) {
		entry := model.Obj(h)
		repair = repair || (entry["kind"] == "repair" && model.Obj(entry["commits"])["green"] != nil)
	}
	if !repair {
		t.Fatalf("no history entry of kind repair with a green commit: %v", record["history"])
	}
	msg, err = igFinal(sim)
	igMust(t, msg, err)
	igEq(t, "phase", sim.Run["phase"], "qc")
}

func TestAGreenRefusedForAnotherUnitsFileGoesStraightToTheIntegrationGreen(t *testing.T) {
	t.Parallel()
	sim := igSemSim(t)
	igOwnFailure(t, sim)
	outside := lanesim.PatchOf(map[string]string{"a.py": "def fa():\n    return 1  # changed from another unit\n"})
	_, err := green(sim, "U2", outside)
	igRefused(t, err, "refusing green", "a.py")
	lane := sim.Lane("U2")
	igEq(t, "check", igCheck(lane), tdd.LaneScope)
	if !tdd.ScopeRefusedAfterIntegration(lane) {
		t.Fatal("the refusal is not seen as a scope refusal of a reopened lane")
	}
	igEq(t, "run step before the reroute", sim.TDD()["step"], "lanes")

	msg, err := sim.Engine("").ToIntegrationGreen(lane)
	igMust(t, msg, err)
	if !strings.Contains(msg, "integration green next") {
		t.Fatalf("message %q", msg)
	}
	record := sim.TDD()
	igEq(t, "lane attempts", model.Obj(lane["attempts"])["green"], 1)
	igEq(t, "lane status and step", str(lane["status"])+" "+str(lane["step"]), "done final")
	igEq(t, "lane reopened", lane["reopened"], nil)
	igEq(t, "run step", record["step"], model.IntegrationGreen)
	pending := model.Obj(record["pending_merge"])
	igEq(t, "pending unit", pending["unit"], "U2")
	igEq(t, "pending failed", pending["failed"], "[U2]")
	igEq(t, "pending owns", pending["owns"], "[a.py b.py]")
	igEq(t, "repairs used", model.Obj(sim.Run["budgets"])["repairs_used"], 2)
	failures := model.List(record["integration_failures"])
	igEq(t, "failures", len(failures), 1)
	igEq(t, "failure unit and route", str(model.Obj(failures[0])["unit"])+" "+str(model.Obj(failures[0])["route"]), "U2 scope-refused")
	igEq(t, "next of the lane", igNext(sim, "U2"), "green: green")
	igEq(t, "reroute events", len(sim.Details("tdd-integration-rerouted")), 1)
	igEq(t, "integration branch head", igHead(sim), pending["merge_commit"])
	igEq(t, "b.py on the merge", sim.Main.Read("b.py"), igOwnB)
	igEq(t, "run last error", igCheck(record), tdd.LaneScope)

	msg, err = sim.Engine("").Green(igBPatch(igFixedB))
	igMust(t, msg, err)
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
	igEq(t, "b.py on the integration branch", sim.Main.Read("b.py"), igFixedB)
}

func TestAGreenRefusedThatStaysInsideItsOwnsKeepsItsAttempts(t *testing.T) {
	t.Parallel()
	sim := igSemSim(t)
	igOwnFailure(t, sim)
	_, err := green(sim, "U2", igBPatch(igOwnB+"# no change in behavior\n"))
	igRefused(t, err, "refusing green")
	lane := sim.Lane("U2")
	igEq(t, "lane step", lane["step"], "green")
	igEq(t, "lane green attempts", model.Obj(lane["attempts"])["green"], 1)
	igEq(t, "run step", sim.TDD()["step"], "lanes")
	igEq(t, "check", igCheck(lane), "tests")
	if tdd.ScopeRefusedAfterIntegration(lane) {
		t.Fatal("a refusal inside the lane's owns is sent to the integration green")
	}
}

func TestPastTheRepairCapTheRunPausesAsAGateFailureDoes(t *testing.T) {
	t.Parallel()
	sim := igSemSim(t, igBudgets(map[string]any{"repair_cap": 0}))
	msg := igOwnFailure(t, sim)
	if !strings.HasPrefix(msg, "paused: repair cap exceeded") {
		t.Fatalf("message %q", msg)
	}
	igEq(t, "phase", sim.Run["phase"], "paused")
	escalations := model.List(sim.Run["escalations"])
	igEq(t, "escalation kind", model.Obj(escalations[len(escalations)-1])["kind"], "repair-cap")
	igEq(t, "lane status and step", str(sim.Lane("U2")["status"])+" "+str(sim.Lane("U2")["step"]), "active green")
	igEq(t, "integration branch head", igHead(sim), sim.Lane("U1")["merged_commit"])
	detail := sim.Detail("tdd-integration-failed")
	igEq(t, "event repairs", detail["repairs_used"], 1)
	igEq(t, "event repair cap", detail["repair_cap"], 0)

	_, err := green(sim, "U2", igBPatch(igFixedB))
	igRefused(t, err, "phase")

	// what resume does with a raised cap
	model.Obj(sim.Run["budgets"])["repair_cap"] = 1
	if err := model.Transition(sim.Run, "tdd"); err != nil {
		t.Fatal(err)
	}
	if _, err := green(sim, "U2", igBPatch(igFixedB)); err != nil {
		t.Fatal(err)
	}
	igIntegrate(t, sim, "U2")
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
}

func TestAnIntegrationGreenFailingPastTheAttemptLimitPausesTheRun(t *testing.T) {
	t.Parallel()
	sim := igSemSim(t, igBudgets(map[string]any{"attempt_limit": 1}))
	igMergedFailure(t, sim)
	stillBroken := igBPatch(igMergedB + "# still broken\n")

	_, err := sim.Engine("").Green(stillBroken)
	igRefused(t, err, "refusing green")
	igEq(t, "green attempts", model.Obj(sim.TDD()["attempts"])["green"], 1)
	igEq(t, "phase", sim.Run["phase"], "tdd")

	msg, err := sim.Engine("").Green(stillBroken)
	igMust(t, msg, err)
	if !strings.HasPrefix(msg, "paused: ") {
		t.Fatalf("message %q", msg)
	}
	escalations := model.List(sim.Run["escalations"])
	igEq(t, "phase and kind", str(sim.Run["phase"])+" "+str(model.Obj(escalations[len(escalations)-1])["kind"]), "paused attempt-limit")
	igEq(t, "merge pending", sim.TDD()["step"], model.IntegrationGreen)

	if err := model.Transition(sim.Run, "tdd"); err != nil {
		t.Fatal(err)
	}
	msg, err = sim.Engine("").Green(igBPatch(moduleSource("b", 1)))
	igMust(t, msg, err)
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
}

// A profile that reads `go test -json` gets the events of the merge run: the failure the lane is
// handed is the text of the events, with no test name in it, and blame follows the text.
func TestAMergeFailureIsReadFromGoTestEvents(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, route, failed string
		fail                func(*testing.T, *lanesim.Sim) string
	}{
		{"the merging lane's tests", "own-tests", "[U2]", igOwnFailure},
		{"a merged lane's tests", "integration-green", "[U1]", igMergedFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sim := igSemSim(t, igTestsOf(igGoJSON(igTests)), igTask(map[string]any{"test_report": "go-json"}))
			tc.fail(t, sim)
			detail := sim.Detail("tdd-integration-failed")
			igEq(t, "route", detail["route"], tc.route)
			igEq(t, "failed lanes", detail["failed_lanes"], tc.failed)
			failure := model.Obj(sim.TDD()["last_error"])
			if tc.route == "own-tests" {
				failure = model.Obj(sim.Lane("U2")["last_error"])
			}
			shown, _ := json.Marshal(failure["tail"])
			if !strings.Contains(string(shown), "AssertionError") || strings.Contains(string(shown), `{\"Action`) {
				t.Fatalf("failure tail %s is not the text of the events", shown)
			}
		})
	}
}
