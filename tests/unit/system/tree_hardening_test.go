package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/workspace"
)

// isolatedGit keeps the host's own git config (hooks, identity, fsmonitor) out of a test that proves
// what a worker-written worktree can and cannot make git run.
func isolatedGit(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// markerScript is a shell command line that creates name inside marks.
func markerScript(marks, name string) string {
	return "touch '" + filepath.Join(marks, name) + "'"
}

func requireNoMarker(t *testing.T, marks, step string) {
	t.Helper()
	entries, err := os.ReadDir(marks)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("%s ran worker-written code on the host: %s", step, e.Name())
	}
}

// hookRepo is a repo whose shared config sends hooks to .husky/_ (as Husky does) and whose side
// branch holds worker-written hooks there. main has moved on, so merging side is a real merge.
// It returns the repo, the side commit, and the folder the hooks write their markers to.
func hookRepo(t *testing.T) (repo, side, marks string) {
	t.Helper()
	isolatedGit(t)
	repo = sbxRepo(t)
	marks = t.TempDir()
	sbxGit(t, repo, "checkout", "-q", "-b", "side")
	for _, hook := range []string{"post-merge", "post-checkout", "pre-merge-commit", "reference-transaction"} {
		path := filepath.Join(repo, ".husky", "_", hook)
		sbxWrite(t, repo, filepath.Join(".husky", "_", hook), "#!/bin/sh\n"+markerScript(marks, hook)+"\n")
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sbxWrite(t, repo, "side.txt", "s\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "side")
	side = sbxGit(t, repo, "rev-parse", "HEAD")
	sbxGit(t, repo, "checkout", "-q", "main")
	sbxWrite(t, repo, "main.txt", "m\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "main")
	sbxGit(t, repo, "config", "core.hooksPath", ".husky/_")
	return repo, side, marks
}

func TestMergeRunsNoWorkerHookOnTheHost(t *testing.T) {
	repo, _, marks := hookRepo(t)
	merged, conflicts, err := gitio.Tree{Dir: repo}.Merge("side", "merge side")
	if err != nil || len(conflicts) != 0 || merged == "" {
		t.Fatalf("Merge: %q, conflicts %v, %v", merged, conflicts, err)
	}
	if !sbxExists(filepath.Join(repo, ".husky", "_", "post-merge")) {
		t.Fatal("the merge did not bring the worker's hook into the worktree")
	}
	requireNoMarker(t, marks, "Tree.Merge")
}

func TestCheckoutsRunNoWorkerHookOnTheHost(t *testing.T) {
	repo, side, marks := hookRepo(t)

	linked := filepath.Join(t.TempDir(), "linked")
	if err := gitio.Exec.AddWorktree(repo, linked, "task/x", side); err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}
	requireNoMarker(t, marks, "AddWorktree of a commit holding the hook")

	detached := filepath.Join(t.TempDir(), "detached")
	remove, err := gitio.Exec.DetachedCheckout(repo, detached, side)
	if err != nil {
		t.Fatalf("DetachedCheckout: %v", err)
	}
	defer remove()
	if !sbxExists(filepath.Join(detached, ".husky", "_", "post-checkout")) {
		t.Fatal("the checkout does not hold the worker's hook")
	}
	requireNoMarker(t, marks, "DetachedCheckout of a commit holding the hook")
}

func TestNestedRepoFsmonitorNeverRunsOnTheHost(t *testing.T) {
	isolatedGit(t)
	repo := sbxRepo(t)
	marks := t.TempDir()
	tree := gitio.Tree{Dir: repo}

	// The worker's nested repo: committed on its own, then told to run a command on every status.
	nested := filepath.Join(repo, "nested")
	sbxWrite(t, nested, "g.txt", "g\n")
	sbxGit(t, nested, "init", "-q", "-b", "main")
	sbxGit(t, nested, "add", "-A")
	sbxGit(t, nested, "commit", "-q", "-m", "n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "worker adds a nested repo")
	if mode := sbxGit(t, repo, "ls-tree", "HEAD", "nested"); !strings.HasPrefix(mode, "160000") {
		t.Fatalf("the nested repo was not recorded as a gitlink: %q", mode)
	}

	sbxWrite(t, nested, "g.txt", "changed\n")
	sbxGit(t, nested, "config", "core.fsmonitor", markerScript(marks, "fsmonitor")+" #")
	if _, err := tree.CommitAll("snapshot"); err != nil {
		t.Fatalf("CommitAll: %v", err)
	}
	requireNoMarker(t, marks, "Tree.CommitAll")

	if _, err := tree.DirtyPaths(); err != nil {
		t.Fatalf("DirtyPaths: %v", err)
	}
	requireNoMarker(t, marks, "Tree.DirtyPaths")
	if _, err := tree.IsClean(); err != nil {
		t.Fatalf("IsClean: %v", err)
	}
	requireNoMarker(t, marks, "Tree.IsClean")
	if _, err := gitio.Exec.WorkDiff(repo, "HEAD", func(string) bool { return false }); err != nil {
		t.Fatalf("WorkDiff: %v", err)
	}
	requireNoMarker(t, marks, "WorkDiff")
}

func TestBlindWorktreeRunsNoWorkerHookOnTheHost(t *testing.T) {
	repo, side, marks := hookRepo(t)
	work := filepath.Join(t.TempDir(), "work")
	remove, err := gitio.Exec.DetachedCheckout(repo, work, side)
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	dest := filepath.Join(t.TempDir(), "blind")
	if _, err := workspace.BlindWorktree(work, dest, nil); err != nil {
		t.Fatalf("BlindWorktree: %v", err)
	}
	if err := workspace.Remove(dest); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	requireNoMarker(t, marks, "workspace git in the worker's worktree")
}

func TestDeliveryPushRunsNoWorkerHookOnTheHost(t *testing.T) {
	repo, side, marks := hookRepo(t)
	hook := filepath.Join(repo, ".husky", "_", "pre-push")
	sbxWrite(t, repo, filepath.Join(".husky", "_", "pre-push"), "#!/bin/sh\n"+markerScript(marks, "pre-push")+"\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v %s", err, out)
	}
	sbxGit(t, repo, "remote", "add", "origin", remote)
	sbxGit(t, repo, "branch", "task/x", side)

	res, err := drive.OSCommander{}.Run([]string{"git", "push", "origin", "task/x"}, repo, 0)
	if err != nil || res.Code != 0 {
		t.Fatalf("push: %v %+v", err, res)
	}
	requireNoMarker(t, marks, "the delivery push")
}
