package system

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// treeDirty puts a worktree in a state with every kind of change: an edit, a deletion, a staged deletion, a
// staged new file, new files in new folders, a symlink, an executable and an ignored file.
func treeDirty(t *testing.T, repo string) {
	t.Helper()
	sbxWrite(t, repo, "edit.txt", "b\n")
	treeRemove(t, repo, "gone.txt")
	sbxGit(t, repo, "rm", "-q", "dir/old.txt")
	sbxWrite(t, repo, "staged-new.txt", "s\n")
	sbxGit(t, repo, "add", "staged-new.txt")
	sbxWrite(t, repo, "new/deep/file.txt", "n\n")
	sbxWrite(t, repo, "x.log", "ignored\n")
	if err := os.Symlink("keep.txt", filepath.Join(repo, "link")); err != nil {
		t.Fatal(err)
	}
	sbxWrite(t, repo, "run.sh", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(repo, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func treeBaseFiles(t *testing.T, repo string) string {
	t.Helper()
	sbxWrite(t, repo, ".gitignore", "*.log\n")
	sbxWrite(t, repo, "keep.txt", "keep\n")
	sbxWrite(t, repo, "edit.txt", "a\n")
	sbxWrite(t, repo, "gone.txt", "gone\n")
	sbxWrite(t, repo, "dir/old.txt", "old\n")
	return treeCommit(t, repo, "base files")
}

func TestTreeCommitAllIsHeadPlusEveryChangeAndMovesNothing(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	head := treeBaseFiles(t, repo)
	treeDirty(t, repo)
	status, index := treeRaw(t, repo, "status", "--porcelain", "--untracked-files=all"), treeRaw(t, repo, "ls-files", "-s")

	commit, err := tree.CommitAll("tdd(demo-1): snapshot")
	if err != nil {
		t.Fatal(err)
	}
	if got := sbxGit(t, repo, "rev-parse", commit+"^"); got != head {
		t.Errorf("parent = %s, want HEAD %s", got, head)
	}
	if got := sbxGit(t, repo, "log", "-1", "--format=%s", commit); got != "tdd(demo-1): snapshot" {
		t.Errorf("message = %q", got)
	}
	treeSameSet(t, "files in the commit", treeLines(sbxGit(t, repo, "ls-tree", "-r", "--name-only", commit)), []string{
		".gitignore", "README.md", "keep.txt", "edit.txt", "staged-new.txt", "new/deep/file.txt", "link", "run.sh",
		// gone.txt and dir/old.txt are deleted; x.log is ignored
	})
	if got := sbxGit(t, repo, "show", commit+":edit.txt"); got != "b" {
		t.Errorf("edit.txt in the commit = %q", got)
	}
	if got := sbxGit(t, repo, "ls-tree", commit, "run.sh"); !strings.HasPrefix(got, "100755 ") {
		t.Errorf("run.sh mode: %q", got)
	}
	if got := sbxGit(t, repo, "ls-tree", commit, "link"); !strings.HasPrefix(got, "120000 ") {
		t.Errorf("link mode: %q", got)
	}

	if got := sbxGit(t, repo, "rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD moved to %s", got)
	}
	if got := sbxGit(t, repo, "rev-parse", "main"); got != head {
		t.Errorf("main moved to %s", got)
	}
	if got := treeRaw(t, repo, "status", "--porcelain", "--untracked-files=all"); got != status {
		t.Errorf("status changed:\n%s\nwas:\n%s", got, status)
	}
	if got := treeRaw(t, repo, "ls-files", "-s"); got != index {
		t.Errorf("the real index changed:\n%s\nwas:\n%s", got, index)
	}
	treeNoPrivateIndex(t, repo)
}

func TestTreeCommitAllOfACleanTreeHoldsHeadsFiles(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	head := treeBaseFiles(t, repo)
	commit, err := tree.CommitAll("nothing changed")
	if err != nil {
		t.Fatal(err)
	}
	if commit == head {
		t.Error("a commit of an unchanged tree is still a new commit")
	}
	if a, b := sbxGit(t, repo, "rev-parse", commit+"^{tree}"), sbxGit(t, repo, "rev-parse", "HEAD^{tree}"); a != b {
		t.Errorf("tree %s differs from HEAD's %s", a, b)
	}
}

func TestTreeCommitAllWorksInALinkedWorktree(t *testing.T) {
	t.Parallel()
	repo, _ := treeRepo(t)
	treeBaseFiles(t, repo)
	linked := treeLinked(t, repo, "feature")
	linkedHead := sbxGit(t, linked, "rev-parse", "HEAD")
	sbxWrite(t, repo, "main-only.txt", "x\n")
	sbxWrite(t, linked, "new/linked.txt", "x\n")
	sbxWrite(t, linked, "edit.txt", "linked edit\n")
	mainStatus := treeRaw(t, repo, "status", "--porcelain")

	commit, err := treeAt(linked).CommitAll("linked snapshot")
	if err != nil {
		t.Fatal(err)
	}
	if got := sbxGit(t, linked, "rev-parse", commit+"^"); got != linkedHead {
		t.Errorf("parent = %s, want the linked worktree's HEAD %s", got, linkedHead)
	}
	files := treeLines(sbxGit(t, linked, "ls-tree", "-r", "--name-only", commit))
	if !slices.Contains(files, "new/linked.txt") || slices.Contains(files, "main-only.txt") {
		t.Errorf("files = %q: the linked worktree's changes, not the main one's", files)
	}
	if got := sbxGit(t, linked, "show", commit+":edit.txt"); got != "linked edit" {
		t.Errorf("edit.txt = %q", got)
	}
	if got := sbxGit(t, linked, "rev-parse", "feature"); got != linkedHead {
		t.Errorf("feature moved to %s", got)
	}
	if got := treeRaw(t, repo, "status", "--porcelain"); got != mainStatus {
		t.Errorf("the main worktree changed: %q", got)
	}
	treeNoPrivateIndex(t, repo)
}

func TestTreeCommitAllReplacesALeftoverPrivateIndex(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "new.txt", "x\n")
	if err := os.WriteFile(filepath.Join(repo, ".git", "t12-index"), []byte("a crashed step's garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	commit, err := tree.CommitAll("after a crash")
	if err != nil {
		t.Fatal(err)
	}
	if got := sbxGit(t, repo, "show", commit+":new.txt"); got != "x" {
		t.Errorf("new.txt = %q", got)
	}
	treeNoPrivateIndex(t, repo)
}

func TestTreeCommitAllFailsOutsideARepoAndLeavesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sbxWrite(t, dir, "f.txt", "x")
	if commit, err := treeAt(dir).CommitAll("nope"); err == nil {
		t.Errorf("a plain folder made commit %q", commit)
	}
}

func TestTreeDiffNumstatCountsAddedLinesAndABinaryFileAsUnbounded(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "text.txt", "a\nb\n")
	sbxWrite(t, repo, "gone.txt", "g1\ng2\ng3\n")
	sbxWrite(t, repo, "with space.txt", "one\n")
	sbxWrite(t, repo, "tab\tname.txt", "one\n")
	sbxWrite(t, repo, "old.txt", "1\n2\n3\n4\n5\n6\n")
	sbxWrite(t, repo, "bin.dat", "\x00\x01\x02")
	a := treeCommit(t, repo, "a")

	sbxWrite(t, repo, "text.txt", "a\nb\nc\nd\ne\n")
	treeRemove(t, repo, "gone.txt")
	sbxWrite(t, repo, "with space.txt", "one\ntwo\n")
	sbxWrite(t, repo, "tab\tname.txt", "one\ntwo\nthree\n")
	sbxWrite(t, repo, "d/n.txt", "1\n2\n3\n4\n")
	sbxGit(t, repo, "mv", "old.txt", "renamed.txt")
	sbxWrite(t, repo, "bin.dat", "\x00\x01\x02\x03changed")
	sbxWrite(t, repo, "new.bin", "\x00\xff")
	b := treeCommit(t, repo, "b")

	files, err := tree.DiffNumstat(a, b)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, f := range files {
		if _, dup := got[f.Path]; dup {
			t.Errorf("%q listed twice", f.Path)
		}
		got[f.Path] = f.Added
	}
	// A rename is its old path (nothing added) and its new path (all its lines added): no rename detection.
	want := map[string]int{
		"text.txt": 3, "gone.txt": 0, "with space.txt": 1, "tab\tname.txt": 2, "d/n.txt": 4,
		"old.txt": 0, "renamed.txt": 6,
	}
	for path, added := range want {
		if got[path] != added {
			t.Errorf("%q: %d lines added, want %d", path, got[path], added)
		}
	}
	for _, binary := range []string{"bin.dat", "new.bin"} {
		if got[binary] < 1_000_000_000 {
			t.Errorf("binary %s counted as %d lines; no size limit may wave it through", binary, got[binary])
		}
	}
	if len(got) != len(want)+2 {
		t.Errorf("files = %v", got)
	}
	if _, err := tree.DiffNumstat(a, "no-such-commit"); err == nil {
		t.Error("an unknown commit did not fail")
	}
}

func TestTreeChangedLinesCountsAddedAndDeletedInTheKeptFiles(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "text.txt", "a\nb\n")
	sbxWrite(t, repo, "edit.txt", "1\n2\n3\n")
	sbxWrite(t, repo, "gone.txt", "g1\ng2\ng3\n")
	sbxWrite(t, repo, "docs/skip.md", "x\n")
	sbxWrite(t, repo, "bin.dat", "\x00\x01\x02")
	a := treeCommit(t, repo, "a")

	sbxWrite(t, repo, "text.txt", "a\nb\nc\nd\ne\n")             // +3
	sbxWrite(t, repo, "edit.txt", "1\nX\n3\n")                   // +1 -1
	treeRemove(t, repo, "gone.txt")                              // -3
	sbxWrite(t, repo, "docs/skip.md", strings.Repeat("y\n", 11)) // +10 -0 (one line kept)
	sbxWrite(t, repo, "new.txt", "1\n2\n3\n4\n")                 // +4
	sbxWrite(t, repo, "bin.dat", "\x00\x01\x02\x03")
	b := treeCommit(t, repo, "b")

	var seen []string
	notBinary := func(path string) bool {
		seen = append(seen, path)
		return !strings.HasPrefix(path, "docs/") && path != "bin.dat"
	}
	total, err := tree.ChangedLines(a, b, notBinary)
	if err != nil {
		t.Fatal(err)
	}
	if want := 3 + 2 + 3 + 4; total != want {
		t.Errorf("ChangedLines = %d, want %d", total, want)
	}
	treeSameSet(t, "paths the filter was asked about", seen,
		[]string{"text.txt", "edit.txt", "gone.txt", "docs/skip.md", "new.txt", "bin.dat"})
	withBinary, err := tree.ChangedLines(a, b, func(path string) bool { return path == "bin.dat" })
	if err != nil {
		t.Fatal(err)
	}
	if withBinary < 1_000_000_000 {
		t.Errorf("a changed binary file counted as %d lines", withBinary)
	}
	if none, err := tree.ChangedLines(a, a, func(string) bool { return true }); err != nil || none != 0 {
		t.Errorf("no change: %d, %v", none, err)
	}
	if _, err := tree.ChangedLines(a, "no-such-commit", func(string) bool { return true }); err == nil {
		t.Error("an unknown commit did not fail")
	}
}

func TestTreeBlobMapIsPathToBlobOfTheKeptFiles(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "a.go", "package a\n")
	sbxWrite(t, repo, "dir/b.go", "package b\n")
	sbxWrite(t, repo, "sp ace/c.go", "package c\n")
	sbxWrite(t, repo, "tab\tname.go", "package d\n")
	sbxWrite(t, repo, "notes.txt", "notes\n")
	if err := os.Symlink("a.go", filepath.Join(repo, "link.go")); err != nil {
		t.Fatal(err)
	}
	first := treeCommit(t, repo, "first")
	sbxWrite(t, repo, "a.go", "package a // changed\n")
	treeRemove(t, repo, "dir/b.go")
	sbxWrite(t, repo, "later.go", "package later\n")
	second := treeCommit(t, repo, "second")

	isGo := func(path string) bool { return strings.HasSuffix(path, ".go") }
	blobs, err := tree.BlobMap(first, isGo)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"a.go", "dir/b.go", "sp ace/c.go", "tab\tname.go", "link.go"}
	for _, name := range wantNames {
		if want := sbxGit(t, repo, "rev-parse", first+":"+name); blobs[name] != want {
			t.Errorf("blob of %q = %q, want %q", name, blobs[name], want)
		}
	}
	keys := make([]string, 0, len(blobs))
	for k := range blobs {
		keys = append(keys, k)
	}
	treeSameSet(t, "kept paths", keys, wantNames)

	later, err := tree.BlobMap(second, isGo)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := later["dir/b.go"]; ok {
		t.Error("a deleted file is still in the map")
	}
	if later["later.go"] == "" || later["a.go"] == blobs["a.go"] {
		t.Errorf("the later commit's blobs: %v", later)
	}
	everything, _ := tree.BlobMap(second, func(string) bool { return true })
	if _, ok := everything["notes.txt"]; !ok || len(everything) != len(later)+2 { // + notes.txt and README.md
		t.Errorf("a keep that accepts all: %v", everything)
	}
	if _, err := tree.BlobMap("no-such-commit", isGo); err == nil {
		t.Error("an unknown commit did not fail")
	}
}

func TestTreeMoveBranchToMovesBranchAndIndexButNotFiles(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	treeBaseFiles(t, repo)
	treeDirty(t, repo)
	commit, err := tree.CommitAll("snapshot")
	if err != nil {
		t.Fatal(err)
	}
	if err := tree.MoveBranchTo(commit); err != nil {
		t.Fatal(err)
	}
	if got := sbxGit(t, repo, "rev-parse", "main"); got != commit {
		t.Errorf("main = %s, want %s", got, commit)
	}
	if got := sbxGit(t, repo, "rev-parse", "HEAD"); got != commit {
		t.Errorf("HEAD = %s, want %s", got, commit)
	}
	if got := sbxGit(t, repo, "branch", "--show-current"); got != "main" {
		t.Errorf("the checked-out branch is %q", got)
	}
	if clean, _ := tree.IsClean(); !clean {
		t.Errorf("the index should match the commit: %s", treeRaw(t, repo, "status", "--porcelain"))
	}
	if got := treeRead(t, repo, "edit.txt"); got != "b\n" {
		t.Errorf("edit.txt on disk = %q", got)
	}
	if got := treeRead(t, repo, "new/deep/file.txt"); got != "n\n" {
		t.Errorf("new file on disk = %q", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "gone.txt")); err == nil {
		t.Error("a deleted file came back")
	}
	if err := tree.MoveBranchTo("no-such-commit"); err == nil {
		t.Error("an unknown commit did not fail")
	}
}

func TestTreeMoveBranchToInALinkedWorktreeMovesOnlyItsBranch(t *testing.T) {
	t.Parallel()
	repo, _ := treeRepo(t)
	treeBaseFiles(t, repo)
	main := sbxGit(t, repo, "rev-parse", "main")
	linked := treeLinked(t, repo, "feature")
	sbxWrite(t, linked, "x.txt", "x\n")
	tree := treeAt(linked)
	commit, err := tree.CommitAll("snapshot")
	if err != nil {
		t.Fatal(err)
	}
	if err := tree.MoveBranchTo(commit); err != nil {
		t.Fatal(err)
	}
	if got := sbxGit(t, repo, "rev-parse", "feature"); got != commit {
		t.Errorf("feature = %s, want %s", got, commit)
	}
	if got := sbxGit(t, repo, "rev-parse", "main"); got != main {
		t.Errorf("main moved to %s", got)
	}
	if clean, _ := tree.IsClean(); !clean {
		t.Error("the linked worktree is not clean after the move")
	}
}

func TestTreeResetHardRestoresTrackedFilesAndRemovesUntrackedOnes(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	head := treeBaseFiles(t, repo)
	treeDirty(t, repo)
	sbxWrite(t, repo, "junk/deep/more/x.txt", "x\n")
	if err := tree.ResetHard(head); err != nil {
		t.Fatal(err)
	}
	if clean, _ := tree.IsClean(); !clean {
		t.Errorf("not clean:\n%s", treeRaw(t, repo, "status", "--porcelain", "--untracked-files=all"))
	}
	for name, want := range map[string]string{"edit.txt": "a\n", "gone.txt": "gone\n", "dir/old.txt": "old\n"} {
		if got := treeRead(t, repo, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"new", "junk", "staged-new.txt", "link", "run.sh"} {
		if _, err := os.Lstat(filepath.Join(repo, name)); err == nil {
			t.Errorf("untracked %s survived the reset", name)
		}
	}
}

func TestTreeResetHardMovesTheBranchToAnotherCommit(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	base := treeBaseFiles(t, repo)
	sbxWrite(t, repo, "edit.txt", "second\n")
	sbxWrite(t, repo, "added-later.txt", "x\n")
	second := treeCommit(t, repo, "second")
	if err := tree.ResetHard(base); err != nil {
		t.Fatal(err)
	}
	if got := sbxGit(t, repo, "rev-parse", "main"); got != base {
		t.Errorf("main = %s, want %s", got, base)
	}
	if _, err := os.Stat(filepath.Join(repo, "added-later.txt")); err == nil {
		t.Error("a file of the later commit is still on disk")
	}
	if err := tree.ResetHard(second); err != nil {
		t.Fatal(err)
	}
	if got := treeRead(t, repo, "edit.txt"); got != "second\n" {
		t.Errorf("edit.txt = %q after going forward", got)
	}
	if err := tree.ResetHard("no-such-commit"); err == nil {
		t.Error("an unknown commit did not fail")
	}
}
