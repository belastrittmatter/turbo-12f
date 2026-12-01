package engineer_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
)

func finalContext(t *testing.T) engineer.FinalContext {
	dir := t.TempDir()
	write(t, dir, "src/a.test.ts", "x\n")
	write(t, dir, "src/a.ts", "x\n")
	return engineer.FinalContext{Brief: brief, Worktree: dir, TestGlobs: []string{"**/*.test.ts"}}
}

func TestCheckFinalAcceptsAnAnswerThatNamesRealTestsAndBriefIds(t *testing.T) {
	t.Parallel()
	f, err := engineer.CheckFinal(map[string]any{"summary": " adds it ", "tests": []any{"src/a.test.ts"},
		"requirements": []any{"SLUG-1"}, "scenarios": []any{"slug-1-s1"}}, finalContext(t))
	if err != nil || f.Summary != "adds it" || len(f.Tests) != 1 {
		t.Fatalf("%v %+v", err, f)
	}
}

func TestCheckFinalSaysEverythingThatIsWrongAtOnce(t *testing.T) {
	t.Parallel()
	_, err := engineer.CheckFinal(map[string]any{"summary": "", "tests": []any{"src/a.ts", "../x.test.ts", "src/nope.test.ts"},
		"requirements": []any{"SLUG-1", "SLUG-99"}, "scenarios": []any{}}, finalContext(t))
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"summary must be", "does not match the test globs", "must be a path relative", `"src/nope.test.ts" is not a file`,
		`"SLUG-99" does not appear in the brief`, "scenarios must list the ids"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), `"SLUG-1" does not`) {
		t.Errorf("a real id was refused:\n%v", err)
	}
}

func TestCheckFinalHoldsTheSessionToTheIdsItWasGiven(t *testing.T) {
	t.Parallel()
	c := finalContext(t)
	c.RequirementIDs, c.ScenarioIDs = []string{"SLUG-1", "SLUG-2"}, []string{"SLUG-1-S1"}
	_, err := engineer.CheckFinal(map[string]any{"summary": "s", "tests": []any{"src/a.test.ts"},
		"requirements": []any{"SLUG-1"}, "scenarios": []any{"SLUG-1-S1"}}, c)
	if err == nil || !strings.Contains(err.Error(), `"SLUG-2" is in the brief but no test covers it`) {
		t.Fatalf("%v", err)
	}
}

func TestCheckFinalLetsAPartWithoutScenariosFinishWithNone(t *testing.T) {
	t.Parallel()
	c := finalContext(t)
	c.Brief = "### BLK-REQ-002: overlap warning (time-blocks)\n\nThe planner SHALL warn about overlapping slots.\n\n" +
		"## Plan (Analyzer)\n\nUnit tests only; the E2E scenario belongs to the sibling part t4-3.\n"
	if _, err := engineer.CheckFinal(map[string]any{"summary": "s", "tests": []any{"src/a.test.ts"},
		"requirements": []any{"BLK-REQ-002"}, "scenarios": []any{}}, c); err != nil {
		t.Fatalf("a part with no scenario of its own was refused: %v", err)
	}
	c.Brief += "- Scenario BLK-SC-002, warns on overlap:\n  - Given two slots\n"
	if _, err := engineer.CheckFinal(map[string]any{"summary": "s", "tests": []any{"src/a.test.ts"},
		"requirements": []any{"BLK-REQ-002"}, "scenarios": []any{}}, c); err == nil || !strings.Contains(err.Error(), "scenarios must list the ids") {
		t.Fatalf("a listed scenario was left unclaimed: %v", err)
	}
}

func TestTheFinalSchemaAndHostToolsNameBothTools(t *testing.T) {
	t.Parallel()
	schema := engineer.FinalSchema()
	enum := schema["properties"].(map[string]any)["tool"].(map[string]any)["enum"].([]string)
	if len(enum) != 2 || enum[0] != engineer.ToolDone || enum[1] != engineer.ToolEscalate {
		t.Fatalf("%v", enum)
	}
	tools := engineer.HostTools()
	if len(tools) != 2 || tools[0]["name"] != engineer.ToolDone || tools[1]["name"] != engineer.ToolEscalate {
		t.Fatalf("%v", tools)
	}
}
