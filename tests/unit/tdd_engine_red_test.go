package unit

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// redCase is a case after the analyzer's one-item list (the Python RedTest.setUp).
func engRedCase(t *testing.T) *engCase {
	t.Helper()
	c := newEng(t, engOpts{})
	c.mustAnalyze()
	return c
}

var engPassingTest = strings.Replace(engAddTest, "add(1, 2), 3", "1, 1", 1)

func engDevilArgs(c *engCase, text string, extra map[string]any) map[string]any {
	args := c.redArgs("new", map[string]any{"add_items": engList(engItem(text, 1)),
		"test_file": "tests/test_neg.py", "test_name": "test_neg"})
	maps.Copy(args, extra)
	return args
}

func engWriteNeg(c *engCase, text string) {
	c.w.write("tests/test_neg.py", strings.Replace(text, "test_add", "test_neg", 1))
}

func TestEngRedAProperRedIsCommittedAndLocksTheTestBlobs(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	msg, err := c.red(engAddTest, nil)
	if err != nil {
		t.Fatal(err)
	}
	engContains(t, "message", msg, "red verified for T1")
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "head is the red commit", c.head(), c.tdd["red_commit"])
	engEqual(t, "last good", c.tdd["last_good_commit"], c.tdd["red_commit"])
	if _, ok := model.Obj(c.tdd["locked"])["tests/test_add.py"]; !ok {
		t.Errorf("locked = %v, want tests/test_add.py", c.tdd["locked"])
	}
	if _, ok := model.Obj(c.tdd["locked"])["tests/test_old.py"]; !ok {
		t.Errorf("locked = %v, want every test blob, tests/test_old.py too", c.tdd["locked"])
	}
	engEqual(t, "status", c.item(0)["status"], "red")
	engEqual(t, "test_name", c.item(0)["test_name"], "test_add")
	engEqual(t, "test_file", c.item(0)["test_file"], "tests/test_add.py")
	engEqual(t, "defeats", c.item(0)["defeats"], "return 0")
	engEqual(t, "history kind", model.Obj(model.List(c.tdd["history"])[0])["kind"], "cycle")
	engEqual(t, "history open", model.Obj(model.List(c.tdd["history"])[0])["open"], true)
	engEqual(t, "events", c.host.events(), []string{"tdd-list", "tdd-red"})
	engEqual(t, "created_tests", c.tdd["created_tests"], []any{"tests/test_add.py"})
	engEqual(t, "current", c.tdd["current"], "T1")
	engEqual(t, "attempts.red", c.attempts("red"), 0)
	engEqual(t, "last_error", c.tdd["last_error"], nil)
}

func TestEngRedRunsTheItemsTierAndNamesTheEvidence(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.mustRed(engAddTest, nil)
	engEqual(t, "runs", len(c.host.runs), 1)
	run := c.lastRun()
	engEqual(t, "tier", run.Tier, "unit")
	engEqual(t, "argv", run.Argv, c.tierArgv("unit"))
	engEqual(t, "evidence name", run.Name, "tdd-001-red.txt")
	engEqual(t, "commit is the snapshot", run.Commit, c.tdd["red_commit"])
}

func TestEngRedAPassingTestIsATautology(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	_, err := c.red(engPassingTest, nil)
	c.wantRefused(err, "red-tautology")
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "events", c.host.events(), []string{"tdd-list", "red-failed"})
	engEqual(t, "attempts.red", c.attempts("red"), 1)
	engEqual(t, "item stays todo", c.item(0)["status"], "todo")
	engEqual(t, "head not moved", c.head(), c.tdd["last_good_commit"])
	engContains(t, "message", c.message(), "tautology: the new test passes, so it proves nothing")
}

func TestEngRedAnErrorThatIsNoAssertionIsRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	_, err := c.red(strings.Replace(engAddTest, "self.assertEqual(add(1, 2), 3)", "raise ValueError('x')", 1), nil)
	c.wantRefused(err, "red-assertion")
	engContains(t, "message", c.message(), "assertion_pattern /AssertionError/")
	engContains(t, "hint to stub", c.message(), "add the smallest stub")
}

func TestEngRedTheFailureMustBeAtTheNamedLastAssertion(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	_, err := c.red(engAddTest, map[string]any{"last_assertion_line": 7})
	c.wantRefused(err, "red-location")
	engContains(t, "message", c.message(), "test_add.py:7")
}

func TestEngRedThePythonTracebackLocationFormIsRecognised(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.mustRed(engAddTest, map[string]any{"last_assertion_line": 8})
	engEqual(t, "last_assertion_line", c.tdd["red"].(map[string]any)["last_assertion_line"], 8)
	engEqual(t, "red.tier", c.tdd["red"].(map[string]any)["tier"], "unit")
}

func TestEngRedTheLocationNeedsTheWholeLineNumber(t *testing.T) {
	t.Parallel()
	// The failure is at line 8: line 80 or 18 is not a match, and neither is a different file.
	for _, line := range []int{80, 18, 0} {
		c := engRedCase(t)
		_, err := c.red(engAddTest, map[string]any{"last_assertion_line": line})
		c.wantRefused(err, "red-location")
	}
	c := engRedCase(t)
	c.w.write("tests/test_other.py", engPassingTest)
	_, err := c.red(engAddTest, map[string]any{"test_file": "tests/test_other.py"})
	c.wantRefused(err, "red-location")
}

func TestEngRedEditingAnExistingTestIsRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.w.write("tests/test_old.py", engOldTest+"    def test_more(self):\n        self.fail()\n")
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-existing-test")
	engContains(t, "message", c.message(), "tests/test_old.py")
}

func TestEngRedDeletingAnExistingTestIsRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	delete(c.w.files, "tests/test_old.py")
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-existing-test")
}

// engStub is n distinct lines of stub code.
func engStub(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "x%d = 1\n", i)
	}
	return b.String()
}

func TestEngRedAStubOverTheLineLimitIsRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.w.write("app.py", engApp+engStub(20))
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-stub")
	engContains(t, "message", c.message(), "red added 20 lines to non-test files; the limit is 10")
}

func TestEngRedAStubOneOverTheLineLimitIsRefusedAndAtItIsFine(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.w.write("app.py", engApp+engStub(11))
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-stub")
	d := engRedCase(t)
	d.w.write("app.py", engApp+engStub(10))
	d.mustRed(engAddTest, nil)
	engEqual(t, "step", d.step(), "green")
}

func TestEngRedATestFileMustHaveChanged(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	_, err := c.eng.Red(c.redArgs("T1", nil))
	c.wantRefused(err, "red-test-file")
	engContains(t, "message", c.message(), "no test file changed")
}

func TestEngRedTheNamedTestFileMustBeAmongTheChangedOnes(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	_, err := c.red(engAddTest, map[string]any{"test_file": "tests/test_elsewhere.py"})
	c.wantRefused(err, "red-test-file")
	engContains(t, "message", c.message(), "not among the changed test files: tests/test_add.py")
}

func TestEngRedNewItemIdTakesTheFirstAddedItem(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.w.write("tests/test_add.py", engAddTest)
	_, err := c.eng.Red(c.redArgs("new", map[string]any{"add_items": engList(engItem("add negatives", 1), engItem("add zero", 0))}))
	if err != nil {
		t.Fatal(err)
	}
	var ids []any
	for _, i := range model.List(c.tdd["items"]) {
		ids = append(ids, model.Obj(i)["id"])
	}
	engEqual(t, "ids", ids, []any{"T1", "T2", "T3"})
	engEqual(t, "current", c.tdd["current"], "T2")
	engEqual(t, "T2 status", c.item(1)["status"], "red")
	engEqual(t, "T3 status", c.item(2)["status"], "todo")
	engEqual(t, "T1 status", c.item(0)["status"], "todo")
}

func TestEngRedNewItemIdNeedsAnAddedItem(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.w.write("tests/test_add.py", engAddTest)
	_, err := c.eng.Red(c.redArgs("new", nil))
	c.wantRefused(err, "red-item")
	engContains(t, "message", c.message(), "item_id 'new' needs a non-empty add_items")
}

func TestEngRedAnUnknownItemIsRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.w.write("tests/test_add.py", engAddTest)
	_, err := c.eng.Red(c.redArgs("T9", nil))
	c.wantRefused(err, "red-item")
	engContains(t, "message", c.message(), "item_id T9 is not an unchecked item (unchecked: T1)")
}

func TestEngRedAnItemThatIsAlreadyRedIsRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.item(0)["status"] = "done"
	c.w.write("tests/test_add.py", engAddTest)
	_, err := c.eng.Red(c.redArgs("T1", nil))
	c.wantRefused(err, "red-item")
	engContains(t, "message", c.message(), "(unchecked: none)")
}

func TestEngRedAnAddedItemOfBadShapeIsRefusedBeforeAnythingRuns(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.w.write("tests/test_add.py", engAddTest)
	_, err := c.eng.Red(c.redArgs("new", map[string]any{"add_items": engList(engItem("  ", 1))}))
	c.wantRefused(err, "red-item")
	engContains(t, "message", c.message(), "item 1 has empty text")
	_, err = c.eng.Red(c.redArgs("new", map[string]any{"add_items": engList(engItem("ok", 9))}))
	c.wantRefused(err, "red-item")
	engContains(t, "message", c.message(), "unknown criterion 9")
	engEqual(t, "no test ran", len(c.host.runs), 0)
}

func TestEngRedNoCheatLeftWithUncheckedItemsIsRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	_, err := c.eng.NoCheatLeft(map[string]any{"reason": "done"})
	c.wantRefused(err, "no-cheat-left")
	engEqual(t, "step", c.step(), "red")
	engContains(t, "message", c.message(), "unchecked items remain (T1)")
}

func TestEngRedNoCheatLeftWithNoUncheckedItemGoesToFinal(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.item(0)["status"] = "done"
	if _, err := c.eng.NoCheatLeft(map[string]any{"reason": "nothing left"}); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "final")
	engEqual(t, "no_cheat", c.tdd["no_cheat"], true)
	engEqual(t, "events", c.host.events(), []string{"tdd-list", "tdd-no-cheat"})
}

func TestEngRedAttemptsPastTheLimitPauseTheRun(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.tdd["attempts"].(map[string]any)["red"] = 3
	msg, err := c.red(engPassingTest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(msg, "paused") {
		t.Fatalf("message %q", msg)
	}
	engEqual(t, "phase", c.run["phase"], "paused")
	engEqual(t, "kind", c.lastEscalation()["kind"], "attempt-limit")
	engEqual(t, "events", c.host.events(), []string{"tdd-list", "red-failed", "human-contact"})
}

func TestEngRedAttemptsAtTheLimitStillReturnAnError(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.tdd["attempts"].(map[string]any)["red"] = 2
	_, err := c.red(engPassingTest, nil)
	c.wantRefused(err, "red-tautology")
	engEqual(t, "attempts", c.attempts("red"), 3)
	engEqual(t, "phase", c.run["phase"], "tdd")
}

func TestEngRedADevilTestMayNotChangeProductionCode(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	engWriteNeg(c, engAddTest)
	c.w.write("app.py", engApp+"# cheat stub\n")
	_, err := c.eng.Red(engDevilArgs(c, "adds negatives", nil))
	c.wantRefused(err, "red-stub")
	engContains(t, "message", c.message(), "current production code")
	engContains(t, "message", c.message(), "app.py")
}

func TestEngRedADevilTestThatPassesOnTheCurrentCodePointsToNoCheatLeft(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	engWriteNeg(c, engPassingTest)
	_, err := c.eng.Red(engDevilArgs(c, "adds negatives", nil))
	c.wantRefused(err, "red-tautology")
	engContains(t, "message", c.message(), "already handles this case")
	engContains(t, "message", c.message(), "no_cheat_left")
	engEqual(t, "no item added", len(model.List(c.tdd["items"])), 1)
}

func TestEngRedADevilTestThatFailsUnaidedIsAccepted(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	engWriteNeg(c, engAddTest)
	if _, err := c.eng.Red(engDevilArgs(c, "adds negatives", nil)); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "green")
	last := model.Obj(model.List(c.tdd["items"])[len(model.List(c.tdd["items"]))-1])
	engEqual(t, "text", last["text"], "adds negatives")
	engEqual(t, "status", last["status"], "red")
	engEqual(t, "test_file", last["test_file"], "tests/test_neg.py")
	engEqual(t, "T1 untouched", c.item(0)["status"], "todo")
}

func TestEngRedAStubIsStillFineForAnUncheckedItem(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.w.write("app.py", engApp+"# stub\n")
	c.mustRed(engAddTest, nil)
	engEqual(t, "step", c.step(), "green")
}

func TestEngRedAPrunedCaseGetsTheClearerMessage(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.tdd["gaps"] = []any{"redundant: Adds  NEGATIVES (same class as adds two numbers)", "ungrounded: nothing"}
	engWriteNeg(c, engPassingTest)
	_, err := c.eng.Red(engDevilArgs(c, "adds negatives", nil))
	c.wantRefused(err, "red-tautology")
	engContains(t, "message", c.message(), "analyzer pruned this as redundant")
	engContains(t, "message", c.message(), "only if the current code fails it")
}

func TestEngRedAnItemThePrunerKeptGetsNoPrunedNote(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.tdd["gaps"] = []any{"redundant: something else (why)"}
	engWriteNeg(c, engPassingTest)
	_, err := c.eng.Red(engDevilArgs(c, "adds negatives", nil))
	c.wantRefused(err, "red-tautology")
	engNotContains(t, "message", c.message(), "pruned")
}

func TestEngRedContextListsThePrunedItems(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	ctx, err := tdd.RedContext(c.run, c.w, nil)
	if err != nil {
		t.Fatal(err)
	}
	engEqual(t, "redundant before", ctx["redundant"], []any{})
	c.tdd["gaps"] = []any{`redundant: 6 -> "Fizz" (same class as 3)`, "ungrounded: null (x)", `redundant: 10 -> "Buzz"`}
	ctx, err = tdd.RedContext(c.run, c.w, nil)
	if err != nil {
		t.Fatal(err)
	}
	engEqual(t, "redundant after", ctx["redundant"], []any{`6 -> "Fizz"`, `10 -> "Buzz"`})
}

func TestEngRedIsRefusedOutsideTheRedStep(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.w.write("tests/test_add.py", engAddTest)
	_, err := c.eng.Red(c.redArgs("T1", nil))
	if err == nil || !strings.Contains(err.Error(), "needs tdd step red") {
		t.Fatalf("err = %v", err)
	}
	engEqual(t, "no test ran", len(c.host.runs), 0)
}

func TestEngRedProtectedAndOutsideTouchesAreRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.run["protected_paths"] = []any{"docs"}
	c.w.write("docs/readme.md", "x\n")
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-protected")
	engContains(t, "message", c.message(), "docs/readme.md")

	d := engRedCase(t)
	d.run["touches"] = []any{"app.py"}
	d.w.write("docs/readme.md", "x\n")
	_, err = d.red(engAddTest, nil)
	d.wantRefused(err, "red-touches")
	engContains(t, "message", d.message(), "docs/readme.md")
	if strings.Contains(d.message(), "tests/test_add.py") {
		t.Errorf("a test file was counted against touches: %s", d.message())
	}
}

// touches limit the production change; the tests red writes are part of every task.
func TestEngRedAcceptsATestOutsideTouches(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.run["touches"] = []any{"app.py"}
	if _, err := c.red(engAddTest, nil); err != nil {
		t.Fatalf("red refused a test outside touches: %v (%s)", err, c.message())
	}
}

func TestEngRedTheRecordedFailureCarriesTheTailAndEvidence(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	_, err := c.red(engAddTest, map[string]any{"last_assertion_line": 7})
	c.wantRefused(err, "red-location")
	last := model.Obj(c.tdd["last_error"])
	engEqual(t, "exit_code", model.Int(last["exit_code"]), 1)
	engContains(t, "tail", c.tail(), "AssertionError: 0 != 3")
	detail := c.host.saves[len(c.host.saves)-1].Detail
	engEqual(t, "event item", detail["item"], "T1")
	engEqual(t, "event check", detail["check"], "red-location")
	engEqual(t, "event attempt", detail["attempt"], 1)
	if detail["evidence"] == nil {
		t.Error("the refusal event holds no evidence of the run")
	}
}

func TestEngRedTextModeCountsFailuresWithTheFailureCountPattern(t *testing.T) {
	t.Parallel()
	two := engAddTest + "\n    def test_two(self):\n        self.assertEqual(add(2, 2), 4)\n"
	c := engRedCase(t)
	_, err := c.red(two, map[string]any{"last_assertion_line": 8})
	c.wantRefused(err, "red-count")
	engContains(t, "message", c.message(), "failure_count_pattern gave 2")

	// With no pattern in the profile the count is not checked.
	d := newEng(t, engOpts{over: map[string]any{"failure_count_pattern": nil}})
	d.mustAnalyze()
	d.mustRed(two, nil)
	engEqual(t, "step", d.step(), "green")
}

func TestEngRedTextModeAFailureCountNoPatternMatchIsRefused(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{over: map[string]any{"failure_count_pattern": `ZZZ=(\d+)`}})
	c.mustAnalyze()
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-count")
	engContains(t, "message", c.message(), "failure_count_pattern gave no match")
}

func TestEngRedTextModePatternsAreMatchedPerLine(t *testing.T) {
	t.Parallel()
	// `^AssertionError` holds only because (?m) lets ^ match at a line start.
	c := newEng(t, engOpts{over: map[string]any{"assertion_pattern": `^AssertionError: 0 != 3$`}})
	c.mustAnalyze()
	c.mustRed(engAddTest, nil)
	engEqual(t, "step", c.step(), "green")
}

func TestEngRedNotRedPatternRefusesAPanicInTextMode(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{over: map[string]any{"test_report": "text", "not_red_pattern": `^ValueError`}})
	c.mustAnalyze()
	// The ValueError output also holds an assertion line from the second test.
	text := engAddTest + "\n    def test_boom(self):\n        raise ValueError('x')\n"
	_, err := c.red(text, nil)
	c.wantRefused(err, "red-not-red")
	engContains(t, "message", c.message(), "not_red_pattern /^ValueError/")
}

func TestEngRedATestFileCreatedByAnEarlierRedMayGrow(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.mustRed(engAddTest, nil)
	c.mustGreen("a + b")
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	c.item(0)["status"] = "done"
	grown := engAddTest + "\n    def test_neg(self):\n        self.assertEqual(add(-1, -1), 0)\n"
	c.w.write("tests/test_add.py", grown)
	args := c.redArgs("new", map[string]any{"add_items": engList(engItem("negatives", 1)), "test_name": "test_neg", "last_assertion_line": 11})
	if _, err := c.eng.Red(args); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "green")
}

func TestEngRedAnExistingTestFileNotCreatedByRedStaysReadOnlyAfterACycle(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.mustRed(engAddTest, nil)
	c.mustGreen("a + b")
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	c.w.write("tests/test_old.py", engOldTest+"# more\n")
	args := c.redArgs("new", map[string]any{"add_items": engList(engItem("negatives", 1)), "test_file": "tests/test_old.py"})
	_, err := c.eng.Red(args)
	c.wantRefused(err, "red-existing-test")
}

func TestEngRedEachStepCountsOneOperation(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	ops := func() int { return model.Int(model.Obj(c.run["budgets"])["ops_used"]) }
	c.mustRed(engAddTest, nil)
	engEqual(t, "after red", ops(), 1)
	_, err := c.eng.Green(c.greenPatch("a - b"))
	c.wantRefused(err, "tests")
	engEqual(t, "after a refused green", ops(), 2)
	c.mustGreen("a + b")
	engEqual(t, "after green", ops(), 3)
}

func TestEngRedADeletedTestThatRedCreatedIsRefused(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.mustRed(engAddTest, nil)
	c.mustGreen("a + b")
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	delete(c.w.files, "tests/test_add.py")
	c.w.write("tests/test_other.py", engAddTest)
	args := c.redArgs("new", map[string]any{"add_items": engList(engItem("negatives", 1)), "test_file": "tests/test_other.py"})
	_, err := c.eng.Red(args)
	c.wantRefused(err, "red-existing-test")
	engContains(t, "message", c.message(), "tests/test_add.py")
}

func TestEngRedIsRefusedWhileTheRunIsStillReady(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.run["phase"] = "ready"
	c.w.write("tests/test_add.py", engAddTest)
	_, err := c.eng.Red(c.redArgs("T1", nil))
	if err == nil || !strings.Contains(err.Error(), "phase 'ready'") {
		t.Fatalf("err = %v", err)
	}
}

func TestEngRedTheTestFilePathIsNormalised(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.mustRed(engAddTest, map[string]any{"test_file": "./tests/../tests/test_add.py"})
	engEqual(t, "recorded test_file", c.item(0)["test_file"], "tests/test_add.py")
}

func TestEngRedTheRefusalTailKeepsTheLastFortyLinesOfTheRun(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	var out strings.Builder
	for i := range 60 {
		fmt.Fprintf(&out, "output line %d\n", i+1)
	}
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 1, Output: out.String()})
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-assertion")
	tail := model.StringList(model.Obj(c.tdd["last_error"])["tail"])
	engEqual(t, "tail length", len(tail), 40)
	engEqual(t, "first", tail[0], "output line 21")
	engEqual(t, "last", tail[39], "output line 60")
}
