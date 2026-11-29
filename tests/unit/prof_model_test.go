package unit

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

// profExpected is the transition table the spec gives, written out by hand.
var profExpected = map[string][]string{
	"unadmitted":     {"ready"},
	"ready":          {"tdd", "paused", "stopped"},
	"tdd":            {"qc", "paused", "stopped"},
	"qc":             {"tdd", "local-verified", "paused", "stopped"},
	"local-verified": {},
	"paused":         {"ready", "tdd", "qc", "stopped"},
	"stopped":        {},
}

func profBareRun(phase string) model.Run {
	return model.Run{
		"version": model.Version, "task_id": "spec", "phase": phase, "prior_phase": nil,
		"budgets": map[string]any{"time_limit_s": 3600, "op_limit": 100, "repair_cap": 3,
			"cycle_limit": 50, "attempt_limit": 3, "started_at": 1763300000.0, "ops_used": 0, "repairs_used": 0},
	}
}

func profSorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

func TestProfTheTransitionMatrixMatchesTheSpec(t *testing.T) {
	t.Parallel()
	if !slices.Equal(profSorted(model.Phases), profSorted(profKeysOf(profExpected))) {
		t.Fatalf("phases = %q, want the spec's", model.Phases)
	}
	for _, phase := range model.Phases {
		for _, target := range model.Phases {
			run, before := profBareRun(phase), profBareRun(phase)
			err := model.Transition(run, target)
			if slices.Contains(profExpected[phase], target) || target == phase {
				if err != nil || run["phase"] != target {
					t.Errorf("%s -> %s: phase %v, err %v; want the move to happen", phase, target, run["phase"], err)
				}
				continue
			}
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("cannot move spec from %s to %s", phase, target)) {
				t.Errorf("%s -> %s: err %v; want a refusal naming both phases", phase, target, err)
			}
			if !reflect.DeepEqual(run, before) {
				t.Errorf("%s -> %s refused but mutated the run: %v", phase, target, run)
			}
		}
	}
}

func profKeysOf(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestProfEveryPhaseAppearsInTransitions(t *testing.T) {
	t.Parallel()
	for _, phase := range model.Phases {
		if got := model.Transitions(phase); !slices.Equal(profSorted(got), profSorted(profExpected[phase])) {
			t.Errorf("Transitions(%s) = %q, want %q", phase, got, profExpected[phase])
		}
	}
	if got := model.Transitions("no-such-phase"); len(got) != 0 {
		t.Errorf("an unknown phase moves nowhere, got %q", got)
	}
}

func TestProfTheOldLanesAreGone(t *testing.T) {
	t.Parallel()
	for _, old := range []string{"red", "green"} {
		if slices.Contains(model.Phases, old) {
			t.Errorf("%q is a TDD step now, not a phase", old)
		}
	}
}

func TestProfAMoveToTheSamePhaseChangesNothing(t *testing.T) {
	t.Parallel()
	run, before := profBareRun("local-verified"), profBareRun("local-verified")
	if err := model.Transition(run, "local-verified"); err != nil || !reflect.DeepEqual(run, before) {
		t.Errorf("a same-phase move = %v, run %v", err, run)
	}
	if err := model.Transition(profBareRun("ready"), "no-such-phase"); err == nil || !strings.Contains(err.Error(), "allowed:") {
		t.Errorf("an unknown target = %v, want a refusal listing what is allowed", err)
	}
}

func TestProfTimeInPausedIsAddedToTheBudgetWhenTheRunLeaves(t *testing.T) {
	t.Parallel()
	run := profBareRun("tdd")
	if err := model.Transition(run, "paused"); err != nil {
		t.Fatal(err)
	}
	if run["paused_at"] == nil {
		t.Fatal("pausing must record when")
	}
	run["paused_at"] = float64(time.Now().Unix() - 100)
	if err := model.Transition(run, "tdd"); err != nil {
		t.Fatal(err)
	}
	if run["paused_at"] != nil {
		t.Errorf("paused_at = %v after resuming, want none", run["paused_at"])
	}
	paused, _ := run["budgets"].(map[string]any)["paused_s"].(float64)
	if paused < 99 || paused > 105 {
		t.Errorf("paused_s = %v, want about 100", paused)
	}
	// A second pause adds to the first.
	run["paused_at"] = float64(time.Now().Unix() - 50)
	run["phase"] = "paused"
	if err := model.Transition(run, "stopped"); err != nil {
		t.Fatal(err)
	}
	if again, _ := run["budgets"].(map[string]any)["paused_s"].(float64); again < paused+49 {
		t.Errorf("paused_s = %v, want the earlier %v plus about 50", again, paused)
	}
}

func TestProfArchiveKeepsTheRunAndItsEvents(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	run := profBareRun("stopped")
	run["task_id"] = "demo-1"
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	ref, err := evidence.Write(home, "demo-1", "red.txt", []byte("FAIL\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(home, run, "stopped", map[string]any{"reason": "x", "output": ref}); err != nil {
		t.Fatal(err)
	}
	recordBefore, err := model.ReadRun(home, "demo-1")
	if err != nil {
		t.Fatal(err)
	}
	eventLines := func(name string) string {
		rows, err := home.DB.ReadEvents(context.Background(), model.RunStream(name), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		var lines strings.Builder
		for _, row := range rows {
			lines.Write(row.Line)
			lines.WriteByte('\n')
		}
		return lines.String()
	}
	eventsBefore := eventLines("demo-1")

	base, err := model.ArchiveRun(home, run)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := model.RunExists(home, "demo-1"); err != nil || ok {
		t.Errorf("the live record must be gone: %v, %v", ok, err)
	}
	if _, err := model.ReadEvents(home, "demo-1"); err == nil {
		t.Error("the live event log must be gone")
	}
	if !strings.HasPrefix(base, "demo-1.superseded-") {
		t.Errorf("base = %q", base)
	}
	loaded, err := model.ReadRun(home, base)
	if err != nil || loaded["phase"] != "stopped" || toJSON(t, loaded) != toJSON(t, recordBefore) {
		t.Errorf("archived record = %v, %v; want %v", loaded, err, recordBefore)
	}
	if events := eventLines(base); events == "" || events != eventsBefore {
		t.Errorf("archive changed the event lines: %q, was %q", events, eventsBefore)
	}
	if err := evidence.VerifyRef(home, base, ref); err != nil {
		t.Errorf("the evidence must move with the run: %v", err)
	}
	if hasEvidence(t, home, "demo-1", "red.txt") {
		t.Error("the live run must hold no evidence after the archive")
	}
}

func TestProfArchiveTakesTheLanesAndToleratesAMissingLog(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	run := profBareRun("stopped")
	run["task_id"] = "demo-1"
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	if err := model.SaveLane(home, "demo-1", map[string]any{"unit": "U1"}); err != nil {
		t.Fatal(err)
	}
	base, err := model.ArchiveRun(home, run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.LoadLane(home, base, "U1"); err != nil {
		t.Errorf("the lanes must move with the run: %v", err)
	}
	if lanes, err := model.ListLanes(home, "demo-1"); err != nil || len(lanes) != 0 {
		t.Errorf("the old lanes must be gone: %v, %v", lanes, err)
	}
	if _, err := model.ReadEvents(home, base); err == nil {
		t.Error("no events existed, none may appear")
	}
}

func TestProfArchivingARunWithoutARecordFails(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	run := profBareRun("stopped")
	run["task_id"] = "ghost"
	if _, err := model.ArchiveRun(home, run); err == nil {
		t.Error("archiving a run that has no record must fail, not invent an archive")
	}
}

// ---- NewRun ----

const profRunTask = `{"id": "t1", "acceptance_criteria": ["it works"], "static": [{"name": "unit", "command": ["true"]}]}`

func profNewRun(t *testing.T, task string, opt model.NewRunOptions) model.Run {
	t.Helper()
	run, err := model.NewRun(profTask(t, task), "/repo", "/home", "abc", profParse(t, "").Roles, opt)
	if err != nil {
		t.Fatalf("NewRun(%s): %v", task, err)
	}
	return run
}

func profNewRunRefused(t *testing.T, task, want string) {
	t.Helper()
	run, err := model.NewRun(profTask(t, task), "/repo", "/home", "abc", profParse(t, "").Roles, model.NewRunOptions{})
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("NewRun(%s) = %v, %v; want an error containing %q", task, run, err, want)
	}
}

// profWith is the base task with members of it replaced or added.
func profWith(t *testing.T, members string) string {
	t.Helper()
	return strings.TrimSuffix(profRunTask, "}") + "," + members + "}"
}

func TestProfANewRunHasTheTddBudgetsAndNoTddRecordYet(t *testing.T) {
	t.Parallel()
	run := profNewRun(t, profRunTask, model.NewRunOptions{})
	if run["version"] != model.Version || model.Version != 8 || run["phase"] != "unadmitted" {
		t.Errorf("version %v phase %v", run["version"], run["phase"])
	}
	budgets := run["budgets"].(map[string]any)
	want := map[string]any{"time_limit_s": 3600, "op_limit": 300, "repair_cap": 3, "cycle_limit": 50, "attempt_limit": 3}
	for key, v := range want {
		if budgets[key] != v {
			t.Errorf("budgets[%s] = %v, want %v", key, budgets[key], v)
		}
	}
	if run["tdd"] != nil || run["budget_source"] != "builtin" {
		t.Errorf("tdd %v, budget_source %v", run["tdd"], run["budget_source"])
	}
	for _, gone := range []string{"red", "replay"} {
		if _, ok := run[gone]; ok {
			t.Errorf("run has %q, which the TDD record replaced", gone)
		}
	}
	if !slices.Equal(run["required_reviews"].([]string), model.DefaultReviews) || !slices.Equal(model.DefaultReviews, []string{"reviewer-bugs", "reviewer-quality"}) {
		t.Errorf("required_reviews = %v", run["required_reviews"])
	}
	if run["worktree"] != "/home/worktrees/t1" || run["branch"] != "task/t1" || run["base"] != "main" || run["title"] != "t1" {
		t.Errorf("defaults: worktree %v branch %v base %v title %v", run["worktree"], run["branch"], run["base"], run["title"])
	}
}

func TestProfATaskSetsItsOwnTddBudgets(t *testing.T) {
	t.Parallel()
	run := profNewRun(t, profWith(t, `"cycle_limit": 7, "attempt_limit": 2`), model.NewRunOptions{})
	budgets := run["budgets"].(map[string]any)
	if budgets["cycle_limit"] != 7 || budgets["attempt_limit"] != 2 || budgets["op_limit"] != 300 {
		t.Errorf("budgets = %v", budgets)
	}
	if run["budget_source"] != "task" {
		t.Errorf("budget_source = %v, want task", run["budget_source"])
	}
}

func TestProfCalibratedDefaultsFillWhatTheTaskLeavesOut(t *testing.T) {
	t.Parallel()
	calibrated := &limits.Calibrated{Values: map[string]int{"time_limit_s": 900, "op_limit": 40, "repair_cap": 2, "cycle_limit": 8, "attempt_limit": 4}}
	run := profNewRun(t, profWith(t, `"op_limit": 99`), model.NewRunOptions{Defaults: calibrated, DefaultsSource: "limits.json"})
	budgets := run["budgets"].(map[string]any)
	if budgets["time_limit_s"] != 900 || budgets["op_limit"] != 99 || budgets["attempt_limit"] != 4 {
		t.Errorf("budgets = %v, want calibrated 900/4 and the task's 99", budgets)
	}
	if run["budget_source"] != "task" {
		t.Errorf("budget_source = %v: a task value outranks the calibration", run["budget_source"])
	}
	run = profNewRun(t, profRunTask, model.NewRunOptions{Defaults: calibrated, DefaultsSource: "limits.json"})
	if run["budget_source"] != "limits.json" || run["budgets"].(map[string]any)["op_limit"] != 40 {
		t.Errorf("budget_source %v budgets %v", run["budget_source"], run["budgets"])
	}
}

func TestProfANonIntegerBudgetIsRefused(t *testing.T) {
	t.Parallel()
	profNewRunRefused(t, profWith(t, `"op_limit": "9"`), "op_limit must be an integer")
	profNewRunRefused(t, profWith(t, `"cycle_limit": 1.5`), "cycle_limit must be an integer")
}

func TestProfANewRunRefusesATaskWithoutStaticChecksOrCriteria(t *testing.T) {
	t.Parallel()
	profNewRunRefused(t, `{"id": "t1", "acceptance_criteria": ["x"]}`, "task must declare at least one static check")
	profNewRunRefused(t, `{"id": "t1", "acceptance_criteria": ["x"], "static": []}`, "task must declare at least one static check")
	profNewRunRefused(t, `{"id": "t1", "static": [{"name": "u", "command": ["true"]}]}`, "at least one acceptance criterion")
	profNewRunRefused(t, `{"id": "t1", "acceptance_criteria": [], "static": [{"name": "u", "command": ["true"]}]}`, "at least one acceptance criterion")
}

func TestProfNewRunRefusesATaskThatStillSaysGates(t *testing.T) {
	t.Parallel()
	profNewRunRefused(t, `{"id": "t1", "acceptance_criteria": ["x"], "gates": [{"name": "u", "command": ["true"]}]}`, "`gates` was renamed `static`")
}

func TestProfNewRunRefusesAStaticCheckWithoutCommandNamingTheCheck(t *testing.T) {
	t.Parallel()
	for _, static := range []string{`[{"name": "unit"}]`, `[{"name": "unit", "command": []}]`, `[{"name": "unit", "command": "true"}]`, `[{"name": "unit", "command": [1]}]`} {
		_, err := model.NewRun(profTask(t, `{"id": "t1", "acceptance_criteria": ["it works"], "static": `+static+`}`),
			"/repo", "/home", "abc", profParse(t, "").Roles, model.NewRunOptions{})
		if err == nil || !strings.Contains(err.Error(), "must have a non-empty argv command") || !strings.Contains(err.Error(), "unit") {
			t.Errorf("static %s: %v, want the argv message naming the check", static, err)
		}
	}
	profNewRunRefused(t, `{"id": "t1", "acceptance_criteria": ["x"], "static": [1]}`, "must have a non-empty argv command")
}

func TestProfNewRunRecordsTheStaticChecksAsNameAndCommandOnly(t *testing.T) {
	t.Parallel()
	run := profNewRun(t, `{"id": "t1", "acceptance_criteria": ["x"], "static": [
		{"name": "a", "command": ["go", "vet"]},
		{"name": "b", "command": ["go", "test"]}]}`, model.NewRunOptions{})
	static := run["static"].([]any)
	if len(static) != 2 {
		t.Fatalf("static = %v", static)
	}
	a, b := static[0].(map[string]any), static[1].(map[string]any)
	if len(a) != 2 || a["name"] != "a" || !slices.Equal(a["command"].([]string), []string{"go", "vet"}) {
		t.Errorf("static a = %v, want only name and command", a)
	}
	if len(b) != 2 || b["name"] != "b" || !slices.Equal(b["command"].([]string), []string{"go", "test"}) {
		t.Errorf("static b = %v", b)
	}
	if _, ok := run["gates"]; ok {
		t.Errorf("the run still has gates: %v", run["gates"])
	}
}

func TestProfRequiredReviewsMustBeReviewRoles(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{`["green"]`, `["security"]`, `"reviewer-bugs"`, `["reviewer"]`, `[1]`, `null`} {
		profNewRunRefused(t, profWith(t, `"required_reviews": `+bad), "required_reviews must be a list of review roles")
	}
	run := profNewRun(t, profWith(t, `"required_reviews": []`), model.NewRunOptions{})
	if len(run["required_reviews"].([]string)) != 0 {
		t.Errorf("an empty list stays empty: %v", run["required_reviews"])
	}
	custom := profParse(t, profDoc(`"roles": {"ux-copy": {"kind": "review"}}`))
	run, err := model.NewRun(profTask(t, profWith(t, `"required_reviews": ["reviewer-bugs", "ux-copy"]`)), "/r", "/h", "abc", custom.Roles, model.NewRunOptions{})
	if err != nil || !slices.Equal(run["required_reviews"].([]string), []string{"reviewer-bugs", "ux-copy"}) {
		t.Errorf("custom review role: %v, %v", run["required_reviews"], err)
	}
}

func TestProfVerifyDepsMustBeRelativeAndNotOverlap(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{`".venv"`, `[""]`, `["/abs"]`, `["../x"]`, `["."]`, `[".git"]`, `[".git/hooks"]`, `[1]`, `null`} {
		profNewRunRefused(t, profWith(t, `"verify_deps": `+bad), "verify_deps must be a list of relative paths inside the worktree")
	}
	for _, overlap := range []string{`["a", "a"]`, `["a", "a/b"]`, `["a/b", "a"]`, `["a", "./a"]`, `["a/b", "a/b/"]`} {
		profNewRunRefused(t, profWith(t, `"verify_deps": `+overlap), "verify_deps entries overlap")
	}
	run := profNewRun(t, profWith(t, `"verify_deps": ["./.venv", "node_modules/", "ab", "a"]`), model.NewRunOptions{})
	if got := run["verify_deps"].([]string); !slices.Equal(got, []string{".venv", "node_modules", "ab", "a"}) {
		t.Errorf("verify_deps = %q, want normalized, in order; a name that only starts like another does not overlap", got)
	}
	if got := profNewRun(t, profRunTask, model.NewRunOptions{})["verify_deps"].([]string); len(got) != 0 {
		t.Errorf("verify_deps default = %q", got)
	}
}

func TestProfTouchesAreNormalizedAndValidated(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{`[]`, `""`, `["/abs"]`, `["../x"]`, `[".git/x"]`, `[1]`, `["src", ""]`} {
		profNewRunRefused(t, profWith(t, `"touches": `+bad), "touches must be a non-empty list of relative paths inside the worktree")
	}
	run := profNewRun(t, profWith(t, `"touches": ["src/b", "./src/a", "src/b/", "docs"]`), model.NewRunOptions{})
	if got := run["touches"].([]string); !slices.Equal(got, []string{"docs", "src/a", "src/b"}) {
		t.Errorf("touches = %q, want cleaned, deduplicated and sorted", got)
	}
	if profNewRun(t, profRunTask, model.NewRunOptions{})["touches"] != nil || profNewRun(t, profWith(t, `"touches": null`), model.NewRunOptions{})["touches"] != nil {
		t.Error("no touches means unrestricted (nil)")
	}
}

func TestProfDependsOnMustBeTaskIds(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{`"t0"`, `[1]`, `["../x"]`, `["a b"]`, `[""]`, `["-x"]`, `null`} {
		profNewRunRefused(t, profWith(t, `"depends_on": `+bad), "depends_on must be a list of task ids")
	}
	run := profNewRun(t, profWith(t, `"depends_on": ["t0", "base-2"]`), model.NewRunOptions{})
	if got := run["depends_on"].([]string); !slices.Equal(got, []string{"t0", "base-2"}) {
		t.Errorf("depends_on = %q", got)
	}
}

func TestProfSourceIsValidatedAndNormalized(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{`"github"`, `{}`, `[]`, `{"adapter": "gh"}`, `{"ref": "1"}`,
		`{"adapter": "gh", "ref": "a b"}`, `{"adapter": "", "ref": "1"}`, `{"adapter": 1, "ref": "1"}`,
		`{"adapter": "gh", "ref": "1", "token": "x"}`, `{"adapter": "gh", "ref": "1", "url": "ftp://x"}`,
		`{"adapter": "gh", "ref": "1", "url": "https://a b"}`, `{"adapter": "gh", "ref": "1", "url": 5}`} {
		profNewRunRefused(t, profWith(t, `"source": `+bad), "source must be")
	}
	run := profNewRun(t, profWith(t, `"source": {"adapter": "gh", "ref": "o/r#4", "url": "https://x.test/4"}`), model.NewRunOptions{})
	if want := map[string]any{"adapter": "gh", "ref": "o/r#4", "url": "https://x.test/4"}; !reflect.DeepEqual(run["source"], want) {
		t.Errorf("source = %v", run["source"])
	}
	run = profNewRun(t, profWith(t, `"source": {"adapter": "gh", "ref": "4", "url": null}`), model.NewRunOptions{})
	if want := map[string]any{"adapter": "gh", "ref": "4", "url": nil}; !reflect.DeepEqual(run["source"], want) {
		t.Errorf("source = %v, want an absent url as nil", run["source"])
	}
	if profNewRun(t, profRunTask, model.NewRunOptions{})["source"] != nil || profNewRun(t, profWith(t, `"source": null`), model.NewRunOptions{})["source"] != nil {
		t.Error("a task without a source has none")
	}
}

func TestProfATaskIdThatCouldLeaveTheStateHomeIsRefused(t *testing.T) {
	t.Parallel()
	for _, id := range []string{`"../x"`, `"a/b"`, `""`, `"-x"`, `"a b"`, `3`, `null`} {
		profNewRunRefused(t, `{"id": `+id+`, "acceptance_criteria": ["x"], "static": [{"name": "u", "command": ["true"]}]}`, "task id must match")
	}
}

func TestProfTheRunRemembersTheDigestOfTheMergedTaskAndWhatTheHostChose(t *testing.T) {
	t.Parallel()
	a := profNewRun(t, profRunTask, model.NewRunOptions{SandboxAdapter: "landlock", Supersedes: "old"})
	b := profNewRun(t, profWith(t, `"op_limit": 5`), model.NewRunOptions{SandboxImage: "img"})
	if a["config_digest"] == b["config_digest"] || len(a["config_digest"].(string)) != 64 {
		t.Errorf("digests %v %v: a changed task must change the digest", a["config_digest"], b["config_digest"])
	}
	if a["run_id"] == b["run_id"] {
		t.Error("two runs share a run id")
	}
	if a["sandbox_adapter"] != "landlock" || a["sandbox_image"] != nil || a["supersedes"] != "old" || b["sandbox_image"] != "img" || b["sandbox_adapter"] != nil || b["supersedes"] != nil {
		t.Errorf("host choices: %v %v %v / %v %v %v", a["sandbox_adapter"], a["sandbox_image"], a["supersedes"], b["sandbox_adapter"], b["sandbox_image"], b["supersedes"])
	}
}

// ---- NewTDD ----

func profTddTiers() map[string]any {
	return map[string]any{"unit": map[string]any{"command": []any{"go", "test"}, "globs": []any{"tests/**"}}}
}

func profMergedTask(t *testing.T, p profile.Profile, task string) map[string]any {
	t.Helper()
	return profApply(t, p, task)
}

func TestProfTheTddRecordHasTheContractShape(t *testing.T) {
	t.Parallel()
	p := profParse(t, profWithTiers())
	tdd, err := model.NewTDD(p, profMergedTask(t, p, `{"id": "t"}`), "abc123", model.DefaultMaxLanes)
	if err != nil {
		t.Fatal(err)
	}
	if tdd["step"] != "analyzer" || tdd["mode"] != "initial" || tdd["cycle"] != 0 {
		t.Errorf("step/mode/cycle = %v %v %v", tdd["step"], tdd["mode"], tdd["cycle"])
	}
	if want := map[string]any{"analyzer": 0, "red": 0, "green": 0, "refactor": 0, "engineer": 0}; !reflect.DeepEqual(tdd["attempts"], want) {
		t.Errorf("attempts = %v", tdd["attempts"])
	}
	if got := profJSON(t, tdd["tiers"]); got != `{"unit":{"command":["go","test","./tests/unit/..."],"globs":["tests/unit/**"]}}` {
		t.Errorf("tiers = %s", got)
	}
	if tdd["lint_command"] != nil || tdd["assertion_pattern"] != "AssertionError" || tdd["failure_count_pattern"] != nil {
		t.Errorf("lint %v assertion %v count %v", tdd["lint_command"], tdd["assertion_pattern"], tdd["failure_count_pattern"])
	}
	if profNums(tdd["red_stub_max_lines"], tdd["refactor_skip_max_lines"], tdd["lines_since_refactor"]) != "10 5 0" {
		t.Errorf("stub/skip/since = %v %v %v", tdd["red_stub_max_lines"], tdd["refactor_skip_max_lines"], tdd["lines_since_refactor"])
	}
	if tdd["last_good_commit"] != "abc123" || tdd["max_lanes"] != 3 {
		t.Errorf("last_good_commit %v max_lanes %v", tdd["last_good_commit"], tdd["max_lanes"])
	}
	for _, empty := range []string{"items", "gaps", "directives", "history", "integration_failures"} {
		if list, ok := tdd[empty].([]any); !ok || len(list) != 0 {
			t.Errorf("%s = %v, want an empty list", empty, tdd[empty])
		}
	}
	if locked, ok := tdd["locked"].(map[string]any); !ok || len(locked) != 0 {
		t.Errorf("locked = %v", tdd["locked"])
	}
	for _, none := range []string{"current", "red", "red_commit", "green_commit", "final", "last_error", "findings", "mutant", "test_build_command", "not_red_pattern"} {
		if v, ok := tdd[none]; !ok || v != nil {
			t.Errorf("%s = %v, want a present nil", none, v)
		}
	}
	if profNums(tdd["build_timeout_s"], tdd["qc_timeout_s"], tdd["test_report"], tdd["integrations"], tdd["attempts_peak"]) != "300 1800 text 0 0" {
		t.Errorf("build %v qc %v report %v", tdd["build_timeout_s"], tdd["qc_timeout_s"], tdd["test_report"])
	}
	for _, gone := range []string{"test_command", "test_globs", "marker", "hidden_globs", "covers"} {
		if _, ok := tdd[gone]; ok {
			t.Errorf("tdd has %q: tiers replaced the test command and globs", gone)
		}
	}
}

func TestProfTddSettingsComeFromTheMergedTaskThenTheProfile(t *testing.T) {
	t.Parallel()
	p := profParse(t, profDoc(
		`"tiers": {"unit": {"command": ["go", "test"], "globs": ["spec/**"]}}`, `"lint_command": ["vet"]`,
		`"test_build_command": ["go", "build"]`, `"build_timeout_s": 77`, `"qc_timeout_s": 88`,
		`"test_report": "go-json"`, `"not_red_pattern": "panic"`))
	merged := profMergedTask(t, p, `{"id": "t"}`)
	tdd, err := model.NewTDD(p, merged, "b", 3)
	if err != nil {
		t.Fatal(err)
	}
	if got := profJSON(t, tdd["tiers"]); !strings.Contains(got, `"globs":["spec/**"]`) {
		t.Errorf("tiers = %s, want the merged task's", got)
	}
	if got := profJSON(t, tdd["lint_command"]); got != `["vet"]` {
		t.Errorf("lint_command = %s", got)
	}
	if got := profJSON(t, tdd["test_build_command"]); got != `["go","build"]` {
		t.Errorf("test_build_command = %s, want the profile's", got)
	}
	if profNums(tdd["build_timeout_s"], tdd["qc_timeout_s"], tdd["test_report"], tdd["not_red_pattern"]) != "77 88 go-json panic" {
		t.Errorf("profile settings = %v %v %v %v", tdd["build_timeout_s"], tdd["qc_timeout_s"], tdd["test_report"], tdd["not_red_pattern"])
	}
	// A task that names its own tiers (the profile has none) is what the record keeps.
	bare := profParse(t, "")
	own, err := model.NewTDD(bare, profMergedTask(t, bare, `{"tiers": {"unit": {"command": ["t"], "globs": ["a/**"]}}, "lint_command": ["x"]}`), "b", 3)
	if err != nil || profJSON(t, own["tiers"]) != `{"unit":{"command":["t"],"globs":["a/**"]}}` || profJSON(t, own["lint_command"]) != `["x"]` {
		t.Errorf("task-set tiers: %v, %v", own, err)
	}
	if err != nil || own["test_report"] != "text" {
		t.Errorf("a repo without a profile takes the defaults: %v", own["test_report"])
	}
}

func TestProfNoTiersIsRefused(t *testing.T) {
	t.Parallel()
	for name, task := range map[string]map[string]any{"absent": {}, "null": {"tiers": nil}} {
		if tdd, err := model.NewTDD(profParse(t, ""), task, "b", 3); err == nil || !strings.Contains(err.Error(), "tiers is required") {
			t.Errorf("%s: NewTDD = %v, %v; want a refusal", name, tdd, err)
		}
	}
	if _, err := model.NewTDD(profParse(t, ""), map[string]any{"tiers": profTddTiers()}, "b", 3); err != nil {
		t.Errorf("a task with tiers must pass: %v", err)
	}
}

func TestProfMaxLanesDefaultsToThreeAndATaskOrProfileSetsIt(t *testing.T) {
	t.Parallel()
	if model.DefaultMaxLanes != 3 {
		t.Errorf("DefaultMaxLanes = %d, want 3", model.DefaultMaxLanes)
	}
	none := profParse(t, profWithTiers())
	tdd, _ := model.NewTDD(none, profMergedTask(t, none, `{}`), "b", model.DefaultMaxLanes)
	if tdd["max_lanes"] != 3 {
		t.Errorf("default max_lanes = %v", tdd["max_lanes"])
	}
	set := profParse(t, profWithTiers(`"max_lanes": 2`))
	if tdd, _ = model.NewTDD(set, profMergedTask(t, set, `{}`), "b", model.DefaultMaxLanes); tdd["max_lanes"] != 2 {
		t.Errorf("the profile's max_lanes = %v, want 2", tdd["max_lanes"])
	}
	if tdd, _ = model.NewTDD(set, profMergedTask(t, set, `{"max_lanes": 1}`), "b", model.DefaultMaxLanes); tdd["max_lanes"] != 1 {
		t.Errorf("the task's max_lanes = %v, want 1", tdd["max_lanes"])
	}
}

func TestProfMaxLanesMustBeAPositiveInteger(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"0", "-1", "true", `"2"`, "1.5", "null"} {
		profParseRefused(t, profDoc(`"max_lanes": `+bad), "max_lanes")
		profApplyRefused(t, profParse(t, profWithTiers()), `{"max_lanes": `+bad+`}`, "max_lanes must be")
	}
}

func TestProfACalibratedMaxLanesIsTheDefaultTheTaskAndProfileOverride(t *testing.T) {
	t.Parallel()
	tiers := map[string]any{"tiers": profTddTiers()}
	p := profParse(t, "")
	if tdd, _ := model.NewTDD(p, tiers, "b", 2); tdd["max_lanes"] != 2 {
		t.Errorf("calibrated = %v, want 2", tdd["max_lanes"])
	}
	withLanes := profTask(t, `{"max_lanes": 3}`)
	withLanes["tiers"] = profTddTiers()
	if tdd, _ := model.NewTDD(p, withLanes, "b", 2); tdd["max_lanes"] != 3 {
		t.Errorf("an explicit max_lanes = %v, want 3 over the calibrated 2", tdd["max_lanes"])
	}
	if tdd, _ := model.NewTDD(p, tiers, "b", model.DefaultMaxLanes); tdd["max_lanes"] != model.DefaultMaxLanes {
		t.Errorf("uncalibrated = %v", tdd["max_lanes"])
	}
}

// ---- CheckStatic ----

func profStaticJSON(t *testing.T, text string) map[string]any {
	t.Helper()
	return profTask(t, text)
}

func profStaticRefused(t *testing.T, text string, wants ...string) {
	t.Helper()
	err := model.CheckStatic(profStaticJSON(t, text))
	if err == nil {
		t.Errorf("CheckStatic(%s) passed; want it refused", text)
		return
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("CheckStatic(%s) = %q; want it to contain %q", text, err, want)
		}
	}
}

func TestProfAStaticCheckWithAKeyOtherThanNameAndCommandIsRefusedNamingTheCheck(t *testing.T) {
	t.Parallel()
	profStaticRefused(t, `{"name": "docs-lint", "command": ["true"], "order": 1}`, "docs-lint", "unknown keys ['order']", "only name and command")
	profStaticRefused(t, `{"name": "docs-lint", "command": ["true"], "zeta": 1, "alpha": 2}`, "['alpha', 'zeta']")
}

func TestProfTheRetiredGateKeysAreUnknownKeysOfAStaticCheck(t *testing.T) {
	t.Parallel()
	for _, extra := range []string{`"when": {"files": ["src/**"]}`, `"advisory": true`, `"reruns": 2`, `"base_check": true`, `"tier": "unit"`} {
		key := strings.Trim(strings.SplitN(extra, ":", 2)[0], `"`)
		profStaticRefused(t, `{"name": "docs-lint", "command": ["true"], `+extra+`}`, "docs-lint", "unknown keys ['"+key+"']")
	}
}

func TestProfTheForbiddenFlagIsNamedEvenWhenTheCheckAlsoHasAnUnknownKey(t *testing.T) {
	t.Parallel()
	profStaticRefused(t, `{"name": "unit", "order": 1, "command": ["agy", "--dangerously-skip-permissions"]}`, "--dangerously-skip-permissions", "unit")
	for _, flag := range []string{"--no-sandbox", "--bypass-sandbox", "--NO-SANDBOX", "--no-sandbox=1"} {
		profStaticRefused(t, `{"name": "unit", "command": ["x", "`+flag+`"]}`, flag)
	}
	if err := model.CheckStatic(profStaticJSON(t, `{"name": "unit", "command": ["grep", "--no-sandboxed", "a--no-sandbox"]}`)); err != nil {
		t.Errorf("a flag only inside another token is not a bypass: %v", err)
	}
}

func TestProfAStaticCheckWithoutACommandIsRefusedWithTheArgvMessage(t *testing.T) {
	t.Parallel()
	profStaticRefused(t, `{"name": "unit"}`, "must have a non-empty argv command", "unit")
}

func TestProfAStaticCommandThatIsNullFalseZeroOrEmptyIsRefused(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"null", "false", "0", `""`} {
		profStaticRefused(t, `{"name": "unit", "command": `+value+`}`, "must have a non-empty argv command", "unit")
	}
}

func TestProfAStaticCommandThatIsNotAListOfStringsIsRefusedWithoutPanicking(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"true", "5", `"pytest"`, "[1]", "[]", `["a", null]`, `{"a": 1}`, `[["a"]]`} {
		profStaticRefused(t, `{"name": "unit", "command": `+value+`}`, "must have a non-empty argv command", "unit")
	}
}

func TestProfAWellFormedStaticCheckPasses(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		`{"name": "unit", "command": ["go", "test"]}`,
		`{"name": "vet", "command": ["go", "vet", "./..."]}`,
	} {
		if err := model.CheckStatic(profStaticJSON(t, text)); err != nil {
			t.Errorf("CheckStatic(%s) = %v", text, err)
		}
	}
}
