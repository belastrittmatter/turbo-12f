package unit

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cage"
)

// register links the world's worktree from the shared git dir the way
// `git worktree add` does, and returns the per-worktree git dir.
func (w *cageWorld) register() string {
	w.t.Helper()
	admin := filepath.Join(w.gitDir, "worktrees", "demo-1")
	if err := os.MkdirAll(admin, 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(admin, "gitdir"), []byte(filepath.Join(w.worktree, ".git")+"\n"), 0o644); err != nil {
		w.t.Fatal(err)
	}
	w.point(admin)
	return admin
}

func (w *cageWorld) point(gitDir string) {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.worktree, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *cageWorld) commit(message string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := cage.Main([]string{"commit", "--home", w.home, "--task-id", "demo-1", "--message", message}, &stdout, &stderr, w.deps())
	return code, stdout.String(), stderr.String()
}

func (w *cageWorld) onBranch() {
	w.git.answers["symbolic-ref"] = "refs/heads/t12/demo-1"
	w.git.answers["rev-parse"] = "0123456789abcdef0123456789abcdef01234567"
}

func TestCageCommitStagesEverythingAndCommitsWithHooksOffOnTheRunsBranch(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	admin := w.register()
	w.onBranch()
	code, stdout, stderr := w.commit("feat: builder edit")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if want := "committed: task=demo-1 branch=t12/demo-1 commit=0123456789abcdef0123456789abcdef01234567\n"; stdout != want {
		t.Errorf("stdout %q, want %q", stdout, want)
	}
	if want := []string{"symbolic-ref HEAD", "add -A", "commit -q -m feat: builder edit", "rev-parse HEAD"}; !slices.Equal(w.git.asked(), want) {
		t.Errorf("git was asked %v, want %v", w.git.asked(), want)
	}
	for _, call := range w.git.calls {
		if call[0] != admin {
			t.Errorf("git ran against %s, not the prepared git dir %s", call[0], admin)
		}
	}
}

func TestCageCommitRefusesAChangedGitPointerBeforeRunningGit(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	w.register()
	w.onBranch()
	w.point(filepath.Join(w.root, "decoy", ".git"))
	code, stdout, stderr := w.commit("m")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "the worktree's .git pointer changed since prepare") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if len(w.git.calls) != 0 {
		t.Errorf("git ran after the pointer changed: %v", w.git.asked())
	}
}

func TestCageCheckPointerRefusesEveryWayThePointerCanDiffer(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gitDir := filepath.Join(dir, "admin")
	pointer := filepath.Join(dir, "wt", ".git")
	if err := os.Mkdir(filepath.Dir(pointer), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		_ = os.Remove(pointer)
		if err := os.WriteFile(pointer, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("gitdir: " + gitDir + "\n")
	if err := cage.CheckPointer(filepath.Dir(pointer), gitDir); err != nil {
		t.Errorf("the pointer prepare wrote: %v", err)
	}
	for name, text := range map[string]string{
		"another git dir":  "gitdir: " + dir + "/other\n",
		"extra bytes":      "gitdir: " + gitDir + "\nmore\n",
		"no newline":       "gitdir: " + gitDir,
		"an empty file":    "",
		"a prefix of it":   "gitdir: " + gitDir[:len(gitDir)-2] + "\n",
		"trailing garbage": "gitdir: " + gitDir + "\n\x00",
	} {
		write(text)
		if err := cage.CheckPointer(filepath.Dir(pointer), gitDir); err == nil || !strings.Contains(err.Error(), "pointer changed since prepare") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A symlink in place of the file is never followed.
	_ = os.Remove(pointer)
	real := filepath.Join(dir, "real")
	if err := os.WriteFile(real, []byte("gitdir: "+gitDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, pointer); err != nil {
		t.Fatal(err)
	}
	if err := cage.CheckPointer(filepath.Dir(pointer), gitDir); err == nil || !strings.Contains(err.Error(), "cannot read the worktree's .git pointer") {
		t.Errorf("a symlinked pointer: %v", err)
	}
	// A folder, or no .git at all.
	_ = os.Remove(pointer)
	if err := cage.CheckPointer(filepath.Dir(pointer), gitDir); err == nil {
		t.Error("a missing pointer was accepted")
	}
	if err := os.Mkdir(pointer, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cage.CheckPointer(filepath.Dir(pointer), gitDir); err == nil {
		t.Error("a .git folder was accepted as the pointer file")
	}
}

func TestCageCommitRefusesAWorktreeNotOnTheRunsBranch(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	w.register()
	w.onBranch()
	w.git.answers["symbolic-ref"] = "refs/heads/main"
	code, _, stderr := w.commit("m")
	if code != 1 || !strings.Contains(stderr, "refusing: the worktree is not on 't12/demo-1'") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if slices.Contains(w.git.asked(), "add -A") {
		t.Error("staged on the wrong branch")
	}
}

func TestCageCommitRefusesANestedRepoBeforeStaging(t *testing.T) {
	t.Parallel()
	for name, mark := range map[string]func(string){
		"a .git folder": func(dir string) { _ = os.Mkdir(filepath.Join(dir, ".git"), 0o755) },
		"a .git file":   func(dir string) { _ = os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: x\n"), 0o644) },
	} {
		w := newCageWorld(t)
		w.register()
		w.onBranch()
		nested := filepath.Join(w.worktree, "vendor", "lib")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		mark(nested)
		code, _, stderr := w.commit("m")
		if code != 1 || !strings.Contains(stderr, "nested git repository in the worktree: "+nested) {
			t.Errorf("%s: exit %d, stderr %q", name, code, stderr)
		}
		if slices.Contains(w.git.asked(), "add -A") {
			t.Errorf("%s: staged a nested repo", name)
		}
	}
}

func TestCageNestedRepoFindsOnlyReposBelowTheRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := cage.NestedRepo(root); got != "" {
		t.Errorf("the worktree's own .git pointer counted as nested: %q", got)
	}
	if err := os.Mkdir(filepath.Join(root, "src", "deep", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := cage.NestedRepo(root); got != filepath.Join(root, "src", "deep") {
		t.Errorf("nested repo %q", got)
	}
	// A .git folder at the root is never descended into: what is inside it is git's own.
	if err := os.Remove(filepath.Join(root, "src", "deep", ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git", "modules", "m", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := cage.NestedRepo(root); got != "" {
		t.Errorf("a repo inside the root .git folder counted as nested: %q", got)
	}
}

func TestCageCommitRefusesAWorktreeTheRepoDoesNotKnow(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	w.onBranch()
	w.point(w.gitDir)
	code, _, stderr := w.commit("m")
	if code != 1 || !strings.Contains(stderr, "the product repo has no worktree registered at "+w.worktree) {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestCagePreparedGitDirIsFoundFromTheSharedSideOnly(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	admin := filepath.Join(w.gitDir, "worktrees")
	add := func(name, gitdir string) {
		if err := os.MkdirAll(filepath.Join(admin, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if gitdir != "" {
			if err := os.WriteFile(filepath.Join(admin, name, "gitdir"), []byte(gitdir+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("a-unreadable", "")
	add("b-elsewhere", filepath.Join(w.root, "elsewhere", ".git"))
	add("c-not-a-dot-git", filepath.Join(w.worktree, "config"))
	add("d-ours", filepath.Join(w.worktree, ".git"))
	if got, err := cage.PreparedGitDir(w.gitDir, w.worktree); err != nil || got != filepath.Join(admin, "d-ours") {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := cage.PreparedGitDir(filepath.Join(w.root, "no-such-git-dir"), w.worktree); err == nil {
		t.Error("a repo with no worktrees found one")
	}
}

func TestCageCommitReportsAFailedGitCommand(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	w.register()
	w.onBranch()
	w.git.failures["commit"] = errors.New("git commit failed (exit=1): nothing to commit")
	code, stdout, stderr := w.commit("m")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "nothing to commit") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestCageCommandLineParsing(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	run := func(args ...string) (int, string) {
		var stderr bytes.Buffer
		code := cage.Main(args, &bytes.Buffer{}, &stderr, w.deps())
		return code, stderr.String()
	}
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no home":               {[]string{"--task-id", "demo-1", "--", "true"}, "the following arguments are required: --home"},
		"no task id":            {[]string{"--home", w.home, "--", "true"}, "the following arguments are required: --task-id"},
		"no command":            {[]string{"--home", w.home, "--task-id", "demo-1", "--"}, "no command given after --"},
		"no separator":          {[]string{"--home", w.home, "--task-id", "demo-1"}, "no command given after --"},
		"a stray argument":      {[]string{"--home", w.home, "--task-id", "demo-1", "true", "--", "true"}, "unrecognized arguments: true"},
		"an unknown flag":       {[]string{"--home", w.home, "--task-id", "demo-1", "--bogus", "--", "true"}, "flag provided but not defined: -bogus"},
		"commit without text":   {[]string{"commit", "--home", w.home, "--task-id", "demo-1"}, "the following arguments are required: --message"},
		"commit with a command": {[]string{"commit", "--home", w.home, "--task-id", "demo-1", "--message", "m", "--", "true"}, "unrecognized arguments"},
	} {
		if code, stderr := run(c.args...); code != 2 || !strings.Contains(stderr, c.want) {
			t.Errorf("%s: exit %d, stderr %q, want it to contain %q", name, code, stderr, c.want)
		}
	}
	if len(w.launcher.plans) != 0 || len(w.git.calls) != 0 {
		t.Error("a malformed command line ran something")
	}
}

func TestCageCommandLinePassesFlagsAndKeepsEverythingAfterTheSeparatorForTheCommand(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	w.launcher.code = 7
	r1, r2, w1 := w.mkdir("r1"), w.mkdir("r2"), w.mkdir("w1")
	var stderr bytes.Buffer
	code := cage.Main([]string{"--home", w.home, "--task-id", "demo-1", "--read", r1, "--write=" + w1, "--network", "--read", r2,
		"--", "tool", "--write", "x", "--home", "y"}, &bytes.Buffer{}, &stderr, w.deps())
	if code != 7 || stderr.String() != "" {
		t.Fatalf("exit %d (the command's code is 7): %s", code, stderr.String())
	}
	p := w.launcher.plans[0]
	if !slices.Equal(p.Argv, []string{"tool", "--write", "x", "--home", "y"}) {
		t.Errorf("argv %v", p.Argv)
	}
	if !slices.Equal(p.Policy.ReadOnly, []string{w.gitDir, r1, r2}) || !slices.Contains(p.Policy.Writable, w1) || !p.Policy.Network {
		t.Errorf("policy %+v", p.Policy)
	}
}
