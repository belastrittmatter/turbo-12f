package unit

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// prepProjects is a profile with three projects: the factory (go-json, its own build and
// timeouts), web (vitest-json), and chatbridge, declared and not started.
func prepProjects(e *prepEnv) {
	e.setProfile(map[string]any{"tiers": nil, "projects": map[string]any{
		"factory": map[string]any{
			"paths":              []any{"factory/**"},
			"test_report":        "go-json",
			"test_build_command": []any{"go", "-C", "factory", "build"},
			"build_timeout_s":    111,
			"qc_timeout_s":       222,
			"assertion_pattern":  `_test\.go:\d+`,
			"static":             []any{map[string]any{"name": "guard", "command": []any{"true"}}},
			"tiers": map[string]any{
				"unit": map[string]any{"command": []any{"go", "-C", "factory", "test", "./u"}, "globs": []any{"factory/tests/unit/**"}},
				"e2e":  map[string]any{"command": []any{"go", "-C", "factory", "test", "./e"}, "globs": []any{"factory/tests/e2e/**"}},
			},
		},
		"web": map[string]any{
			"paths":       []any{"web/**"},
			"test_report": "vitest-json",
			"tiers": map[string]any{
				"unit": map[string]any{"command": []any{"vp", "test", "run"}, "globs": []any{"web/**/*.test.ts"}},
			},
		},
		"chatbridge": map[string]any{"paths": []any{"chatbridge/**"}},
	}})
	e.setTask(map[string]any{"project": "factory"})
}

func TestPrepareARunOfAProjectUsesThatProjectsSettingsEverywhere(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepProjects(e)
	e.mustPrepare()
	run := e.run("demo-1")
	if run["project"] != "factory" || !slices.Equal(prepStrings(run["project_paths"]), []string{"factory/**"}) {
		t.Errorf("project %v paths %v", run["project"], run["project_paths"])
	}
	// The prepare timing runs the factory's unit command only, with its build and timeout.
	if len(e.tiers.runs) != 1 {
		t.Fatalf("%d tier runs, want 1", len(e.tiers.runs))
	}
	if spec := e.tiers.runs[0]; spec.Tier != "unit" || !slices.Equal(spec.Command, []string{"go", "-C", "factory", "test", "./u"}) ||
		!slices.Equal(spec.BuildCommand, []string{"go", "-C", "factory", "build"}) || spec.BuildTimeoutS != 111 {
		t.Errorf("unit run: %+v", spec)
	}
	// Red, green, refactor, final and QC read the run's tdd record.
	tdd := model.Obj(run["tdd"])
	if tdd["test_report"] != "go-json" || tdd["assertion_pattern"] != `_test\.go:\d+` ||
		model.Int(tdd["build_timeout_s"]) != 111 || model.Int(tdd["qc_timeout_s"]) != 222 ||
		!slices.Equal(model.StringList(tdd["test_build_command"]), []string{"go", "-C", "factory", "build"}) {
		t.Errorf("tdd record: %v", tdd)
	}
	if got := model.StringList(model.Obj(model.Obj(tdd["tiers"])["unit"])["command"]); !slices.Equal(got, []string{"go", "-C", "factory", "test", "./u"}) {
		t.Errorf("tdd unit command %v", got)
	}
	// The project's static checks are the run's static checks (the task adds the unit check of the fixture).
	static := model.List(run["static"])
	if len(static) != 2 || model.Obj(static[0])["name"] != "guard" {
		t.Errorf("static %v", static)
	}
}

func TestPrepareAnotherProjectGetsItsOwnSettingsNotTheFactorys(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepProjects(e)
	e.setTask(map[string]any{"project": "web", "touches": []any{"web/src"}})
	e.mustPrepare()
	run := e.run("demo-1")
	tdd := model.Obj(run["tdd"])
	if run["project"] != "web" || tdd["test_report"] != "vitest-json" || tdd["test_build_command"] != nil ||
		model.Int(tdd["build_timeout_s"]) != profile.DefaultBuildTimeoutS || tdd["assertion_pattern"] != "AssertionError" {
		t.Errorf("project %v tdd %v", run["project"], tdd)
	}
	if len(e.tiers.runs) != 1 || !slices.Equal(e.tiers.runs[0].Command, []string{"vp", "test", "run"}) || e.tiers.runs[0].BuildCommand != nil {
		t.Errorf("tier runs %+v", e.tiers.runs)
	}
	if tiers := model.Obj(tdd["tiers"]); len(tiers) != 1 || tiers["e2e"] != nil {
		t.Errorf("web has the factory's tiers: %v", tiers)
	}
	if !slices.Equal(model.StringList(run["touches"]), []string{"web/src"}) {
		t.Errorf("touches %v", run["touches"])
	}
}

func TestPrepareRefusesATaskThatDoesNotFitItsProject(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		task map[string]any
		want string
	}{
		"no project":              {map[string]any{"project": nil}, "task names no project: set project to one of chatbridge, factory, web"},
		"an unknown project":      {map[string]any{"project": "mobile"}, "unknown project mobile"},
		"a project with no tiers": {map[string]any{"project": "chatbridge"}, "project chatbridge has no tiers yet"},
		"touches of the other":    {map[string]any{"project": "factory", "touches": []any{"web/src"}}, `touches "web/src" is outside the paths of project factory`},
		"a touch outside all":     {map[string]any{"project": "web", "touches": []any{"web/src", "README.md"}}, `touches "README.md" is outside`},
	} {
		e := newPrep(t)
		prepProjects(e)
		e.setTask(c.task)
		e.refuses(c.want)
		e.untouched("demo-1")
		if len(e.tiers.runs) != 0 {
			t.Errorf("%s: %d tier runs happened before the refusal", name, len(e.tiers.runs))
		}
	}
}

func TestPrepareRefusesAProjectOfAProfileWithoutProjects(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setTask(map[string]any{"project": "factory"})
	e.refuses("task names project factory, but .t12/project.json declares no projects")
	e.untouched("demo-1")
	e.setTask(map[string]any{"project": nil})
	e.mustPrepare()
	if e.run("demo-1")["project"] != nil || e.run("demo-1")["project_paths"] != nil {
		t.Errorf("a repo without projects records project %v", e.run("demo-1")["project"])
	}
}

func TestPrepareRefusesAVersionTwoProfileWithAClearMessage(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.files[profile.Path] = `{"version": 2, "tiers": {"unit": {"command": ["go", "test"], "globs": ["t/**"]}}}`
	e.refuses(`version 2 is no longer read; set "version" to 3`)
	e.untouched("demo-1")
	if len(e.tiers.runs) != 0 {
		t.Error("tiers ran against a refused profile")
	}
}

func TestPrepareARunOfAProjectMayNotCarryTheProjectsOwnKeysInTheTaskFile(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepProjects(e)
	e.setTask(map[string]any{"test_report": "text"})
	e.refuses("test_report belongs in .t12/project.json, not in a task file")
	e.untouched("demo-1")
}
