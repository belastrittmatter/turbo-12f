package system

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

func TestEngineGitAGreenPatchIsCommittedOnTopOfRedAndHeadMovesOnlyAfterTheChecks(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.analyze()
	c.mustRed()
	red := c.head()
	patch := c.greenPatch()
	runsBefore := len(c.host.runs)

	msg, err := c.eng.Green(patch)
	if err != nil {
		t.Fatal(err)
	}
	green := c.head()
	if green == red || sbxGit(t, c.repo, "rev-parse", green+"^") != red {
		t.Errorf("the green commit %.12s must sit directly on the red commit %.12s", green, red)
	}
	if !strings.Contains(msg, green[:12]) {
		t.Errorf("message %q does not name the commit", msg)
	}
	rec := c.rec()
	if rec["green_commit"] != green || rec["last_good_commit"] != green || rec["red_commit"] != red {
		t.Errorf("green_commit %v, last_good_commit %v, red_commit %v", rec["green_commit"], rec["last_good_commit"], rec["red_commit"])
	}
	if got := treeRead(t, c.repo, "app.txt"); got != engGreen {
		t.Errorf("app.txt = %q", got)
	}
	if got := sbxGit(t, c.repo, "show", green+":app.txt"); got != strings.TrimSpace(engGreen) {
		t.Errorf("app.txt in the commit = %q", got)
	}
	c.rolledBackTo(green)
	if got := sbxGit(t, c.repo, "branch", "--show-current"); got != "main" {
		t.Errorf("checked-out branch = %q", got)
	}
	runs := c.host.runs[runsBefore:]
	if len(runs) != 1 || runs[0].Commit != green || runs[0].Head != red {
		t.Errorf("runs = %+v: the tests must run on %.12s while HEAD is still %.12s", runs, green, red)
	}
	if model.Obj(model.List(rec["items"])[0])["status"] != "done" || c.step() != "refactor" {
		t.Errorf("item %v, step %s", model.List(rec["items"])[0], c.step())
	}
}

func TestEngineGitABreakingRefactorIsRolledBackToTheGreenCommit(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.toRefactor()
	green := c.head()
	patch := c.patch(func() { c.write("app.txt", "value=0\n"); c.write("lib/new/file.txt", "x\n") })

	_, err := c.eng.Refactor(map[string]any{"changed": true}, patch)
	c.refused("refactor", err, "tests")
	c.rolledBackTo(green)
	if c.exists("lib/new") || c.attempts("refactor") != 1 || c.step() != "refactor" {
		t.Errorf("lib/new exists %t, attempts %d, step %s", c.exists("lib/new"), c.attempts("refactor"), c.step())
	}
}

func TestEngineGitACleanRefactorMovesHeadAndASkipKeepsIt(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.toRefactor()
	green := c.head()
	patch := c.patch(func() { c.write("app.txt", "# the sum\nvalue=3\n") })
	msg, err := c.eng.Refactor(map[string]any{"changed": true}, patch)
	if err != nil {
		t.Fatal(err)
	}
	refactored := c.head()
	if refactored == green || sbxGit(t, c.repo, "rev-parse", refactored+"^") != green {
		t.Errorf("the refactor commit %.12s must sit on the green commit %.12s", refactored, green)
	}
	if !strings.Contains(msg, refactored[:12]) || c.rec()["last_good_commit"] != refactored {
		t.Errorf("message %q, last_good_commit %v", msg, c.rec()["last_good_commit"])
	}
	c.rolledBackTo(refactored)

	// A second cycle that says nothing changed leaves HEAD where it is.
	c2 := newEng(t)
	c2.toRefactor()
	green2 := c2.head()
	if _, err := c2.eng.Refactor(map[string]any{"changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	c2.rolledBackTo(green2)
}

func TestEngineGitTheRefactorContextListsTheProductionFilesTheRealDiffChanged(t *testing.T) {
	t.Parallel()
	c := newEng(t)
	c.toRefactor()
	ctx, err := tdd.RefactorContext(c.run, c.tree, nil)
	if err != nil {
		t.Fatal(err)
	}
	files := model.StringList(ctx["changed_files"])
	if len(files) != 1 || files[0] != "app.txt" {
		t.Errorf("changed_files = %v: the test file is not a production file", files)
	}
	stat := model.Str(ctx["diff_stat"])
	if !strings.Contains(stat, "app.txt") || strings.Contains(stat, "add_test") || !strings.Contains(stat, "1 file changed") {
		t.Errorf("diff_stat:\n%s", stat)
	}
}
