package lanes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// clDepsFix is a run whose untracked deps/ folder is a declared dependency; the lanes fan out
// after the folder exists in the integration worktree.
func clDepsFix(t *testing.T) *clFix {
	t.Helper()
	f := clNew(t, clOptions{
		profile: map[string]any{"verify_deps": []any{"deps"}},
		task:    map[string]any{"verify_deps": []any{"deps"}},
		exclude: []string{"deps/"},
	})
	toyrepo.WriteFile(t, f.Worktree, "deps/lib.sh", "VALUE=1\n")
	f.clFanOut()
	return f
}

// clAssertLinked fails unless the lane's worktree holds deps as a link to the integration
// worktree's folder and git shows nothing.
func (f *clFix) clAssertLinked(unit string) {
	f.t.Helper()
	link := filepath.Join(f.clWT(unit), "deps")
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		f.t.Fatalf("%s: deps is not a link (%v, %v)", unit, info, err)
	}
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		f.t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(filepath.Join(f.Worktree, "deps"))
	if err != nil {
		f.t.Fatal(err)
	}
	if resolved != want {
		f.t.Errorf("%s: deps resolves to %s, want %s", unit, resolved, want)
	}
	if got := toyrepo.Git(f.t, f.clWT(unit), "status", "--porcelain"); got != "" {
		f.t.Errorf("%s: the link shows in git status: %q", unit, got)
	}
}

// LaneDepsTest: a lane's worktree links the declared dependencies without showing them in git.
func TestALaneWorktreeLinksTheDeclaredDependenciesWithoutShowingThem(t *testing.T) {
	t.Parallel()
	f := clDepsFix(t)
	for _, unit := range []string{"U1", "U2"} {
		f.clAssertLinked(unit)
	}
	clMust(t, f.clRed("U1", "a", clModuleTest("a")))
	if f.clLane("U1")["step"] != "green" {
		t.Errorf("U1 is at %v after its red", f.clLane("U1")["step"])
	}
	f.clFinish("U2", "b")
	clMust(t, f.clIntegrate("U2"))
	if f.clLaneStatus("U2") != "merged" {
		t.Errorf("U2 is %s after its merge", f.clLaneStatus("U2"))
	}
}

func TestALaneStartedAfterAMergeGetsTheLinksToo(t *testing.T) {
	t.Parallel()
	f := clDepsFix(t)
	f.clFinish("U1", "a")
	clMust(t, f.clIntegrate("U1"))
	f.clFinish("U2", "b")
	clMust(t, f.clIntegrate("U2"))
	if f.clLaneStatus("U3") != "active" {
		t.Fatalf("U3 is %s after both of its units merged", f.clLaneStatus("U3"))
	}
	f.clAssertLinked("U3")
}

// Semantic conflict: b.sh sources a.sh and adds one to it. U2 passes its own test next to the
// old a.sh; merged with U1's a.sh, only U2's test fails.
const (
	clOwnB   = ". ./a.sh\nfb() { echo $(( $(fa) + 1 )); }\n"
	clFixedB = ". ./a.sh\nfb() { echo \"$(fa)\"; }\n"
)

func (f *clFix) clSemanticPair() {
	f.t.Helper()
	f.clFinish("U1", "a")
	clMust(f.t, f.clRed("U2", "b", clModuleTest("b")))
	clMust(f.t, f.clGreen("U2", f.clPatch(f.clWT("U2"), map[string]string{"b.sh": clOwnB})))
	clMust(f.t, f.clNoCheat("U2"))
	clMust(f.t, f.clIntegrate("U1"))
}

// A merge whose tests fail only for the merging lane reopens that lane at green; the next green
// fixes the merge, the lane integrates, and the run moves on.
func TestAMergeThatBreaksOnlyTheMergingLanesTestsReopensItAtGreenAndTheFixMerges(t *testing.T) {
	t.Parallel()
	f := clPair(t)
	f.clSemanticPair()
	pre := model.Str(f.clLane("U1")["merged_commit"])
	res := f.clIntegrate("U2")
	if res.Code != 0 || !strings.Contains(res.Stdout, "own-tests") {
		t.Fatalf("integrate U2 exited %d:\n%s", res.Code, res.Out())
	}
	run, lane := f.Run(), f.clLane("U2")
	tdd := model.Obj(run["tdd"])
	if lane["status"] != "active" || lane["step"] != "green" {
		t.Fatalf("lane U2: status %v, step %v; want active at green", lane["status"], lane["step"])
	}
	if tdd["step"] != "lanes" || f.clTip() != pre {
		t.Errorf("run step %v, tip %s; want lanes and the pre-merge tip %s", tdd["step"], f.clTip(), pre)
	}
	if got := toyrepo.Git(t, f.Worktree, "rev-parse", "HEAD"); got != pre {
		t.Errorf("the integration worktree is at %s, want the pre-merge tip %s (the merge is rolled back)", got, pre)
	}
	if got := toyrepo.Git(t, f.clWT("U2"), "rev-parse", "HEAD"); got != model.Str(lane["last_good_commit"]) || got == pre {
		t.Errorf("U2's worktree is at %s, its tip is %v; the pre-merge tip is %s", got, lane["last_good_commit"], pre)
	}
	if got := clRead(t, f.clWT("U2"), "a.sh"); got != "fa() { echo 1; }\n" {
		t.Errorf("U2's worktree lacks the merged a.sh: %q", got)
	}
	lastError := model.Obj(lane["last_error"])
	if lastError["check"] != "tests" {
		t.Errorf("last_error %v, want check tests", lastError)
	}
	if shown, _ := json.Marshal(lastError["tail"]); !strings.Contains(string(shown), "b.sh:3") || strings.Contains(string(shown), "a.sh:3") {
		t.Errorf("the failure tail should show U2's test only: %s", shown)
	}
	if model.Int(model.Obj(run["budgets"])["repairs_used"]) != 1 {
		t.Errorf("repairs_used %v, want 1", model.Obj(run["budgets"])["repairs_used"])
	}
	failure := model.Obj(model.List(tdd["integration_failures"])[0])
	if failure["unit"] != "U2" || failure["route"] != "own-tests" || !slices.Equal(model.StringList(failure["failed"]), []string{"U2"}) {
		t.Errorf("integration failure %v", failure)
	}
	if f.clNext("U2") != "green: green" {
		t.Errorf("next of U2 is %q, want green: green", f.clNext("U2"))
	}
	event := f.clDetails("tdd-integration-failed")[0]
	if event["route"] != "own-tests" || !slices.Equal(model.StringList(event["failed_lanes"]), []string{"U2"}) || event["rolled_back_to"] != pre {
		t.Errorf("tdd-integration-failed: %v", event)
	}
	context := f.clContext("green", "U2")
	if shown, _ := json.Marshal(context["failure"]); context["unit"] != "U2" || !strings.Contains(string(shown), "b.sh:3") {
		t.Errorf("green context of U2: unit %v, failure %s", context["unit"], shown)
	}

	clMust(t, f.clGreen("U2", f.clPatch(f.clWT("U2"), map[string]string{"b.sh": clFixedB})))
	if lane = f.clLane("U2"); lane["status"] != "done" || lane["step"] != "final" {
		t.Fatalf("after the green: status %v, step %v; want done at final", lane["status"], lane["step"])
	}
	clMust(t, f.clIntegrate("U2"))
	run = f.Run()
	tdd = model.Obj(run["tdd"])
	if model.Obj(model.List(run["lanes"])[1])["status"] != "merged" || !slices.Equal(f.clMergeOrder(), []string{"U1", "U2"}) {
		t.Errorf("U2 row %v, merge order %v", model.Obj(model.List(run["lanes"])[1])["status"], f.clMergeOrder())
	}
	if model.Int(tdd["integrations"]) != 3 || len(model.List(tdd["integration_failures"])) != 1 || tdd["step"] != "final" {
		t.Errorf("integrations %v, failures %d, step %v; want 3, 1, final", tdd["integrations"], len(model.List(tdd["integration_failures"])), tdd["step"])
	}
	if got := clRead(t, f.Worktree, "b.sh"); got != clFixedB {
		t.Errorf("b.sh on the integration branch: %q", got)
	}
	f.clVerifyChain()
}
