package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type pushFixture struct {
	t      *testing.T
	origin string
	prod   string
	person string
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, name, content, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", name)
	gitIn(t, dir, "commit", "-q", "-m", msg)
}

// newPushFixture is a GitHub stand-in (bare origin with main and staging holding shared.txt), the worker's checkout of
// it (prod) and a person's checkout (person).
func newPushFixture(t *testing.T) *pushFixture {
	t.Helper()
	tmp := t.TempDir()
	f := &pushFixture{t: t, origin: filepath.Join(tmp, "origin.git"), prod: filepath.Join(tmp, "prod"), person: filepath.Join(tmp, "person")}
	seed := filepath.Join(tmp, "seed")
	if out, err := exec.Command("git", "init", "--bare", "-q", "-b", "main", f.origin).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, out)
	}
	if out, err := exec.Command("git", "init", "-q", "-b", "main", seed).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	gitIn(t, seed, "config", "user.name", "Seed")
	gitIn(t, seed, "config", "user.email", "seed@example.com")
	commitFile(t, seed, "shared.txt", "one\n", "init")
	gitIn(t, seed, "branch", "staging")
	gitIn(t, seed, "push", "-q", f.origin, "main", "staging")
	for _, dir := range []string{f.prod, f.person} {
		if out, err := exec.Command("git", "clone", "-q", f.origin, dir).CombinedOutput(); err != nil {
			t.Fatalf("git clone: %v\n%s", err, out)
		}
		gitIn(t, dir, "config", "user.name", "Someone")
		gitIn(t, dir, "config", "user.email", "someone@example.com")
		gitIn(t, dir, "branch", "staging", "origin/staging")
	}
	return f
}

// personPushes adds a commit to GitHub's staging from outside the worker.
func (f *pushFixture) personPushes(name, content string) {
	f.t.Helper()
	gitIn(f.t, f.person, "checkout", "-q", "staging")
	commitFile(f.t, f.person, name, content, "person edits "+name)
	gitIn(f.t, f.person, "push", "-q", "origin", "staging")
}

// factoryMerges merges a lane's commit into the worker's local staging the way a run does (a merge commit).
func (f *pushFixture) factoryMerges(lane, name, content string) {
	f.t.Helper()
	gitIn(f.t, f.prod, "checkout", "-q", "-b", lane, "staging")
	commitFile(f.t, f.prod, name, content, "lane "+name)
	gitIn(f.t, f.prod, "checkout", "-q", "staging")
	gitIn(f.t, f.prod, "merge", "-q", "--no-ff", "-m", "merge "+lane, lane)
}

func (f *pushFixture) originRev(ref string) string {
	return gitIn(f.t, f.origin, "rev-parse", ref)
}

func (f *pushFixture) originHas(ref, name string) bool {
	_, err := exec.Command("git", "-C", f.origin, "cat-file", "-e", ref+":"+name).CombinedOutput()
	return err == nil
}

func TestPushProjectRepoMergesStagingGitHubMoved(t *testing.T) {
	for _, checkedOut := range []string{"staging", "main"} {
		t.Run("on "+checkedOut, func(t *testing.T) {
			f := newPushFixture(t)
			cfg := workerConfig{Repository: "acme/app"}

			f.factoryMerges("t12/r-1/t1", "lane.txt", "lane\n")
			gitIn(t, f.prod, "checkout", "-q", checkedOut)
			f.personPushes("person.txt", "person\n")

			if err := cfg.pushProjectRepo(f.prod); err != nil {
				t.Fatalf("pushProjectRepo: %v", err)
			}
			for _, name := range []string{"shared.txt", "lane.txt", "person.txt"} {
				if !f.originHas("staging", name) {
					t.Errorf("origin staging lacks %s", name)
				}
			}
			if got, want := f.originRev("staging"), gitIn(t, f.prod, "rev-parse", "staging"); got != want {
				t.Errorf("origin staging = %s, local staging = %s", got, want)
			}
			if f.originRev("t12/r-1/t1") != gitIn(t, f.prod, "rev-parse", "t12/r-1/t1") {
				t.Error("the lane branch did not reach origin")
			}
			if author := gitIn(t, f.origin, "log", "-1", "--format=%an", "staging"); author != "t12-cloud-worker" {
				t.Errorf("merge author = %q", author)
			}
			if wts := gitIn(t, f.prod, "worktree", "list", "--porcelain"); strings.Count(wts, "worktree ") != 1 {
				t.Errorf("a temporary worktree was left behind:\n%s", wts)
			}
		})
	}
}

func TestPushProjectRepoConflictLeavesOriginUntouched(t *testing.T) {
	for _, checkedOut := range []string{"staging", "main"} {
		t.Run("on "+checkedOut, func(t *testing.T) {
			f := newPushFixture(t)
			cfg := workerConfig{Repository: "acme/app"}

			f.factoryMerges("t12/r-1/t1", "shared.txt", "factory\n")
			gitIn(t, f.prod, "checkout", "-q", checkedOut)
			f.personPushes("shared.txt", "person\n")
			before := f.originRev("staging")
			localBefore := gitIn(t, f.prod, "rev-parse", "staging")

			err := cfg.pushProjectRepo(f.prod)
			if err == nil || !strings.Contains(err.Error(), "staging on GitHub moved and conflicts with the factory's merges: shared.txt") {
				t.Fatalf("pushProjectRepo error = %v", err)
			}
			if got := f.originRev("staging"); got != before {
				t.Errorf("origin staging moved: %s -> %s", before, got)
			}
			if got := gitIn(t, f.prod, "rev-parse", "staging"); got != localBefore {
				t.Errorf("local staging moved: %s -> %s", localBefore, got)
			}
			if status := gitIn(t, f.prod, "status", "--porcelain"); status != "" {
				t.Errorf("an aborted merge left the work tree dirty:\n%s", status)
			}
		})
	}
}

func TestPushProjectRepoFastForwardsBehindBranch(t *testing.T) {
	f := newPushFixture(t)
	cfg := workerConfig{Repository: "acme/app"}
	f.personPushes("person.txt", "person\n")
	gitIn(t, f.prod, "checkout", "-q", "-b", "t12/r-1/t1")
	commitFile(t, f.prod, "lane.txt", "lane\n", "lane")

	if err := cfg.pushProjectRepo(f.prod); err != nil {
		t.Fatalf("pushProjectRepo: %v", err)
	}
	if got, want := gitIn(t, f.prod, "rev-parse", "staging"), f.originRev("staging"); got != want {
		t.Errorf("local staging = %s, origin staging = %s", got, want)
	}
	if !f.originHas("t12/r-1/t1", "lane.txt") {
		t.Error("the lane branch did not reach origin")
	}
}

func TestPushProjectRepoForcePushesLanesOnly(t *testing.T) {
	f := newPushFixture(t)
	cfg := workerConfig{Repository: "acme/app"}
	lane := "t12/r-1/t1"
	gitIn(t, f.prod, "checkout", "-q", "-b", lane)
	commitFile(t, f.prod, "lane.txt", "v1\n", "lane v1")
	if err := cfg.pushProjectRepo(f.prod); err != nil {
		t.Fatalf("first push: %v", err)
	}

	gitIn(t, f.prod, "reset", "-q", "--hard", "staging")
	commitFile(t, f.prod, "lane.txt", "v2\n", "lane v2")
	f.personPushes("person.txt", "person\n")
	if err := cfg.pushProjectRepo(f.prod); err != nil {
		t.Fatalf("second push: %v", err)
	}
	if got, want := f.originRev(lane), gitIn(t, f.prod, "rev-parse", lane); got != want {
		t.Errorf("origin lane = %s, want the rewritten %s", got, want)
	}
	if !f.originHas("staging", "person.txt") {
		t.Error("the person's commit on staging was lost")
	}
}
