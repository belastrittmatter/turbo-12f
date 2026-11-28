package system

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

func TestEngineGitFinalPinsTheRealHeadAsTheCandidate(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.toFinal()
	head := c.head()
	msg, err := c.eng.Final()
	if err != nil {
		t.Fatalf("final: %v (%s)", err, msg)
	}
	if got := model.Str(model.Obj(c.run["candidate"])["commit"]); got != head {
		t.Errorf("candidate = %q, want the real HEAD %s", got, head)
	}
	if got := model.Str(model.Obj(c.rec()["final"])["commit"]); got != head {
		t.Errorf("final.commit = %q, want %s", got, head)
	}
	if c.run["phase"] != "qc" || c.step() != "done" {
		t.Errorf("phase %v, step %s", c.run["phase"], c.step())
	}
	if !strings.Contains(msg, head[:12]) {
		t.Errorf("message %q does not name the candidate", msg)
	}
	if got := c.host.saves[len(c.host.saves)-1]; got != "tdd-final" {
		t.Errorf("last event = %s", got)
	}
	c.rolledBackTo(head)
	// The unit tier ran on the tip commit itself.
	last := c.host.runs[len(c.host.runs)-1]
	if last.Commit != head || last.Tier != "unit" {
		t.Errorf("last run = %+v", last)
	}
	if paths := model.StringList(c.run["security_paths_touched"]); len(paths) != 0 {
		t.Errorf("security paths = %v", paths)
	}
}

func TestEngineGitFinalNamesTheSecurityPathsTheRealBranchTouched(t *testing.T) {
	t.Parallel()
	repo, tree := newEngRepo(t)
	c := newEngCase(t, repo, tree, map[string]any{"security_review_paths": []any{"lib"}}, nil)
	c.analyze()
	c.mustRed()
	if msg, err := c.eng.Green(c.patch(func() { c.write("app.txt", engGreen); c.write("lib/deep/auth.txt", "x\n") })); err != nil {
		t.Fatalf("green: %v (%s)", err, msg)
	}
	if _, err := c.eng.Refactor(map[string]any{"changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.eng.NoCheatLeft(map[string]any{"reason": "done"}); err != nil {
		t.Fatal(err)
	}
	if msg, err := c.eng.Final(); err != nil {
		t.Fatalf("final: %v (%s)", err, msg)
	}
	if got := model.StringList(c.run["security_paths_touched"]); len(got) != 1 || got[0] != "lib/deep/auth.txt" {
		t.Errorf("security_paths_touched = %v", got)
	}
}

func TestEngineGitAFailingFinalGoesBackToGreenAndPinsNothing(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.toFinal()
	c.host.tests = func(map[string]string, string) tdd.Outcome {
		return tdd.Outcome{ExitCode: 1, Output: "AssertionError: late failure\n"}
	}
	head := c.head()
	_, err := c.eng.Final()
	c.refused("green", err, "tests")
	c.rolledBackTo(head)
	if c.step() != "green" || c.run["phase"] != "tdd" || c.run["candidate"] != nil {
		t.Errorf("step %s, phase %v, candidate %v", c.step(), c.run["phase"], c.run["candidate"])
	}
}
