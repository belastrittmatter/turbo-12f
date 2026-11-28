package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

// sbxGit runs real git in dir and returns its trimmed output.
func sbxGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// sbxRepo is a repo on main with one commit holding README.md ("one\n").
func sbxRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if out, err := exec.Command("git", "init", "-q", "-b", "main", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	sbxWrite(t, repo, "README.md", "one\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "one")
	return repo
}

func sbxWrite(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sbxExists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestSbxGitIsRepo(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	plain := t.TempDir()
	file := filepath.Join(plain, "f")
	sbxWrite(t, plain, "f", "x")
	for name, c := range map[string]struct {
		dir  string
		want bool
	}{
		"repo":         {repo, true},
		"plain folder": {plain, false}, "missing": {filepath.Join(plain, "gone"), false}, "a file": {file, false},
	} {
		if got := gitio.Exec.IsRepo(c.dir); got != c.want {
			t.Errorf("IsRepo(%s) = %t, want %t", name, got, c.want)
		}
	}
}

func TestSbxGitRevParse(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	want := sbxGit(t, repo, "rev-parse", "HEAD")
	for _, ref := range []string{"main", "refs/heads/main", "HEAD"} {
		if got, err := gitio.Exec.RevParse(repo, ref); err != nil || got != want {
			t.Errorf("RevParse(%q) = %q, %v, want %s", ref, got, err, want)
		}
	}
	if got, err := gitio.Exec.RevParse(repo, "refs/heads/develop"); err == nil {
		t.Errorf("RevParse found a branch that does not exist: %q", got)
	}
	// A ref that looks like a git option is not run as one.
	if got, err := gitio.Exec.RevParse(repo, "--git-dir"); err == nil {
		t.Errorf("RevParse accepted an option as a ref: %q", got)
	}
}

func TestSbxGitIsClean(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	if clean, err := gitio.Exec.IsClean(repo); err != nil || !clean {
		t.Fatalf("a fresh repo: clean=%t err=%v", clean, err)
	}
	sbxWrite(t, repo, "untracked.txt", "x")
	if clean, err := gitio.Exec.IsClean(repo); err != nil || clean {
		t.Errorf("an untracked file: clean=%t err=%v", clean, err)
	}
	os.Remove(filepath.Join(repo, "untracked.txt"))
	sbxWrite(t, repo, "README.md", "changed\n")
	if clean, err := gitio.Exec.IsClean(repo); err != nil || clean {
		t.Errorf("a modified file: clean=%t err=%v", clean, err)
	}
	if _, err := gitio.Exec.IsClean(t.TempDir()); err == nil {
		t.Error("IsClean of a plain folder did not fail")
	}
}

func TestSbxGitSharesHistory(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	sbxGit(t, repo, "checkout", "-q", "-b", "feature")
	sbxWrite(t, repo, "f.txt", "x")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "feature")
	sbxGit(t, repo, "checkout", "-q", "--orphan", "unrelated")
	sbxGit(t, repo, "rm", "-rfq", ".")
	sbxWrite(t, repo, "other.txt", "x")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "unrelated")
	if !gitio.Exec.SharesHistory(repo, "main", "feature") {
		t.Error("main and feature share history")
	}
	if gitio.Exec.SharesHistory(repo, "main", "unrelated") {
		t.Error("an orphan branch shares no history with main")
	}
	if gitio.Exec.SharesHistory(repo, "main", "no-such-ref") {
		t.Error("a missing ref shares no history")
	}
}

func TestSbxGitFileAt(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	first := sbxGit(t, repo, "rev-parse", "HEAD")
	sbxWrite(t, repo, "README.md", "two\n")
	sbxWrite(t, repo, "dir/inner.txt", "inner\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "two")
	if got, err := gitio.Exec.FileAt(repo, "main", "README.md"); err != nil || string(got) != "two\n" {
		t.Errorf("present at the tip: %q, %v", got, err)
	}
	if got, err := gitio.Exec.FileAt(repo, first, "README.md"); err != nil || string(got) != "one\n" {
		t.Errorf("present at the first commit: %q, %v", got, err)
	}
	if got, err := gitio.Exec.FileAt(repo, first, "dir/inner.txt"); err != nil || got != nil {
		t.Errorf("absent at the first commit: %q, %v; want nil, nil", got, err)
	}
	if got, err := gitio.Exec.FileAt(repo, "main", "nowhere.txt"); err != nil || got != nil {
		t.Errorf("absent: %q, %v; want nil, nil", got, err)
	}
	if got, err := gitio.Exec.FileAt(repo, "main", "dir"); err == nil || !strings.Contains(err.Error(), "not a file") || got != nil {
		t.Errorf("a folder at the path: %q, %v; want an error", got, err)
	}
	// A file that exists only in the working tree is not at the commit.
	sbxWrite(t, repo, "worktree-only.txt", "x")
	if got, err := gitio.Exec.FileAt(repo, "main", "worktree-only.txt"); err != nil || got != nil {
		t.Errorf("a worktree-only file: %q, %v", got, err)
	}
	// An empty file is present, not absent.
	sbxWrite(t, repo, "empty.txt", "")
	sbxGit(t, repo, "add", "empty.txt")
	sbxGit(t, repo, "commit", "-q", "-m", "empty")
	if got, err := gitio.Exec.FileAt(repo, "main", "empty.txt"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("an empty file: %#v, %v; want empty and non-nil", got, err)
	}
}

func TestSbxGitBranchExists(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	sbxGit(t, repo, "branch", "feature/x")
	for branch, want := range map[string]bool{"main": true, "feature/x": true, "feature": false, "develop": false} {
		if got := gitio.Exec.BranchExists(repo, branch); got != want {
			t.Errorf("BranchExists(%q) = %t, want %t", branch, got, want)
		}
	}
	sbxGit(t, repo, "tag", "v1")
	if gitio.Exec.BranchExists(repo, "v1") {
		t.Error("a tag is not a branch")
	}
}

func TestSbxGitWorktreeAddAndForceRemove(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	path := filepath.Join(t.TempDir(), "wt", "lane-1")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gitio.Exec.AddWorktree(repo, path, "t12/lane-1", "main"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(path, "README.md")); string(got) != "one\n" {
		t.Errorf("the worktree holds %q", got)
	}
	if !gitio.Exec.BranchExists(repo, "t12/lane-1") || sbxGit(t, path, "rev-parse", "--abbrev-ref", "HEAD") != "t12/lane-1" {
		t.Error("the worktree is not on its new branch")
	}
	if err := gitio.Exec.AddWorktree(repo, filepath.Join(t.TempDir(), "again"), "t12/lane-1", "main"); err == nil {
		t.Error("AddWorktree reused a branch checked out elsewhere")
	}
	sbxGit(t, repo, "branch", "old-work")
	if err := gitio.Exec.AddWorktree(repo, filepath.Join(t.TempDir(), "again"), "old-work", "main"); err == nil {
		t.Error("AddWorktree reset an existing branch instead of refusing it")
	}
	// Force removal takes a worktree with uncommitted work.
	sbxWrite(t, path, "dirty.txt", "x")
	sbxWrite(t, path, "README.md", "edited\n")
	if err := gitio.Exec.RemoveWorktreeForce(repo, path); err != nil {
		t.Fatal(err)
	}
	if sbxExists(path) || strings.Contains(sbxGit(t, repo, "worktree", "list"), "lane-1") {
		t.Error("the worktree is still there")
	}
	// Removing something already gone is fine.
	if err := gitio.Exec.RemoveWorktreeForce(repo, path); err != nil {
		t.Errorf("removing a missing worktree: %v", err)
	}
}

func TestSbxGitRemoveWorktreeForceHandlesStaleMetadata(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	path := filepath.Join(t.TempDir(), "lane-2")
	if err := gitio.Exec.AddWorktree(repo, path, "t12/lane-2", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(path); err != nil { // deleted by hand: git still lists it
		t.Fatal(err)
	}
	if !strings.Contains(sbxGit(t, repo, "worktree", "list"), "lane-2") {
		t.Fatal("test setup: git forgot the worktree already")
	}
	if err := gitio.Exec.RemoveWorktreeForce(repo, path); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sbxGit(t, repo, "worktree", "list"), "lane-2") {
		t.Error("the stale metadata is still listed")
	}
	// The branch is free to be used again once the metadata is gone.
	if err := gitio.Exec.DeleteBranch(repo, "t12/lane-2"); err != nil {
		t.Fatal(err)
	}
	if err := gitio.Exec.AddWorktree(repo, path, "t12/lane-2", "main"); err != nil {
		t.Errorf("re-adding at the same path: %v", err)
	}
}

func TestSbxGitRemoveWorktreeForcePrunesStaleMetadataBehindARecreatedFolder(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	path := filepath.Join(t.TempDir(), "lane-3")
	if err := gitio.Exec.AddWorktree(repo, path, "t12/lane-3", "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	sbxWrite(t, path, "junk.txt", "x") // a plain folder where git still lists a worktree
	if err := gitio.Exec.RemoveWorktreeForce(repo, path); err != nil {
		t.Fatal(err)
	}
	if sbxExists(path) || strings.Contains(sbxGit(t, repo, "worktree", "list"), "lane-3") {
		t.Errorf("folder exists=%t, worktrees:\n%s", sbxExists(path), sbxGit(t, repo, "worktree", "list"))
	}
}

func TestSbxGitRemoveWorktreeForceClearsAFolderThatIsNotAWorktree(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	path := filepath.Join(t.TempDir(), "leftover")
	sbxWrite(t, path, "junk.txt", "x")
	if err := gitio.Exec.RemoveWorktreeForce(repo, path); err != nil || sbxExists(path) {
		t.Errorf("err=%v, still exists=%t", err, sbxExists(path))
	}
}

func TestSbxGitDeleteBranch(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	sbxGit(t, repo, "branch", "feature")
	// An unmerged branch goes too (force).
	sbxGit(t, repo, "checkout", "-q", "feature")
	sbxWrite(t, repo, "f.txt", "x")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "unmerged work")
	sbxGit(t, repo, "checkout", "-q", "main")
	if err := gitio.Exec.DeleteBranch(repo, "feature"); err != nil || gitio.Exec.BranchExists(repo, "feature") {
		t.Errorf("DeleteBranch: err=%v, exists=%t", err, gitio.Exec.BranchExists(repo, "feature"))
	}
	if err := gitio.Exec.DeleteBranch(repo, "feature"); err == nil || !strings.Contains(err.Error(), "branch -D feature") {
		t.Errorf("deleting a missing branch: %v", err)
	}
}

func TestSbxGitDetachedCheckoutIsExactlyTheCommit(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	first := sbxGit(t, repo, "rev-parse", "HEAD")
	sbxWrite(t, repo, ".gitignore", "ignored.txt\n")
	sbxWrite(t, repo, "README.md", "two\n")
	sbxWrite(t, repo, "later.txt", "later\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "two")
	// Junk in the main checkout that a checkout of `first` must never show.
	sbxWrite(t, repo, "untracked.txt", "u")
	sbxWrite(t, repo, "ignored.txt", "i")
	path := filepath.Join(t.TempDir(), "deep", "check")
	remove, err := gitio.Exec.DetachedCheckout(repo, path, first)
	if err != nil {
		t.Fatal(err)
	}
	if got := sbxGit(t, path, "rev-parse", "HEAD"); got != first {
		t.Errorf("HEAD = %s, want %s", got, first)
	}
	if sbxGit(t, path, "rev-parse", "--abbrev-ref", "HEAD") != "HEAD" {
		t.Error("the checkout is on a branch, not detached")
	}
	if got, _ := os.ReadFile(filepath.Join(path, "README.md")); string(got) != "one\n" {
		t.Errorf("README.md = %q, want the first commit's", got)
	}
	entries, _ := os.ReadDir(path)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != ".git,README.md" {
		t.Errorf("checkout holds %v; nothing from later commits, untracked or ignored files may show", names)
	}
	if out := sbxGit(t, path, "status", "--porcelain"); out != "" {
		t.Errorf("the checkout is not clean: %q", out)
	}
	// Asked by branch name, it is still detached and does not hold the branch.
	sbxGit(t, repo, "branch", "side", first)
	byNamePath := filepath.Join(t.TempDir(), "by-name")
	byName, err := gitio.Exec.DetachedCheckout(repo, byNamePath, "side")
	if err != nil {
		t.Fatal(err)
	}
	defer byName()
	if sbxGit(t, byNamePath, "rev-parse", "--abbrev-ref", "HEAD") != "HEAD" {
		t.Error("a checkout asked for by branch name is on the branch, not detached")
	}
	remove()
	if sbxExists(path) || strings.Contains(sbxGit(t, repo, "worktree", "list"), "check") {
		t.Error("the returned function did not remove the checkout and its metadata")
	}
}

func TestSbxGitDetachedCheckoutReplacesALeftoverAtTheSamePath(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	head := sbxGit(t, repo, "rev-parse", "HEAD")
	path := filepath.Join(t.TempDir(), "check")
	remove, err := gitio.Exec.DetachedCheckout(repo, path, head)
	if err != nil {
		t.Fatal(err)
	}
	sbxWrite(t, path, "leftover.txt", "from the last run")
	remove2, err := gitio.Exec.DetachedCheckout(repo, path, head)
	if err != nil {
		t.Fatalf("a second checkout at the same path: %v", err)
	}
	if sbxExists(filepath.Join(path, "leftover.txt")) {
		t.Error("the old checkout's files survived into the new one")
	}
	remove2()
	remove() // removing twice is harmless
	if sbxExists(path) {
		t.Error("the checkout is still there")
	}
	if _, err := gitio.Exec.DetachedCheckout(repo, filepath.Join(t.TempDir(), "x"), "no-such-commit"); err == nil {
		t.Error("a checkout of a missing commit did not fail")
	}
}

func TestSbxGitWorkDiff(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	sbxWrite(t, repo, "keep.txt", "kept\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "keep")
	base := sbxGit(t, repo, "rev-parse", "HEAD")
	skip := func(p string) bool { return strings.HasPrefix(p, ".t12/") || p == "skipme.txt" }

	if diff, err := gitio.Exec.WorkDiff(repo, base, skip); err != nil || diff != "" {
		t.Errorf("nothing changed: %q, %v", diff, err)
	}

	sbxWrite(t, repo, "README.md", "changed\n")
	sbxWrite(t, repo, "brand-new.txt", "new file\n")
	sbxWrite(t, repo, "sub/nested.txt", "nested\n")
	sbxWrite(t, repo, "skipme.txt", "skipped\n")
	sbxWrite(t, repo, ".t12/state.json", "{}")
	if err := os.Remove(filepath.Join(repo, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	diff, err := gitio.Exec.WorkDiff(repo, base, skip)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"+changed", "-one", "/brand-new.txt", "+new file", "/sub/nested.txt", "/keep.txt", "deleted file mode"} {
		if !strings.Contains(diff, want) {
			t.Errorf("diff lacks %q:\n%s", want, diff)
		}
	}
	for _, left := range []string{"skipme.txt", ".t12/state.json", "skipped"} {
		if strings.Contains(diff, left) {
			t.Errorf("diff holds the skipped path %q:\n%s", left, diff)
		}
	}

	// Only skipped paths changed: empty.
	only := sbxRepo(t)
	onlyBase := sbxGit(t, only, "rev-parse", "HEAD")
	sbxWrite(t, only, "skipme.txt", "x")
	sbxWrite(t, only, ".t12/state.json", "{}")
	if diff, err := gitio.Exec.WorkDiff(only, onlyBase, skip); err != nil || diff != "" {
		t.Errorf("only skipped paths changed: %q, %v", diff, err)
	}

	// A path that looks like a pathspec pattern is taken literally.
	odd := sbxRepo(t)
	oddBase := sbxGit(t, odd, "rev-parse", "HEAD")
	sbxWrite(t, odd, "a*.txt", "star\n")
	sbxWrite(t, odd, "abc.txt", "abc\n")
	if diff, err := gitio.Exec.WorkDiff(odd, oddBase, func(p string) bool { return p == "abc.txt" }); err != nil ||
		!strings.Contains(diff, "+star") || strings.Contains(diff, "abc.txt") || strings.Contains(diff, "+abc") {
		t.Errorf("literal pathspec: %q, %v", diff, err)
	}
}

func TestSbxGitFilesListsTheFilesUnderAFolderAtACommit(t *testing.T) {
	t.Parallel()
	repo := sbxRepo(t)
	sbxWrite(t, repo, "factory/.claude/skills/verify/SKILL.md", "v\n")
	sbxWrite(t, repo, "factory/.claude/skills/model/SKILL.md", "m\n")
	sbxWrite(t, repo, "factory/.claude/skills/model/model/Chain.tla", "t\n")
	sbxWrite(t, repo, "factory/other.txt", "o\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "skills")
	head := sbxGit(t, repo, "rev-parse", "HEAD")
	files, err := gitio.Exec.Files(repo, head, "factory/.claude/skills")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"factory/.claude/skills/verify/SKILL.md": true, "factory/.claude/skills/model/SKILL.md": true,
		"factory/.claude/skills/model/model/Chain.tla": true}
	if len(files) != len(want) {
		t.Fatalf("files %v, want %v", files, want)
	}
	for _, f := range files {
		if !want[f] {
			t.Errorf("unexpected %s", f)
		}
	}
	if none, err := gitio.Exec.Files(repo, head, "no/such/folder"); err != nil || len(none) != 0 {
		t.Errorf("an absent folder lists %v, %v", none, err)
	}
	if all, _ := gitio.Exec.Files(repo, head, "."); len(all) != 5 {
		t.Errorf("the whole tree lists %v", all)
	}
}
