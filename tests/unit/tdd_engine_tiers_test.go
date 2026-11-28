package unit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// Tier tests: a run with unit and e2e tiers. Each tier runs the Python test files of
// its own directory, so an e2e test fails only when the e2e command runs it.

var engTierDirs = map[string]string{"unit": "tests/unit/", "e2e": "tests/e2e/"}

func engTierCase(t *testing.T) *engCase {
	t.Helper()
	return newEng(t, engOpts{
		tiers: engTwoTiers,
		files: map[string]string{"app.py": engApp, "tests/unit/test_old.py": engOldTest},
		tests: engByTier(engTierDirs),
	})
}

// engTierItemCase is a case whose list is one item of the tier.
func engTierItemCase(t *testing.T, tier string) *engCase {
	t.Helper()
	c := engTierCase(t)
	c.mustAnalyze(engItemIn(tier, "adds in "+tier, 0, 1))
	return c
}

func (c *engCase) redIn(tier string) (string, error) {
	c.w.write("tests/"+tier+"/test_add.py", engAddTest)
	return c.eng.Red(c.redArgs("T1", map[string]any{"test_file": "tests/" + tier + "/test_add.py"}))
}

func (c *engCase) tiersRun() []string {
	var tiers []string
	for _, r := range c.host.runs {
		tiers = append(tiers, r.Tier)
	}
	return tiers
}

func TestEngTiersAnE2EItemIsProvenRedByTheE2ECommand(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "tiers run", c.tiersRun(), []string{"e2e"})
	run := c.lastRun()
	engEqual(t, "argv", run.Argv, []string{"go", "test", "./tests/e2e/..."})
	engEqual(t, "evidence", run.Name, "tdd-001-red.txt")
	engEqual(t, "red.tier", model.Obj(c.tdd["red"])["tier"], "e2e")
	engEqual(t, "step", c.step(), "green")
	if c.tdd["unit_suite_s"] != nil {
		t.Errorf("an e2e run set unit_suite_s = %v", c.tdd["unit_suite_s"])
	}
}
func TestEngTiersAUnitItemIsProvenRedByTheUnitCommandOnly(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "unit")
	if _, err := c.redIn("unit"); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "tiers run", c.tiersRun(), []string{"unit"})
	engEqual(t, "argv", c.lastRun().Argv, []string{"go", "test", "./tests/unit/..."})
}

func TestEngTiersTheItemsTierDecidesWhichRunMustFail(t *testing.T) {
	t.Parallel()
	// Only the e2e tier sees the failing file; the unit tier (not run) would pass it.
	c := engTierItemCase(t, "e2e")
	c.override = func(tier string) (tdd.Outcome, bool) {
		if tier == "unit" {
			return failing("AssertionError: unit tier must not be asked\n"), true
		}
		return tdd.Outcome{}, false
	}
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatalf("red asked the unit tier: %v", err)
	}
}

func TestEngTiersATestThatPassesInItsOwnTierIsATautology(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	// The unit tier would fail this file, the e2e tier passes it: the item is not red.
	c.override = func(tier string) (tdd.Outcome, bool) {
		if tier == "e2e" {
			return passing(), true
		}
		return tdd.Outcome{}, false
	}
	_, err := c.redIn("e2e")
	c.wantRefused(err, "red-tautology")
}

func TestEngTiersTheTestFileMustMatchTheGlobsOfTheItemsTier(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ item, dir string }{
		{"e2e", "unit"}, {"unit", "e2e"},
	} {
		c := engTierItemCase(t, tc.item)
		c.w.write("tests/"+tc.dir+"/test_add.py", engAddTest)
		_, err := c.eng.Red(c.redArgs("T1", map[string]any{"test_file": "tests/" + tc.dir + "/test_add.py"}))
		c.wantRefused(err, "red-test-file")
		engContains(t, "message", c.message(), "does not match the globs of the "+tc.item+" tier")
		engContains(t, "message", c.message(), "tests/"+tc.item+"/**")
		engEqual(t, "no test ran", len(c.host.runs), 0)
	}
}

func TestEngTiersAddItemsCarryTheirTier(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "unit")
	c.w.write("tests/e2e/test_add.py", engAddTest)
	args := c.redArgs("new", map[string]any{
		"test_file": "tests/e2e/test_add.py",
		"add_items": engList(engItemIn("e2e", "adds on disk", 1), engItemIn("e2e", "adds end to end", 0)),
	})
	if _, err := c.eng.Red(args); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "added tier 1", c.item(1)["tier"], "e2e")
	engEqual(t, "added tier 2", c.item(2)["tier"], "e2e")
	engEqual(t, "tiers run", c.tiersRun(), []string{"e2e"})
	engEqual(t, "current", c.tdd["current"], "T2")
}

func TestEngTiersAnAddedItemMustFitTheTierOfItsTestFile(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "unit")
	c.w.write("tests/unit/test_add.py", engAddTest)
	args := c.redArgs("new", map[string]any{
		"test_file": "tests/unit/test_add.py", "add_items": engList(engItemIn("e2e", "adds on disk", 1))})
	_, err := c.eng.Red(args)
	c.wantRefused(err, "red-test-file")
}

func TestEngTiersAnAddedItemOfATierTheRunLacksIsRefused(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{tiers: engTwoTiers, files: map[string]string{"app.py": engApp, "tests/unit/test_old.py": engOldTest},
		tests: engByTier(engTierDirs)})
	c.mustAnalyze(engItemIn("unit", "adds", 0, 1))
	c.w.write("tests/e2e/test_add.py", engAddTest)
	args := c.redArgs("new", map[string]any{
		"test_file": "tests/e2e/test_add.py", "add_items": engList(engItemIn("smoke", "adds end to end", 1))})
	_, err := c.eng.Red(args)
	c.wantRefused(err, "red-item")
	engContains(t, "message", c.message(), "item 1 names tier 'smoke'")
	engContains(t, "message", c.message(), "['unit', 'e2e']")
	engEqual(t, "no test ran", len(c.host.runs), 0)
}

func TestEngTiersARunWithOnlyTheUnitTierHasNoE2ETierToRun(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.mustAnalyze()
	c.w.write("tests/test_add.py", engAddTest)
	args := c.redArgs("new", map[string]any{"add_items": engList(engItemIn("e2e", "adds on disk", 1))})
	_, err := c.eng.Red(args)
	c.wantRefused(err, "red-item")
	engEqual(t, "no test ran", len(c.host.runs), 0)
}

func TestEngTiersGreenRunsTheItemsTierToo(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	before := len(c.host.runs)
	c.mustGreen("a + b")
	runs := c.host.runs[before:]
	engEqual(t, "tiers", []string{runs[0].Tier, runs[1].Tier}, []string{"unit", "e2e"})
	engEqual(t, "run count", len(runs), 2)
	engEqual(t, "argv", runs[1].Argv, []string{"go", "test", "./tests/e2e/..."})
	if !strings.HasSuffix(runs[0].Name, "-green-tests.txt") || !strings.HasSuffix(runs[1].Name, "-green-tests-e2e.txt") {
		t.Errorf("evidence names %q, %q", runs[0].Name, runs[1].Name)
	}
	entry := model.Obj(model.List(c.tdd["history"])[0])
	if entry["green_tier"] == nil || entry["green_tests"] == nil {
		t.Errorf("history entry %v lacks green_tier or green_tests", entry)
	}
	engEqual(t, "item", c.item(0)["status"], "done")
	engEqual(t, "step", c.step(), "refactor")
}

func TestEngTiersAUnitItemsGreenRunsTheUnitTierOnly(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "unit")
	if _, err := c.redIn("unit"); err != nil {
		t.Fatal(err)
	}
	before := len(c.host.runs)
	c.mustGreen("a + b")
	engEqual(t, "tiers", c.tiersRun()[before:], []string{"unit"})
	entry := model.Obj(model.List(c.tdd["history"])[0])
	if _, ok := entry["green_tier"]; ok {
		t.Errorf("a unit item's cycle holds green_tier: %v", entry["green_tier"])
	}
}

func TestEngTiersAFailingE2ERunRefusesGreen(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	red := model.Str(c.tdd["red_commit"])
	before := len(c.host.runs)
	// a - b passes the unit tier (no unit test) and fails the e2e test.
	_, err := c.eng.Green(c.greenPatch("a - b"))
	c.wantRefused(err, "tests")
	engEqual(t, "tiers", c.tiersRun()[before:], []string{"unit", "e2e"})
	engEqual(t, "head", c.head(), red)
	engEqual(t, "clean", c.clean(), true)
	engEqual(t, "attempts", c.attempts("green"), 1)
	engEqual(t, "step", c.step(), "green")
	engContains(t, "tail", c.tail(), "AssertionError: -1 != 3")
	engNotContains(t, "tail", c.tail(), "test_add")
	engNotContains(t, "tail", c.tail(), "tests/e2e")
	engEqual(t, "item", c.item(0)["status"], "red")
}

func TestEngTiersAFailingUnitRunStopsGreenBeforeTheItemsTier(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	c.override = func(tier string) (tdd.Outcome, bool) {
		if tier == "unit" {
			return failing("AssertionError: 1 != 2\n"), true
		}
		return tdd.Outcome{}, false
	}
	before := len(c.host.runs)
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "tests")
	engEqual(t, "tiers", c.tiersRun()[before:], []string{"unit"})
}

func TestEngTiersRefactorAndFinalRunTheUnitTierOnly(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	c.mustGreen("a + b")
	before := len(c.host.runs)
	patch := patchOf(map[string]string{"app.py": "def add(a, b):\n    # sum\n    return a + b\n"})
	if _, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, patch); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "refactor tiers", c.tiersRun()[before:], []string{"unit"})
	if _, err := c.eng.NoCheatLeft(map[string]any{"reason": "done"}); err != nil {
		t.Fatal(err)
	}
	before = len(c.host.runs)
	if _, err := c.eng.Final(); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "final tiers", c.tiersRun()[before:], []string{"unit"})
}

func TestEngTiersAnE2EItemFinishesTheLoop(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	c.mustGreen("a + b")
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.eng.NoCheatLeft(map[string]any{"reason": "done"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.eng.Final(); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "phase", c.run["phase"], "qc")
}

func TestEngTiersAUnitItemAfterAnE2EOneRunsTheUnitTierOnly(t *testing.T) {
	t.Parallel()
	c := engTierCase(t)
	c.mustAnalyze(engItemIn("e2e", "disk", 0), engItemIn("unit", "plain", 1))
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	c.mustGreen("a + b")
	if _, err := c.eng.Refactor(map[string]any{"summary": "none", "changed": false}, ""); err != nil {
		t.Fatal(err)
	}
	c.w.write("tests/unit/test_two.py", strings.Replace(engSecondTest, ", 4)", ", 5)", 1))
	args := c.redArgs("T2", map[string]any{"test_file": "tests/unit/test_two.py", "test_name": "test_add2"})
	if _, err := c.eng.Red(args); err != nil {
		t.Fatal(err)
	}
	before := len(c.host.runs)
	c.mustGreen("5")
	engEqual(t, "tiers", c.tiersRun()[before:], []string{"unit"})
}

// Slow, timed out and failed builds.

func engOutcomeFor(tier string, out tdd.Outcome) func(string) (tdd.Outcome, bool) {
	return func(got string) (tdd.Outcome, bool) { return out, got == tier }
}

func engSlow() tdd.Outcome {
	return tdd.Outcome{ExitCode: 0, Slow: true, DurationS: 10.4}
}

func TestEngSlowRedIsRefusedAndCostsAnAttempt(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.override = engOutcomeFor("unit", engSlow())
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-slow")
	engEqual(t, "attempts.red", c.attempts("red"), 1)
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "events", c.host.events(), []string{"tdd-list", "red-failed"})
	engContains(t, "message", c.message(), "the unit tier ran past its limit of 10s (it took 10.4s)")
	engEqual(t, "head not moved", c.head(), c.tdd["last_good_commit"])
	engEqual(t, "item", c.item(0)["status"], "todo")
}

func TestEngSlowRedCheckComesBeforeTheOutputChecks(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	// A run past the limit that also failed with an exception: slow is the verdict.
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 1, Slow: true, Output: "ValueError: x\n", DurationS: 12})
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-slow")
}

func TestEngSlowRedKilledAtTheLimitSaysSo(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: -9, Slow: true, TimedOut: true, DurationS: 10})
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-slow")
	engContains(t, "message", c.message(), "it was killed at the limit")
}

func TestEngSlowRedOfAnE2EItemNamesTheE2ELimit(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	c.override = engOutcomeFor("e2e", tdd.Outcome{ExitCode: 1, Slow: true, DurationS: 11.2})
	_, err := c.redIn("e2e")
	c.wantRefused(err, "red-slow")
	engContains(t, "message", c.message(), "the e2e tier ran past its limit of 10s (it took 11.2s)")
}

func TestEngSlowRedAttemptLimitPausesTheRun(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.override = engOutcomeFor("unit", engSlow())
	c.tdd["attempts"].(map[string]any)["red"] = 3
	msg, err := c.red(engAddTest, nil)
	if err != nil || !strings.HasPrefix(msg, "paused") {
		t.Fatalf("msg %q err %v", msg, err)
	}
	engEqual(t, "phase", c.run["phase"], "paused")
	engEqual(t, "kind", c.lastEscalation()["kind"], "attempt-limit")
	engEqual(t, "last check", model.Obj(c.tdd["last_error"])["check"], "red-slow")
}

func TestEngSlowGreenIsRefusedRolledBackAndCostsAnAttempt(t *testing.T) {
	t.Parallel()
	c, red := engGreenCase(t)
	c.override = engOutcomeFor("unit", engSlow())
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "green-slow")
	engEqual(t, "attempts", c.attempts("green"), 1)
	engEqual(t, "head", c.head(), red)
	engEqual(t, "clean", c.clean(), true)
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "tail", model.StringList(model.Obj(c.tdd["last_error"])["tail"]),
		[]string{"the unit tier ran past its limit of 10s (it took 10.4s)"})
	engContains(t, "message", c.message(), "the unit tier ran past its limit of 10s on the green commit")
	engEqual(t, "events", c.host.events()[len(c.host.events())-1], "tdd-green-failed")
	engEqual(t, "item", c.item(0)["status"], "red")
	engEqual(t, "evidence kept in the event", c.host.saves[len(c.host.saves)-1].Detail["check"], "green-slow")
}

func TestEngSlowGreenAttemptLimitPausesTheRun(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	c.override = engOutcomeFor("unit", engSlow())
	c.tdd["attempts"].(map[string]any)["green"] = 3
	msg, err := c.eng.Green(c.greenPatch("a + b"))
	if err != nil || !strings.HasPrefix(msg, "paused") {
		t.Fatalf("msg %q err %v", msg, err)
	}
	engEqual(t, "phase", c.run["phase"], "paused")
	engEqual(t, "kind", c.lastEscalation()["kind"], "attempt-limit")
	engEqual(t, "head rolled back", c.head(), c.tdd["red_commit"])
}

func TestEngSlowGreenOnTheItemsTierRefusesToo(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	c.override = engOutcomeFor("e2e", tdd.Outcome{ExitCode: 0, Slow: true, DurationS: 11})
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "green-slow")
	engEqual(t, "head", c.head(), c.tdd["red_commit"])
}

func TestEngSlowGreenOnTheE2ETierNamesTheE2ELimit(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	c.override = engOutcomeFor("e2e", tdd.Outcome{ExitCode: 0, Slow: true, DurationS: 11})
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "green-slow")
	engContains(t, "message", c.message(), "e2e tier ran past its limit of 10s")
	engNotContains(t, "message", c.message(), "unit tier")
}

func TestEngSlowRefactorIsRefusedRolledBackAndCostsAnAttempt(t *testing.T) {
	t.Parallel()
	c, green := engRefactorCase(t)
	c.override = engOutcomeFor("unit", engSlow())
	patch := patchOf(map[string]string{"app.py": "def add(a, b):\n    # sum\n    return a + b\n"})
	_, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, patch)
	c.wantRefused(err, "refactor-slow")
	engEqual(t, "attempts", c.attempts("refactor"), 1)
	engEqual(t, "head", c.head(), green)
	engEqual(t, "clean", c.clean(), true)
	engEqual(t, "step", c.step(), "refactor")
	engEqual(t, "tail", model.StringList(model.Obj(c.tdd["last_error"])["tail"]),
		[]string{"the unit tier ran past its limit after your refactor"})
	engEqual(t, "event", c.host.events()[len(c.host.events())-1], "tdd-refactor-failed")
	engEqual(t, "cycle not counted", c.tdd["cycle"], 0)
}

func TestEngSlowRefactorAttemptLimitPausesTheRun(t *testing.T) {
	t.Parallel()
	c, _ := engRefactorCase(t)
	c.override = engOutcomeFor("unit", engSlow())
	c.tdd["attempts"].(map[string]any)["refactor"] = 3
	patch := patchOf(map[string]string{"app.py": "def add(a, b):\n    # sum\n    return a + b\n"})
	msg, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, patch)
	if err != nil || !strings.HasPrefix(msg, "paused") {
		t.Fatalf("msg %q err %v", msg, err)
	}
	engEqual(t, "phase", c.run["phase"], "paused")
	engEqual(t, "kind", c.lastEscalation()["kind"], "attempt-limit")
}

func TestEngSlowFinalGoesBackToGreenAndCostsAnAttempt(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.override = engOutcomeFor("unit", engSlow())
	_, err := c.eng.Final()
	c.wantRefused(err, "final-slow")
	engEqual(t, "attempts.green", c.attempts("green"), 1)
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "phase", c.run["phase"], "tdd")
	engEqual(t, "candidate", c.run["candidate"], nil)
	engEqual(t, "event", c.host.events()[len(c.host.events())-1], "tdd-final-failed")
	engContains(t, "message", c.message(), "the unit tier ran past its limit of 10s on the tip")
	engEqual(t, "no final record", c.tdd["final"], nil)
}

func TestEngSlowFinalAttemptLimitPausesTheRun(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.override = engOutcomeFor("unit", engSlow())
	c.tdd["attempts"].(map[string]any)["green"] = 3
	msg, err := c.eng.Final()
	if err != nil || !strings.HasPrefix(msg, "paused") {
		t.Fatalf("msg %q err %v", msg, err)
	}
	engEqual(t, "phase", c.run["phase"], "paused")
	engEqual(t, "kind", c.lastEscalation()["kind"], "attempt-limit")
	engEqual(t, "last check", model.Obj(c.tdd["last_error"])["check"], "final-slow")
}

func TestEngSlowAFinishedRunPastTheLimitIsNotAPass(t *testing.T) {
	t.Parallel()
	// Exit code 0 but Slow: the unit tier ran too long, so the run must not pass.
	c, _ := engGreenCase(t)
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 0, Slow: true, DurationS: 10.01})
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "green-slow")
	engEqual(t, "step", c.step(), "green")
}

func TestEngBuildFailureInRedIsRefusedBeforeTheTestsAreRead(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 2, BuildFailed: true, Output: "app.py:2: undefined: x\n"})
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-build")
	engContains(t, "message", c.message(), "test_build_command failed (exit 2)")
	engEqual(t, "attempts", c.attempts("red"), 1)
	engEqual(t, "step", c.step(), "red")
	engContains(t, "tail", c.tail(), "app.py:2: undefined: x")
}

func TestEngBuildFailureInGreenRollsBackWithoutTestPaths(t *testing.T) {
	t.Parallel()
	c, red := engGreenCase(t)
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 2, BuildFailed: true,
		Output: "# app\ntests/test_add.py:3: imported and not used\napp.py:2: undefined: x\n"})
	_, err := c.eng.Green(c.greenPatch("x"))
	c.wantRefused(err, "build")
	engEqual(t, "head", c.head(), red)
	engEqual(t, "clean", c.clean(), true)
	engEqual(t, "attempts", c.attempts("green"), 1)
	engContains(t, "tail", c.tail(), "app.py:2: undefined: x")
	engNotContains(t, "tail", c.tail(), "test_add")
	engEqual(t, "message", c.message(), "test_build_command failed on the green commit")
}

func TestEngBuildFailureInRefactorRollsBackWithTheRefactorHead(t *testing.T) {
	t.Parallel()
	c, green := engRefactorCase(t)
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 2, BuildFailed: true, Output: "app.py:2: undefined: x\n"})
	_, err := c.eng.Refactor(map[string]any{"summary": "x", "changed": true}, c.greenPatch("x"))
	c.wantRefused(err, "build")
	engEqual(t, "head", c.head(), green)
	engEqual(t, "tail", model.StringList(model.Obj(c.tdd["last_error"])["tail"]),
		[]string{"red tests or lint failed after your refactor", "app.py:2: undefined: x"})
}

func TestEngBuildFailureInFinalGoesBackToGreen(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 2, BuildFailed: true, Output: "app.py:2: undefined: x\n"})
	_, err := c.eng.Final()
	c.wantRefused(err, "build")
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "attempts.green", c.attempts("green"), 1)
}

func TestEngBuildFailureIsNotATimeOfTheUnitTier(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.override = engOutcomeFor("unit", tdd.Outcome{ExitCode: 2, BuildFailed: true, DurationS: 3})
	_, _ = c.red(engAddTest, nil)
	if c.tdd["unit_suite_s"] != nil {
		t.Errorf("unit_suite_s = %v after a failed build, want it unset", c.tdd["unit_suite_s"])
	}
}

func TestEngE2ETimeoutInRedIsRefused(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	c.override = engOutcomeFor("e2e", tdd.Outcome{ExitCode: -9, TimedOut: true, DurationS: 1800})
	_, err := c.redIn("e2e")
	c.wantRefused(err, "red-timeout")
	engContains(t, "message", c.message(), "timed out")
	engEqual(t, "attempts", c.attempts("red"), 1)
	engEqual(t, "step", c.step(), "red")
}

func TestEngTimeoutWithoutSlowInGreenIsATestFailure(t *testing.T) {
	t.Parallel()
	c := engTierItemCase(t, "e2e")
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	c.override = engOutcomeFor("e2e", tdd.Outcome{ExitCode: -9, TimedOut: true, DurationS: 1800})
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "tests")
	engEqual(t, "head", c.head(), c.tdd["red_commit"])
}

// tdd_suite_s: the latest unit run's time.

func TestEngSuiteSecondsIsTheLatestUnitRunsTime(t *testing.T) {
	t.Parallel()
	c := engRedCase(t)
	c.run["prepare"] = map[string]any{"unit": map[string]any{"observation": map[string]any{"duration_s": json.Number("1.5")}}}
	engEqual(t, "from prepare", tdd.SuiteSeconds(c.run), 1.5)
	// Even a refused red run is the latest measure of the unit tier.
	c.override = engOutcomeFor("unit", tdd.Outcome{DurationS: 6.25})
	_, err := c.red(engAddTest, nil)
	c.wantRefused(err, "red-tautology")
	engEqual(t, "after a red run", tdd.SuiteSeconds(c.run), 6.25)
	c.override = engOutcomeFor("unit", tdd.Outcome{DurationS: 3.5})
	_, err = c.red(engAddTest, nil)
	c.wantRefused(err, "red-tautology")
	engEqual(t, "after the next run", tdd.SuiteSeconds(c.run), 3.5)
}

func TestEngSuiteSecondsFollowsEachUnitRunOfTheLoop(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{tiers: engTwoTiers, files: map[string]string{"app.py": engApp, "tests/unit/test_old.py": engOldTest},
		tests: func(files map[string]string, tier string, argv []string) tdd.Outcome {
			out := engByTier(engTierDirs)(files, tier, argv)
			out.DurationS = map[string]float64{"unit": 2.5, "e2e": 15}[tier]
			return out
		}})
	c.mustAnalyze(engItemIn("e2e", "disk", 0, 1))
	if _, err := c.redIn("e2e"); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "an e2e run is not the unit tier's time", tdd.SuiteSeconds(c.run), 0.0)
	c.mustGreen("a + b")
	engEqual(t, "green's unit run", tdd.SuiteSeconds(c.run), 2.5)
	engEqual(t, "stored", c.tdd["unit_suite_s"], 2.5)
}
