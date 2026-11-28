package unit

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

const engTwoTiers = `{"unit":{"command":["go","test","./tests/unit/..."],"globs":["tests/unit/**"]},` +
	`"e2e":{"command":["go","test","./tests/e2e/..."],"globs":["tests/e2e/**"]}}`

func TestEngAnalyzeRefusesAListThatLeavesACriterionUncovered(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	_, err := c.analyze(engItem("adds two numbers", 0))
	c.wantRefused(err, "criteria-coverage")
	engContains(t, "error", err.Error(), "[1]")
	engContains(t, "error", err.Error(), "covered by no item")
	engEqual(t, "items", c.tdd["items"], []any{})
	engEqual(t, "phase", c.run["phase"], "ready")
	engEqual(t, "step", c.step(), "analyzer")
	engEqual(t, "attempts.analyzer", c.attempts("analyzer"), 1)
	engEqual(t, "events", c.host.events(), []string{"tdd-list-failed"})
}

func TestEngAnalyzeAcceptsACoveringListAndAssignsIds(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.mustAnalyze(engItem("adds two numbers", 0), engItem("negatives", 1))
	engEqual(t, "id 1", c.item(0)["id"], "T1")
	engEqual(t, "id 2", c.item(1)["id"], "T2")
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "phase", c.run["phase"], "tdd")
	engEqual(t, "events", c.host.events(), []string{"tdd-list"})
	engEqual(t, "analyzer attempts", c.attempts("analyzer"), 0)
}

func TestEngAnalyzeReviewFixNeedsEveryFindingIdAnswered(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.run["phase"] = "tdd"
	c.tdd["mode"] = "review-fix"
	c.tdd["findings"] = map[string]any{"source": "review", "report": nil, "ids": []any{"F1", "F2"}}
	args := map[string]any{"items": engList(engItem("handles F1 overflow")), "gaps": []any{}, "directives": []any{}}
	_, err := c.eng.Analyze(args)
	c.wantRefused(err, "finding-coverage")
	engContains(t, "error", err.Error(), `['F2']`)
	args["directives"] = []any{"rename helpers (F2)"}
	if _, err := c.eng.Analyze(args); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "directives", c.tdd["directives"], []any{"rename helpers (F2)"})
}

func TestEngAnalyzeReviewFixFindingIdsMatchWholeWordsOnly(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.run["phase"] = "tdd"
	c.tdd["mode"] = "review-fix"
	c.tdd["findings"] = map[string]any{"ids": []any{"F1"}}
	// F10 and F1-2 hold "F1" but do not answer finding F1.
	args := map[string]any{"items": engList(engItem("handles F10 and F1-2")), "gaps": []any{}, "directives": []any{}}
	_, err := c.eng.Analyze(args)
	c.wantRefused(err, "finding-coverage")
	args["items"] = engList(engItem("handles (F1)."))
	if _, err := c.eng.Analyze(args); err != nil {
		t.Fatal(err)
	}
}

func TestEngAnalyzeReviewFixWithNoItemsAndNoDirectivesIsRefused(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.run["phase"] = "tdd"
	c.tdd["mode"] = "review-fix"
	c.tdd["findings"] = map[string]any{"ids": []any{}}
	_, err := c.eng.Analyze(map[string]any{"items": []any{}, "gaps": []any{}, "directives": []any{}})
	c.wantRefused(err, "test-list")
	engContains(t, "error", err.Error(), "list items or give directives")
}

func TestEngAnalyzeInitialModeNeedsAnItem(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	_, err := c.eng.Analyze(map[string]any{"items": []any{}, "gaps": []any{}, "directives": []any{}})
	c.wantRefused(err, "test-list")
	engContains(t, "error", err.Error(), "items is empty")
}

func TestEngAnalyzeIsRefusedOutsideTheAnalyzerStep(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.mustAnalyze()
	_, err := c.analyze()
	if err == nil || !strings.Contains(err.Error(), "needs tdd step analyzer") {
		t.Fatalf("err = %v, want a step refusal", err)
	}
	engEqual(t, "items kept", len(model.List(c.tdd["items"])), 1)
}

func TestEngAnalyzeAttemptLimitPausesTheRun(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.tdd["attempts"].(map[string]any)["analyzer"] = 3
	msg, err := c.analyze(engItem("adds two numbers", 0))
	if err != nil {
		t.Fatalf("a refusal past the limit pauses, it does not fail: %v", err)
	}
	if !strings.HasPrefix(msg, "paused: ") {
		t.Fatalf("message %q does not start with paused", msg)
	}
	engEqual(t, "phase", c.run["phase"], "paused")
	engEqual(t, "escalation kind", c.lastEscalation()["kind"], "attempt-limit")
	engEqual(t, "events", c.host.events(), []string{"tdd-list-failed", "human-contact"})
}

func TestEngAnalyzeKeepsGapsAndDirectives(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	args := c.analyzeArgs(engItem("adds two numbers", 0, 1))
	args["gaps"] = []any{"ungrounded: x (why)"}
	args["directives"] = []any{"  ", "inline the helper"}
	if _, err := c.eng.Analyze(args); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "gaps", c.tdd["gaps"], []any{"ungrounded: x (why)"})
	engEqual(t, "directives drop blanks", c.tdd["directives"], []any{"inline the helper"})
}

// test_red_covers.py

func TestEngAnalyzeRefusesAListMissingACriterion(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	_, err := c.analyze(engItem("named greeting", 0))
	c.wantRefused(err, "criteria-coverage")
	engContains(t, "error", err.Error(), "[1]")
	engContains(t, "error", err.Error(), "covered by no item")
	engEqual(t, "phase", c.run["phase"], "ready")
	engEqual(t, "items", c.tdd["items"], []any{})
}

func TestEngAnalyzeRefusesAnUnknownCriterion(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	_, err := c.analyze(engItem("everything", 0, 1, 7))
	c.wantRefused(err, "test-list")
	engContains(t, "error", err.Error(), "unknown criterion 7")
	engEqual(t, "phase", c.run["phase"], "ready")
	_, err = c.analyze(engItem("everything", 0, 1, -1))
	engContains(t, "negative index", err.Error(), "unknown criterion -1")
}

func TestEngAnalyzeRefusesAnItemWithNoText(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	_, err := c.analyze(engItem("   ", 0, 1))
	c.wantRefused(err, "test-list")
	engContains(t, "error", err.Error(), "item 1 has empty text")
}

func TestEngAnalyzeRecordsTheCriteriaEachItemCovers(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.mustAnalyze(engItem("named greeting", 0), engItem("default greeting", 1, 0))
	var got [][]any
	for _, i := range model.List(c.tdd["items"]) {
		item := model.Obj(i)
		got = append(got, []any{item["id"], item["criteria"], item["status"]})
	}
	engEqual(t, "items", got, [][]any{{"T1", []any{0}, "todo"}, {"T2", []any{1, 0}, "todo"}})
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "phase", c.run["phase"], "tdd")
}

// Tiers.

func TestEngAnalyzeRecordsTheTierOfEachItem(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{tiers: engTwoTiers})
	c.mustAnalyze(engItemIn("unit", "adds", 0), engItemIn("e2e", "adds on disk", 1))
	engEqual(t, "tier 1", c.item(0)["tier"], "unit")
	engEqual(t, "tier 2", c.item(1)["tier"], "e2e")
}

func TestEngAnalyzeRefusesATierTheRunLacks(t *testing.T) {
	t.Parallel()
	for _, tier := range []string{"integration", "e2e", "smoke", ""} {
		c := newEng(t, engOpts{})
		_, err := c.analyze(engItemIn(tier, "adds", 0, 1))
		c.wantRefused(err, "test-list")
		engContains(t, "error for tier "+tier, err.Error(), fmt.Sprintf("item 1 names tier '%s'", tier))
		engContains(t, "error lists the run's tiers", err.Error(), "['unit']")
		engEqual(t, "phase", c.run["phase"], "ready")
	}
}

func TestEngAnalyzeNamesThePositionOfTheItemWithTheBadTier(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{tiers: engTwoTiers})
	_, err := c.analyze(engItemIn("unit", "ok", 0), engItemIn("smoke", "no such tier", 1))
	c.wantRefused(err, "test-list")
	engContains(t, "error", err.Error(), "item 2 names tier 'smoke'")
	engContains(t, "error", err.Error(), "['unit', 'e2e']")
}

func TestEngAnalyzeChecksTheRulesOfTwoUnitsWhenTheRunMayFanOut(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{over: map[string]any{"max_lanes": json.Number("2")}})
	args := c.analyzeArgs(engItem("adds", 0, 1))
	args["units"] = []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}
	_, err := c.eng.Analyze(args)
	c.wantRefused(err, "unit-paths")
}

func TestEngAnalyzeAcceptsOneUnit(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{over: map[string]any{"max_lanes": json.Number("2")}})
	args := c.analyzeArgs(engItem("adds", 0, 1))
	args["units"] = []any{map[string]any{"id": "a"}}
	if _, err := c.eng.Analyze(args); err != nil {
		t.Fatal(err)
	}
}

func TestEngAnalyzeTwoUnitsAreFineWhenTheRunHasOneLane(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{over: map[string]any{"max_lanes": json.Number("1")}})
	args := c.analyzeArgs(engItem("adds", 0, 1))
	args["units"] = []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}
	if _, err := c.eng.Analyze(args); err != nil {
		t.Fatalf("max_lanes 1 does not refuse units: %v", err)
	}
}

func TestEngAnalyzeRefusesItemsThatNameAnUndeclaredUnit(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	item := engItem("adds", 0, 1)
	item["unit"] = "zeta"
	other := engItem("more", 0)
	other["unit"] = "alpha"
	dup := engItem("dup", 0)
	dup["unit"] = "zeta"
	args := c.analyzeArgs(item, other, dup)
	args["units"] = []any{map[string]any{"id": "alpha"}}
	_, err := c.eng.Analyze(args)
	c.wantRefused(err, "unit-items")
	engContains(t, "error", err.Error(), "['zeta']")
}

// tdd_suite_s

func engPrepareSeconds(c *engCase, seconds string) {
	c.run["prepare"] = map[string]any{"unit": map[string]any{"observation": map[string]any{"duration_s": json.Number(seconds)}}}
}

func engUnitItems(n int) []map[string]any {
	items := []map[string]any{engItem("unit item 1", 0, 1)}
	for i := 2; i <= n; i++ {
		items = append(items, engItem(fmt.Sprintf("unit item %d", i), 0))
	}
	return items
}

func TestEngSuiteSecondsReadsPreparesObservationUntilAUnitRunUpdatesIt(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	engEqual(t, "no measure", tdd.SuiteSeconds(c.run), 0.0)
	engPrepareSeconds(c, "4.25")
	engEqual(t, "prepare's observation", tdd.SuiteSeconds(c.run), 4.25)
	c.tdd["unit_suite_s"] = 7.5
	engEqual(t, "a unit run's time wins", tdd.SuiteSeconds(c.run), 7.5)
	c.tdd["unit_suite_s"] = nil
	engEqual(t, "a null measure falls back", tdd.SuiteSeconds(c.run), 4.25)
	c.tdd["unit_suite_s"] = json.Number("3.5")
	engEqual(t, "a stored number", tdd.SuiteSeconds(c.run), 3.5)
}

func TestEngSuiteSecondsIsZeroForARunWithoutPrepareOrTdd(t *testing.T) {
	t.Parallel()
	engEqual(t, "empty run", tdd.SuiteSeconds(model.Run{}), 0.0)
}

func TestEngAnalyzeAcceptsTheSuiteBudgetExactlyAtTheLimit(t *testing.T) {
	t.Parallel()
	cases := []struct {
		suite string
		items int
	}{{"9.5", 5}, {"9.7", 3}, {"0", 100}}
	for _, tc := range cases {
		c := newEng(t, engOpts{})
		engPrepareSeconds(c, tc.suite)
		if _, err := c.analyze(engUnitItems(tc.items)...); err != nil {
			t.Errorf("suite %ss + %d unit items: %v", tc.suite, tc.items, err)
		}
	}
}

func TestEngAnalyzeAFullSuiteTakesAListWithNoUnitItem(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{tiers: engTwoTiers})
	engPrepareSeconds(c, "10")
	c.mustAnalyze(engItemIn("e2e", "needs disk", 0, 1))
}

func TestEngAnalyzeRefusesTheSuiteBudgetJustOverTheLimit(t *testing.T) {
	t.Parallel()
	cases := []struct {
		suite string
		items int
	}{{"9.5", 6}, {"9.7", 4}, {"9.95", 1}, {"10.1", 1}, {"0", 101}}
	for _, tc := range cases {
		c := newEng(t, engOpts{})
		engPrepareSeconds(c, tc.suite)
		_, err := c.analyze(engUnitItems(tc.items)...)
		c.wantRefused(err, "suite-budget")
		engContains(t, "message", err.Error(), fmt.Sprintf("%d unit items would pass the 10s limit", tc.items))
		engEqual(t, "phase", c.run["phase"], "ready")
		engEqual(t, "items", c.tdd["items"], []any{})
	}
}

func TestEngAnalyzeSuiteBudgetMessageShowsTheArithmetic(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	engPrepareSeconds(c, "9.5")
	_, err := c.analyze(engUnitItems(6)...)
	engContains(t, "message", err.Error(), "the unit tier takes 9.5s and each new unit item adds about 0.1s")
	engContains(t, "message", err.Error(), "(9.5s + 0.6s = 10.1s)")
	engContains(t, "message", err.Error(), "e2e tier")
}

func TestEngAnalyzeE2EItemsDoNotCountAgainstTheSuite(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{tiers: engTwoTiers})
	engPrepareSeconds(c, "9.95")
	// One unit item over the limit is refused ...
	_, err := c.analyze(engItemIn("unit", "u1", 0, 1))
	c.wantRefused(err, "suite-budget")
	// ... but any number of e2e items is not.
	c.mustAnalyze(engItemIn("e2e", "e1", 0, 1), engItemIn("e2e", "e2", 0),
		engItemIn("e2e", "e3", 1), engItemIn("e2e", "e4", 1))
}

func TestEngAnalyzeOnlyTheUnitItemsOfAMixedListCount(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{tiers: engTwoTiers})
	engPrepareSeconds(c, "9.8")
	items := []map[string]any{engItemIn("e2e", "e1", 0, 1), engItemIn("e2e", "e2", 1)}
	items = append(items, engItemIn("unit", "u1", 0), engItemIn("unit", "u2", 0))
	c.mustAnalyze(items...)
	c2 := newEng(t, engOpts{tiers: engTwoTiers})
	engPrepareSeconds(c2, "9.8")
	_, err := c2.analyze(append(items, engItemIn("unit", "u3", 0))...)
	c2.wantRefused(err, "suite-budget")
	engContains(t, "three unit items", err.Error(), "3 unit items")
}

func TestEngAnalyzeSuiteBudgetUsesTheLatestUnitRun(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	engPrepareSeconds(c, "1.0")
	c.tdd["unit_suite_s"] = 9.95
	_, err := c.analyze(engUnitItems(1)...)
	c.wantRefused(err, "suite-budget")
	engContains(t, "message", err.Error(), "the unit tier takes 9.9s")
}

func TestEngSuiteBudgetProblemRoundsTheMeasureToTheMillisecond(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		suite float64
		items int
		ok    bool
	}{
		{9.5, 5, true}, {9.7, 3, true}, {9.5, 6, false}, {9.7, 4, false}, {10, 0, true},
		{10.0004, 0, true}, {10.0006, 0, false}, {0, 100, true}, {0, 101, false},
	} {
		got := tdd.SuiteBudgetProblem(tc.suite, tc.items)
		if (got == "") != tc.ok {
			t.Errorf("SuiteBudgetProblem(%v, %d) = %q, want ok=%v", tc.suite, tc.items, got, tc.ok)
		}
	}
}

func TestEngAnalyzeSuiteBudgetRefusalPausesAtTheAttemptLimit(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	engPrepareSeconds(c, "9.95")
	c.tdd["attempts"].(map[string]any)["analyzer"] = 3
	msg, err := c.analyze(engUnitItems(1)...)
	if err != nil || !strings.HasPrefix(msg, "paused: ") {
		t.Fatalf("msg %q err %v, want a pause", msg, err)
	}
	engEqual(t, "phase", c.run["phase"], "paused")
	engEqual(t, "last check", model.Str(model.Obj(c.tdd["last_error"])["check"]), "suite-budget")
}

func TestEngAnalyzeReviewFixWithOnlyDirectivesGoesStraightToRefactor(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	c.run["phase"] = "tdd"
	c.tdd["mode"] = "review-fix"
	c.tdd["findings"] = map[string]any{"ids": []any{"F1"}}
	args := map[string]any{"items": []any{}, "gaps": []any{}, "directives": []any{"rename helpers (F1)"}}
	if _, err := c.eng.Analyze(args); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "refactor")
	engEqual(t, "phase", c.run["phase"], "tdd")
}

func TestEngAnalyzeAnInitialListMovesTheRunFromReadyToTdd(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	engEqual(t, "before", c.run["phase"], "ready")
	c.mustAnalyze()
	engEqual(t, "after", c.run["phase"], "tdd")
	engEqual(t, "no_cheat", c.tdd["no_cheat"], false)
	engEqual(t, "current", c.tdd["current"], nil)
}

func TestEngAnalyzeAnIndexJustPastTheLastCriterionIsUnknown(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{})
	_, err := c.analyze(engItem("everything", 0, 1, 2))
	c.wantRefused(err, "test-list")
	engContains(t, "error", err.Error(), "unknown criterion 2; criteria are 0..1")
}

func TestEngAnalyzeIsRefusedInAPhaseThatIsNeitherReadyNorTdd(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"paused", "qc", "local-verified", "stopped"} {
		c := newEng(t, engOpts{})
		c.run["phase"] = phase
		_, err := c.analyze()
		if err == nil || !strings.Contains(err.Error(), "the run is in phase '"+phase+"'") {
			t.Errorf("phase %s: err = %v", phase, err)
		}
		engEqual(t, "items", len(model.List(c.tdd["items"])), 0)
	}
}
