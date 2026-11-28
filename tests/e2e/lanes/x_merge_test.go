package lanes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// Units own disjoint files, so a textual conflict means something edited the integration branch
// behind the lanes' backs. The merge is aborted, the branch stays where it was, and the run
// pauses for a person; the answer takes it back to tdd.
func TestX_ATextualConflictAbortsTheMergeAndPausesTheRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	must(t, f.analyzeUnits(pairUnits(), pairItems()...))
	f.finish("U2", "B")

	// an edit of U2's file on the integration branch that the lane never saw
	toyrepo.WriteFile(t, f.Worktree, "b.go", "package toy\n\nfunc FB() int {\n\treturn 2\n}\n")
	toyrepo.Git(t, f.Worktree, "commit", "-qam", "an edit the lanes did not see")
	injected := f.WT("rev-parse", "HEAD")
	run := f.Run()
	model.Obj(run["tdd"])["last_good_commit"] = injected
	if err := model.SaveRun(f.Home, run); err != nil {
		t.Fatal(err)
	}

	res := must(t, f.integrate("U2"))
	if !strings.Contains(res.Stdout, "paused") {
		t.Errorf("integrate said:\n%s", res.Out())
	}
	run = f.Run()
	if run["phase"] != "paused" {
		t.Fatalf("phase %v, want paused", run["phase"])
	}
	escalations := model.List(run["escalations"])
	if last := model.Obj(escalations[len(escalations)-1]); last["kind"] != "integration-conflict" {
		t.Errorf("escalation kind %v, want integration-conflict", last["kind"])
	}
	if head := f.WT("rev-parse", "HEAD"); head != injected {
		t.Errorf("the integration branch is at %s after the aborted merge, want the injected %s", head, injected)
	}
	if dirty := f.WT("status", "--porcelain"); dirty != "" {
		t.Errorf("the integration worktree is not clean:\n%s", dirty)
	}
	gitDir := f.WT("rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(gitDir, "MERGE_HEAD")); err == nil {
		t.Errorf("a merge is still open in %s", gitDir)
	}
	conflicts := xDetails(f, "tdd-integration-conflict")
	if len(conflicts) != 1 || conflicts[0]["unit"] != "U2" || strings.Join(model.StringList(conflicts[0]["files"]), ",") != "b.go" {
		t.Errorf("tdd-integration-conflict events: %v", conflicts)
	}
	failures := model.List(model.Obj(run["tdd"])["integration_failures"])
	if len(failures) != 1 || model.Obj(failures[0])["route"] != "conflict" {
		t.Errorf("integration_failures: %v", failures)
	}
	if got := model.Str(f.lane("U2")["status"]); got != "done" {
		t.Errorf("lane U2 is %q, want done: a conflict leaves the lane as it was", got)
	}
	if res := f.CallPatch("green", "green_ready", map[string]any{"summary": "x"}, ""); res.Code == 0 {
		t.Errorf("a green was accepted while the run is paused:\n%s", res.Out())
	}
	verified := must(t, f.T12(append([]string{"verify"}, f.Flags()...)...))
	if strings.Contains(verified.Stdout, "FAIL") {
		t.Errorf("verify:\n%s", verified.Stdout)
	}

	// the question needs an answer; the answer takes the run back to tdd
	if res := f.T12(append([]string{"resume"}, f.Flags()...)...); res.Code == 0 {
		t.Errorf("resume without an answer was accepted:\n%s", res.Out())
	}
	must(t, f.T12(append([]string{"resume"}, append(f.Flags(), "--answer", "the edit is mine; the lane will be redone")...)...))
	if got := f.Run()["phase"]; got != "tdd" {
		t.Errorf("phase %v after resume, want tdd", got)
	}
}

// A lane whose code only passes next to the old state of another unit: U2's FB is FA()+1, right
// while FA returns 0 in its own worktree and wrong once U1 has merged. Only U2's own test fails
// on the merge, so the merge is undone and U2 reopens at green; a green that stops depending on
// FA lets it merge, and the run reaches its final.
func TestX_AMergeThatBreaksTheMergingLanesOwnTestReopensItAtGreenAndTheFixMerges(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	must(t, f.analyzeUnits(pairUnits(), pairItems()...))
	f.finish("U1", "A")
	must(t, f.red("U2", "B", moduleTest("B")))
	must(t, f.green("U2", xPatch("b.go", "B", "return 0", "return FA() + 1")))
	must(t, f.noCheat("U2"))

	must(t, f.integrate("U1"))
	preMerge := model.Str(f.lane("U1")["merged_commit"])
	res := must(t, f.integrate("U2"))
	if !strings.Contains(res.Stdout, "reopened at green") {
		t.Fatalf("integrate said:\n%s", res.Out())
	}
	lane, run := f.lane("U2"), f.Run()
	if lane["status"] != "active" || lane["step"] != "green" {
		t.Errorf("lane U2 is %v at %v, want active at green", lane["status"], lane["step"])
	}
	if model.Obj(run["tdd"])["step"] != "lanes" || model.Obj(run["tdd"])["last_good_commit"] != preMerge {
		t.Errorf("the run is at %v on %v, want lanes on U1's merge %s", model.Obj(run["tdd"])["step"], model.Obj(run["tdd"])["last_good_commit"], preMerge)
	}
	if head := f.WT("rev-parse", "HEAD"); head != preMerge {
		t.Errorf("the integration branch is at %s, want it rolled back to %s", head, preMerge)
	}
	if got := model.Str(model.Obj(lane["last_error"])["check"]); got != "tests" {
		t.Errorf("last_error %q, want tests", got)
	}
	laneA, err := os.ReadFile(filepath.Join(f.laneWT("U2"), "a.go"))
	if err != nil || !strings.Contains(string(laneA), "return 1") {
		t.Errorf("the reopened lane does not hold the merged a.go (%v):\n%s", err, laneA)
	}
	if used := model.Int(model.Obj(run["budgets"])["repairs_used"]); used != 1 {
		t.Errorf("repairs_used %d, want 1", used)
	}
	failed := xDetails(f, "tdd-integration-failed")
	if len(failed) != 1 || failed[0]["route"] != "own-tests" || strings.Join(model.StringList(failed[0]["failed_lanes"]), ",") != "U2" || failed[0]["rolled_back_to"] != preMerge {
		t.Errorf("tdd-integration-failed events: %v", failed)
	}
	if got := model.Str(xJSON(t, must(t, f.T12(append([]string{"status"}, f.Flags()...)...)))["phase"]); got != "tdd" {
		t.Errorf("phase %q, want tdd", got)
	}

	// the lane's green may not go on depending on FA
	must(t, f.green("U2", xPatch("b.go", "B", "return FA() + 1", "return 1")))
	must(t, f.integrate("U2"))
	run = f.Run()
	if got := model.Str(f.lane("U2")["status"]); got != "merged" {
		t.Fatalf("lane U2 is %q after the fixed merge, want merged", got)
	}
	if got := model.Obj(run["tdd"])["step"]; got != "final" {
		t.Fatalf("tdd step %v, want final", got)
	}
	if got := model.Int(model.Obj(run["tdd"])["integrations"]); got != 3 {
		t.Errorf("integrations %d, want 3 (merge, failed merge, merge again)", got)
	}
	must(t, f.T12(append([]string{"tdd-step"}, f.Flags()...)...))
	if got := f.Run()["phase"]; got != "qc" {
		t.Errorf("phase %v, want qc", got)
	}
	verified := must(t, f.T12(append([]string{"verify"}, f.Flags()...)...))
	if strings.Contains(verified.Stdout, "FAIL") {
		t.Errorf("verify:\n%s", verified.Stdout)
	}
}
