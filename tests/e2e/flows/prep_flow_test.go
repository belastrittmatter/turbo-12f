package flows

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/preptoy"
)

func TestPrepareCreatesTheBranchAndWorktreeAndTimesTheBaseInTheCage(t *testing.T) {
	t.Parallel()
	// the tier passes only inside a clean checkout of the base, under the verify home
	p := preptoy.New(t, preptoy.UnitTier("sh", "-c", `test -f app.txt && test ! -e .git/index.lock && case "$PWD" in */verify/demo-1) exit 0;; *) exit 1;; esac`), nil)
	code, out, stderr := p.Prepare()
	if code != 0 || !strings.Contains(out, "ready: task=demo-1") || strings.Contains(out, "warning") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	run := p.Run()
	worktree := filepath.Join(p.Home, "worktrees", "demo-1")
	if run["phase"] != "ready" || run["worktree"] != worktree || !preptoy.Exists(filepath.Join(worktree, "app.txt")) {
		t.Errorf("phase %v, worktree %v", run["phase"], run["worktree"])
	}
	if got := preptoy.Git(t, p.Repo, "rev-parse", "task/demo-1"); got != run["base_commit"] || got != preptoy.Git(t, p.Repo, "rev-parse", "main") {
		t.Errorf("branch task/demo-1 at %s, base_commit %v", got, run["base_commit"])
	}
	obs := run["prepare"].(map[string]any)["unit"].(map[string]any)["observation"].(map[string]any)
	if obs["sandbox"] != preptoy.Sandbox(t) || obs["exit_code"] != float64(0) && obs["exit_code"] != json.Number("0") {
		t.Errorf("observation %v, want sandbox %s and exit 0", obs, preptoy.Sandbox(t))
	}
	if checkout := filepath.Join(p.Home, "verify", "demo-1"); preptoy.Exists(checkout) {
		t.Errorf("the detached checkout %s was not removed", checkout)
	}
	if list := preptoy.Git(t, p.Repo, "worktree", "list"); strings.Contains(list, filepath.Join(p.Home, "verify", "demo-1")) {
		t.Errorf("git still lists the checkout:\n%s", list)
	}
	if code, out, stderr := p.T12("verify", "--home", p.Home, "--task-id", "demo-1"); code != 0 {
		t.Errorf("verify exited %d: %s %s", code, out, stderr)
	}
}

func TestSupersedeCarryRealGitKeepsTheWorkOutsideTheTestFiles(t *testing.T) {
	t.Parallel()
	p := preptoy.New(t, preptoy.UnitTier("true"), nil)
	if code, _, stderr := p.Prepare(); code != 0 {
		t.Fatalf("prepare exited %d: %s", code, stderr)
	}
	old := p.Run()
	worktree := old["worktree"].(string)
	preptoy.WriteFile(t, worktree, "app.txt", "v1\n# carried marker\n")
	preptoy.WriteFile(t, worktree, "new.txt", "brand new\n")
	preptoy.WriteFile(t, worktree, "tests/unit/old_test.txt", "old defective test\n")
	old["phase"] = "stopped"
	if err := model.SaveRun(p.H, old); err != nil {
		t.Fatal(err)
	}
	oldBranchTip := preptoy.Git(t, p.Repo, "rev-parse", "task/demo-1")
	code, _, stderr := p.Prepare("--supersede", "--carry")
	if code != 0 {
		t.Fatalf("supersede exited %d: %s", code, stderr)
	}
	run := p.Run()
	patchRef := run["carried"].(map[string]any)["patch"].(map[string]any)
	patch, err := evidence.Read(p.H, "demo-1", evidence.Ref(patchRef))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# carried marker", "brand new"} {
		if !strings.Contains(string(patch), want) {
			t.Errorf("patch lacks %q:\n%s", want, patch)
		}
	}
	if strings.Contains(string(patch), "old defective test") {
		t.Errorf("the carried patch holds a test file:\n%s", patch)
	}
	newWorktree := run["worktree"].(string)
	if data, _ := os.ReadFile(filepath.Join(newWorktree, "app.txt")); string(data) != "v1\n" || preptoy.Exists(filepath.Join(newWorktree, "new.txt")) {
		t.Error("the new worktree is not a clean checkout of the base")
	}
	if preptoy.Git(t, p.Repo, "rev-parse", "task/demo-1") != oldBranchTip {
		t.Error("the new branch does not start at the base")
	}
	if code, out, stderr := p.T12("verify", "--home", p.Home, "--task-id", "demo-1"); code != 0 {
		t.Errorf("verify exited %d: %s %s", code, out, stderr)
	}
}
