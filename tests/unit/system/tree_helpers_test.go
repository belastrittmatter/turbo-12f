package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

// treeRepo is sbxRepo (main, one commit holding README.md) with an identity of its own, because
// Tree.CommitAll runs plain git and git will not make a commit without one.
func treeRepo(t *testing.T) (string, gitio.Tree) {
	t.Helper()
	repo := sbxRepo(t)
	sbxGit(t, repo, "config", "user.name", "t")
	sbxGit(t, repo, "config", "user.email", "t@t")
	sbxGit(t, repo, "config", "commit.gpgsign", "false")
	return repo, gitio.Tree{Dir: repo}
}

// treeRaw is git's stdout untouched (sbxGit trims it, which would eat the first column of status).
func treeRaw(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// treeCommit commits everything and returns the new HEAD.
func treeCommit(t *testing.T, dir, message string) string {
	t.Helper()
	sbxGit(t, dir, "add", "-A")
	sbxGit(t, dir, "commit", "-q", "-m", message)
	return sbxGit(t, dir, "rev-parse", "HEAD")
}

// treeLinked adds a linked worktree on a new branch and returns its folder.
func treeLinked(t *testing.T, repo, branch string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "linked")
	sbxGit(t, repo, "worktree", "add", "-q", "-b", branch, path)
	sbxGit(t, path, "config", "user.name", "t")
	sbxGit(t, path, "config", "user.email", "t@t")
	return path
}

func treeRead(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func treeRemove(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// treeSameSet compares two path lists as sorted sets, duplicates included.
func treeSameSet(t *testing.T, what string, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

// treeLines is the names git lists, one per line.
func treeLines(out string) []string {
	var names []string
	for line := range strings.SplitSeq(out, "\n") {
		if line != "" {
			names = append(names, line)
		}
	}
	return names
}

func treeNoPrivateIndex(t *testing.T, repo string) {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(repo, ".git", "t12-index"))
	linked, _ := filepath.Glob(filepath.Join(repo, ".git", "worktrees", "*", "t12-index"))
	if all := append(found, linked...); len(all) > 0 {
		t.Errorf("a private index was left behind: %v", all)
	}
}

// treePatchOf records what change does to the repo as a real `git diff` against HEAD (new files, deletions,
// renames and symlinks included), then puts the repo back the way it was.
func treePatchOf(t *testing.T, repo string, change func(), diffArgs ...string) string {
	t.Helper()
	change()
	sbxGit(t, repo, "add", "-A")
	patch := treeRaw(t, repo, append([]string{"diff", "--cached", "HEAD"}, diffArgs...)...)
	sbxGit(t, repo, "reset", "-q", "--hard")
	sbxGit(t, repo, "clean", "-fdq")
	if patch == "" {
		t.Fatal("the change made no diff")
	}
	return patch
}

func treeAt(dir string) gitio.Tree { return gitio.Tree{Dir: dir} }

// treeNotARepo is a Tree over a plain folder.
func treeNotARepo(t *testing.T) gitio.Tree { return treeAt(t.TempDir()) }
