package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const treeNoApply = "patch does not apply:"

// treeAppliedRepo is a repo whose HEAD holds the files the patch tests change.
func treeAppliedRepo(t *testing.T) string {
	t.Helper()
	repo, _ := treeRepo(t)
	sbxWrite(t, repo, "app.txt", "one\ntwo\nthree\nfour\nfive\n")
	sbxWrite(t, repo, "other.txt", "alpha\nbeta\n")
	sbxWrite(t, repo, "gone.txt", "bye\n")
	sbxWrite(t, repo, "old-name.txt", "1\n2\n3\n4\n5\n6\n7\n8\n")
	sbxWrite(t, repo, "bin.dat", "\x00\x01\x02\x03")
	treeCommit(t, repo, "files")
	return repo
}

func TestTreeApplyPatchAppliesARealGitDiffToTheWorktreeOnly(t *testing.T) {
	t.Parallel()
	repo := treeAppliedRepo(t)
	patch := treePatchOf(t, repo, func() {
		sbxWrite(t, repo, "app.txt", "one\nTWO\nthree\nfour\nfive\nsix\n")
		sbxWrite(t, repo, "other.txt", "alpha\nbeta\ngamma\n")
	})
	head := sbxGit(t, repo, "rev-parse", "HEAD")
	if err := treeAt(repo).ApplyPatch(patch); err != nil {
		t.Fatal(err)
	}
	if got := treeRead(t, repo, "app.txt"); got != "one\nTWO\nthree\nfour\nfive\nsix\n" {
		t.Errorf("app.txt = %q", got)
	}
	if got := treeRead(t, repo, "other.txt"); got != "alpha\nbeta\ngamma\n" {
		t.Errorf("other.txt = %q", got)
	}
	if got := treeRaw(t, repo, "status", "--porcelain"); got != " M app.txt\n M other.txt\n" {
		t.Errorf("status = %q: the index must stay untouched", got)
	}
	if got := sbxGit(t, repo, "rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD moved to %s", got)
	}
}

func TestTreeApplyPatchCreatesDeletesRenamesAndLinks(t *testing.T) {
	t.Parallel()
	repo := treeAppliedRepo(t)
	patch := treePatchOf(t, repo, func() {
		sbxWrite(t, repo, "new/deep/file.txt", "created\n")
		sbxWrite(t, repo, "tool.sh", "#!/bin/sh\n")
		if err := os.Chmod(filepath.Join(repo, "tool.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		treeRemove(t, repo, "gone.txt")
		if err := os.MkdirAll(filepath.Join(repo, "renamed"), 0o755); err != nil {
			t.Fatal(err)
		}
		sbxGit(t, repo, "mv", "old-name.txt", "renamed/new-name.txt")
		if err := os.Symlink("app.txt", filepath.Join(repo, "alias")); err != nil {
			t.Fatal(err)
		}
	})
	for _, marker := range []string{"new file mode 100644", "new file mode 100755", "deleted file mode", "rename from old-name.txt", "new file mode 120000"} {
		if !strings.Contains(patch, marker) {
			t.Fatalf("the patch lacks %q:\n%s", marker, patch)
		}
	}
	if err := treeAt(repo).ApplyPatch(patch); err != nil {
		t.Fatal(err)
	}
	if got := treeRead(t, repo, "new/deep/file.txt"); got != "created\n" {
		t.Errorf("new file = %q", got)
	}
	if info, err := os.Stat(filepath.Join(repo, "tool.sh")); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("tool.sh is not executable: %v, %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "gone.txt")); err == nil {
		t.Error("gone.txt was not deleted")
	}
	if _, err := os.Stat(filepath.Join(repo, "old-name.txt")); err == nil {
		t.Error("the rename left old-name.txt")
	}
	if got := treeRead(t, repo, "renamed/new-name.txt"); got != "1\n2\n3\n4\n5\n6\n7\n8\n" {
		t.Errorf("renamed file = %q", got)
	}
	if target, err := os.Readlink(filepath.Join(repo, "alias")); err != nil || target != "app.txt" {
		t.Errorf("symlink: %q, %v", target, err)
	}
	if got := treeRaw(t, repo, "diff", "--cached", "--name-only"); got != "" {
		t.Errorf("the index changed: %q", got)
	}
}

func TestTreeApplyPatchAppliesABinaryDiff(t *testing.T) {
	t.Parallel()
	repo := treeAppliedRepo(t)
	patch := treePatchOf(t, repo, func() { sbxWrite(t, repo, "bin.dat", "\x00\x01\x02\x03\x04\xff") }, "--binary")
	if err := treeAt(repo).ApplyPatch(patch); err != nil {
		t.Fatal(err)
	}
	if got := treeRead(t, repo, "bin.dat"); got != "\x00\x01\x02\x03\x04\xff" {
		t.Errorf("bin.dat = %q", got)
	}
}

func TestTreeApplyPatchWorksInALinkedWorktree(t *testing.T) {
	t.Parallel()
	repo := treeAppliedRepo(t)
	linked := treeLinked(t, repo, "feature")
	patch := treePatchOf(t, linked, func() { sbxWrite(t, linked, "app.txt", "one\ntwo\nthree\nfour\nFIVE\n") })
	if err := treeAt(linked).ApplyPatch(patch); err != nil {
		t.Fatal(err)
	}
	if got := treeRead(t, linked, "app.txt"); got != "one\ntwo\nthree\nfour\nFIVE\n" {
		t.Errorf("linked app.txt = %q", got)
	}
	if got := treeRead(t, repo, "app.txt"); !strings.HasSuffix(got, "five\n") {
		t.Errorf("the main worktree changed: %q", got)
	}
}

func TestTreeApplyPatchIgnoresTheReposWhitespacePolicy(t *testing.T) {
	t.Parallel()
	repo := treeAppliedRepo(t)
	patch := treePatchOf(t, repo, func() { sbxWrite(t, repo, "other.txt", "alpha\nbeta  \n\tgamma   \n") })
	sbxGit(t, repo, "config", "apply.whitespace", "error")
	if err := treeAt(repo).ApplyPatch(patch); err != nil {
		t.Fatalf("a patch with trailing whitespace: %v", err)
	}
	if got := treeRead(t, repo, "other.txt"); got != "alpha\nbeta  \n\tgamma   \n" {
		t.Errorf("other.txt = %q", got)
	}
}

func TestTreeApplyPatchThatDoesNotApplyFailsAndChangesNothing(t *testing.T) {
	t.Parallel()
	repo := treeAppliedRepo(t)
	good := treePatchOf(t, repo, func() { sbxWrite(t, repo, "other.txt", "alpha\nbeta\ngamma\n") })
	stale := treePatchOf(t, repo, func() { sbxWrite(t, repo, "app.txt", "one\ntwo\nTHREE\nfour\nfive\n") })
	exists := treePatchOf(t, repo, func() { sbxWrite(t, repo, "fresh.txt", "x\n") })
	deletion := treePatchOf(t, repo, func() { treeRemove(t, repo, "gone.txt") })

	// The repo moves on: app.txt changes where the stale patch edits, fresh.txt appears, gone.txt is edited.
	sbxWrite(t, repo, "app.txt", "one\ntwo\nthree-changed\nfour\nfive\n")
	sbxWrite(t, repo, "fresh.txt", "already here\n")
	sbxWrite(t, repo, "gone.txt", "edited\n")
	before := treeRaw(t, repo, "status", "--porcelain", "--untracked-files=all")

	for name, patch := range map[string]string{
		"context mismatch":               stale,
		"creates a file that exists":     exists,
		"deletes a file that was edited": deletion,
		"not a patch":                    "this is not a patch\n",
		"first file fine, second not":    good + stale,
		"truncated":                      stale[:len(stale)/2],
	} {
		err := treeAt(repo).ApplyPatch(patch)
		if err == nil || !strings.HasPrefix(err.Error(), treeNoApply) {
			t.Errorf("%s: err = %v, want %q", name, err, treeNoApply)
		}
		if got := treeRaw(t, repo, "status", "--porcelain", "--untracked-files=all"); got != before {
			t.Errorf("%s: status changed:\n%s", name, got)
		}
		if got := treeRead(t, repo, "other.txt"); got != "alpha\nbeta\n" {
			t.Errorf("%s: other.txt = %q: part of a patch that failed was applied", name, got)
		}
	}
}

func TestTreeApplyPatchRefusesPathsThatEscapeTheWorktree(t *testing.T) {
	t.Parallel()
	repo := treeAppliedRepo(t)
	outside := t.TempDir()
	newFile := func(path, body string) string {
		return "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\n--- /dev/null\n+++ b/" + path +
			"\n@@ -0,0 +1 @@\n+" + body + "\n"
	}
	link := "diff --git a/link b/link\nnew file mode 120000\n--- /dev/null\n+++ b/link\n@@ -0,0 +1 @@\n+" +
		outside + "\n\\ No newline at end of file\n"
	for name, patch := range map[string]string{
		"parent folder":              newFile("../escape.txt", "x"),
		"git hooks":                  newFile(".git/hooks/post-commit", "touch /tmp/pwned"),
		"git config":                 newFile(".git/config", "[core]"),
		"through a symlink it makes": link + newFile("link/pwned.txt", "x"),
	} {
		err := treeAt(repo).ApplyPatch(patch)
		if err == nil || !strings.HasPrefix(err.Error(), treeNoApply) {
			t.Errorf("%s: err = %v, want %q", name, err, treeNoApply)
		}
	}
	for _, path := range []string{filepath.Join(filepath.Dir(repo), "escape.txt"), filepath.Join(repo, ".git", "hooks", "post-commit"),
		filepath.Join(outside, "pwned.txt"), filepath.Join(repo, "link")} {
		if _, err := os.Lstat(path); err == nil {
			t.Errorf("%s exists: a refused patch wrote it", path)
		}
	}
	if clean, _ := treeAt(repo).IsClean(); !clean {
		t.Errorf("the worktree changed:\n%s", treeRaw(t, repo, "status", "--porcelain"))
	}
}
