package system

import (
	"strings"
	"testing"
)

func TestTreeChangedPathsListsEveryPathThatDiffersAndARenameAsBoth(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "edit.txt", "a\n")
	sbxWrite(t, repo, "gone.txt", "g\n")
	sbxWrite(t, repo, "same.txt", "s\n")
	sbxWrite(t, repo, "with space.txt", "a\n")
	sbxWrite(t, repo, "old-name.txt", "1\n2\n3\n4\n5\n6\n")
	a := treeCommit(t, repo, "a")

	sbxWrite(t, repo, "edit.txt", "b\n")
	treeRemove(t, repo, "gone.txt")
	sbxWrite(t, repo, "with space.txt", "b\n")
	sbxWrite(t, repo, "new/deep/file.txt", "n\n")
	sbxGit(t, repo, "mv", "old-name.txt", "new-name.txt")
	b := treeCommit(t, repo, "b")

	got, err := tree.ChangedPaths(a, b)
	if err != nil {
		t.Fatal(err)
	}
	treeSameSet(t, "changed paths", got, []string{
		"edit.txt", "gone.txt", "with space.txt", "new/deep/file.txt", "old-name.txt", "new-name.txt",
	})
	if back, _ := tree.ChangedPaths(b, a); len(back) != len(got) {
		t.Errorf("the reverse diff names %q", back)
	}
	if same, err := tree.ChangedPaths(a, a); err != nil || len(same) != 0 {
		t.Errorf("a commit against itself: %q, %v", same, err)
	}
	if _, err := tree.ChangedPaths(a, "no-such-commit"); err == nil {
		t.Error("an unknown commit did not fail")
	}
}

func TestTreeChangedPathsSkipsWhatDidNotChangeBetweenNonAdjacentCommits(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "kept.txt", "1\n")
	sbxWrite(t, repo, "flipped.txt", "1\n")
	a := treeCommit(t, repo, "a")
	sbxWrite(t, repo, "flipped.txt", "2\n")
	sbxWrite(t, repo, "kept.txt", "2\n")
	treeCommit(t, repo, "b")
	sbxWrite(t, repo, "kept.txt", "1\n")
	c := treeCommit(t, repo, "c: kept.txt is back as it was")
	got, _ := tree.ChangedPaths(a, c)
	treeSameSet(t, "changed paths", got, []string{"flipped.txt"})
}

func TestTreeMergeBaseIsWhereTheBranchLeftTrunk(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	fork := sbxGit(t, repo, "rev-parse", "HEAD")
	sbxGit(t, repo, "checkout", "-q", "-b", "work")
	sbxWrite(t, repo, "work.txt", "w\n")
	tip := treeCommit(t, repo, "work")
	sbxGit(t, repo, "checkout", "-q", "main")
	sbxWrite(t, repo, "trunk.txt", "t\n")
	trunk := treeCommit(t, repo, "trunk moves on")
	sbxGit(t, repo, "checkout", "-q", "work")

	for _, c := range []struct{ a, b string }{{trunk, tip}, {tip, trunk}, {"main", "work"}} {
		if got, err := tree.MergeBase(c.a, c.b); err != nil || got != fork {
			t.Errorf("MergeBase(%.7s, %.7s) = %q, %v, want %s", c.a, c.b, got, err, fork)
		}
	}
	if got, err := tree.MergeBase(tip, tip); err != nil || got != tip {
		t.Errorf("a commit's merge base with itself: %q, %v", got, err)
	}
	sbxGit(t, repo, "checkout", "-q", "--orphan", "unrelated")
	sbxGit(t, repo, "rm", "-rfq", ".")
	sbxWrite(t, repo, "other.txt", "x\n")
	other := treeCommit(t, repo, "unrelated")
	if got, err := tree.MergeBase(trunk, other); err == nil {
		t.Errorf("unrelated histories have a merge base: %q", got)
	}
}

func TestTreeDiffStatShowsTheChangesOfTheNamedPathsOnly(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "app.txt", "1\n2\n")
	sbxWrite(t, repo, "test.txt", "1\n")
	sbxWrite(t, repo, "with space.txt", "1\n")
	a := treeCommit(t, repo, "a")
	sbxWrite(t, repo, "app.txt", "1\n2\n3\n4\n")
	sbxWrite(t, repo, "test.txt", "1\n2\n")
	sbxWrite(t, repo, "with space.txt", "1\n2\n")
	b := treeCommit(t, repo, "b")

	all, err := tree.DiffStat(a, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.txt", "test.txt", "with space.txt", "3 files changed"} {
		if !strings.Contains(all, name) {
			t.Errorf("stat of everything lacks %q:\n%s", name, all)
		}
	}
	some, err := tree.DiffStat(a, b, []string{"app.txt", "with space.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(some, "app.txt") || !strings.Contains(some, "with space.txt") || strings.Contains(some, "test.txt") ||
		!strings.Contains(some, "2 files changed") {
		t.Errorf("stat of two paths:\n%s", some)
	}
	if none, err := tree.DiffStat(a, a, nil); err != nil || none != "" {
		t.Errorf("nothing changed: %q, %v", none, err)
	}
	if _, err := tree.DiffStat(a, "no-such-commit", nil); err == nil {
		t.Error("an unknown commit did not fail")
	}
}

func TestTreeDiffStatNamesPathsLiterally(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "a[1].txt", "1\n")
	sbxWrite(t, repo, "star*.txt", "1\n")
	sbxWrite(t, repo, "a1.txt", "1\n")
	sbxWrite(t, repo, "starX.txt", "1\n")
	a := treeCommit(t, repo, "a")
	for _, name := range []string{"a[1].txt", "star*.txt", "a1.txt", "starX.txt"} {
		sbxWrite(t, repo, name, "1\n2\n")
	}
	b := treeCommit(t, repo, "b")

	// The engine hands DiffStat the paths of the production files it found; a name with glob characters is a name.
	got, err := tree.DiffStat(a, b, []string{"a[1].txt", "star*.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "a[1].txt") || !strings.Contains(got, "star*.txt") {
		t.Errorf("a path with glob characters is missing:\n%s", got)
	}
	if strings.Contains(got, "a1.txt") || strings.Contains(got, "starX.txt") {
		t.Errorf("a glob pulled in other files:\n%s", got)
	}
}
