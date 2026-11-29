package system

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cage"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagefix"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func cageCommit(f *cagefix.Fixture, message string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	deps := cage.Real()
	deps.DB = f.H.DB
	code = cage.Main([]string{"commit", "--home", f.Home, "--task-id", cagefix.TaskID, "--message", message}, &out, &errs, deps)
	return code, out.String(), errs.String()
}

func TestCageCommitLandsWorktreeChangesOnTheRunBranch(t *testing.T) {
	t.Parallel()
	f := cagefix.New(t)
	before := cagefix.Git(t, f.Repo, "rev-parse", cagefix.Branch)
	f.WriteWorktree("app.py", "BUILDER_EDIT = True\n")
	f.WriteWorktree("new.py", "NEW = 1\n")
	// A hook in the shared .git must not run: the cage committed with hooks off.
	hook := filepath.Join(f.GitDir(), "hooks", "pre-commit")
	if err := exefile.Write(hook, []byte("#!/bin/sh\ntouch "+filepath.Join(f.Root, "hook-ran")+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := cageCommit(f, "feat: builder edit")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	after := cagefix.Git(t, f.Repo, "rev-parse", cagefix.Branch)
	if after == before {
		t.Fatal("the branch did not move")
	}
	if want := "committed: task=demo-1 branch=" + cagefix.Branch + " commit=" + after + "\n"; stdout != want {
		t.Errorf("stdout %q, want %q", stdout, want)
	}
	if parent := cagefix.Git(t, f.Repo, "rev-parse", after+"^"); parent != before {
		t.Errorf("parent %s, want %s", parent, before)
	}
	if subject := cagefix.Git(t, f.Repo, "log", "-1", "--format=%s", after); subject != "feat: builder edit" {
		t.Errorf("subject %q", subject)
	}
	if got := cagefix.Git(t, f.Repo, "show", after+":app.py"); got != "BUILDER_EDIT = True" {
		t.Errorf("app.py at the commit: %q", got)
	}
	if got := cagefix.Git(t, f.Repo, "show", after+":new.py"); got != "NEW = 1" {
		t.Errorf("new.py at the commit: %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.Root, "hook-ran")); err == nil {
		t.Error("a hook from the shared .git ran during the commit")
	}
	if main := cagefix.Git(t, f.Repo, "rev-parse", "main"); main != before {
		t.Error("main moved")
	}
}

func TestCageCommitRefusesAChangedGitPointer(t *testing.T) {
	t.Parallel()
	f := cagefix.New(t)
	decoy := filepath.Join(f.Root, "decoy")
	cagefix.InitRepo(t, decoy)
	cagefix.Git(t, decoy, "commit", "-q", "--allow-empty", "-m", "decoy")
	decoyHead := cagefix.Git(t, decoy, "rev-parse", "HEAD")
	before := cagefix.Git(t, f.Repo, "rev-parse", cagefix.Branch)
	f.WriteWorktree("app.py", "BUILDER_EDIT = True\n")
	f.WriteWorktree(".git", "gitdir: "+filepath.Join(decoy, ".git")+"\n")

	code, stdout, stderr := cageCommit(f, "feat: builder edit")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "pointer changed since prepare") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := cagefix.Git(t, f.Repo, "rev-parse", cagefix.Branch); got != before {
		t.Error("the run's branch moved")
	}
	if got := cagefix.Git(t, decoy, "rev-parse", "HEAD"); got != decoyHead {
		t.Error("the decoy repo got a commit")
	}
}

func TestCageCommitRefusesANestedGitRepoAndAWorktreeOffTheRunBranch(t *testing.T) {
	t.Parallel()
	f := cagefix.New(t)
	before := cagefix.Git(t, f.Repo, "rev-parse", cagefix.Branch)
	nested := filepath.Join(f.Worktree, "vendor", "lib")
	cagefix.InitRepo(t, nested)
	code, _, stderr := cageCommit(f, "m")
	if code != 1 || !strings.Contains(stderr, "nested git repository in the worktree: "+nested) {
		t.Errorf("nested repo: exit %d, stderr %q", code, stderr)
	}
	if err := os.RemoveAll(nested); err != nil {
		t.Fatal(err)
	}

	cagefix.Git(t, f.Worktree, "switch", "-q", "-c", "other")
	code, _, stderr = cageCommit(f, "m")
	if code != 1 || !strings.Contains(stderr, "the worktree is not on '"+cagefix.Branch+"'") {
		t.Errorf("wrong branch: exit %d, stderr %q", code, stderr)
	}
	cagefix.Git(t, f.Worktree, "switch", "-q", cagefix.Branch)
	if got := cagefix.Git(t, f.Repo, "rev-parse", cagefix.Branch); got != before {
		t.Error("a refused commit moved the run's branch")
	}
}
