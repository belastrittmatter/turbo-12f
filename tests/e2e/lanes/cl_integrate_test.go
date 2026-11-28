package lanes

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// clTwoUnits is two units with no dependency: U1 owns a.sh, U2 owns b.sh.
func clTwoUnits() []any { return []any{clUnit("U1", "a"), clUnit("U2", "b")} }

// clPair is a fixture of the two units, both started. U1's item covers criteria 0 and 2.
func clPair(t *testing.T) *clFix {
	t.Helper()
	f := clNew(t, clOptions{})
	first := clItem("U1", 0)
	first["criteria"] = []any{0, 2}
	clMust(t, f.clAnalyze(clTwoUnits(), first, clItem("U2", 1)))
	return f
}

func (f *clFix) clTip() string { return model.Str(model.Obj(f.Run()["tdd"])["last_good_commit"]) }

func (f *clFix) clMergeOrder() []string {
	return model.StringList(model.Obj(f.Run()["tdd"])["merge_order"])
}

// IntegrateTest: a clean merge is a real merge commit on the integration branch.
func TestACleanMergeRecordsTheLaneOnTheIntegrationBranch(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	f.clFinish("U1", "a")
	before := f.clTip()
	clMust(t, f.clIntegrate("U1"))
	run, lane := f.Run(), f.clLane("U1")
	merged := model.Str(lane["merged_commit"])
	if lane["status"] != "merged" || model.Obj(model.List(run["lanes"])[0])["status"] != "merged" {
		t.Errorf("lane %v, run row %v; want merged", lane["status"], model.Obj(model.List(run["lanes"])[0])["status"])
	}
	if got := toyrepo.Git(t, f.Worktree, "rev-parse", "HEAD"); got != merged {
		t.Errorf("the run worktree is at %s, want the merge commit %s", got, merged)
	}
	if f.clTip() != merged {
		t.Errorf("last_good_commit %s, want %s", f.clTip(), merged)
	}
	parents := strings.Fields(toyrepo.Git(t, f.Dir, "rev-list", "--parents", "-n1", merged))[1:]
	if len(parents) != 2 || parents[0] != before || parents[1] != model.Str(lane["last_good_commit"]) {
		t.Errorf("merge parents %v; want [%s, the lane tip %v]", parents, before, lane["last_good_commit"])
	}
	if got := clRead(t, f.Worktree, "a.sh"); got != "fa() { echo 1; }\n" {
		t.Errorf("a.sh on the integration branch: %q", got)
	}
	tdd := model.Obj(run["tdd"])
	if _, locked := model.Obj(tdd["locked"])[clTestFile("a")]; !locked {
		t.Errorf("the merged lane's test is not locked: %v", tdd["locked"])
	}
	if items := model.List(tdd["items"]); len(items) != 1 || model.Obj(items[0])["id"] != "U1-T1" || model.Obj(items[0])["status"] != "done" {
		t.Errorf("run items %v, want U1-T1 done", items)
	}
	if model.Int(tdd["cycle"]) != 1 || !slices.Equal(f.clMergeOrder(), []string{"U1"}) || model.Int(tdd["integrations"]) != 1 ||
		len(model.List(tdd["integration_failures"])) != 0 {
		t.Errorf("cycle %v, merge_order %v, integrations %v, failures %v", tdd["cycle"], tdd["merge_order"], tdd["integrations"], tdd["integration_failures"])
	}
	if model.Int(model.Obj(run["budgets"])["ops_used"]) < model.Int(lane["ops_used"]) {
		t.Errorf("the run's ops %v do not include the lane's %v", model.Obj(run["budgets"])["ops_used"], lane["ops_used"])
	}
	if got := model.LaneOpsUsed(f.Home, f.ID); got != 0 {
		t.Errorf("the lanes still count %d operations after the merge", got)
	}
	detail := f.clDetails("tdd-integrated")[0]
	if detail["unit"] != "U1" || detail["via"] != "merge" || !slices.Equal(model.StringList(detail["order"]), []string{"U1"}) {
		t.Errorf("tdd-integrated detail: %v", detail)
	}
	f.clVerifyChain()
	if res := f.clCmd("verify"); res.Code != 0 {
		t.Errorf("verify exited %d:\n%s", res.Code, res.Out())
	}
}

func TestAWaitingLaneStartsOnceEveryUnitItFollowsIsMerged(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	f.clFinish("U1", "a")
	clMust(t, f.clIntegrate("U1"))
	if f.clLaneStatus("U3") != "waiting" {
		t.Fatalf("U3 is %s after one of its two units merged", f.clLaneStatus("U3"))
	}
	if _, err := os.Stat(f.clWT("U3")); !os.IsNotExist(err) {
		t.Fatalf("U3 has a worktree while it waits (stat error %v)", err)
	}
	f.clFinish("U2", "b")
	clMust(t, f.clIntegrate("U2"))
	tip, lane := f.clTip(), f.clLane("U3")
	if lane["status"] != "active" || lane["fork_commit"] != tip {
		t.Errorf("U3: status %v, fork %v; want active at the tip %s", lane["status"], lane["fork_commit"], tip)
	}
	if got := toyrepo.Git(t, f.clWT("U3"), "rev-parse", "HEAD"); got != tip {
		t.Errorf("U3's worktree is at %s, want the tip %s", got, tip)
	}
	for _, rel := range []string{"a.sh", "b.sh"} {
		got := clRead(t, f.clWT("U3"), rel)
		if got != clRead(t, f.Worktree, rel) || !strings.Contains(got, "echo 1") {
			t.Errorf("U3's %s is %q, want the merged file", rel, got)
		}
	}
	if got := f.clNext("U3"); got != "red: red" {
		t.Errorf("next of U3 is %q, want red: red", got)
	}
	if row := model.Obj(model.List(f.Run()["lanes"])[2]); row["status"] != "active" {
		t.Errorf("the run's row of U3 says %v", row["status"])
	}
	started := f.clDetails("tdd-integrated")[1]["started"]
	if !slices.Equal(model.StringList(started), []string{"U3"}) {
		t.Errorf("the second merge started %v, want [U3]", started)
	}
}

// Lanes merge in the order they finished; lanes that finished at the same moment merge in unit id order.
func TestLanesMergeInFinishOrderAndTiesByUnitID(t *testing.T) {
	t.Parallel()
	t.Run("tie", func(t *testing.T) {
		t.Parallel()
		f := clPair(t)
		f.clFinish("U2", "b")
		f.clFinish("U1", "a")
		for _, unit := range []string{"U1", "U2"} {
			f.clRewriteLane(unit, func(lane map[string]any) { lane["finished_at"] = 1000.0 })
		}
		if f.clNext("U1") != "tdd-step: integrate" || f.clNext("U2") != "waiting: after U1" {
			t.Errorf("next: U1 %q, U2 %q", f.clNext("U1"), f.clNext("U2"))
		}
		refused := f.clIntegrate("U2")
		clRefused(t, refused, "U1")
		if f.clLaneStatus("U2") != "done" {
			t.Errorf("a refused integrate left U2 %s", f.clLaneStatus("U2"))
		}
		clMust(t, f.clIntegrate("U1"))
		clMust(t, f.clIntegrate("U2"))
		var orders [][]string
		for _, d := range f.clDetails("tdd-integrated") {
			orders = append(orders, model.StringList(d["order"]))
		}
		if len(orders) != 2 || !slices.Equal(orders[0], []string{"U1"}) || !slices.Equal(orders[1], []string{"U1", "U2"}) {
			t.Errorf("merge orders %v", orders)
		}
	})
	t.Run("first finished", func(t *testing.T) {
		t.Parallel()
		f := clPair(t)
		f.clFinish("U2", "b")
		f.clFinish("U1", "a")
		if f.clNext("U2") != "tdd-step: integrate" || f.clNext("U1") != "waiting: after U2" {
			t.Errorf("next: U2 %q, U1 %q", f.clNext("U2"), f.clNext("U1"))
		}
		clRefused(t, f.clIntegrate("U1"), "U2")
		clMust(t, f.clIntegrate("U2"))
		clMust(t, f.clIntegrate("U1"))
		if got := f.clMergeOrder(); !slices.Equal(got, []string{"U2", "U1"}) {
			t.Errorf("merge order %v, want [U2 U1]", got)
		}
	})
}

// A textual conflict is aborted: the integration worktree is clean and mid-merge no more, and the run
// waits for a human.
func TestATextualConflictAbortsTheMergeAndPausesTheRun(t *testing.T) {
	t.Parallel()
	f := clPair(t)
	f.clFinish("U2", "b")
	toyrepo.WriteFile(t, f.Worktree, "b.sh", "fb() { echo 2; }\n")
	toyrepo.Git(t, f.Worktree, "commit", "-qam", "an edit the lanes did not see")
	injected := toyrepo.Git(t, f.Worktree, "rev-parse", "HEAD")
	f.clRewriteRun(func(run model.Run) { model.Obj(run["tdd"])["last_good_commit"] = injected })
	res := clMust(t, f.clIntegrate("U2"))
	if !strings.Contains(res.Stdout, "paused") {
		t.Errorf("integrate says %q", res.Stdout)
	}
	run := f.Run()
	escalations := model.List(run["escalations"])
	if run["phase"] != "paused" || len(escalations) == 0 || model.Obj(escalations[len(escalations)-1])["kind"] != "integration-conflict" {
		t.Fatalf("phase %v, escalations %v; want paused with an integration-conflict", run["phase"], escalations)
	}
	if got := toyrepo.Git(t, f.Worktree, "rev-parse", "HEAD"); got != injected {
		t.Errorf("the integration branch is at %s after the aborted merge, want %s", got, injected)
	}
	if got := toyrepo.Git(t, f.Worktree, "status", "--porcelain"); got != "" {
		t.Errorf("the integration worktree is dirty after the abort: %q", got)
	}
	probe := exec.Command("git", "rev-parse", "-q", "--verify", "MERGE_HEAD")
	probe.Dir = f.Worktree
	if err := probe.Run(); err == nil {
		t.Error("MERGE_HEAD is still there: the merge was not aborted")
	}
	conflict := f.clDetails("tdd-integration-conflict")[0]
	if conflict["unit"] != "U2" || !slices.Equal(model.StringList(conflict["files"]), []string{"b.sh"}) {
		t.Errorf("conflict event: %v", conflict)
	}
	failures := model.List(model.Obj(run["tdd"])["integration_failures"])
	if len(failures) != 1 || model.Obj(failures[0])["route"] != "conflict" {
		t.Errorf("integration_failures %v, want one conflict", failures)
	}
	if f.clLaneStatus("U2") != "done" {
		t.Errorf("U2 is %s; the merge never happened, so the lane stays done", f.clLaneStatus("U2"))
	}
	clRefused(t, f.clAct("", "green", "green_ready", map[string]any{"summary": "x"}, new("")), "paused")
}

// The integration lock serializes merges; lane commands do not take it.
func TestTheIntegrationLockSerializesMergesAndLaneCommandsDoNotTakeIt(t *testing.T) {
	t.Parallel()
	f := clPair(t)
	f.clFinish("U1", "a")
	err := model.WithIntegrationLock(f.Home, f.ID, func() error {
		clRefused(t, f.clIntegrate("U1"), "integrating")
		clMust(t, f.clRed("U2", "b", clModuleTest("b")))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.clLaneStatus("U1") != "done" {
		t.Errorf("a refused integrate left U1 %s", f.clLaneStatus("U1"))
	}
	clMust(t, f.clIntegrate("U1"))
	if f.clLaneStatus("U1") != "merged" {
		t.Errorf("U1 is %s after the lock was released", f.clLaneStatus("U1"))
	}
}

// A lane integrates only once it reached its final.
func TestALaneThatHasNotFinishedCannotIntegrate(t *testing.T) {
	t.Parallel()
	f := clPair(t)
	clRefused(t, f.clIntegrate("U1"), "integrates once it reaches its final")
	clMust(t, f.clRed("U1", "a", clModuleTest("a")))
	clRefused(t, f.clIntegrate("U1"), "integrates once it reaches its final")
	if f.clLaneStatus("U1") != "active" || f.clTip() != model.Str(f.clLane("U2")["fork_commit"]) {
		t.Errorf("a refused integrate changed the lane (%s) or the integration branch", f.clLaneStatus("U1"))
	}
}

// A lane whose tip has a test that differs from the red commit's is refused tests-touched, and
// reopens at green.
func TestALaneWhoseTipChangedATestSinceRedIsRefusedAndReopensAtGreen(t *testing.T) {
	t.Parallel()
	f := clPair(t)
	f.clFinish("U1", "a")
	wt := f.clWT("U1")
	toyrepo.WriteFile(t, wt, clTestFile("a"), clModuleTest("a")+"# softened\n")
	toyrepo.Git(t, wt, "commit", "-qam", "touch the test")
	f.clRewriteLane("U1", func(lane map[string]any) { lane["last_good_commit"] = toyrepo.Git(t, wt, "rev-parse", "HEAD") })
	before := f.clTip()
	res := f.clIntegrate("U1")
	clRefused(t, res, "tests differ from the red commit: "+clTestFile("a"))
	lane := f.clLane("U1")
	if lane["step"] != "green" || lane["status"] != "active" || model.Str(model.Obj(lane["last_error"])["check"]) != "tests-touched" {
		t.Errorf("lane U1: step %v, status %v, last_error %v; want active at green after tests-touched", lane["step"], lane["status"], lane["last_error"])
	}
	if f.clTip() != before || len(f.clMergeOrder()) != 0 {
		t.Errorf("the integration branch moved on a refused integrate: tip %s, order %v", f.clTip(), f.clMergeOrder())
	}
}
