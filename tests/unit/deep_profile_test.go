package unit

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// mergedEngineer is the engineer mode a task gets under a profile: its project's view, the merge.
func mergedEngineer(t *testing.T, profileText, task string) any {
	t.Helper()
	p := profParse(t, profileText)
	view, err := p.ForTask(profTask(t, task))
	if err != nil {
		t.Fatal(err)
	}
	return profApply(t, view, task)["engineer"]
}

func TestTheEngineerModeComesFromTheProfileAndTheTaskWins(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		profile, task string
		want          any
	}{
		"neither sets it":            {profWithTiers(), `{"id": "t"}`, nil},
		"the profile sets it":        {profWithTiers(`"engineer": "deep"`), `{"id": "t"}`, "deep"},
		"the task sets it":           {profWithTiers(), `{"id": "t", "engineer": "deep"}`, "deep"},
		"the task wins over deep":    {profWithTiers(`"engineer": "deep"`), `{"id": "t", "engineer": "tdd"}`, "tdd"},
		"the task wins over default": {profWithTiers(`"engineer": "tdd"`), `{"id": "t", "engineer": "deep"}`, "deep"},
	} {
		if got := mergedEngineer(t, c.profile, c.task); got != c.want {
			t.Errorf("%s: engineer = %v, want %v", name, got, c.want)
		}
	}
}

func TestTheEngineerModeMaySitOnAProjectAndOnTheTopLevelAtOnce(t *testing.T) {
	t.Parallel()
	doc := `{"version": 3, "engineer": "tdd", "projects": {
		"a": {"paths": ["a/**"], "engineer": "deep", "tiers": {` + unitTier + `}},
		"b": {"paths": ["b/**"], "tiers": {` + unitTier + `}}}}`
	for task, want := range map[string]any{`{"id": "t", "project": "a"}`: "deep", `{"id": "t", "project": "b"}`: "tdd",
		`{"id": "t", "project": "a", "engineer": "tdd"}`: "tdd"} {
		if got := mergedEngineer(t, doc, task); got != want {
			t.Errorf("%s: engineer = %v, want %v", task, got, want)
		}
	}
}

func TestAnEngineerModeThatIsNeitherTddNorDeepIsRefused(t *testing.T) {
	t.Parallel()
	profParseRefused(t, profWithTiers(`"engineer": "fast"`), `engineer must be one of [tdd deep], got "fast"`)
	profParseRefused(t, `{"version": 3, "projects": {"a": {"paths": ["a/**"], "engineer": "fast"}}}`, `engineer must be one of [tdd deep]`)
	profApplyRefused(t, profParse(t, profWithTiers()), `{"id": "t", "engineer": "fast"}`, `engineer must be one of [tdd deep]`)
	profApplyRefused(t, profParse(t, profWithTiers()), `{"id": "t", "engineer": 3}`, "task: engineer must be a str")
}

func TestARunRecordsTheEngineerModeAndAnOldRunIsTdd(t *testing.T) {
	t.Parallel()
	for task, want := range map[string]string{profRunTask: "tdd", profWith(t, `"engineer": "deep"`): "deep", profWith(t, `"engineer": "tdd"`): "tdd"} {
		run := profNewRun(t, task, model.NewRunOptions{})
		if run["engineer"] != want || model.EngineerMode(run) != want {
			t.Errorf("%s: engineer %v, want %s", task, run["engineer"], want)
		}
	}
	if got := model.EngineerMode(model.Run{}); got != "tdd" {
		t.Errorf("a run with no mode is %q, want tdd", got)
	}
}

func TestADeepRepairSendsEverySourceToTheEngineer(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ source, mode string }{
		{model.RepairFromStatic, "repair"},
		{model.RepairFromStaticTest, "repair"},
		{model.RepairFromVerification, "repair"},
		{model.RepairFromReview, "review-fix"},
		{model.RepairFromTierOverflow, "repair"},
		{model.RepairFromMutation, "mutant"},
	} {
		run := gtModelRun(t, "qc")
		run["engineer"] = "deep"
		phase, err := model.RepairOrPause(run, c.source, gtRef("report-1.txt"))
		loop := model.Obj(run["tdd"])
		if err != nil || phase != "tdd" || loop["step"] != "engineer" || loop["mode"] != c.mode {
			t.Errorf("%s: phase %q (%v) step %v mode %v, want tdd at the engineer in mode %s", c.source, phase, err, loop["step"], loop["mode"], c.mode)
		}
		if got := model.NextStep(run); got != "engineer: engineer" {
			t.Errorf("%s: next = %q", c.source, got)
		}
	}
}

func TestADeepRepairPastTheCapPausesAndResumesAtTheEngineer(t *testing.T) {
	t.Parallel()
	run := gtModelRun(t, "qc")
	run["engineer"] = "deep"
	b := model.Obj(run["budgets"])
	b["repairs_used"] = b["repair_cap"]
	phase, err := model.RepairOrPause(run, model.RepairFromReview, gtRef("r.txt"))
	if err != nil || phase != "paused" || model.Obj(run["tdd"])["step"] != "engineer" {
		t.Errorf("phase %q (%v) step %v, want paused with the engineer next", phase, err, model.Obj(run["tdd"])["step"])
	}
}

func TestTheEngineerRoleIsBuiltInAndTheDeepToolsAreItsOwn(t *testing.T) {
	t.Parallel()
	p := profParse(t, "")
	if p.Roles["engineer"].Kind != "engineer" || !slices.Contains(profile.Kinds, "engineer") {
		t.Errorf("roles %v kinds %v: the engineer is a built-in role of its own kind", p.Roles, profile.Kinds)
	}
}
