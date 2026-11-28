package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// greenRefusals are patches a blind role might send; each must be refused with the named check and leave the
// worktree exactly at the red commit: no edited file, no stray file or folder, no staged change.
func TestEngineGitARefusedGreenRollsTheWorktreeBackToTheRedCommit(t *testing.T) {
	t.Parallel()
	type refusal struct {
		over   map[string]any
		lint   bool
		change func(c *engCase)
		check  string
		names  []string // the message names these paths
	}
	for name, r := range map[string]refusal{
		"a test edited": {check: "tests-touched", names: []string{engNewPath},
			change: func(c *engCase) { c.write(engNewPath, engNewTest+"# edit\n"); c.write("app.txt", engGreen) }},
		"a test deleted": {check: "tests-touched", names: []string{engNewPath},
			change: func(c *engCase) { treeRemove(c.t, c.repo, engNewPath); c.write("app.txt", engGreen) }},
		"an old test deleted": {check: "tests-touched", names: []string{"tests/unit/old_test.txt"},
			change: func(c *engCase) { treeRemove(c.t, c.repo, "tests/unit/old_test.txt") }},
		"a new test in a new folder": {check: "tests-touched", names: []string{"tests/unit/deeper/extra_test.txt"},
			change: func(c *engCase) {
				c.write("tests/unit/deeper/extra_test.txt", "expect=3\n")
				c.write("app.txt", engGreen)
			}},
		"a test renamed in place": {check: "tests-touched", names: []string{engNewPath, "tests/unit/renamed_test.txt"},
			change: func(c *engCase) { sbxGit(c.t, c.repo, "mv", engNewPath, "tests/unit/renamed_test.txt") }},
		"a test renamed out of the test folder": {check: "tests-touched", names: []string{engNewPath},
			change: func(c *engCase) {
				if err := os.MkdirAll(filepath.Join(c.repo, "docs"), 0o755); err != nil {
					c.t.Fatal(err)
				}
				sbxGit(c.t, c.repo, "mv", engNewPath, "docs/add.txt")
			}},
		"a protected path": {over: map[string]any{"protected_paths": []any{"lib"}}, check: "protected", names: []string{"lib/deep/new.txt"},
			change: func(c *engCase) { c.write("lib/deep/new.txt", "x\n"); c.write("app.txt", engGreen) }},
		"outside the touches": {over: map[string]any{"touches": []any{"app.txt", "tests"}}, check: "touches", names: []string{"other/deep/new.txt"},
			change: func(c *engCase) { c.write("other/deep/new.txt", "x\n"); c.write("app.txt", engGreen) }},
		"a failing test": {check: "tests",
			change: func(c *engCase) { c.write("app.txt", "value=2\n"); c.write("lib/new/file.txt", "x\n") }},
		"a failing lint": {check: "lint", lint: true,
			change: func(c *engCase) { c.write("app.txt", engGreen+"# lint-bad\n"); c.write("lib/new/file.txt", "x\n") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, tree := newEngRepo(t)
			task := map[string]any{}
			if r.lint {
				task["lint_command"] = []any{"fake", "lint"}
			}
			c := newEngCase(t, repo, tree, r.over, task)
			c.host.lint = func(files map[string]string) tdd.Outcome {
				if strings.Contains(files["app.txt"], "lint-bad") {
					return tdd.Outcome{ExitCode: 1, Output: "app.txt:2: lint says no\n"}
				}
				return tdd.Outcome{}
			}
			c.analyze()
			c.mustRed()
			red := c.head()
			patch := c.patch(func() { r.change(c) })

			_, err := c.eng.Green(patch)
			c.refused("green", err, r.check)
			for _, path := range r.names {
				if !strings.Contains(c.message(), path) {
					t.Errorf("message %q does not name %s", c.message(), path)
				}
			}
			c.rolledBackTo(red)
			if got := treeRead(t, c.repo, "app.txt"); got != engApp {
				t.Errorf("app.txt = %q: the rollback left the patch's edit", got)
			}
			for _, stray := range []string{"lib/deep", "lib/new", "other", "tests/unit/deeper", "tests/unit/renamed_test.txt", "docs"} {
				if c.exists(stray) {
					t.Errorf("%s survived the rollback", stray)
				}
			}
			if !c.exists(engNewPath) {
				t.Errorf("%s is gone after the rollback", engNewPath)
			}
			if c.attempts("green") != 1 || c.step() != "green" {
				t.Errorf("attempts %d, step %s", c.attempts("green"), c.step())
			}
			tail := strings.Join(model.StringList(model.Obj(c.rec()["last_error"])["tail"]), "\n")
			if r.check == "tests" && (tail == "" || strings.Contains(tail, "add_test") || strings.Contains(tail, "tests/")) {
				t.Errorf("the blind role's tail must show the failure and name no test: %q", tail)
			}
		})
	}
}

func TestEngineGitAGreenPatchGitWillNotApplyIsPatchApplyAndChangesNothing(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	newFile := func(path string) string {
		return "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\n--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+x\n"
	}
	link := "diff --git a/lib/sneaky b/lib/sneaky\nnew file mode 120000\n--- /dev/null\n+++ b/lib/sneaky\n@@ -0,0 +1 @@\n+" +
		outside + "\n\\ No newline at end of file\n"
	for name, patch := range map[string]func(c *engCase) string{
		"context that is not there": func(c *engCase) string {
			return "diff --git a/app.txt b/app.txt\n--- a/app.txt\n+++ b/app.txt\n@@ -1 +1 @@\n-value=9\n+value=3\n"
		},
		"not a patch": func(c *engCase) string { return "I changed app.txt, trust me\n" },
		"half of a patch": func(c *engCase) string {
			p := c.greenPatch()
			return p[:len(p)/2]
		},
		"a file outside the worktree": func(c *engCase) string { return newFile("../escape.txt") },
		"a hook":                      func(c *engCase) string { return newFile(".git/hooks/post-commit") },
		"through a symlink the patch makes": func(c *engCase) string {
			return link + newFile("lib/sneaky/pwned.txt")
		},
		"one part good, one part stale": func(c *engCase) string {
			return c.greenPatch() + "diff --git a/lib/util.txt b/lib/util.txt\n--- a/lib/util.txt\n+++ b/lib/util.txt\n@@ -1 +1 @@\n-nope\n+util2\n"
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newEng(t)
			c.analyze()
			c.mustRed()
			red := c.head()
			p := patch(c)
			_, err := c.eng.Green(p)
			c.refused("green", err, "patch-apply")
			if !strings.Contains(c.message(), "patch does not apply:") {
				t.Errorf("message = %q", c.message())
			}
			c.rolledBackTo(red)
			if got := treeRead(t, c.repo, "app.txt"); got != engApp {
				t.Errorf("app.txt = %q: a refused patch was half applied", got)
			}
			for _, stray := range []string{filepath.Join(filepath.Dir(c.repo), "escape.txt"), filepath.Join(outside, "pwned.txt"),
				filepath.Join(c.repo, ".git", "hooks", "post-commit")} {
				if _, err := os.Lstat(stray); err == nil {
					t.Errorf("%s exists", stray)
				}
			}
			if c.attempts("green") != 1 {
				t.Errorf("attempts = %d", c.attempts("green"))
			}
		})
	}
}

func TestEngineGitAnEmptyGreenPatchIsRefusedAndTouchesNothing(t *testing.T) {
	t.Parallel()
	for name, patch := range map[string]string{"empty": "", "blank": " \n\n\t\n"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newEng(t)
			c.analyze()
			c.mustRed()
			red := c.head()
			_, err := c.eng.Green(patch)
			c.refused("green", err, "empty-patch")
			c.rolledBackTo(red)
		})
	}
}

func TestEngineGitGreenAndRefactorWantACleanWorktreeAtTheLastGoodCommit(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(c *engCase){
		"an untracked file":                 func(c *engCase) { c.write("stray.txt", "x\n") },
		"an untracked file in a new folder": func(c *engCase) { c.write("stray/deep/x.txt", "x\n") },
		"an edited file":                    func(c *engCase) { c.write("lib/util.txt", "edited\n") },
		"a staged change": func(c *engCase) {
			c.write("lib/util.txt", "staged\n")
			sbxGit(c.t, c.repo, "add", "lib/util.txt")
		},
		"another commit on top": func(c *engCase) {
			c.write("lib/other.txt", "x\n")
			treeCommit(c.t, c.repo, "someone else")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newEng(t)
			c.analyze()
			c.mustRed()
			patch := c.greenPatch()
			spoil(c)
			status, head := c.status(), c.head()
			msg, err := c.eng.Green(patch)
			if err == nil || strings.HasPrefix(err.Error(), "refusing") {
				t.Fatalf("Green = %q, %v: want an error that is not a refusal", msg, err)
			}
			if c.attempts("green") != 0 {
				t.Errorf("a broken worktree is not the role's attempt: attempts = %d", c.attempts("green"))
			}
			if got := c.status(); got != status || c.head() != head {
				t.Errorf("the engine changed a worktree it refused to work in:\n%s", got)
			}
		})
	}
}

func TestEngineGitTheRedContextListsTheTrackedFilesOfTheWorktree(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.analyze()
	c.write("untracked.txt", "x\n")
	ctx, err := tdd.RedContext(c.run, c.tree, nil)
	if err != nil {
		t.Fatal(err)
	}
	treeSameSet(t, "files", model.StringList(ctx["files"]), []string{"README.md", "app.txt", "lib/util.txt", "tests/unit/old_test.txt"})
}
