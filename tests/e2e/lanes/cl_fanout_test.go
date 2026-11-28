package lanes

import (
	"os"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// FanOutTest: the units without a dependency get a real branch and a real worktree at the
// integration tip; the waiting unit gets neither until it starts.
func TestFanOutMakesRealBranchesAndWorktreesForTheStartedLanes(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	run := f.Run()
	if run["phase"] != "tdd" || model.Str(model.Obj(run["tdd"])["step"]) != "lanes" {
		t.Fatalf("phase %v, step %v; want tdd/lanes", run["phase"], model.Obj(run["tdd"])["step"])
	}
	tip := model.Str(model.Obj(run["tdd"])["last_good_commit"])
	if got := toyrepo.Git(t, f.Worktree, "rev-parse", "HEAD"); got != tip {
		t.Fatalf("the integration tip is %s, the run worktree is at %s", tip, got)
	}
	for _, unit := range []string{"U1", "U2"} {
		wt := f.clWT(unit)
		if got := toyrepo.Git(t, wt, "branch", "--show-current"); got != f.clBranch(unit) {
			t.Errorf("%s worktree is on branch %q, want %q", unit, got, f.clBranch(unit))
		}
		if got := toyrepo.Git(t, wt, "rev-parse", "HEAD"); got != tip {
			t.Errorf("%s worktree is at %s, want the integration tip %s", unit, got, tip)
		}
		lane := f.clLane(unit)
		if lane["status"] != "active" || lane["fork_commit"] != tip || lane["step"] != "red" {
			t.Errorf("%s lane: status %v, fork %v, step %v", unit, lane["status"], lane["fork_commit"], lane["step"])
		}
		if lane["worktree"] != wt || lane["branch"] != f.clBranch(unit) {
			t.Errorf("%s lane names worktree %v and branch %v", unit, lane["worktree"], lane["branch"])
		}
	}
	waiting := f.clLane("U3")
	if waiting["status"] != "waiting" || waiting["fork_commit"] != nil || strings.Join(model.StringList(waiting["after"]), ",") != "U1,U2" {
		t.Errorf("U3 lane: status %v, fork %v, after %v", waiting["status"], waiting["fork_commit"], waiting["after"])
	}
	if _, err := os.Stat(f.clWT("U3")); !os.IsNotExist(err) {
		t.Errorf("the waiting lane has a worktree before it starts (stat error %v)", err)
	}
	branches := toyrepo.Git(t, f.Dir, "branch", "--list", "t12/"+f.ID+"/*")
	if n := strings.Count(branches, "t12/"); n != 2 || strings.Contains(branches, "U3") {
		t.Errorf("branches of the run: %q; want only U1 and U2", branches)
	}
	if got := toyrepo.Git(t, f.clWT("U1"), "status", "--porcelain"); got != "" {
		t.Errorf("a fresh lane worktree is dirty: %q", got)
	}
}
