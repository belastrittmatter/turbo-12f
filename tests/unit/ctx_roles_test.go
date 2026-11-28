package unit

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

var ctxRoles = []string{"analyzer", "red", "green", "refactor", "reviewer-bugs", "reviewer-quality"}

func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// withoutWorktree is the context as text with the worktree path taken out, since the path holds the test's name.
func withoutWorktree(t *testing.T, context map[string]any) string {
	t.Helper()
	rest := map[string]any{}
	for k, v := range context {
		if k != "worktree" {
			rest[k] = v
		}
	}
	data, err := json.Marshal(rest)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEveryContextCarriesWhatTheHostNeeds(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	for _, role := range ctxRoles {
		_, context := a.context(role)
		if context["role"] != role {
			t.Errorf("%s: role %v", role, context["role"])
		}
		if got := toJSON(t, context["test_globs"]); got != `["tests/**"]` {
			t.Errorf("%s: test_globs %s", role, got)
		}
		if got := toJSON(t, context["protected_paths"]); got != `[]` {
			t.Errorf("%s: protected_paths %s", role, got)
		}
		if got := toJSON(t, context["human_responses"]); got != `[]` {
			t.Errorf("%s: human_responses %s", role, got)
		}
		if tools, _ := context["tools"].([]any); len(tools) == 0 || toolNames(context)[len(tools)-1] != "escalate" {
			t.Errorf("%s: tools %v", role, context["tools"])
		}
		if context["worktree"] != a.worktree {
			t.Errorf("%s: worktree %v, want %s", role, context["worktree"], a.worktree)
		}
		if _, ok := context["budgets"].(map[string]any); !ok {
			t.Errorf("%s: budgets %v", role, context["budgets"])
		}
	}
}

func TestContextBudgetsAreWhatTheRunHasLeft(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"op_limit": 40, "repair_cap": 2, "time_limit_s": 600}})
	a.analyze().ok(t)
	_, context := a.context("red")
	budgets := model.Obj(context["budgets"])
	if model.Int(budgets["ops_left"]) != 39 {
		t.Errorf("ops_left %v, want 39 (40 minus the analyzer's)", budgets["ops_left"])
	}
	if fmt.Sprint(budgets["repairs_left"]) != "2" {
		t.Errorf("repairs_left %v", budgets["repairs_left"])
	}
	if left := model.Int(budgets["time_left_s"]); left < 590 || left > 600 {
		t.Errorf("time_left_s %d, want about 600", left)
	}
}

func TestAnalyzerContext(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	_, context := a.context("analyzer")
	if context["mode"] != "initial" {
		t.Errorf("mode %v", context["mode"])
	}
	if got := toJSON(t, context["criteria"]); got != toJSON(t, []string{actCriteria0, actCriteria1}) {
		t.Errorf("criteria %s", got)
	}
	if !slices.Contains(model.StringList(context["files"]), "app.py") {
		t.Errorf("files %v", context["files"])
	}
	if context["last_error"] != nil || context["findings"] != nil {
		t.Errorf("last_error %v findings %v, want both null", context["last_error"], context["findings"])
	}
	if got := toolNames(context); !reflect.DeepEqual(got, []string{"test_list_ready", "escalate"}) {
		t.Errorf("tools %v", got)
	}
	if context["items"] == nil || len(context["items"].([]any)) != 0 {
		t.Errorf("items %v, want an empty list", context["items"])
	}
	for key, want := range map[string]any{"task_id": actTaskID, "title": "Add greet()", "phase": "ready", "requested_phase": "review", "branch": "task/demo-1"} {
		if context[key] != want {
			t.Errorf("%s %v, want %v", key, context[key], want)
		}
	}
	if context["touches"] != nil || toJSON(t, context["carried_open_questions"]) != "[]" {
		t.Errorf("touches %v carried_open_questions %s, want null and []", context["touches"], toJSON(t, context["carried_open_questions"]))
	}
	a.analyze([]map[string]any{}...).refused(t, "refusing analyzer: items is empty")
	_, context = a.context("analyzer")
	last := model.Obj(context["last_error"])
	if last["check"] != "test-list" || last["message"] == nil || last["tail"] == nil {
		t.Errorf("last_error %v", last)
	}
}

func TestAnalyzerContextTellsTheRunsMaxLanes(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"max_lanes": 3}})
	if got := a.tddRecord()["max_lanes"]; fmt.Sprint(got) != "3" {
		t.Fatalf("the record's max_lanes is %v", got)
	}
	_, context := a.context("analyzer")
	if fmt.Sprint(context["max_lanes"]) != "3" {
		t.Errorf("max_lanes %v, want 3: the analyzer is told what the run may split into", context["max_lanes"])
	}
}

func TestRedContext(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	_, context := a.context("red")
	item := model.Obj(context["current_item"])
	if item["id"] != "T1" || item["tier"] != "unit" || item["needed"] != actNeeded {
		t.Errorf("current_item %v", item)
	}
	if first := model.Obj(model.List(context["items"])[0]); first["status"] != "todo" || first["tier"] != "unit" {
		t.Errorf("items[0] %v", first)
	}
	if got := toJSON(t, model.Obj(model.Obj(context["tiers"])["unit"])["command"]); got != toJSON(t, actTestCommand) {
		t.Errorf("tiers.unit.command %s", got)
	}
	if got := toJSON(t, context["criteria"]); got != toJSON(t, []string{actCriteria0, actCriteria1}) {
		t.Errorf("criteria %s", got)
	}
	if fmt.Sprint(context["red_stub_max_lines"]) != "10" || toJSON(t, context["redundant"]) != "[]" {
		t.Errorf("red_stub_max_lines %v redundant %v", context["red_stub_max_lines"], context["redundant"])
	}
	if !slices.Contains(model.StringList(context["files"]), "tests/__init__.py") {
		t.Errorf("files %v", context["files"])
	}
	if got := toolNames(context); !reflect.DeepEqual(got, []string{"red_test_ready", "no_cheat_left", "mutant_equivalent", "escalate"}) {
		t.Errorf("tools %v", got)
	}
	a.redOK().ok(t)
	_, context = a.context("red")
	if first := model.Obj(model.List(context["items"])[0]); first["status"] != "red" {
		t.Errorf("items[0] after red: %v", first)
	}
	if context["current_item"] != nil {
		t.Errorf("current_item %v: every item is checked, the devil pass is next", context["current_item"])
	}
}

func TestGreenContextHasNoCriteriaNoTestPathsAndNoTestNames(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	_, context := a.context("green")
	text := withoutWorktree(t, context)
	for _, secret := range []string{"Hello, Ana", "Hello, world", "test_greet", "test_named", "test_default", actTestPath, "criteria"} {
		if strings.Contains(text, secret) {
			t.Errorf("the green context holds %q: %s", secret, text)
		}
	}
	if _, has := context["instructions"]; has {
		t.Error("the green context lists its instructions")
	}
	base := []string{"role", "tools", "budgets", "human_responses", "worktree", "test_globs", "protected_paths", "skills"}
	want := append(base, "current_item", "failure", "findings", "last_error")
	slices.Sort(want)
	if got := keysOf(context); !reflect.DeepEqual(got, want) {
		t.Errorf("keys %v, want %v", got, want)
	}
	if got := toJSON(t, context["current_item"]); got != toJSON(t, map[string]any{"id": "T1", "text": actItem()["text"], "needed": actNeeded}) {
		t.Errorf("current_item %s", got)
	}
	if context["failure"] != nil {
		t.Errorf("failure %v", context["failure"])
	}
	if got := toolNames(context); !reflect.DeepEqual(got, []string{"green_ready", "escalate"}) {
		t.Errorf("tools %v", got)
	}
}

func TestAFailedGreenHandsBackOnlySanitizedFailureLines(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.green(map[string]string{"app.py": actAppWrong}).refused(t, "tests failed")
	_, context := a.context("green")
	text := withoutWorktree(t, context)
	for _, secret := range []string{"test_greet", "test_named", "test_default", actTestPath} {
		if strings.Contains(text, secret) {
			t.Errorf("the green context holds %q: %s", secret, text)
		}
	}
	last := model.Obj(context["last_error"])
	if last["check"] != "tests" {
		t.Errorf("last_error %v", last)
	}
	failure := model.StringList(context["failure"])
	if !slices.ContainsFunc(failure, func(line string) bool { return strings.Contains(line, "AssertionError") }) {
		t.Errorf("failure lines %v", failure)
	}
	if !reflect.DeepEqual(failure, model.StringList(last["tail"])) {
		t.Errorf("failure %v differs from last_error.tail %v", failure, last["tail"])
	}
	// the red role sees the raw failure the engine kept; green never does
	_, red := a.context("red")
	if model.Obj(red["last_error"]) == nil {
		t.Errorf("red context last_error %v", red["last_error"])
	}
}

func TestRefactorContextListsProductionFilesOnly(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.greenOK().ok(t)
	_, context := a.context("refactor")
	if got := toJSON(t, context["changed_files"]); got != `["app.py"]` {
		t.Errorf("changed_files %s", got)
	}
	if !strings.Contains(model.Str(context["diff_stat"]), "app.py") {
		t.Errorf("diff_stat %q", context["diff_stat"])
	}
	text := withoutWorktree(t, context)
	if strings.Contains(text, "test_greet") || strings.Contains(text, "criteria") {
		t.Errorf("the refactor context shows tests or criteria: %s", text)
	}
	if toJSON(t, context["directives"]) != "[]" {
		t.Errorf("directives %v", context["directives"])
	}
	if got := toolNames(context); !reflect.DeepEqual(got, []string{"refactor_done", "escalate"}) {
		t.Errorf("tools %v", got)
	}
	if _, has := context["instructions"]; has {
		t.Error("the refactor context lists its instructions")
	}
}

func TestAnalyzerAndRedContextsCarryTheTiersAndTheTimeLimits(t *testing.T) {
	t.Parallel()
	e2e := map[string]any{"command": []any{"go", "test", "./tests/e2e/..."}, "globs": []any{"tests/e2e/**"}}
	a := newAct(t, actSetup{profile: map[string]any{"qc_timeout_s": 900, "tiers": map[string]any{
		"unit": map[string]any{"command": actTestCommand, "globs": []any{"tests/unit/**"}},
		"e2e":  e2e}}})
	for _, role := range []string{"analyzer", "red"} {
		_, context := a.context(role)
		if fmt.Sprint(context["tdd_limit_s"]) != "10" || fmt.Sprint(context["qc_timeout_s"]) != "900" {
			t.Errorf("%s: limits %v %v", role, context["tdd_limit_s"], context["qc_timeout_s"])
		}
		tiers := model.Obj(context["tiers"])
		if got := keysOf(tiers); !reflect.DeepEqual(got, []string{"e2e", "unit"}) {
			t.Errorf("%s: tiers %v", role, got)
		}
		if got := toJSON(t, tiers["e2e"]); got != toJSON(t, e2e) {
			t.Errorf("%s: e2e tier %s", role, got)
		}
		if got := toJSON(t, model.Obj(tiers["unit"])["globs"]); got != `["tests/unit/**"]` {
			t.Errorf("%s: unit globs %s", role, got)
		}
		if fmt.Sprint(context["tdd_suite_s"]) != "0.2" {
			t.Errorf("%s: tdd_suite_s %v, want 0.2 (what prepare measured)", role, context["tdd_suite_s"])
		}
	}
	unitItem := actItem()
	e2eItem := actItem()
	e2eItem["tier"], e2eItem["text"] = "e2e", "greet works through the real module loader"
	a.analyze(unitItem, e2eItem).ok(t)
	_, context := a.context("analyzer")
	tiersOf := func(items any) string {
		var tiers []string
		for _, i := range items.([]any) {
			tiers = append(tiers, model.Str(model.Obj(i)["tier"]))
		}
		return strings.Join(tiers, ",")
	}
	if got := tiersOf(context["items"]); got != "unit,e2e" {
		t.Errorf("analyzer items carry tiers %q", got)
	}
	_, context = a.context("red")
	if got := tiersOf(context["items"]); got != "unit,e2e" || model.Obj(context["current_item"])["tier"] != "unit" {
		t.Errorf("red items carry tiers %q, current %v", got, context["current_item"])
	}
}

func TestTheUnitSuiteTimeIsTheLastUnitRunNotPreparesMeasure(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.ts.seconds["unit"] = actSuiteDelay
	a.analyze().ok(t)
	_, context := a.context("red")
	if fmt.Sprint(context["tdd_suite_s"]) != "0.2" {
		t.Errorf("before any unit run: tdd_suite_s %v, want prepare's 0.2", context["tdd_suite_s"])
	}
	a.redOK().ok(t)
	for _, role := range []string{"analyzer", "red"} {
		_, context = a.context(role)
		if fmt.Sprint(context["tdd_suite_s"]) != "0.37" {
			t.Errorf("%s after a unit run: tdd_suite_s %v, want 0.37", role, context["tdd_suite_s"])
		}
	}
	if got := fmt.Sprint(a.tddRecord()["unit_suite_s"]); got != "0.37" {
		t.Errorf("unit_suite_s in the record: %s", got)
	}
}

func TestContextOfARunWithoutTddStateIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	run := a.record()
	delete(run, "tdd")
	if err := model.SaveRun(a.home, run); err != nil {
		t.Fatal(err)
	}
	a.t12(a.base("context", "--role", "analyzer", "--phase", "ready")...).refused(t, "this run has no tdd state")
}

func TestAnalyzerAndRedContextsListAtMostTwoHundredFiles(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app.py": actApp1}
	for i := range 250 {
		files[fmt.Sprintf("src/f%03d.py", i)] = ""
	}
	a := newAct(t, actSetup{files: files})
	a.analyze().ok(t)
	for _, role := range []string{"analyzer", "red"} {
		_, context := a.context(role)
		listed := model.StringList(context["files"])
		if len(listed) != 200 || !sort.StringsAreSorted(listed) {
			t.Errorf("%s: %d files, sorted %v; want the first 200", role, len(listed), sort.StringsAreSorted(listed))
		}
	}
}
