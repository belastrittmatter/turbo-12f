package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

const appV2 = "greet() { echo v2; }\n"

// Python test_a_base_on_another_runs_branch_cannot_hide_its_edits: task B starts from task A's
// branch, where A loosened a protected file and the profile. B's rules are the trunk's, and what
// A hid in its base is still B's change, so B's final step refuses it.
func TestABaseOnAnotherRunsBranchCannotHideItsEdits(t *testing.T) {
	t.Parallel()
	a := flowRepo(t, toyrepo.Options{Profile: map[string]any{"protected_paths": []any{"guards"}}})
	if res := a.Prepare(); res.Code != 0 {
		t.Fatalf("prepare A exited %d:\n%s", res.Code, res.Out())
	}
	a.Write("guards/check.sh", "# loosened\n")
	profile, err := os.ReadFile(filepath.Join(a.Worktree, ".t12", "project.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.Write(".t12/project.json", strings.Replace(string(profile), `"protected_paths":["guards"]`, `"protected_paths":[]`, 1))
	a.WT("add", "-A")
	a.WT("commit", "-qm", "chore: loosen the rules, never pinned")

	b := a.Another("toy-b")
	setTask(t, b, "base", "task/"+a.ID)
	if res := b.Prepare(); res.Code != 0 {
		t.Fatalf("prepare B exited %d:\n%s", res.Code, res.Out())
	}
	if got := jsonOf(t, b.Run()["protected_paths"]); got != `["guards"]` {
		t.Fatalf("B's protected_paths = %s, want the trunk's [\"guards\"], not what A's branch says", got)
	}
	if res := b.Analyze(toyrepo.Item("greet says v2", "unit", 0, 1)); res.Code != 0 {
		t.Fatalf("analyzer refused:\n%s", res.Out())
	}
	redOK(t, b)
	green := b.Diff(map[string]*string{"app.sh": new(appV2)})
	if res := b.CallPatch("green", "green_ready", map[string]any{"summary": "greet says v2"}, green); res.Code != 0 {
		t.Fatalf("green exited %d:\n%s", res.Code, res.Out())
	}
	if res := b.CallPatch("refactor", "refactor_done", map[string]any{"summary": "nothing to tidy", "changed": false}, ""); res.Code != 0 {
		t.Fatalf("refactor exited %d:\n%s", res.Code, res.Out())
	}
	if res := b.Call("red", "no_cheat_left", map[string]any{"reason": "covered"}); res.Code != 0 {
		t.Fatalf("no_cheat_left exited %d:\n%s", res.Code, res.Out())
	}
	res := b.T12(append([]string{"tdd-step"}, b.Flags()...)...)
	if res.Code != 1 || !strings.Contains(res.Stderr, "protected paths: guards/check.sh") {
		t.Fatalf("tdd-step: exit %d, %q; want a refusal naming guards/check.sh", res.Code, res.Out())
	}
	if phase := b.Run()["phase"]; phase != "tdd" {
		t.Errorf("the refused final left phase %v, want tdd", phase)
	}
}
