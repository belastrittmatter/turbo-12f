package system

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/preptoy"
)

func TestPrepareBuildsUntimedBeforeTheTestsRunInTheSameCheckout(t *testing.T) {
	t.Parallel()
	p := preptoy.New(t, preptoy.UnitTier("sh", "-c", "test -f built.txt"),
		map[string]any{"test_build_command": []any{"sh", "-c", "echo built > built.txt"}})
	code, out, stderr := p.Prepare()
	if code != 0 || strings.Contains(out, "warning") {
		t.Fatalf("exit %d, stdout %q, stderr %q: the tier did not see what the build wrote", code, out, stderr)
	}
	row, err := p.H.DB.QueryRow(context.Background(), `SELECT count(*) FROM files WHERE scope = $1 AND starts_with(path, 'prepare-unit-build-')`, model.RunScope("demo-1"))
	var n int
	if err == nil {
		err = row.Scan(&n)
	}
	if err != nil || n != 1 {
		t.Errorf("build evidence files: %d, %v", n, err)
	}
}

func TestAFailingBuildRefusesTheProfileAndLeavesNoBranchOrCheckout(t *testing.T) {
	t.Parallel()
	p := preptoy.New(t, preptoy.UnitTier("true"), map[string]any{"test_build_command": []any{"sh", "-c", "echo no >&2; exit 3"}})
	code, _, stderr := p.Prepare()
	if code != 1 || !strings.Contains(stderr, "test_build_command failed on the base commit (exit 3") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if out := preptoy.Git(t, p.Repo, "branch", "--list", "task/*"); out != "" {
		t.Errorf("branches: %s", out)
	}
	if exists, err := model.RunExists(p.H, "demo-1"); err != nil || exists || preptoy.Exists(filepath.Join(p.Home, "worktrees", "demo-1")) || preptoy.Exists(filepath.Join(p.Home, "verify", "demo-1")) {
		t.Errorf("a worktree, checkout or run was left behind (run exists %v, %v)", exists, err)
	}
	if list := preptoy.Git(t, p.Repo, "worktree", "list"); strings.Count(list, "\n") != 0 {
		t.Errorf("worktrees:\n%s", list)
	}
}

func TestPrepareRefusesAFolderInPlaceOfTheProfileInRealGit(t *testing.T) {
	t.Parallel()
	p := preptoy.New(t, preptoy.UnitTier("true"), nil)
	preptoy.Git(t, p.Repo, "rm", "-q", ".t12/project.json")
	preptoy.WriteFile(t, p.Repo, ".t12/project.json/x", "{}")
	preptoy.Git(t, p.Repo, "add", ".")
	preptoy.Git(t, p.Repo, "commit", "-qm", "odd profile")
	code, _, stderr := p.Prepare()
	if code != 1 || !strings.Contains(stderr, "is a tree, not a file") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestPrepareRefusesALeftoverPolicyFileAndABaseUnrelatedToTheTrunkInRealGit(t *testing.T) {
	t.Parallel()
	p := preptoy.New(t, preptoy.UnitTier("true"), nil)
	preptoy.Git(t, p.Repo, "switch", "-q", "--orphan", "stray")
	preptoy.WriteFile(t, p.Repo, "x.txt", "x\n")
	preptoy.Git(t, p.Repo, "add", "x.txt")
	preptoy.Git(t, p.Repo, "commit", "-qm", "stray")
	preptoy.Git(t, p.Repo, "switch", "-qf", "main")
	task, _ := json.Marshal(map[string]any{"id": "demo-1", "base": "stray", "acceptance_criteria": []any{"x"},
		"static": []any{map[string]any{"name": "unit", "command": []any{"true"}}}})
	preptoy.WriteFile(t, filepath.Dir(p.TaskPath), "task.json", string(task))
	if code, _, stderr := p.Prepare(); code != 1 || !strings.Contains(stderr, `base "stray" shares no history with trunk "main"`) {
		t.Errorf("unrelated base: exit %d, stderr %q", code, stderr)
	}
	preptoy.WriteFile(t, p.Repo, ".t12/policy.json", `{"security_review_paths": ["app.txt"]}`)
	preptoy.Git(t, p.Repo, "add", ".")
	preptoy.Git(t, p.Repo, "commit", "-qm", "old policy")
	task, _ = json.Marshal(map[string]any{"id": "demo-1", "acceptance_criteria": []any{"x"},
		"static": []any{map[string]any{"name": "unit", "command": []any{"true"}}}})
	preptoy.WriteFile(t, filepath.Dir(p.TaskPath), "task.json", string(task))
	if code, _, stderr := p.Prepare(); code != 1 || !strings.Contains(stderr, ".t12/policy.json is no longer read") {
		t.Errorf("leftover policy: exit %d, stderr %q", code, stderr)
	}
}
