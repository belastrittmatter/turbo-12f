package unit

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	profTiers = `"tiers": {"unit": {"command": ["go", "test", "./tests/unit/..."], "globs": ["tests/unit/**"]}}`
	profGate  = `{"name": "unit", "command": ["go", "test"]}`
)

// profDoc is a version-2 profile document with the given extra members.
func profDoc(members ...string) string {
	return "{" + strings.Join(append([]string{`"version": 3`}, members...), ",") + "}"
}

// profWithTiers is profDoc with the unit tier the tests need so a task can be merged.
func profWithTiers(members ...string) string {
	return profDoc(append([]string{profTiers}, members...)...)
}

// profParse parses text; "" is a repo without a profile file.
func profParse(t *testing.T, text string) profile.Profile {
	t.Helper()
	var data []byte
	if text != "" {
		data = []byte(text)
	}
	p, err := profile.Parse(data)
	if err != nil {
		t.Fatalf("Parse(%s): %v", text, err)
	}
	return p
}

// profTask decodes a task file as the factory does, so numbers are json.Number.
func profTask(t *testing.T, text string) map[string]any {
	t.Helper()
	var task map[string]any
	if err := store.Decode([]byte(text), &task); err != nil {
		t.Fatalf("task %s: %v", text, err)
	}
	return task
}

func profApply(t *testing.T, p profile.Profile, task string) map[string]any {
	t.Helper()
	merged, err := profile.Apply(p, profTask(t, task))
	if err != nil {
		t.Fatalf("Apply(%s): %v", task, err)
	}
	return merged
}

func profApplyRefused(t *testing.T, p profile.Profile, task, want string) {
	t.Helper()
	merged, err := profile.Apply(p, profTask(t, task))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Apply(%s) = %v, %v; want an error containing %q", task, merged, err, want)
	}
}

func profParseRefused(t *testing.T, text, want string) {
	t.Helper()
	if _, err := profile.Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Parse(%s) = %v; want an error containing %q", text, err, want)
	}
}

// profNums prints the values space-separated; json.Number prints as written.
func profNums(values ...any) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = fmt.Sprint(v)
	}
	return strings.Join(parts, " ")
}

func profJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := store.Canonical(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestProfSecurityRootsAlwaysNameTheProfileFolder(t *testing.T) {
	t.Parallel()
	none := profParse(t, "")
	if roots := none.SecurityRoots(); !slices.Equal(roots, []string{".t12"}) {
		t.Errorf("roots without a profile = %q, want [.t12]", roots)
	}
	listed := profParse(t, profDoc(`"security_review_paths": ["src/auth", "./src/auth", "docs/../ops"]`))
	if roots := listed.SecurityRoots(); !slices.Equal(roots, []string{"ops", "src/auth", ".t12"}) {
		t.Errorf("roots = %q, want the cleaned, sorted, deduplicated paths then .t12", roots)
	}
}

func TestProfBuiltinRolesAreTheTddRolesTwoReviewersAndTheVerifier(t *testing.T) {
	t.Parallel()
	for _, p := range []profile.Profile{profParse(t, ""), profParse(t, profDoc())} {
		kinds := map[string]string{}
		for name, role := range p.Roles {
			kinds[name] = role.Kind
		}
		want := map[string]string{"analyzer": "analyzer", "red": "red", "green": "green",
			"refactor": "refactor", "reviewer-bugs": "review", "reviewer-quality": "review", "verifier": "verifier", "engineer": "engineer"}
		if !reflect.DeepEqual(kinds, want) {
			t.Errorf("roles = %v, want %v", kinds, want)
		}
		if got := profile.ReviewRoles(p.Roles); !slices.Equal(got, model.DefaultReviews) {
			t.Errorf("review roles = %q", got)
		}
	}
	custom := profParse(t, profDoc(`"roles": {"ux-copy": {"kind": "review", "prompt": "./.t12/prompts/ux.md", "skills": ["copy"]}}`,
		`"required_reviews": ["reviewer-bugs", "ux-copy"]`))
	if got := profile.ReviewRoles(custom.Roles); !slices.Equal(got, []string{"reviewer-bugs", "reviewer-quality", "ux-copy"}) {
		t.Errorf("review roles = %q, want the built-in and the project's, sorted", got)
	}
	if role := custom.Roles["ux-copy"]; role.Prompt != ".t12/prompts/ux.md" || !slices.Equal(role.Skills, []string{"copy"}) {
		t.Errorf("ux-copy = %+v, want the cleaned prompt path and its skills", role)
	}
}

func TestProfABuiltinRoleCannotChangeKindAndUnknownKindsAreRefused(t *testing.T) {
	t.Parallel()
	cases := map[string][2]string{
		"built-in changes kind":         {profDoc(`"roles": {"green": {"kind": "review"}}`), "is built in as kind"},
		"required review not a role":    {profDoc(`"required_reviews": ["security"]`), "are not review roles"},
		"the old reviewer role is gone": {profDoc(`"required_reviews": ["reviewer"]`), "are not review roles"},
		"required review not review":    {profDoc(`"required_reviews": ["green"]`), "are not review roles"},
		"old kind is not a kind":        {profDoc(`"roles": {"builder": {"kind": "builder"}}`), "kind must be one of"},
		"kind is not a string":          {profDoc(`"roles": {"qa": {"kind": 3}}`), "kind must be one of"},
		"role name with a space":        {profDoc(`"roles": {"a b": {"kind": "review"}}`), "a role name must match"},
		"role with an extra key":        {profDoc(`"roles": {"qa": {"kind": "review", "model": "x"}}`), "must be an object of kind, prompt and skills"},
		"role that is not an object":    {profDoc(`"roles": {"qa": "review"}`), "must be an object of kind, prompt and skills"},
		"absolute prompt":               {profDoc(`"roles": {"qa": {"kind": "review", "prompt": "/etc/x"}}`), "prompt must be a relative path"},
		"prompt leaving the repo":       {profDoc(`"roles": {"qa": {"kind": "review", "prompt": "../x"}}`), "prompt must be a relative path"},
		"skill name with a slash":       {profDoc(`"roles": {"qa": {"kind": "review", "skills": ["a/b"]}}`), "skills must be a list of names"},
		"skills not a list":             {profDoc(`"roles": {"qa": {"kind": "review", "skills": "copy"}}`), "skills must be a list of names"},
		"roles not an object":           {profDoc(`"roles": []`), "roles must be an object"},
		"roles null":                    {profDoc(`"roles": null`), "roles"},
	}
	for _, c := range cases {
		profParseRefused(t, c[0], c[1])
	}
}

func TestProfAMalformedProfileIsRefused(t *testing.T) {
	t.Parallel()
	tier := func(body string) string { return profDoc(`"tiers": {"unit": {` + body + `}}`) }
	cases := []struct{ text, want string }{
		{`[]`, "not a valid JSON object"},
		{`not json`, "not a valid JSON object"},
		{`{"version": 1}`, "version must be 3"},
		{`{"version": 4}`, "version must be 3"},
		{`{}`, "version must be 3"},
		{profDoc(`"gatez": []`), "unknown keys [gatez]"},
		{profDoc(`"protected_paths": ["../x"]`), "protected_paths must be a list of relative paths"},
		{profDoc(`"protected_paths": ["/x"]`), "protected_paths must be a list of relative paths"},
		{profDoc(`"protected_paths": [".git/hooks"]`), "protected_paths must be a list of relative paths"},
		{profDoc(`"protected_paths": [""]`), "protected_paths must be a list of relative paths"},
		{profDoc(`"security_review_paths": ["."]`), "security_review_paths must be a list of relative paths"},
		{profDoc(`"op_limit": true`), "op_limit must be an integer"},
		{profDoc(`"op_limit": 1.5`), "op_limit must be an integer"},
		{profDoc(`"op_limit": "9"`), "op_limit must be an integer"},
		{profDoc(`"time_limit_s": null`), "time_limit_s"},
		{profDoc(`"cycle_limit": 0`), "cycle_limit must be > 0"},
		{profDoc(`"attempt_limit": -2`), "attempt_limit must be > 0"},
		{profDoc(`"attempt_limit": "3"`), "attempt_limit must be an integer"},
		{profDoc(`"max_lanes": 0`), "max_lanes must be > 0"},
		{tier(`"command": [], "globs": ["tests/**"]`), "tiers.unit.command must be a non-empty argv"},
		{tier(`"command": "pytest", "globs": ["tests/**"]`), "tiers must be an object"},
		{tier(`"command": [1], "globs": ["tests/**"]`), "tiers must be an object"},
		{tier(`"command": ["go", null], "globs": ["tests/**"]`), "non-empty argv"},
		{tier(`"command": ["go"], "globs": []`), "tiers.unit.globs must be a non-empty list of relative globs"},
		{tier(`"command": ["go"], "globs": ["/abs/**"]`), "relative globs"},
		{tier(`"command": ["go"], "globs": ["../x/**"]`), "relative globs"},
		{tier(`"command": ["go"], "globs": ["a/../x"]`), "relative globs"},
		{tier(`"command": ["go"], "globs": [" "]`), "relative globs"},
		{profDoc(`"lint_command": []`), "lint_command must be a non-empty argv"},
		{profDoc(`"lint_command": "ruff"`), "lint_command must be"},
		{profDoc(`"lint_command": [" "]`), "lint_command must be a non-empty argv"},
		{profDoc(`"assertion_pattern": "("`), "assertion_pattern is not a valid regular expression"},
		{profDoc(`"assertion_pattern": null`), "assertion_pattern"},
		{profDoc(`"failure_count_pattern": "no group"`), "failure_count_pattern needs a capture group"},
		{profDoc(`"failure_count_pattern": "("`), "failure_count_pattern is not a valid regular expression"},
		{profDoc(`"not_red_pattern": "("`), "not_red_pattern is not a valid regular expression"},
		{profDoc(`"red_stub_max_lines": -1`), "red_stub_max_lines must be >= 0"},
		{profDoc(`"red_stub_max_lines": true`), "red_stub_max_lines must be an integer"},
		{profDoc(`"refactor_skip_max_lines": -1`), "refactor_skip_max_lines must be >= 0"},
		{profDoc(`"refactor_skip_max_lines": false`), "refactor_skip_max_lines must be an integer"},
		{profDoc(`"static": [1]`), "static must be a list of static check objects"},
		{profDoc(`"static": [{"command": ["x"]}]`), "every static check needs a non-empty string name"},
		{profDoc(`"static": [{"name": ["x"]}]`), "every static check needs a non-empty string name"},
		{profDoc(`"gates": []`), "`gates` was renamed `static`: rename the key"},
		{profDoc(`"gates": [{"name": "unit", "command": ["x"]}]`), "`gates` was renamed `static`"},
		{profDoc(`"require_probes": "yes"`), "require_probes must be a boolean"},
		{profDoc(`"required_reviews": [null]`), "required_reviews"},
		{profDoc(`"verify_deps": [null]`), "verify_deps"},
		{profDoc(`"verify_deps": null`), "verify_deps"},
		{profDoc(`"verify_deps": "node_modules"`), "verify_deps must be a list of strings"},
		{profDoc(`"build_timeout_s": null`), "build_timeout_s"},
		{profDoc(`"test_report": null`), "test_report"},
		{profDoc(`"tiers": null`), "tiers"},
		{profDoc(`"name": null`), "name"},
		{profDoc(`"sandbox_adapter": 3`), "sandbox_adapter must be a string"},
	}
	for _, c := range cases {
		profParseRefused(t, c.text, c.want)
	}
}

func TestProfNullIsAllowedOnlyWhereTheProfileSaysNone(t *testing.T) {
	t.Parallel()
	p := profParse(t, profDoc(`"lint_command": null`, `"failure_count_pattern": null`))
	if p.LintCommand != nil || p.FailureCountPattern != "" {
		t.Errorf("lint %v, count %q: null means unset", p.LintCommand, p.FailureCountPattern)
	}
}

func TestProfTheTddKeysAreValidatedAndDefaulted(t *testing.T) {
	t.Parallel()
	merged := profApply(t, profParse(t, profWithTiers()), `{"id": "t"}`)
	if got := profJSON(t, merged["tiers"]); got != `{"unit":{"command":["go","test","./tests/unit/..."],"globs":["tests/unit/**"]}}` {
		t.Errorf("tiers = %s", got)
	}
	if merged["lint_command"] != nil || merged["failure_count_pattern"] != nil {
		t.Errorf("lint %v, count %v: want none", merged["lint_command"], merged["failure_count_pattern"])
	}
	if got := profNums(merged["assertion_pattern"], merged["red_stub_max_lines"], merged["refactor_skip_max_lines"]); got != "AssertionError 10 5" {
		t.Errorf("defaults = %s", got)
	}

	full := profParse(t, profDoc(
		`"tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/**", "**/*_test.go"]}}`,
		`"lint_command": ["golangci-lint", "run"]`, `"assertion_pattern": "assert|Error"`,
		`"failure_count_pattern": "(\\d+) failed"`, `"red_stub_max_lines": 3`,
		`"refactor_skip_max_lines": 0`, `"cycle_limit": 9`, `"attempt_limit": 2`))
	merged = profApply(t, full, `{"id": "t"}`)
	if got := profJSON(t, merged["tiers"]); !strings.Contains(got, `"globs":["tests/**","**/*_test.go"]`) {
		t.Errorf("tiers = %s", got)
	}
	if got := profJSON(t, merged["lint_command"]); got != `["golangci-lint","run"]` {
		t.Errorf("lint_command = %s", got)
	}
	if merged["failure_count_pattern"] != `(\d+) failed` || merged["assertion_pattern"] != "assert|Error" {
		t.Errorf("patterns = %v, %v", merged["assertion_pattern"], merged["failure_count_pattern"])
	}
	if got := profNums(merged["red_stub_max_lines"], merged["cycle_limit"], merged["attempt_limit"], merged["refactor_skip_max_lines"]); got != "3 9 2 0" {
		t.Errorf("numbers = %s", got)
	}
}

func TestProfTiersAreRequiredFromTheProfileOrTheTask(t *testing.T) {
	t.Parallel()
	for name, p := range map[string]profile.Profile{"profile without tiers": profParse(t, profDoc()), "no profile": profParse(t, "")} {
		profApplyRefused(t, p, `{"id": "t"}`, "tiers is required")
		merged := profApply(t, p, `{"id": "t", "tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/**"]}}}`)
		if merged["tiers"] == nil {
			t.Errorf("%s: a task with tiers must merge", name)
		}
	}
	profApplyRefused(t, profParse(t, ""), `{"id": "t", "tiers": null}`, "tiers must be")
	profApplyRefused(t, profParse(t, ""), `{"id": "t", "tiers": {"e2e": {"command": ["x"], "globs": ["e/**"]}}}`, "needs a unit tier")
}

func TestProfATaskMaySetTheTddKeysOnlyWhereTheProfileDoesNot(t *testing.T) {
	t.Parallel()
	base := profParse(t, profWithTiers())
	merged := profApply(t, base, `{"lint_command": ["golangci-lint", "run"], "failure_count_pattern": "(\\d+) failed"}`)
	if got := profJSON(t, merged["lint_command"]); got != `["golangci-lint","run"]` {
		t.Errorf("lint_command = %s, want the task's", got)
	}
	if merged["failure_count_pattern"] != `(\d+) failed` {
		t.Errorf("failure_count_pattern = %v", merged["failure_count_pattern"])
	}

	fixed := profParse(t, profWithTiers(`"assertion_pattern": "AssertionError"`, `"red_stub_max_lines": 10`,
		`"refactor_skip_max_lines": 5`, `"lint_command": ["ruff"]`, `"failure_count_pattern": "(\\d+) failed"`,
		`"sandbox_adapter": "docker"`, `"sandbox_image": "img:1"`))
	for _, loosen := range []struct{ task, want string }{
		{`{"tiers": {"unit": {"command": ["true"], "globs": ["tests/unit/**"]}}}`, "task sets tiers="},
		{`{"assertion_pattern": "."}`, "task sets assertion_pattern='.' but the project profile fixes it at 'AssertionError'"},
		{`{"red_stub_max_lines": 1000}`, "task sets red_stub_max_lines=1000 but the project profile fixes it at 10"},
		{`{"refactor_skip_max_lines": 1000}`, "task sets refactor_skip_max_lines=1000"},
		{`{"lint_command": ["true"]}`, "task sets lint_command=['true'] but the project profile fixes it at ['ruff']"},
		{`{"lint_command": null}`, "task sets lint_command=None"},
		{`{"failure_count_pattern": "(x)"}`, "task sets failure_count_pattern="},
		{`{"sandbox_adapter": "none"}`, "task sets sandbox_adapter='none' but the project profile fixes it at 'docker'"},
		{`{"sandbox_image": "other"}`, "task sets sandbox_image='other'"},
	} {
		profApplyRefused(t, fixed, loosen.task, loosen.want)
	}
	// Repeating the profile's own value is not loosening it.
	profApply(t, fixed, `{"assertion_pattern": "AssertionError", "red_stub_max_lines": 10, "lint_command": ["ruff"], "sandbox_adapter": "docker"}`)
}

func TestProfATaskMayOnlyFixTiersWhereTheProfileHasNone(t *testing.T) {
	t.Parallel()
	task := `{"tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/**"]}}}`
	merged := profApply(t, profParse(t, profDoc()), task)
	if got := profJSON(t, merged["tiers"]); got != `{"unit":{"command":["go","test"],"globs":["tests/**"]}}` {
		t.Errorf("tiers = %s", got)
	}
	// The profile's own tiers cannot be extended, reworded or dropped by a task.
	withE2E := profParse(t, profDoc(
		`"tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/**"]},
		           "e2e": {"command": ["go", "test", "./e"], "globs": ["e/**"]}}`))
	for name, changed := range map[string]string{
		"e2e dropped":           task,
		"e2e command reworded":  `{"tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/**"]}, "e2e": {"command": ["go", "test", "./other"], "globs": ["e/**"]}}}`,
		"unit command reworded": `{"tiers": {"unit": {"command": ["go", "vet"], "globs": ["tests/**"]}, "e2e": {"command": ["go", "test", "./e"], "globs": ["e/**"]}}}`,
		"unit globs narrowed":   `{"tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/a/**"]}, "e2e": {"command": ["go", "test", "./e"], "globs": ["e/**"]}}}`,
		"e2e globs widened":     `{"tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/**"]}, "e2e": {"command": ["go", "test", "./e"], "globs": ["e/**", "x/**"]}}}`,
	} {
		if merged, err := profile.Apply(withE2E, profTask(t, changed)); err == nil || !strings.Contains(err.Error(), "the project profile fixes it at") {
			t.Errorf("%s: Apply = %v, %v; want the tiers refused as fixed", name, merged, err)
		}
	}
	same := `{"tiers": {"e2e": {"globs": ["e/**"], "command": ["go", "test", "./e"]}, "unit": {"globs": ["tests/**"], "command": ["go", "test"]}}}`
	profApply(t, withE2E, same)
}

func TestProfTaskTiersAreValidatedLikeTheProfilesWhenTheProfileHasNone(t *testing.T) {
	t.Parallel()
	none := profParse(t, "")
	for _, c := range []struct{ tiers, want string }{
		{`"unit": {"command": [], "globs": ["a/**"]}`, "task: tiers.unit.command must be a non-empty argv"},
		{`"unit": {"command": ["x"], "globs": ["../a"]}`, "task: tiers.unit.globs must be a non-empty list of relative globs"},
		{`"unit": {"command": ["x"], "globs": []}`, "tiers.unit.globs"},
		{`"unit": {"command": ["x"], "globs": ["a"]}, "smoke": {"command": ["x"], "globs": ["a"]}`, `not "smoke"`},
		{`"unit": {"command": ["x"], "globs": ["a"], "select_command": ["y"]}`, "task: tiers must be an object of tiers"},
		{`"unit": {"command": ["x"], "globs": ["a"], "map_command": ["y"]}`, "task: tiers must be an object of tiers"},
		{`"unit": {"command": ["x"], "globs": ["a"]}, "integration": {"command": ["x"], "globs": ["a"]}`, `not "integration"`},
		{`"unit": {"command": ["x"], "globs": ["a"], "select_comand": ["y"]}`, "task: tiers must be an object of tiers"},
		{`"unit": {"command": "x", "globs": ["a"]}`, "task: tiers must be an object of tiers"},
		{`"integration": {"command": ["x"], "globs": ["a"]}`, "needs a unit tier"},
	} {
		profApplyRefused(t, none, `{"tiers": {`+c.tiers+`}}`, c.want)
	}
	profApplyRefused(t, none, `{"tiers": []}`, "task: tiers must be an object of tiers")
	profApplyRefused(t, none, `{"tiers": "go test"}`, "task: tiers must be an object of tiers")
}

func TestProfATaskWithoutSettingsTakesTheProfile(t *testing.T) {
	t.Parallel()
	merged := profApply(t, profParse(t, profWithTiers(`"static": [`+profGate+`]`, `"op_limit": 9`)), `{"id": "t"}`)
	if want := []any{profTask(t, profGate)}; !reflect.DeepEqual(merged["static"], want) {
		t.Errorf("static = %v, want %v", merged["static"], want)
	}
	if fmt.Sprint(merged["op_limit"]) != "9" {
		t.Errorf("op_limit = %v, want the profile's 9", merged["op_limit"])
	}
	if merged["id"] != "t" {
		t.Errorf("the task's own keys must survive the merge: %v", merged)
	}
}

func TestProfATaskCanTightenButNeverLoosenTheProfile(t *testing.T) {
	t.Parallel()
	base := profParse(t, profWithTiers(`"static": [`+profGate+`]`, `"required_reviews": ["reviewer-bugs"]`,
		`"sandbox_adapter": "docker"`, `"require_probes": true`, `"roles": {"ux-copy": {"kind": "review"}}`,
		`"protected_paths": ["guards"]`, `"security_review_paths": ["auth"]`))
	extra := `{"name": "lint", "command": ["ruff", "check"]}`
	merged := profApply(t, base, `{"static": [`+extra+`], "required_reviews": ["ux-copy", "reviewer-bugs"], "require_probes": false}`)
	if want := []any{profTask(t, profGate), profTask(t, extra)}; !reflect.DeepEqual(merged["static"], want) {
		t.Errorf("static = %v, want the profile's first then the task's", merged["static"])
	}
	if want := []any{"reviewer-bugs", "ux-copy"}; !reflect.DeepEqual(merged["required_reviews"], want) {
		t.Errorf("required_reviews = %v, want the union without repeats", merged["required_reviews"])
	}
	if merged["require_probes"] != true {
		t.Errorf("require_probes = %v, want true: a task cannot switch the profile's probes off", merged["require_probes"])
	}
	for _, c := range []struct{ task, want string }{
		{`{"sandbox_adapter": "none"}`, "fixes it at 'docker'"},
		{`{"static": [` + profGate + `]}`, "task static checks ['unit'] clash with the project profile's static checks"},
		{`{"static": [{"name": "b", "command": ["x"]}, {"name": "unit", "command": ["y"]}]}`, "clash"},
		{`{"gates": [` + profGate + `]}`, "task: `gates` was renamed `static`"},
		{`{"protected_paths": []}`, "protected_paths belongs in .t12/project.json, not in a task file"},
		{`{"security_review_paths": []}`, "security_review_paths belongs in .t12/project.json"},
	} {
		profApplyRefused(t, base, c.task, c.want)
	}
	// A task may also turn probes on where the profile does not.
	on := profApply(t, profParse(t, profWithTiers()), `{"require_probes": true}`)
	if on["require_probes"] != true {
		t.Errorf("require_probes = %v, want true", on["require_probes"])
	}
	off := profApply(t, profParse(t, profWithTiers(`"require_probes": false`)), `{}`)
	if off["require_probes"] != false {
		t.Errorf("require_probes = %v, want the profile's false", off["require_probes"])
	}
}

func TestProfATaskMayOnlyNarrowTheProfilesVerifyDeps(t *testing.T) {
	t.Parallel()
	base := profParse(t, profWithTiers(`"verify_deps": [".venv", "node_modules"]`))
	merged := profApply(t, base, `{"verify_deps": [".venv"]}`)
	if want := []any{".venv"}; !reflect.DeepEqual(merged["verify_deps"], want) {
		t.Errorf("verify_deps = %v, want %v", merged["verify_deps"], want)
	}
	if merged = profApply(t, base, `{"verify_deps": ["./node_modules"]}`); len(merged["verify_deps"].([]any)) != 1 {
		t.Errorf("an entry that normalizes to a listed one narrows: %v", merged["verify_deps"])
	}
	if merged = profApply(t, base, `{}`); !reflect.DeepEqual(merged["verify_deps"], []any{".venv", "node_modules"}) {
		t.Errorf("a task without deps takes the profile's: %v", merged["verify_deps"])
	}
	profApplyRefused(t, base, `{"verify_deps": ["vendor"]}`, "task verify_deps ['vendor'] are not in the project profile's list")
	profApplyRefused(t, base, `{"verify_deps": [".venv", "vendor", "a"]}`, "['a', 'vendor']")
}

func TestProfVerifyDepsMayNotOverlapAProtectedPath(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ protected, dep string }{
		{"guards", "guards"},
		{"guards", "guards/__pycache__"},
		{"guards/a/b.py", "guards"},
		{"guards/a/b.py", "guards/a"},
		{"guards/a/b.py", "guards/a/b.py"},
	} {
		base := profParse(t, profWithTiers(`"protected_paths": ["`+c.protected+`"]`, `"verify_deps": ["`+c.dep+`", ".venv"]`))
		profApplyRefused(t, base, `{"verify_deps": ["`+c.dep+`"]}`, "overlaps protected path")
		// The profile's own list is checked too, even when the task says nothing.
		profApplyRefused(t, base, `{}`, "overlaps protected path")
	}
	free := profParse(t, profWithTiers(`"protected_paths": ["guards"]`, `"verify_deps": ["guardsx", "guards-2/x"]`))
	if merged, err := profile.Apply(free, profTask(t, `{"verify_deps": ["guardsx", "guards-2/x"]}`)); err != nil {
		t.Errorf("a name that only starts like the protected path must pass: %v, %v", merged, err)
	}
}

func TestProfAMistypedTaskValueIsAClearError(t *testing.T) {
	t.Parallel()
	base := profParse(t, profWithTiers(`"static": [`+profGate+`]`, `"required_reviews": ["reviewer-bugs"]`))
	for _, c := range []struct{ task, want string }{
		{`{"static": null}`, "task: static must be a list"},
		{`{"required_reviews": null}`, "task: required_reviews must be a list"},
		{`{"require_probes": "yes"}`, "task: require_probes must be a bool"},
		{`{"op_limit": "9"}`, "task: op_limit must be a int"},
		{`{"op_limit": 1.5}`, "task: op_limit must be a int"},
		{`{"cycle_limit": 0}`, "task: cycle_limit must be > 0"},
		{`{"attempt_limit": true}`, "task: attempt_limit must be a int"},
		{`{"max_lanes": 0}`, "task: max_lanes must be > 0"},
		{`{"red_stub_max_lines": -1}`, "task: red_stub_max_lines must be >= 0"},
		{`{"refactor_skip_max_lines": -1}`, "task: refactor_skip_max_lines must be >= 0"},
		{`{"tiers": "go test"}`, "task: tiers must be an object of tiers"},
		{`{"lint_command": 3}`, "task: lint_command must be a list or null"},
		{`{"lint_command": []}`, "task: lint_command must be a non-empty argv"},
		{`{"assertion_pattern": 3}`, "task: assertion_pattern must be a str"},
		{`{"assertion_pattern": "("}`, "task: assertion_pattern is not a valid regular expression"},
		{`{"failure_count_pattern": "no group"}`, "task: failure_count_pattern needs a capture group"},
		{`{"sandbox_adapter": 3}`, "task: sandbox_adapter must be a str"},
		{`{"verify_deps": ".venv"}`, "task: verify_deps must be a list"},
	} {
		profApplyRefused(t, base, c.task, c.want)
	}
}

func TestProfAProfileThatListsNoDepsAllowsNoneButNoProfileAllowsAny(t *testing.T) {
	t.Parallel()
	profApplyRefused(t, profParse(t, profWithTiers()), `{"verify_deps": [".venv"]}`, "are not in the project profile's list")
	profApplyRefused(t, profParse(t, profWithTiers(`"verify_deps": []`)), `{"verify_deps": [".venv"]}`, "are not in the project profile's list")
	merged := profApply(t, profParse(t, ""), `{"verify_deps": [".venv"], "tiers": {"unit": {"command": ["go"], "globs": ["t/**"]}}}`)
	if want := []any{".venv"}; !reflect.DeepEqual(merged["verify_deps"], want) {
		t.Errorf("verify_deps = %v, want %v: without a profile file the task's deps stand", merged["verify_deps"], want)
	}
}

func TestProfADepBesideAProtectedFileIsRefused(t *testing.T) {
	t.Parallel()
	base := profParse(t, profWithTiers(`"protected_paths": ["guards/test_guard.py"]`, `"verify_deps": ["guards/__pycache__", ".venv"]`))
	profApplyRefused(t, base, `{"verify_deps": ["guards/__pycache__"]}`, "overlaps protected path 'guards'")
	rootFile := profParse(t, profWithTiers(`"protected_paths": ["AGENTS.md"]`, `"verify_deps": [".venv"]`))
	if merged := profApply(t, rootFile, `{}`); !reflect.DeepEqual(merged["verify_deps"], []any{".venv"}) {
		t.Errorf("verify_deps = %v: a protected file in the repo root protects no folder", merged["verify_deps"])
	}
}

func TestProfAMistypedListEntryIsAClearError(t *testing.T) {
	t.Parallel()
	base := profParse(t, profWithTiers(`"static": [`+profGate+`]`, `"verify_deps": [".venv"]`))
	for _, c := range []struct{ task, want string }{
		{`{"verify_deps": [1]}`, "every verify_deps entry must be a str"},
		{`{"static": [1]}`, "every static entry must be a dict"},
		{`{"static": [{"name": ["x"]}]}`, "every static check needs a non-empty string name"},
		{`{"static": [{"command": ["x"]}]}`, "every static check needs a non-empty string name"},
		{`{"static": [{"name": ""}]}`, "every static check needs a non-empty string name"},
		{`{"required_reviews": [null]}`, "every required_reviews entry must be a str"},
		{`{"lint_command": [null]}`, "every lint_command entry must be a str"},
	} {
		profApplyRefused(t, base, c.task, c.want)
	}
}

func TestProfTheTaskSetsItsOwnBudget(t *testing.T) {
	t.Parallel()
	merged := profApply(t, profParse(t, profWithTiers(`"op_limit": 9`)), `{"op_limit": 40, "cycle_limit": 5, "attempt_limit": 2}`)
	if got := profNums(merged["op_limit"], merged["cycle_limit"], merged["attempt_limit"]); got != "40 5 2" {
		t.Errorf("budgets = %s, want the task's 40 5 2", got)
	}
	for _, key := range []string{"time_limit_s", "repair_cap", "max_lanes"} {
		set := profParse(t, profWithTiers(`"`+key+`": 7`))
		if got := profApply(t, set, `{"`+key+`": 2}`)[key]; fmt.Sprint(got) != "2" {
			t.Errorf("%s = %v, want the task's 2", key, got)
		}
		if got := profApply(t, set, `{}`)[key]; fmt.Sprint(got) != "7" {
			t.Errorf("%s = %v, want the profile's 7", key, got)
		}
	}
}

func TestProfAProfileThatSetsNoBudgetsLetsTheTaskSetThem(t *testing.T) {
	t.Parallel()
	none := profParse(t, profWithTiers())
	merged := profApply(t, none, `{"op_limit": 40, "max_lanes": 2}`)
	if got := profNums(merged["op_limit"], merged["max_lanes"]); got != "40 2" {
		t.Errorf("budgets = %s, want the task's", got)
	}
	untouched := profApply(t, none, `{}`)
	for _, key := range []string{"time_limit_s", "op_limit", "repair_cap", "cycle_limit", "attempt_limit", "max_lanes"} {
		if v, ok := untouched[key]; ok {
			t.Errorf("%s = %v: a budget nobody set must stay absent so the state home's defaults apply", key, v)
		}
	}
	if !none.Present["verify_deps"] || none.Present["op_limit"] || none.Present["max_lanes"] {
		t.Errorf("Present = %v", none.Present)
	}
	if profParse(t, "").Present["verify_deps"] {
		t.Error("a repo without a profile file must not claim the profile lists verify_deps")
	}
}

func TestProfParseRefusesKeysOfLaterStepsByName(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"test_command", "test_globs"} {
		profParseRefused(t, profDoc(`"`+key+`": {}`), "unknown keys ["+key+"]")
	}
	profParseRefused(t, profDoc(`"zeta": 1`, `"alpha": 2`), "unknown keys [alpha zeta]")
}

func TestProfApplyRefusesAProfileOnlyKeyInATask(t *testing.T) {
	t.Parallel()
	p := profParse(t, profWithTiers())
	for _, key := range []string{"protected_paths", "security_review_paths", "roles", "intake", "skills",
		"delivery", "jobs", "name", "test_build_command", "build_timeout_s", "qc_timeout_s",
		"test_report", "not_red_pattern"} {
		profApplyRefused(t, p, `{"`+key+`": null}`, key+" belongs in .t12/project.json, not in a task file")
	}
}

func TestProfTheTestBuildAndReportSettingsStayWithTheProfile(t *testing.T) {
	t.Parallel()
	p := profParse(t, profWithTiers(`"test_build_command": ["go", "build"]`, `"build_timeout_s": 600`,
		`"qc_timeout_s": 900`, `"test_report": "go-json"`, `"not_red_pattern": "panic"`, `"name": "demo"`))
	if p.BuildTimeoutS != 600 || p.QCTimeoutS != 900 || p.TestReport != "go-json" || p.NotRedPattern != "panic" ||
		p.Name != "demo" || !slices.Equal(p.TestBuildCommand, []string{"go", "build"}) {
		t.Errorf("profile = %+v", p)
	}
	merged := profApply(t, p, `{"id": "t"}`)
	for _, key := range []string{"test_build_command", "build_timeout_s", "qc_timeout_s", "test_report", "not_red_pattern", "name"} {
		if _, ok := merged[key]; ok {
			t.Errorf("%s leaked into the merged task: only the profile owns it", key)
		}
	}
}
