package system

import (
	"reflect"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

func TestTreeAddedLinesNamesTheLinesAChangeAddedOrRewrote(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "a.go", "one\ntwo\nthree\nfour\nfive\nsix\n")
	sbxWrite(t, repo, "keep.go", "same\n")
	sbxWrite(t, repo, "gone.go", "bye\n")
	sbxWrite(t, repo, "notes.md", "x\n")
	a := treeCommit(t, repo, "a")

	// line 2 rewritten, line 4 deleted, two lines added after the last one
	sbxWrite(t, repo, "a.go", "one\nTWO\nthree\nfive\nsix\nseven\neight\n")
	sbxWrite(t, repo, "new/dir/b.go", "x\ny\nz\n")
	sbxWrite(t, repo, "notes.md", "y\n")
	treeRemove(t, repo, "gone.go")
	b := treeCommit(t, repo, "b")

	got, err := tree.AddedLines(a, b, "*.go")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]gitio.LineRange{
		"a.go":         {{From: 2, To: 2}, {From: 6, To: 7}},
		"new/dir/b.go": {{From: 1, To: 3}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("added lines %v, want %v (a deleted file, an unchanged one and a non-go one have none)", got, want)
	}
	all, err := tree.AddedLines(a, b)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := all["notes.md"]; !ok || len(all) != 3 {
		t.Errorf("without a pathspec every changed path is named: %v", all)
	}
	if same, err := tree.AddedLines(a, a, "*.go"); err != nil || len(same) != 0 {
		t.Errorf("a commit against itself: %v, %v", same, err)
	}
	if _, err := tree.AddedLines(a, "no-such-commit"); err == nil {
		t.Error("an unknown commit did not fail")
	}
}

func TestTreeAddedLinesReadsPathsWithSpacesAndNonAscii(t *testing.T) {
	t.Parallel()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "base.go", "x\n")
	a := treeCommit(t, repo, "a")
	sbxWrite(t, repo, "with space.go", "1\n")
	sbxWrite(t, repo, "héllo.go", "1\n2\n")
	b := treeCommit(t, repo, "b")
	got, err := tree.AddedLines(a, b, "*.go")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]gitio.LineRange{"with space.go": {{From: 1, To: 1}}, "héllo.go": {{From: 1, To: 2}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("added lines %v, want %v", got, want)
	}
}
