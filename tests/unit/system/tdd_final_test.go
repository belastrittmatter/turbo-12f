package system

import (
	"strings"
	"testing"
)

// tamper is a commit the engine did not make, as a role that reached git would: it commits on the branch and
// tells the record the new HEAD is the last good commit, so the "HEAD is where the engine left it" check passes.
func (c *engCase) tamper(change func()) string {
	c.t.Helper()
	change()
	head := treeCommit(c.t, c.repo, "tampered")
	c.rec()["last_good_commit"] = head
	return head
}

func TestEngineGitFinalRefusesTestsThatMovedSinceRed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(c *engCase)
		named  string
	}{
		"a locked test edited":   {named: engNewPath, change: func(c *engCase) { c.write(engNewPath, engNewTest+"# quietly weakened\n") }},
		"a locked test deleted":  {named: engNewPath, change: func(c *engCase) { treeRemove(c.t, c.repo, engNewPath) }},
		"an old test deleted":    {named: "tests/unit/old_test.txt", change: func(c *engCase) { treeRemove(c.t, c.repo, "tests/unit/old_test.txt") }},
		"a test added after red": {named: "tests/unit/sneaky_test.txt", change: func(c *engCase) { c.write("tests/unit/sneaky_test.txt", "keeps passing\n") }},
		"a locked test renamed":  {named: engNewPath, change: func(c *engCase) { sbxGit(c.t, c.repo, "mv", engNewPath, "tests/unit/other_test.txt") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEng(t)
			e.toFinal()
			tip := e.tamper(func() { c.change(e) })
			runsBefore := len(e.host.runs)
			_, err := e.eng.Final()
			e.refused("green", err, "tests-touched")
			if !strings.Contains(e.message(), c.named) {
				t.Errorf("message %q does not name %s", e.message(), c.named)
			}
			if e.step() != "green" || e.run["phase"] != "tdd" || e.run["candidate"] != nil {
				t.Errorf("step %s, phase %v, candidate %v", e.step(), e.run["phase"], e.run["candidate"])
			}
			if got := e.head(); got != tip {
				t.Errorf("HEAD = %.12s: Final must not touch git", got)
			}
			if ran := len(e.host.runs) - runsBefore; ran != 0 {
				t.Errorf("%d test runs: Final ran the tests of a tip whose tests were tampered with", ran)
			}
		})
	}
}

func TestEngineGitFinalRefusesChangesOutsideTouchesAndInProtectedPaths(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		over   map[string]any
		change func(c *engCase)
		check  string
		named  string
	}{
		"outside the touches": {over: map[string]any{"touches": []any{"app.txt", "tests"}}, check: "touches", named: "other/deep/new.txt",
			change: func(c *engCase) { c.write("other/deep/new.txt", "x\n") }},
		"a protected path": {over: map[string]any{"protected_paths": []any{"lib"}}, check: "protected", named: "lib/util.txt",
			change: func(c *engCase) { c.write("lib/util.txt", "changed\n") }},
		"a protected file made in a new folder": {over: map[string]any{"protected_paths": []any{"secret"}}, check: "protected", named: "secret/deep/key.txt",
			change: func(c *engCase) { c.write("secret/deep/key.txt", "x\n") }},
		"a protected file deleted": {over: map[string]any{"protected_paths": []any{"lib"}}, check: "protected", named: "lib/util.txt",
			change: func(c *engCase) { treeRemove(c.t, c.repo, "lib/util.txt") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, tree := newEngRepo(t)
			e := newEngCase(t, repo, tree, c.over, nil)
			e.toFinal()
			e.tamper(func() { c.change(e) })
			_, err := e.eng.Final()
			e.refused("green", err, c.check)
			if !strings.Contains(e.message(), c.named) {
				t.Errorf("message %q does not name %s", e.message(), c.named)
			}
			if e.step() != "green" || e.run["candidate"] != nil {
				t.Errorf("step %s, candidate %v", e.step(), e.run["candidate"])
			}
		})
	}
}

// A protected change made on the branch before the run's base commit is still the branch's change: only the
// merge base with trunk says so. A change trunk made after the fork is not the branch's.
func TestEngineGitFinalJudgesProtectedPathsFromTheMergeBaseWithTrunk(t *testing.T) {
	t.Parallel()
	over := func(trunk string) map[string]any {
		return map[string]any{"protected_paths": []any{"lib"}, "trunk_commit": trunk}
	}
	t.Run("a protected change before the base commit", func(t *testing.T) {
		t.Parallel()
		repo, tree := newEngRepo(t)
		fork := sbxGit(t, repo, "rev-parse", "HEAD")
		sbxGit(t, repo, "checkout", "-q", "-b", "work")
		sbxWrite(t, repo, "lib/secret.txt", "slipped in\n")
		treeCommit(t, repo, "before the run's base")
		c := newEngCase(t, repo, tree, over(fork), nil) // base_commit is the commit above; trunk is the fork
		c.toFinal()
		sbxGit(t, repo, "rev-parse", "HEAD")
		_, err := c.eng.Final()
		c.refused("green", err, "protected")
		if !strings.Contains(c.message(), "lib/secret.txt") {
			t.Errorf("message %q does not name lib/secret.txt", c.message())
		}
	})
	t.Run("a protected change trunk made after the fork", func(t *testing.T) {
		t.Parallel()
		repo, tree := newEngRepo(t)
		sbxGit(t, repo, "checkout", "-q", "-b", "work")
		sbxGit(t, repo, "checkout", "-q", "main")
		sbxWrite(t, repo, "lib/trunk-only.txt", "trunk moved on\n")
		trunk := treeCommit(t, repo, "trunk moves on")
		sbxGit(t, repo, "checkout", "-q", "work")
		c := newEngCase(t, repo, tree, over(trunk), nil)
		c.toFinal()
		if msg, err := c.eng.Final(); err != nil {
			t.Fatalf("a change only trunk made is not the branch's: %v (%s)", err, msg)
		}
		if c.run["phase"] != "qc" {
			t.Errorf("phase = %v", c.run["phase"])
		}
	})
}

func TestEngineGitFinalNeedsACleanWorktreeAtTheLastGoodCommit(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(c *engCase){
		"an untracked file": func(c *engCase) { c.write("stray/deep/x.txt", "x\n") },
		"an edit":           func(c *engCase) { c.write("app.txt", "value=4\n") },
		"another commit":    func(c *engCase) { c.write("lib/other.txt", "x\n"); treeCommit(c.t, c.repo, "someone else") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newEng(t)
			c.toFinal()
			spoil(c)
			if msg, err := c.eng.Final(); err == nil || strings.HasPrefix(err.Error(), "refusing") {
				t.Errorf("Final = %q, %v: want an error that is not a refusal", msg, err)
			}
			if c.run["candidate"] != nil || c.step() != "final" {
				t.Errorf("candidate %v, step %s", c.run["candidate"], c.step())
			}
		})
	}
}
