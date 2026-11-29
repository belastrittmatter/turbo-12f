package unit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

func engGreenCase(t *testing.T) (*engCase, string) {
	t.Helper()
	c := newEng(t, engOpts{})
	c.toGreen()
	return c, model.Str(c.tdd["red_commit"])
}

func TestEngGreenAPassingPatchMakesTheItemDoneAndMovesToRefactor(t *testing.T) {
	t.Parallel()
	c, redCommit := engGreenCase(t)
	msg := c.mustGreen("a + b")
	engContains(t, "message", msg, "green accepted")
	engEqual(t, "status", c.item(0)["status"], "done")
	engEqual(t, "step", c.step(), "refactor")
	engEqual(t, "head", c.head(), c.tdd["green_commit"])
	if c.tdd["green_commit"] == redCommit {
		t.Error("green made no new commit")
	}
	engEqual(t, "clean", c.clean(), true)
	if name := c.lastRun().Name; !strings.HasSuffix(name, "-green-tests.txt") {
		t.Errorf("last run %q, want the green tests evidence", name)
	}
	engEqual(t, "tier", c.lastRun().Tier, "unit")
	engEqual(t, "attempts", c.attempts("green"), 0)
	engEqual(t, "last_error", c.tdd["last_error"], nil)
	entry := model.Obj(model.List(c.tdd["history"])[0])
	engEqual(t, "history commits.green", model.Obj(entry["commits"])["green"], c.tdd["green_commit"])
	engEqual(t, "history open", entry["open"], true)
	if entry["green_tests"] == nil {
		t.Error("the cycle holds no green_tests evidence")
	}
	engEqual(t, "events", c.host.events(), []string{"tdd-list", "tdd-red", "tdd-green"})
}

func TestEngGreenAPatchTouchingATestIsRefusedAndLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	c, redCommit := engGreenCase(t)
	patch := patchOf(map[string]string{"tests/test_add.py": engAddTest + "# edit\n", "app.py": engAppWith("a + b")})
	_, err := c.eng.Green(patch)
	c.wantRefused(err, "tests-touched")
	engEqual(t, "head", c.head(), redCommit)
	engEqual(t, "clean", c.clean(), true)
	engEqual(t, "step", c.step(), "green")
	engContains(t, "message", c.message(), "tests/test_add.py")
	engEqual(t, "no test ran for the refused patch", len(c.host.runs), 1)
}

func TestEngGreenAPatchThatAddsATestFileIsRefused(t *testing.T) {
	t.Parallel()
	c, redCommit := engGreenCase(t)
	patch := patchOf(map[string]string{"tests/test_new.py": engAddTest, "app.py": engAppWith("a + b")})
	_, err := c.eng.Green(patch)
	c.wantRefused(err, "tests-touched")
	engEqual(t, "head", c.head(), redCommit)
	engEqual(t, "clean", c.clean(), true)
}

func TestEngGreenAProtectedPathIsRefused(t *testing.T) {
	t.Parallel()
	c, redCommit := engGreenCase(t)
	c.run["protected_paths"] = []any{"app.py"}
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "protected")
	engEqual(t, "clean", c.clean(), true)
	engEqual(t, "head", c.head(), redCommit)
}

func TestEngGreenGitInternalsAreProtected(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	_, err := c.eng.Green(patchOf(map[string]string{".git/hooks/pre-commit": "#!/bin/sh\n", "app.py": engAppWith("a + b")}))
	c.wantRefused(err, "protected")
}

func TestEngGreenAPathOutsideTheTouchesIsRefused(t *testing.T) {
	t.Parallel()
	c, redCommit := engGreenCase(t)
	c.run["touches"] = []any{"lib"}
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "touches")
	engContains(t, "message", c.message(), "app.py")
	engEqual(t, "head", c.head(), redCommit)
}

func TestEngGreenAnEmptyPatchIsRefused(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	_, err := c.eng.Green("")
	c.wantRefused(err, "empty-patch")
	_, err = c.eng.Green("  \n")
	c.wantRefused(err, "empty-patch")
	engEqual(t, "attempts", c.attempts("green"), 2)
}

func TestEngGreenAPatchThatChangesNothingIsRefused(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	_, err := c.eng.Green(patchOf(map[string]string{"app.py": engApp}))
	c.wantRefused(err, "empty-patch")
	engContains(t, "message", c.message(), "changes nothing")
}

func TestEngGreenAPatchThatDoesNotApplyIsRefusedAndRolledBack(t *testing.T) {
	t.Parallel()
	c, redCommit := engGreenCase(t)
	c.w.applyErr = "hunk 1 failed"
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "patch-apply")
	engContains(t, "message", c.message(), "hunk 1 failed")
	engContains(t, "tail", c.tail(), "hunk 1 failed")
	engEqual(t, "head", c.head(), redCommit)
	engEqual(t, "attempts", c.attempts("green"), 1)
}

func TestEngGreenNeedsAWorktreeAtTheLastGoodCommitAndClean(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	c.w.write("stray.txt", "x\n")
	_, err := c.eng.Green(c.greenPatch("a + b"))
	if err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("err = %v, want the dirty worktree refused", err)
	}
	engEqual(t, "no attempt is charged for a dirty tree", c.attempts("green"), 0)
	d, _ := engGreenCase(t)
	d.tdd["last_good_commit"] = "0123456789abcdef"
	_, err = d.eng.Green(d.greenPatch("a + b"))
	if err == nil || !strings.Contains(err.Error(), "is not the last good commit") {
		t.Fatalf("err = %v, want the moved HEAD refused", err)
	}
}

func TestEngGreenFailingTestsRollBackAndCountAnAttemptWithASanitizedError(t *testing.T) {
	t.Parallel()
	c, redCommit := engGreenCase(t)
	_, err := c.eng.Green(c.greenPatch("a - b"))
	c.wantRefused(err, "tests")
	engEqual(t, "head", c.head(), redCommit)
	engEqual(t, "clean", c.clean(), true)
	engEqual(t, "attempts", c.attempts("green"), 1)
	tail := c.tail()
	engContains(t, "tail", tail, "AssertionError: -1 != 3")
	engNotContains(t, "tail", tail, "test_add")
	engNotContains(t, "tail", tail, "tests/")
	engEqual(t, "step", c.step(), "green")
	engContains(t, "events", strings.Join(c.host.events(), ","), "tdd-green-failed")
	ctx, err := tdd.GreenContext(record.Home{}, c.run, nil)
	if err != nil {
		t.Fatal(err)
	}
	engEqual(t, "context failure", ctx["failure"], model.Obj(c.tdd["last_error"])["tail"])
	engNotContains(t, "context", fmt.Sprint(ctx), "test_add")
	engEqual(t, "context item", model.Obj(ctx["current_item"])["id"], "T1")
}

func TestEngGreenTheAttemptLimitPausesWithAnEscalation(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	c.tdd["attempts"].(map[string]any)["green"] = 3
	msg, err := c.eng.Green(c.greenPatch("a - b"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(msg, "paused") {
		t.Fatalf("message %q", msg)
	}
	engEqual(t, "phase", c.run["phase"], "paused")
	esc := c.lastEscalation()
	engEqual(t, "kind", esc["kind"], "attempt-limit")
	engEqual(t, "answer", esc["answer"], nil)
	engEqual(t, "head rolled back", c.head(), c.tdd["red_commit"])
	engEqual(t, "events", c.host.events()[len(c.host.events())-2:], []string{"tdd-green-failed", "human-contact"})
}

func TestEngGreenTheAttemptsAreResetByAnAcceptedPatch(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	_, err := c.eng.Green(c.greenPatch("a - b"))
	c.wantRefused(err, "tests")
	engEqual(t, "after one refusal", c.attempts("green"), 1)
	c.mustGreen("a + b")
	engEqual(t, "after accept", c.attempts("green"), 0)
}

func TestEngGreenIsRefusedOutsideTheGreenStep(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.mustAnalyze()
	_, err := c.eng.Green(c.greenPatch("a + b"))
	if err == nil || !strings.Contains(err.Error(), "needs tdd step green") {
		t.Fatalf("err = %v", err)
	}
}

// LintTest

func engLintCase(t *testing.T, lint testsFn) *engCase {
	t.Helper()
	return newEng(t, engOpts{
		over: map[string]any{"lint_command": []any{"python3", "-c", "import sys; sys.exit(1)"}},
		lint: lint,
	})
}

func TestEngLintAFailingLintRollsGreenBack(t *testing.T) {
	t.Parallel()
	c := engLintCase(t, func(map[string]string, string, []string) tdd.Outcome { return failing("app.py:2: unused\n") })
	c.toGreen()
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "lint")
	engEqual(t, "head", c.head(), c.tdd["red_commit"])
	engEqual(t, "attempts", c.attempts("green"), 1)
	engContains(t, "tail", c.tail(), "app.py:2: unused")
	last := c.host.runs[len(c.host.runs)-1]
	engEqual(t, "lint ran last", last.Lint, true)
	if !strings.HasSuffix(last.Name, "-green-lint.txt") {
		t.Errorf("lint evidence name %q", last.Name)
	}
}

func TestEngLintFailureHidesLinesThatNameATestFile(t *testing.T) {
	t.Parallel()
	c := engLintCase(t, func(map[string]string, string, []string) tdd.Outcome {
		return failing("tests/test_add.py:8: unused import\napp.py:2: bad name\n")
	})
	c.toGreen()
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "lint")
	engContains(t, "tail", c.tail(), "app.py:2: bad name")
	engNotContains(t, "tail", c.tail(), "test_add")
}

func TestEngLintAPassingLintRunsAfterTheTestsAndIsRecorded(t *testing.T) {
	t.Parallel()
	c := engLintCase(t, nil)
	c.toGreen()
	c.mustGreen("a + b")
	runs := c.host.runs
	engEqual(t, "run count (red, green tests, green lint)", len(runs), 3)
	engEqual(t, "lint last", runs[2].Lint, true)
	entry := model.Obj(model.List(c.tdd["history"])[0])
	if entry["green_lint"] == nil {
		t.Error("history holds no green_lint evidence")
	}
}

func TestEngLintATestFailureStopsBeforeLint(t *testing.T) {
	t.Parallel()
	c := engLintCase(t, nil)
	c.toGreen()
	_, err := c.eng.Green(c.greenPatch("a - b"))
	c.wantRefused(err, "tests")
	for _, r := range c.host.runs {
		if r.Lint {
			t.Error("lint ran after the tests failed")
		}
	}
}

// RefactorTest

func engRefactorCase(t *testing.T) (*engCase, string) {
	t.Helper()
	c := newEng(t, engOpts{})
	c.toRefactor()
	return c, model.Str(c.tdd["green_commit"])
}

func TestEngRefactorABreakingRefactorIsRolledBack(t *testing.T) {
	t.Parallel()
	c, green := engRefactorCase(t)
	_, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, c.greenPatch("0"))
	c.wantRefused(err, "tests")
	engEqual(t, "head", c.head(), green)
	engEqual(t, "clean", c.clean(), true)
	engEqual(t, "attempts", c.attempts("refactor"), 1)
	engEqual(t, "tail", model.StringList(model.Obj(c.tdd["last_error"])["tail"]), []string{"red tests or lint failed after your refactor"})
	engEqual(t, "step", c.step(), "refactor")
	engContains(t, "events", strings.Join(c.host.events(), ","), "tdd-refactor-failed")
}

func TestEngRefactorACleanRefactorClearsDirectivesAndCountsACycle(t *testing.T) {
	t.Parallel()
	c, green := engRefactorCase(t)
	c.tdd["directives"] = []any{"inline the helper"}
	patch := patchOf(map[string]string{"app.py": "def add(a, b):\n    # sum\n    return a + b\n"})
	msg, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, patch)
	if err != nil {
		t.Fatal(err)
	}
	engContains(t, "message", msg, "refactor accepted (commit ")
	engEqual(t, "directives", c.tdd["directives"], []any{})
	engEqual(t, "cycle", c.tdd["cycle"], 1)
	engEqual(t, "step", c.step(), "red")
	if c.tdd["last_good_commit"] == green {
		t.Error("last_good_commit did not move to the refactor commit")
	}
	engEqual(t, "head", c.head(), c.tdd["last_good_commit"])
	engEqual(t, "lines_since_refactor", c.tdd["lines_since_refactor"], 0)
	engEqual(t, "red cleared", c.tdd["red"], nil)
	engEqual(t, "current cleared", c.tdd["current"], nil)
	engEqual(t, "last_item", c.tdd["last_item"], "T1")
	entry := model.Obj(model.List(c.tdd["history"])[0])
	engEqual(t, "cycle closed", entry["open"], false)
	engEqual(t, "attempts", c.attempts("refactor"), 0)
}

func TestEngRefactorAnEmptyPatchWithChangedFalseIsFine(t *testing.T) {
	t.Parallel()
	c, green := engRefactorCase(t)
	msg, err := c.eng.Refactor(map[string]any{"summary": "nothing to do", "changed": false}, "")
	if err != nil {
		t.Fatal(err)
	}
	engContains(t, "message", msg, "no changes")
	engEqual(t, "cycle", c.tdd["cycle"], 1)
	engEqual(t, "last good", c.tdd["last_good_commit"], green)
	engEqual(t, "no test ran", len(c.host.runs), 2)
}

func TestEngRefactorChangedTrueWithNoPatchIsRefused(t *testing.T) {
	t.Parallel()
	c, _ := engRefactorCase(t)
	_, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, "")
	c.wantRefused(err, "empty-patch")
	engContains(t, "message", c.message(), "says changed, but there is no patch")
}

func TestEngRefactorTheCycleLimitPausesTheRun(t *testing.T) {
	t.Parallel()
	c, _ := engRefactorCase(t)
	model.Obj(c.run["budgets"])["cycle_limit"] = 1
	msg, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": false}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(msg, "paused") {
		t.Fatalf("message %q", msg)
	}
	engEqual(t, "kind", c.lastEscalation()["kind"], "cycle-limit")
	engEqual(t, "phase", c.run["phase"], "paused")
}

func TestEngRefactorTheContextListsProductionFilesOnly(t *testing.T) {
	t.Parallel()
	c, _ := engRefactorCase(t)
	ctx, err := tdd.RefactorContext(c.run, c.w, nil)
	if err != nil {
		t.Fatal(err)
	}
	engEqual(t, "changed_files", ctx["changed_files"], []any{"app.py"})
	engContains(t, "diff_stat", model.Str(ctx["diff_stat"]), "app.py")
	engNotContains(t, "diff_stat", model.Str(ctx["diff_stat"]), "test_add")
}

func TestEngRefactorATestTouchingPatchIsRefused(t *testing.T) {
	t.Parallel()
	c, green := engRefactorCase(t)
	patch := patchOf(map[string]string{"tests/test_add.py": engAddTest + "# edit\n"})
	_, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, patch)
	c.wantRefused(err, "tests-touched")
	engEqual(t, "head", c.head(), green)
	engEqual(t, "clean", c.clean(), true)
}

func TestEngRefactorALintFailureRollsBackAndKeepsTheLintLines(t *testing.T) {
	t.Parallel()
	fail := false
	c := engLintCase(t, func(map[string]string, string, []string) tdd.Outcome {
		if fail {
			return failing("app.py:3: too long\n")
		}
		return passing()
	})
	c.toRefactor()
	fail = true
	green := model.Str(c.tdd["green_commit"])
	_, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true},
		patchOf(map[string]string{"app.py": "def add(a, b):\n    # x\n    return a + b\n"}))
	c.wantRefused(err, "lint")
	engEqual(t, "tail", model.StringList(model.Obj(c.tdd["last_error"])["tail"]),
		[]string{"red tests or lint failed after your refactor", "app.py:3: too long"})
	engEqual(t, "head", c.head(), green)
}

func TestEngRefactorTheAttemptLimitPausesTheRun(t *testing.T) {
	t.Parallel()
	c, _ := engRefactorCase(t)
	c.tdd["attempts"].(map[string]any)["refactor"] = 3
	msg, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, c.greenPatch("0"))
	if err != nil || !strings.HasPrefix(msg, "paused") {
		t.Fatalf("msg %q err %v", msg, err)
	}
	engEqual(t, "kind", c.lastEscalation()["kind"], "attempt-limit")
}

// RefactorSkipTest

const engSecondTest = "import unittest\n\nfrom app import add\n\n\nclass AddTest(unittest.TestCase):\n" +
	"    def test_add2(self):\n        self.assertEqual(add(2, 2), 4)\n"

func engSkipCase(t *testing.T, limit int) *engCase {
	t.Helper()
	c := newEng(t, engOpts{over: map[string]any{"refactor_skip_max_lines": limit}})
	c.mustAnalyze(engItem("adds ones", 0), engItem("adds twos", 1))
	return c
}

func (c *engCase) secondRed() {
	c.t.Helper()
	c.w.write("tests/test_add2.py", engSecondTest)
	if _, err := c.eng.Red(c.redArgs("T2", map[string]any{"test_file": "tests/test_add2.py", "test_name": "test_add2"})); err != nil {
		c.t.Fatalf("second red: %v", err)
	}
}

func TestEngRefactorSkipASmallGreenSkipsTheRefactorAndCountsTheCycle(t *testing.T) {
	t.Parallel()
	c := engSkipCase(t, 5)
	c.mustRed(engAddTest, nil)
	msg := c.mustGreen("3")
	engContains(t, "message", msg, "refactor skipped")
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "cycle", c.tdd["cycle"], 1)
	engEqual(t, "lines_since_refactor", c.tdd["lines_since_refactor"], 2)
	engEqual(t, "last_item", c.tdd["last_item"], "T1")
	engEqual(t, "current", c.tdd["current"], nil)
	engEqual(t, "history open", model.Obj(model.List(c.tdd["history"])[0])["open"], false)
	if engHasEvent(c.host.events(), "tdd-refactor") {
		t.Error("a refactor event was saved for a skipped refactor")
	}
	last := c.host.saves[len(c.host.saves)-1]
	engEqual(t, "last event", last.Event, "tdd-refactor-skipped")
	engEqual(t, "last detail", last.Detail, map[string]any{"item": "T1", "lines_since_refactor": 2, "limit": 5})
	engEqual(t, "summary cycles", model.TDDSummary(c.run)["cycles"], 1)
}

func TestEngRefactorSkipSmallGreensAccumulateUntilARefactorRunsAndResetsTheDebt(t *testing.T) {
	t.Parallel()
	c := engSkipCase(t, 3)
	c.mustRed(engAddTest, nil)
	c.mustGreen("3")
	engEqual(t, "step after the first green", c.step(), "red")
	c.secondRed()
	c.mustGreen("a + b")
	engEqual(t, "lines_since_refactor", c.tdd["lines_since_refactor"], 4)
	engEqual(t, "step", c.step(), "refactor")
	engEqual(t, "cycle", c.tdd["cycle"], 1)
	skipped := 0
	for _, e := range c.host.events() {
		if e == "tdd-refactor-skipped" {
			skipped++
		}
	}
	engEqual(t, "skipped events", skipped, 1)
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "lines_since_refactor reset", c.tdd["lines_since_refactor"], 0)
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "cycle", c.tdd["cycle"], 2)
}

func TestEngRefactorSkipTheStepIsSetBeforeTheLastSavePersistsTheRun(t *testing.T) {
	t.Parallel()
	c := engSkipCase(t, 5)
	c.mustRed(engAddTest, nil)
	c.mustGreen("3")
	engEqual(t, "step at the last save", c.host.saves[len(c.host.saves)-1].Step, "red")
	c.tdd["refactor_skip_max_lines"] = 0
	c.secondRed()
	c.mustGreen("a + b")
	engEqual(t, "step at the last save", c.host.saves[len(c.host.saves)-1].Step, "refactor")
}

func TestEngRefactorSkipPendingDirectivesForceTheRefactor(t *testing.T) {
	t.Parallel()
	c := engSkipCase(t, 5)
	c.tdd["directives"] = []any{"inline the helper"}
	c.mustRed(engAddTest, nil)
	c.mustGreen("3")
	engEqual(t, "step", c.step(), "refactor")
	engEqual(t, "cycle", c.tdd["cycle"], 0)
	if engHasEvent(c.host.events(), "tdd-refactor-skipped") {
		t.Error("a skip event was saved with directives pending")
	}
}

func TestEngRefactorSkipALimitOfZeroNeverSkips(t *testing.T) {
	t.Parallel()
	c := engSkipCase(t, 0)
	c.mustRed(engAddTest, nil)
	c.mustGreen("3")
	engEqual(t, "step", c.step(), "refactor")
}

func TestEngRefactorSkipALimitEqualToTheDebtStillSkips(t *testing.T) {
	t.Parallel()
	c := engSkipCase(t, 2)
	c.mustRed(engAddTest, nil)
	c.mustGreen("3")
	engEqual(t, "step", c.step(), "red")
	d := engSkipCase(t, 1)
	d.mustRed(engAddTest, nil)
	d.mustGreen("3")
	engEqual(t, "a debt of 2 over a limit of 1", d.step(), "refactor")
}

func TestEngRefactorSkipASkipStillHonoursTheCycleLimit(t *testing.T) {
	t.Parallel()
	c := engSkipCase(t, 5)
	model.Obj(c.run["budgets"])["cycle_limit"] = 1
	c.mustRed(engAddTest, nil)
	msg := c.mustGreen("3")
	if !strings.HasPrefix(msg, "paused") {
		t.Fatalf("message %q", msg)
	}
	engEqual(t, "kind", c.lastEscalation()["kind"], "cycle-limit")
}

func TestEngRefactorSkipTestEditsDoNotCountAsDebt(t *testing.T) {
	t.Parallel()
	c := engSkipCase(t, 5)
	c.mustRed(engAddTest, nil)
	c.mustGreen("3")
	// The red commit changed tests/test_add.py, but only the green's own change counts.
	engEqual(t, "lines_since_refactor", c.tdd["lines_since_refactor"], 2)
}

// FinalTest

func engFinishCycle(c *engCase) {
	c.t.Helper()
	c.toRefactor()
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		c.t.Fatal(err)
	}
}

func engToFinal(t *testing.T) *engCase {
	t.Helper()
	c := newEng(t, engOpts{})
	engFinishCycle(c)
	if _, err := c.eng.NoCheatLeft(map[string]any{"reason": "nothing left"}); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEngFinalPinsTheCandidateAndMovesToQC(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	engFinishCycle(c)
	engEqual(t, "step", c.step(), "red")
	if _, err := c.eng.NoCheatLeft(map[string]any{"reason": "nothing left"}); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "final")
	msg, err := c.eng.Final()
	if err != nil {
		t.Fatal(err)
	}
	engContains(t, "message", msg, "candidate")
	engEqual(t, "phase", c.run["phase"], "qc")
	head := c.head()
	engEqual(t, "candidate", model.Obj(c.run["candidate"])["commit"], head)
	engEqual(t, "final.commit", model.Obj(c.tdd["final"])["commit"], head)
	engEqual(t, "final.cycles", model.Obj(c.tdd["final"])["cycles"], 1)
	engEqual(t, "qc commit", model.Obj(c.run["qc"])["commit"], head)
	engEqual(t, "qc step", model.Obj(c.run["qc"])["step"], "verification")
	engEqual(t, "step", c.step(), "done")
	last := c.host.saves[len(c.host.saves)-1]
	engEqual(t, "last event", last.Event, "tdd-final")
	engEqual(t, "security paths", c.run["security_paths_touched"], []any{})
	if name := c.lastRun().Name; !strings.HasSuffix(name, "-final-tests.txt") {
		t.Errorf("last run %q, want the final tests evidence", name)
	}
	engEqual(t, "final ran on the tip", c.lastRun().Commit, head)
}

func TestEngFinalAFailingFinalGoesBackToGreenWithFindings(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.failTests = true
	_, err := c.eng.Final()
	c.wantRefused(err, "tests")
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "phase", c.run["phase"], "tdd")
	engEqual(t, "candidate", c.run["candidate"], nil)
	engContains(t, "events", strings.Join(c.host.events(), ","), "tdd-final-failed")
	engEqual(t, "attempts.green", c.attempts("green"), 1)
	engContains(t, "message", c.message(), "tests failed on the tip")
}

func TestEngFinalNeedsTheFinalStep(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	_, err := c.eng.Final()
	if err == nil || !strings.Contains(err.Error(), "needs tdd step final") {
		t.Fatalf("err = %v", err)
	}
}

func TestEngFinalRefusesTestsThatMovedSinceRed(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	model.Obj(c.tdd["locked"])["tests/test_add.py"] = strings.Repeat("0", 40)
	_, err := c.eng.Final()
	c.wantRefused(err, "tests-touched")
	engContains(t, "message", c.message(), "tests/test_add.py")
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "no test ran for the refused final (red and green only)", len(c.host.runs), 2)
}

func TestEngFinalRefusesALockedTestThatWasDeleted(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	model.Obj(c.tdd["locked"])["tests/test_gone.py"] = strings.Repeat("1", 40)
	_, err := c.eng.Final()
	c.wantRefused(err, "tests-touched")
	engContains(t, "message", c.message(), "tests/test_gone.py")
}

func TestEngFinalRefusesChangesOutsideTheTouches(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.run["touches"] = []any{"lib"}
	_, err := c.eng.Final()
	c.wantRefused(err, "touches")
	engEqual(t, "step", c.step(), "green")
}

func TestEngFinalRefusesProtectedPaths(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.run["protected_paths"] = []any{"app.py"}
	_, err := c.eng.Final()
	c.wantRefused(err, "protected")
	engEqual(t, "step", c.step(), "green")
}

func TestEngFinalNamesTheSecurityPathsTheCandidateTouches(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.run["security_review_paths"] = []any{"app.py"}
	if _, err := c.eng.Final(); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "security_paths_touched", c.run["security_paths_touched"], []any{"app.py"})
}

func TestEngFinalNeedsACleanWorktree(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.w.write("stray.txt", "x")
	_, err := c.eng.Final()
	if err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("err = %v", err)
	}
	engEqual(t, "phase", c.run["phase"], "tdd")
}

func TestEngFinalVoidsEarlierReviewsAndReplacesTheQCRecord(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.run["static"] = []any{map[string]any{"name": "unit", "command": []any{"true"}}}
	c.run["qc"] = map[string]any{"commit": "abc", "step": "passed", "static": []any{map[string]any{"name": "unit", "status": "passed", "observation": "x", "commit": "abc"}},
		"verification": map[string]any{"status": "skipped"}}
	c.run["reviews"] = []any{map[string]any{"role": "qa", "commit": "old", "verdict": "approved"}}
	if _, err := c.eng.Final(); err != nil {
		t.Fatal(err)
	}
	qc := model.Obj(c.run["qc"])
	engEqual(t, "qc commit", qc["commit"], c.head())
	engEqual(t, "qc step", qc["step"], "static")
	engEqual(t, "qc verification", qc["verification"], nil)
	check := model.Obj(model.List(qc["static"])[0])
	engEqual(t, "static status", check["status"], "pending")
	engEqual(t, "static commit", check["commit"], nil)
	review := model.Obj(model.List(c.run["reviews"])[0])
	engEqual(t, "review voided", review["voided"], true)
}

func TestEngLintATimedOutOrSlowLintIsRefused(t *testing.T) {
	t.Parallel()
	for _, out := range []tdd.Outcome{{TimedOut: true}, {Slow: true}, {BuildFailed: true}} {
		c := engLintCase(t, func(map[string]string, string, []string) tdd.Outcome { return out })
		c.toGreen()
		_, err := c.eng.Green(c.greenPatch("a + b"))
		c.wantRefused(err, "lint")
		engEqual(t, "head", c.head(), c.tdd["red_commit"])
	}
}

func TestEngRefactorWithNoCheatLeftGoesToFinalWithoutACycleLimitPause(t *testing.T) {
	t.Parallel()
	c, _ := engRefactorCase(t)
	c.tdd["no_cheat"] = true
	model.Obj(c.run["budgets"])["cycle_limit"] = 1
	msg, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, "")
	if err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "final")
	engEqual(t, "phase", c.run["phase"], "tdd")
	engNotContains(t, "message", msg, "paused")
}

func TestEngRefactorWithNoCheatLeftButAnUncheckedItemGoesBackToRed(t *testing.T) {
	t.Parallel()
	c, _ := engRefactorCase(t)
	c.tdd["no_cheat"] = true
	model.NewItem(c.tdd, engItem("one more", 1))
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "red")
}

func TestEngFinalAlwaysNamesTheFactorysOwnDirectoryAsASecurityPath(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	patch := patchOf(map[string]string{"app.py": engAppWith("a + b"), ".t12/project.json": "{}\n"})
	c.mustGreenPatch(patch)
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.eng.NoCheatLeft(map[string]any{"reason": "done"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.eng.Final(); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "security_paths_touched", c.run["security_paths_touched"], []any{".t12/project.json"})
}

func (c *engCase) mustGreenPatch(patch string) {
	c.t.Helper()
	if _, err := c.eng.Green(patch); err != nil {
		c.t.Fatalf("green: %v", err)
	}
}

func TestEngBuildFailureTailKeepsOnlyTheLastFortyLinesThatNameNoTest(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	var out strings.Builder
	for i := range 60 {
		fmt.Fprintf(&out, "app.py:%d: error %d\n", i+1, i+1)
	}
	out.WriteString("tests/test_add.py:3: hidden\n")
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 2, BuildFailed: true, Output: out.String()})
	_, err := c.eng.Green(c.greenPatch("x"))
	c.wantRefused(err, "build")
	tail := model.StringList(model.Obj(c.tdd["last_error"])["tail"])
	engEqual(t, "tail length", len(tail), 40)
	engEqual(t, "first line", tail[0], "app.py:21: error 21")
	engEqual(t, "last line", tail[39], "app.py:60: error 60")
}
