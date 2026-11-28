package system

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTreeDirtyPathsNamesEveryKindOfChange(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, ".gitignore", "*.log\n")
	for _, name := range []string{"modified.txt", "staged.txt", "deleted.txt", "staged-deleted.txt", "mixed.txt",
		"with space.txt", "ünï.txt", "dir/inner.txt"} {
		sbxWrite(t, repo, name, "line one\nline two\nline three\n"+name+"\n")
	}
	sbxWrite(t, repo, "renamed-old.txt", "a\nb\nc\nd\ne\nf\n")
	treeCommit(t, repo, "base")

	if dirty, err := tree.DirtyPaths(); err != nil || len(dirty) != 0 {
		t.Fatalf("a clean tree: %q, %v", dirty, err)
	}

	sbxWrite(t, repo, "modified.txt", "changed\n")
	sbxWrite(t, repo, "staged.txt", "changed\n")
	sbxGit(t, repo, "add", "staged.txt")
	treeRemove(t, repo, "deleted.txt")
	sbxGit(t, repo, "rm", "-q", "staged-deleted.txt")
	sbxWrite(t, repo, "mixed.txt", "staged edit\n")
	sbxGit(t, repo, "add", "mixed.txt")
	sbxWrite(t, repo, "mixed.txt", "unstaged edit on top\n")
	sbxGit(t, repo, "mv", "renamed-old.txt", "renamed-new.txt")
	sbxWrite(t, repo, "with space.txt", "changed\n")
	sbxWrite(t, repo, "ünï.txt", "changed\n")
	sbxWrite(t, repo, "added.txt", "staged new\n")
	sbxGit(t, repo, "add", "added.txt")
	sbxWrite(t, repo, "fresh/deep/one.txt", "x\n")
	sbxWrite(t, repo, "fresh/deep/two.txt", "x\n")
	sbxWrite(t, repo, "fresh/three.txt", "x\n")
	sbxWrite(t, repo, "new space.txt", "x\n")
	sbxWrite(t, repo, "odd \"quote\"\tand tab.txt", "x\n")
	sbxWrite(t, repo, "ignored.log", "never listed\n")

	dirty, err := tree.DirtyPaths()
	if err != nil {
		t.Fatal(err)
	}
	treeSameSet(t, "dirty paths", dirty, []string{
		"modified.txt", "staged.txt", "deleted.txt", "staged-deleted.txt", "mixed.txt",
		"renamed-new.txt", "renamed-old.txt", // a rename names both its paths
		"with space.txt", "ünï.txt", "added.txt",
		"fresh/deep/one.txt", "fresh/deep/two.txt", "fresh/three.txt", // one by one, not as `fresh/`
		"new space.txt", "odd \"quote\"\tand tab.txt",
	})
}

func TestTreeDirtyPathsIsEmptyOnceEverythingIsCommitted(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "new/folder/f.txt", "x\n")
	if dirty, _ := tree.DirtyPaths(); len(dirty) != 1 || dirty[0] != "new/folder/f.txt" {
		t.Fatalf("an untracked file in a new folder: %q", dirty)
	}
	treeCommit(t, repo, "add it")
	if dirty, err := tree.DirtyPaths(); err != nil || len(dirty) != 0 {
		t.Errorf("after the commit: %q, %v", dirty, err)
	}
}

func TestTreeDirtyPathsFailsOutsideARepo(t *testing.T) {
	t.Parallel()
	if dirty, err := (treeNotARepo(t)).DirtyPaths(); err == nil {
		t.Errorf("a plain folder gave %q", dirty)
	}
}

func TestTreeDirtyPathsOfALinkedWorktreeAreItsOwn(t *testing.T) {
	t.Parallel()
	repo, _ := treeRepo(t)
	linked := treeLinked(t, repo, "feature")
	sbxWrite(t, repo, "main-only.txt", "x\n")
	sbxWrite(t, linked, "linked-only/f.txt", "x\n")
	dirty, err := treeAt(linked).DirtyPaths()
	if err != nil {
		t.Fatal(err)
	}
	treeSameSet(t, "linked worktree", dirty, []string{"linked-only/f.txt"})
}

func TestTreeIsRepo(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	linked := treeLinked(t, repo, "feature")
	if !tree.IsRepo() || !treeAt(linked).IsRepo() {
		t.Error("a repo and a linked worktree are repos")
	}
	if treeNotARepo(t).IsRepo() || treeAt(filepath.Join(repo, "missing")).IsRepo() {
		t.Error("a plain folder and a missing folder are not repos")
	}
}

func TestTreeHeadBranchAndCleanliness(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	first := sbxGit(t, repo, "rev-parse", "HEAD")
	if head, err := tree.Head(); err != nil || head != first {
		t.Errorf("Head = %q, %v, want %s", head, err, first)
	}
	if branch, err := tree.CurrentBranch(); err != nil || branch != "main" {
		t.Errorf("CurrentBranch = %q, %v", branch, err)
	}
	if clean, err := tree.IsClean(); err != nil || !clean {
		t.Errorf("clean tree: %t, %v", clean, err)
	}
	for name, change := range map[string]func(){
		"untracked file": func() { sbxWrite(t, repo, "u.txt", "x") },
		"modified file":  func() { sbxWrite(t, repo, "README.md", "changed\n") },
		"staged file":    func() { sbxWrite(t, repo, "s.txt", "x"); sbxGit(t, repo, "add", "s.txt") },
	} {
		sbxGit(t, repo, "reset", "-q", "--hard")
		sbxGit(t, repo, "clean", "-fdq")
		change()
		if clean, err := tree.IsClean(); err != nil || clean {
			t.Errorf("%s: clean=%t, %v", name, clean, err)
		}
	}
	sbxGit(t, repo, "reset", "-q", "--hard")
	sbxGit(t, repo, "clean", "-fdq")
	sbxGit(t, repo, "checkout", "-q", "--detach")
	if branch, err := tree.CurrentBranch(); err != nil || branch != "" {
		t.Errorf("a detached HEAD has no branch: %q, %v", branch, err)
	}
	linked := treeLinked(t, repo, "feature")
	if branch, _ := treeAt(linked).CurrentBranch(); branch != "feature" {
		t.Errorf("linked worktree branch = %q", branch)
	}
	if _, err := treeNotARepo(t).Head(); err == nil {
		t.Error("Head of a plain folder did not fail")
	}
}

func TestTreeFileExistsAnswersForTheDiskNotForGit(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "untracked/new.txt", "x")
	if err := os.Symlink("nowhere", filepath.Join(repo, "dangling")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"README.md": true, "untracked/new.txt": true, "untracked": true,
		"dangling":    true, // a symlink is a file even when its target is gone
		"missing.txt": false, "untracked/missing.txt": false,
	} {
		if got := tree.FileExists(path); got != want {
			t.Errorf("FileExists(%q) = %t, want %t", path, got, want)
		}
	}
	treeRemove(t, repo, "README.md")
	if tree.FileExists("README.md") {
		t.Error("a deleted tracked file still exists")
	}
}

func TestTreeExistsAtAnswersForTheCommitNotTheDisk(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	first := sbxGit(t, repo, "rev-parse", "HEAD")
	sbxWrite(t, repo, "later/file.txt", "x")
	second := treeCommit(t, repo, "later")
	treeRemove(t, repo, "README.md")
	sbxWrite(t, repo, "untracked.txt", "x")
	for _, c := range []struct {
		commit, path string
		want         bool
	}{
		{first, "README.md", true}, {first, "later/file.txt", false},
		{second, "later/file.txt", true}, {second, "README.md", true}, // gone from disk, still in the commit
		{second, "untracked.txt", false}, {second, "missing.txt", false},
		{"0000000000000000000000000000000000000000", "README.md", false},
	} {
		if got := tree.ExistsAt(c.commit, c.path); got != c.want {
			t.Errorf("ExistsAt(%.7s, %q) = %t, want %t", c.commit, c.path, got, c.want)
		}
	}
}

func TestTreeTrackedFilesAreTheIndexNotTheDisk(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, ".gitignore", "*.log\n")
	sbxWrite(t, repo, "dir/with space.txt", "x")
	sbxWrite(t, repo, "ünï.txt", "x")
	treeCommit(t, repo, "files")
	sbxWrite(t, repo, "untracked.txt", "x")
	sbxWrite(t, repo, "ignored.log", "x")
	sbxWrite(t, repo, "staged.txt", "x")
	sbxGit(t, repo, "add", "staged.txt")
	treeRemove(t, repo, "README.md") // deleted on disk, still tracked
	got, err := tree.TrackedFiles()
	if err != nil {
		t.Fatal(err)
	}
	treeSameSet(t, "tracked files", got, []string{".gitignore", "README.md", "dir/with space.txt", "ünï.txt", "staged.txt"})
	if _, err := treeNotARepo(t).TrackedFiles(); err == nil {
		t.Error("TrackedFiles of a plain folder did not fail")
	}
}
