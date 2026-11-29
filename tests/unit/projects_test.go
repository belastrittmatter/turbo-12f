package unit

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

const (
	unitTier = `"unit": {"command": ["go", "test"], "globs": ["tests/unit/**"]}`

	projectsProfile = `{
  "version": 3,
  "required_reviews": ["reviewer-bugs"],
  "protected_paths": ["guards"],
  "projects": {
    "factory": {
      "paths": ["factory/**"],
      "tiers": {"unit": {"command": ["go", "-C", "factory", "test"], "globs": ["factory/tests/unit/**"]}},
      "static": [{"name": "guard", "command": ["bun", "test"]}],
      "test_build_command": ["go", "-C", "factory", "build"],
      "test_report": "go-json",
      "assertion_pattern": "_test\\.go:\\d+",
      "not_red_pattern": "^panic:",
      "build_timeout_s": 600,
      "qc_timeout_s": 900
    },
    "web": {
      "paths": ["web/**"],
      "tiers": {"unit": {"command": ["vp", "test", "run"], "globs": ["web/**/*.test.ts"]}},
      "test_report": "vitest-json"
    },
    "chatbridge": {"paths": ["chatbridge/**"]}
  }
}`
)

func parseProjects(t *testing.T, text string) profile.Profile {
	t.Helper()
	p, err := profile.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func forTask(t *testing.T, p profile.Profile, task map[string]any) profile.Profile {
	t.Helper()
	got, err := p.ForTask(task)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestProjectsAProfileDeclaresProjectsWithTheirOwnTestSettings(t *testing.T) {
	t.Parallel()
	p := parseProjects(t, projectsProfile)
	if got := p.ProjectNames(); !slices.Equal(got, []string{"chatbridge", "factory", "web"}) {
		t.Fatalf("projects = %v", got)
	}
	f, w, c := p.Projects["factory"], p.Projects["web"], p.Projects["chatbridge"]
	if f.TestReport != "go-json" || f.BuildTimeoutS != 600 || f.QCTimeoutS != 900 || f.NotRedPattern != "^panic:" {
		t.Errorf("factory = %+v", f)
	}
	if w.TestReport != "vitest-json" || w.BuildTimeoutS != 300 || w.QCTimeoutS != 1800 || w.AssertionPattern != "AssertionError" {
		t.Errorf("web keeps the defaults of what it leaves out: %+v", w)
	}
	if len(c.Tiers) != 0 || !slices.Equal(c.Paths, []string{"chatbridge/**"}) {
		t.Errorf("chatbridge is declared and not started: %+v", c)
	}
	if p.Tiers != nil || p.Static != nil {
		t.Errorf("the top level holds tiers %v static %v: they belong to the projects", p.Tiers, p.Static)
	}
}

func TestProjectsAProfileWithoutProjectsStillWorksAtTheTopLevel(t *testing.T) {
	t.Parallel()
	p := parseProjects(t, `{"version": 3, "tiers": {`+unitTier+`}}`)
	got := forTask(t, p, map[string]any{"id": "x"})
	if got.Project != "" || got.Tiers["unit"].Command[0] != "go" {
		t.Errorf("%+v", got)
	}
}

func TestProjectsABadProjectsKeyIsRefusedWithTheReason(t *testing.T) {
	t.Parallel()
	one := func(project string) string { return `{"version": 3, "projects": {` + project + `}}` }
	cases := map[string]struct{ text, want string }{
		"the top-level tiers beside projects": {`{"version": 3, "tiers": {` + unitTier + `}, "projects": {"a": {"paths": ["a/**"]}}}`,
			"[tiers] belong inside a project when the profile declares projects"},
		"the top-level report beside projects": {`{"version": 3, "test_report": "go-json", "static": [], "projects": {"a": {"paths": ["a/**"]}}}`,
			"[static test_report] belong inside a project"},
		"top-level gates are renamed":   {`{"version": 3, "gates": [], "projects": {"a": {"paths": ["a/**"]}}}`, "`gates` was renamed `static`"},
		"a project's gates are renamed": {one(`"a": {"paths": ["a/**"], "gates": [{"name": "g", "command": ["x"]}]}`), "projects.a: `gates` was renamed `static`"},
		"no projects":                   {`{"version": 3, "projects": {}}`, "at least one project"},
		"projects is a list":            {`{"version": 3, "projects": []}`, "at least one project"},
		"a project that is a list":      {one(`"a": []`), "projects.a must be an object"},
		"an upper case name":            {one(`"Chat": {"paths": ["c/**"]}`), "a project name must match"},
		"no paths":                      {one(`"a": {}`), "projects.a: paths is required"},
		"empty paths":                   {one(`"a": {"paths": []}`), "projects.a.paths must be a non-empty list of relative globs"},
		"a glob leaving the repo":       {one(`"a": {"paths": ["../a/**"]}`), "relative globs"},
		"an absolute glob":              {one(`"a": {"paths": ["/a/**"]}`), "relative globs"},
		"an unknown key":                {one(`"a": {"paths": ["a/**"], "lint_command": ["x"]}`), "projects.a: unknown keys [lint_command]"},
		"a repo-wide key":               {one(`"a": {"paths": ["a/**"], "protected_paths": ["x"]}`), "unknown keys [protected_paths]"},
		"no unit tier":                  {one(`"a": {"paths": ["a/**"], "tiers": {"e2e": {"command": ["x"], "globs": ["a/e/**"]}}}`), "projects.a: tiers needs a unit tier"},
		"a null tiers":                  {one(`"a": {"paths": ["a/**"], "tiers": null}`), "projects.a: tiers must be"},
		"zero timeout":                  {one(`"a": {"paths": ["a/**"], "build_timeout_s": 0}`), "projects.a: build_timeout_s and qc_timeout_s must be > 0"},
		"unknown report":                {one(`"a": {"paths": ["a/**"], "test_report": "junit"}`), "projects.a: test_report must be one of [text go-json vitest-json]"},
		"a broken pattern":              {one(`"a": {"paths": ["a/**"], "assertion_pattern": "("}`), "projects.a: assertion_pattern is not a valid regular expression"},
		"an empty build command":        {one(`"a": {"paths": ["a/**"], "test_build_command": []}`), "projects.a.test_build_command must be a non-empty argv"},
		"a static check with no name":   {one(`"a": {"paths": ["a/**"], "static": [{"command": ["x"]}]}`), "projects.a: every static check needs a non-empty string name"},
	}
	for name, c := range cases {
		if _, err := profile.Parse([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestProjectsPathsThatCouldMatchOneFileAreRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		paths [2]string
		clash bool
	}{
		{"the same glob", [2]string{"a/**", "a/**"}, true},
		{"one inside the other", [2]string{"a/**", "a/docs/**"}, true},
		{"a file glob inside a directory", [2]string{"a/**", "a/*.md"}, true},
		{"everything and a directory", [2]string{"**", "b/**"}, true},
		{"a wildcard directory and a file", [2]string{"**/*.ts", "b/**"}, true},
		{"sibling directories", [2]string{"a/**", "b/**"}, false},
		{"directories sharing a name prefix", [2]string{"app/**", "app-ui/**"}, false},
		{"deeper siblings", [2]string{"src/a/**", "src/b/**"}, false},
	} {
		text := `{"version": 3, "projects": {"p": {"paths": ["` + c.paths[0] + `"]}, "q": {"paths": ["` + c.paths[1] + `"]}}}`
		_, err := profile.Parse([]byte(text))
		if c.clash != (err != nil && strings.Contains(err.Error(), "projects p and q overlap")) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestProjectsATaskTakesItsSettingsFromItsProject(t *testing.T) {
	t.Parallel()
	p := parseProjects(t, projectsProfile)
	f := forTask(t, p, map[string]any{"project": "factory", "touches": []any{"factory/internal", "factory/tests/unit/a_test.go"}})
	if f.Project != "factory" || !slices.Equal(f.ProjectPaths, []string{"factory/**"}) {
		t.Errorf("project %q paths %v", f.Project, f.ProjectPaths)
	}
	if f.TestReport != "go-json" || f.BuildTimeoutS != 600 || !slices.Equal(f.TestBuildCommand, []string{"go", "-C", "factory", "build"}) ||
		f.Tiers["unit"].Command[0] != "go" || len(f.Static) != 1 {
		t.Errorf("factory profile: %+v", f)
	}
	w := forTask(t, p, map[string]any{"project": "web"})
	if w.TestReport != "vitest-json" || w.Tiers["unit"].Command[0] != "vp" || len(w.Static) != 0 || w.TestBuildCommand != nil {
		t.Errorf("web profile: %+v", w)
	}
	for _, both := range []profile.Profile{f, w} {
		if !slices.Equal(both.ProtectedPaths, []string{"guards"}) || !slices.Equal(both.RequiredReviews, []string{"reviewer-bugs"}) {
			t.Errorf("a project does not change the repo-wide keys: %+v", both)
		}
	}
}

func TestProjectsATaskThatDoesNotFitItsProjectIsRefused(t *testing.T) {
	t.Parallel()
	p := parseProjects(t, projectsProfile)
	for name, c := range map[string]struct {
		task map[string]any
		want string
	}{
		"no project":            {map[string]any{"id": "x"}, "task names no project: set project to one of chatbridge, factory, web"},
		"a null project":        {map[string]any{"project": nil}, "task names no project"},
		"an unknown project":    {map[string]any{"project": "mobile"}, "unknown project mobile; .t12/project.json declares chatbridge, factory, web"},
		"a project not begun":   {map[string]any{"project": "chatbridge"}, "project chatbridge has no tiers yet"},
		"a number":              {map[string]any{"project": 3}, "project must be a non-empty string"},
		"a blank name":          {map[string]any{"project": " "}, "project must be a non-empty string"},
		"touches of another":    {map[string]any{"project": "factory", "touches": []any{"web/src"}}, `touches "web/src" is outside the paths of project factory (factory/**)`},
		"one touch of two":      {map[string]any{"project": "factory", "touches": []any{"factory/x", "README.md"}}, `touches "README.md" is outside`},
		"the repo root":         {map[string]any{"project": "factory", "touches": []any{"."}}, `touches "." is outside`},
		"a parent of the paths": {map[string]any{"project": "web", "touches": []any{"web/../factory"}}, `touches "web/../factory" is outside`},
	} {
		if _, err := p.ForTask(c.task); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
	plain := parseProjects(t, `{"version": 3, "tiers": {`+unitTier+`}}`)
	if _, err := plain.ForTask(map[string]any{"project": "factory"}); err == nil ||
		!strings.Contains(err.Error(), "task names project factory, but .t12/project.json declares no projects") {
		t.Errorf("a profile with no projects accepted a project: %v", err)
	}
}

func TestProjectsTheMergeStillTightensAndNeverLoosens(t *testing.T) {
	t.Parallel()
	p := parseProjects(t, projectsProfile)
	task := func(extra map[string]any) map[string]any {
		out := map[string]any{"id": "x", "project": "factory"}
		maps.Copy(out, extra)
		return out
	}
	apply := func(extra map[string]any) (map[string]any, error) {
		effective, err := p.ForTask(task(extra))
		if err != nil {
			t.Fatal(err)
		}
		return profile.Apply(effective, task(extra))
	}
	merged, err := apply(map[string]any{"static": []any{map[string]any{"name": "extra", "command": []any{"true"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if static := merged["static"].([]any); len(static) != 2 || static[0].(map[string]any)["name"] != "guard" || static[1].(map[string]any)["name"] != "extra" {
		t.Errorf("the project's static checks run first, then the task's: %v", static)
	}
	if merged["project"] != "factory" {
		t.Errorf("merged project = %v", merged["project"])
	}
	for name, c := range map[string]struct {
		extra map[string]any
		want  string
	}{
		"other tiers":         {map[string]any{"tiers": map[string]any{"unit": map[string]any{"command": []any{"true"}, "globs": []any{"a/**"}}}}, "the project profile fixes it"},
		"a static name clash": {map[string]any{"static": []any{map[string]any{"name": "guard", "command": []any{"true"}}}}, "clash with the project profile's static checks"},
		"gates in a task":     {map[string]any{"gates": []any{}}, "`gates` was renamed `static`"},
		"a test report":       {map[string]any{"test_report": "text"}, "test_report belongs in .t12/project.json"},
		"a build command":     {map[string]any{"test_build_command": []any{"true"}}, "test_build_command belongs in .t12/project.json"},
		"another assertion":   {map[string]any{"assertion_pattern": "x"}, "the project profile fixes it"},
	} {
		_, err := apply(c.extra)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
	// web leaves assertion_pattern out, so a task may set it, as in a profile without projects.
	web, err := p.ForTask(map[string]any{"id": "w", "project": "web"})
	if err != nil {
		t.Fatal(err)
	}
	merged, err = profile.Apply(web, map[string]any{"id": "w", "project": "web", "assertion_pattern": "AssertionError: .*"})
	if err != nil {
		t.Fatal(err)
	}
	if merged["assertion_pattern"] != "AssertionError: .*" {
		t.Errorf("assertion_pattern = %v", merged["assertion_pattern"])
	}
}
