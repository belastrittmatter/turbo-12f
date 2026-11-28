package gitio_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

func TestSyncOntoStagingRebasesCleanAndConflictedWorktrees(t *testing.T) {
	t.Parallel()

	l := laneOffStaging(t)
	newBase, synced, err := gitio.SyncOntoStaging(l.dir, "staging")
	if err != nil {
		t.Fatalf("clean non-conflicting sync failed: %v", err)
	}
	if !synced || newBase != l.stagingTip {
		t.Fatalf("synced=%v newBase=%s, want true and %s", synced, newBase, l.stagingTip)
	}
	if head := git(t, l.dir, "rev-parse", "HEAD"); head != l.stagingTip {
		t.Fatalf("HEAD=%s after sync, want %s", head, l.stagingTip)
	}
	if _, err := os.Stat(filepath.Join(l.dir, "other.txt")); err != nil {
		t.Fatalf("expected staging file other.txt in worktree: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(l.dir, "lane.txt")); err != nil || string(data) != "lane work" {
		t.Fatalf("lane.txt=%q err=%v, want lane work", string(data), err)
	}

	_, syncedAgain, err := gitio.SyncOntoStaging(l.dir, "staging")
	if err != nil {
		t.Fatalf("repeat sync on staging failed: %v", err)
	}
	if syncedAgain {
		t.Fatalf("expected synced=false when worktree is already on staging")
	}

	cDir := t.TempDir()
	git(t, cDir, "init", "-q", "-b", "staging")
	commit(t, cDir, "shared.txt", "line1\noriginal\nline3\n")
	git(t, cDir, "checkout", "-q", "-b", "lane")
	commit(t, cDir, "shared.txt", "line1\nlane change\nline3\n")
	git(t, cDir, "checkout", "-q", "staging")
	stagingHead := commit(t, cDir, "shared.txt", "line1\nstaging change\nline3\n")
	git(t, cDir, "checkout", "-q", "lane")

	base, wasSynced, err := gitio.SyncOntoStaging(cDir, "staging")
	if err != nil {
		t.Fatalf("conflicted sync failed: %v", err)
	}
	if !wasSynced || base != stagingHead {
		t.Fatalf("wasSynced=%v base=%s, want true and %s", wasSynced, base, stagingHead)
	}
	if head := git(t, cDir, "rev-parse", "HEAD"); head != stagingHead {
		t.Fatalf("HEAD=%s after conflicted sync, want %s", head, stagingHead)
	}
	content, err := os.ReadFile(filepath.Join(cDir, "shared.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "<<<<<<<") || !strings.Contains(string(content), ">>>>>>>") {
		t.Fatalf("expected conflict markers in shared.txt, got:\n%s", string(content))
	}
	if unmerged := git(t, cDir, "diff", "--name-only", "--diff-filter=U"); unmerged != "" {
		t.Fatalf("expected cleared unmerged index entries, got %q", unmerged)
	}
	if err := os.WriteFile(filepath.Join(cDir, "shared.txt"), []byte("line1\nstaging change\nlane change\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tree := gitio.Tree{Dir: cDir}
	cCommit, err := tree.CommitAll("resolved")
	if err != nil {
		t.Fatalf("CommitAll after resolving conflict: %v", err)
	}
	if err := tree.MoveBranchTo(cCommit); err != nil {
		t.Fatalf("MoveBranchTo: %v", err)
	}
	changedPaths, err := tree.ChangedPaths(base, cCommit)
	if err != nil || len(changedPaths) != 1 || changedPaths[0] != "shared.txt" {
		t.Fatalf("changedPaths=%v err=%v", changedPaths, err)
	}
	if _, err := os.Stat(filepath.Join(cDir, ".git", "SQUASH_MSG")); !os.IsNotExist(err) {
		t.Fatalf("expected SQUASH_MSG to be removed, stat err=%v", err)
	}
}

func TestSyncOntoStagingHandlesFFConfigAndRejectsBinaryOrDeleteConflicts(t *testing.T) {
	t.Parallel()

	for _, ffMode := range []string{"only", "false"} {
		l := laneOffStaging(t)
		git(t, l.dir, "config", "merge.ff", ffMode)
		newBase, synced, err := gitio.SyncOntoStaging(l.dir, "staging")
		if err != nil {
			t.Fatalf("merge.ff=%s sync failed: %v", ffMode, err)
		}
		if !synced || newBase != l.stagingTip {
			t.Fatalf("merge.ff=%s: synced=%v newBase=%s, want true and %s", ffMode, synced, newBase, l.stagingTip)
		}
		if _, err := os.Stat(filepath.Join(l.dir, ".git", "SQUASH_MSG")); !os.IsNotExist(err) {
			t.Fatalf("merge.ff=%s: expected SQUASH_MSG removed, stat err=%v", ffMode, err)
		}
	}

	bDir := t.TempDir()
	git(t, bDir, "init", "-q", "-b", "staging")
	writeBytes := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bDir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, bDir, "add", name)
		git(t, bDir, "commit", "-q", "-m", "write "+name)
	}
	writeBytes("blob.bin", []byte{0x00, 0x01, 0x02, 0xff})
	git(t, bDir, "checkout", "-q", "-b", "lane")
	writeBytes("blob.bin", []byte{0x00, 0x01, 0x03, 0xff})
	laneBinHead := git(t, bDir, "rev-parse", "HEAD")
	git(t, bDir, "checkout", "-q", "staging")
	writeBytes("blob.bin", []byte{0x00, 0x01, 0x04, 0xff})
	git(t, bDir, "checkout", "-q", "lane")

	if _, _, err := gitio.SyncOntoStaging(bDir, "staging"); err == nil || !strings.Contains(err.Error(), "binary conflict") {
		t.Fatalf("expected binary conflict error, got %v", err)
	}
	if head := git(t, bDir, "rev-parse", "HEAD"); head != laneBinHead {
		t.Fatalf("binary conflict rollback failed: HEAD=%s want %s", head, laneBinHead)
	}
	if got, err := os.ReadFile(filepath.Join(bDir, "blob.bin")); err != nil || len(got) != 4 || got[2] != 0x03 {
		t.Fatalf("binary rollback lost lane bytes: got=%x err=%v", got, err)
	}

	dDir := t.TempDir()
	git(t, dDir, "init", "-q", "-b", "staging")
	commit(t, dDir, "drop.txt", "base line\n")
	git(t, dDir, "checkout", "-q", "-b", "lane")
	git(t, dDir, "rm", "-q", "drop.txt")
	git(t, dDir, "commit", "-q", "-m", "delete drop.txt")
	laneDelHead := git(t, dDir, "rev-parse", "HEAD")
	git(t, dDir, "checkout", "-q", "staging")
	commit(t, dDir, "drop.txt", "staging modified\n")
	git(t, dDir, "checkout", "-q", "lane")

	if _, _, err := gitio.SyncOntoStaging(dDir, "staging"); err == nil || !strings.Contains(err.Error(), "lane deleted drop.txt") {
		t.Fatalf("expected UD conflict error, got %v", err)
	}
	if head := git(t, dDir, "rev-parse", "HEAD"); head != laneDelHead {
		t.Fatalf("delete conflict rollback failed: HEAD=%s want %s", head, laneDelHead)
	}
	if _, err := os.Stat(filepath.Join(dDir, "drop.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected drop.txt to stay deleted after rollback, err=%v", err)
	}
}
