package unit

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// prepGet follows keys down a decoded record.
func prepGet(v any, keys ...string) any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

func TestPrepareRefusesABaseUnrelatedToTheTrunk(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.addRepo(e.repo, "main", "stray")
	e.git.noHistory = true
	e.setTask(map[string]any{"base": "stray"})
	e.refuses(`base "stray" shares no history with trunk "main"`)
	e.untouched("demo-1")
}

func TestPrepareRefusesALeftoverPolicyFile(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.files[profile.LegacyPath] = `{"security_review_paths": ["app.py"]}`
	e.refuses(".t12/policy.json is no longer read")
	e.untouched("demo-1")
}

func TestPrepareRefusesAFolderInPlaceOfTheProfile(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.folders[profile.Path] = true
	e.refuses("is a tree, not a file")
	e.untouched("demo-1")
}

func TestPrepareRefusesAProjectPromptThatNamesAFolderOrIsMissing(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"roles": map[string]any{"ux-copy": map[string]any{"kind": "review", "prompt": "sub"}}})
	e.git.folders[".t12/prompts/sub"] = true
	e.refuses("is a tree, not a file")

	e = newPrep(t)
	e.setProfile(map[string]any{"roles": map[string]any{"ux-copy": map[string]any{"kind": "review", "prompt": "ux-copy.md"}}})
	e.refuses("the ux-copy role's prompt .t12/prompts/ux-copy.md is missing")
	e.untouched("demo-1")
}

// A commit the fake names apart from the trunk: the task's base, which a task author picks.
func prepSplitBase(e *prepEnv, baseFiles map[string]string) (trunk, base string) {
	trunk, base = strings.Repeat("b", 40), strings.Repeat("c", 40)
	e.git.refs["refs/heads/main"], e.git.refs["old-base"] = trunk, base
	e.git.commitFiles[base] = baseFiles
	baseFiles[verifySkillFile] = verifySkillText
	e.setTask(map[string]any{"base": "old-base"})
	return trunk, base
}

func TestPrepareReadsTheProfileFromTheTrunkCommitNotTheTaskBase(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"protected_paths": []any{"guards"}})
	weak := map[string]any{"version": 3, "tiers": map[string]any{"unit": map[string]any{"command": []any{"true"}, "globs": []any{"t/**"}}}}
	trunk, base := prepSplitBase(e, map[string]string{profile.Path: prepJSON(t, weak)})
	e.mustPrepare()
	run := e.run("demo-1")
	if run["base_commit"] != base || run["trunk_commit"] != trunk {
		t.Errorf("base_commit %v, trunk_commit %v; want %s and %s", run["base_commit"], run["trunk_commit"], base, trunk)
	}
	if got := prepStrings(run["protected_paths"]); !slices.Equal(got, []string{"guards"}) {
		t.Errorf("protected_paths = %v, want the trunk profile's [guards]", got)
	}
	for _, commit := range e.git.fileReads {
		if commit != trunk {
			t.Errorf("a file was read at %s, not the trunk commit %s", commit, trunk)
		}
	}
}

func TestPrepareReadsProjectPromptsFromTheTrunkCommit(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"roles": map[string]any{"ux-copy": map[string]any{"kind": "review", "prompt": "ux-copy.md"}}})
	e.git.files[".t12/prompts/ux-copy.md"] = "Check every label against the glossary.\n"
	trunk, _ := prepSplitBase(e, map[string]string{})
	e.mustPrepare()
	if _, ok := prepGet(e.run("demo-1"), "role_map", "ux-copy").(map[string]any); !ok {
		t.Errorf("role_map has no ux-copy: %v", e.run("demo-1")["role_map"])
	}
	for _, commit := range e.git.fileReads {
		if commit != trunk {
			t.Errorf("a file was read at %s, not the trunk commit %s", commit, trunk)
		}
	}
}

func TestATagNamedLikeTheTrunkDoesNotChooseTheProfile(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"protected_paths": []any{"guards"}})
	tag, branch := strings.Repeat("d", 40), strings.Repeat("b", 40)
	e.git.refs["main"], e.git.refs["refs/heads/main"] = tag, branch
	e.git.commitFiles[tag] = map[string]string{verifySkillFile: verifySkillText}
	e.mustPrepare()
	run := e.run("demo-1")
	if got := prepStrings(run["protected_paths"]); !slices.Equal(got, []string{"guards"}) || run["trunk_commit"] != branch || run["base_commit"] != tag {
		t.Errorf("protected_paths %v, trunk_commit %v, base_commit %v", got, run["trunk_commit"], run["base_commit"])
	}
}

func TestATaskCannotLoosenTheProfile(t *testing.T) {
	t.Parallel()
	for key, value := range map[string]any{
		"protected_paths":       []any{},
		"security_review_paths": []any{},
		"roles":                 map[string]any{"ux-copy": map[string]any{"kind": "review"}},
	} {
		e := newPrep(t)
		e.setProfile(map[string]any{"required_reviews": []any{"reviewer-bugs"}, "protected_paths": []any{"guards"}})
		e.setTask(map[string]any{key: value})
		e.refuses(key + " belongs in .t12/project.json")
		e.untouched("demo-1")
	}
}

func TestATaskWithoutStaticChecksRunsTheProfileStaticChecks(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"static": []any{map[string]any{"name": "suite", "command": []any{"true"}}}})
	e.setTask(map[string]any{"static": nil})
	e.mustPrepare()
	var names []string
	for _, g := range e.run("demo-1")["static"].([]any) {
		names = append(names, prepGet(g, "name").(string))
	}
	if !slices.Equal(names, []string{"suite"}) {
		t.Errorf("static = %v, want [suite]", names)
	}
}

func TestTheProfileStaticChecksRunBeforeTheTasksOwn(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"static": []any{map[string]any{"name": "suite", "command": []any{"true"}}}})
	e.mustPrepare()
	run := e.run("demo-1")
	var names []string
	for _, g := range run["static"].([]any) {
		names = append(names, prepGet(g, "name").(string))
		if len(g.(map[string]any)) != 2 {
			t.Errorf("static entry %v holds more than name and command", g)
		}
	}
	if !slices.Equal(names, []string{"suite", "unit"}) {
		t.Errorf("static = %v, want the profile's suite then the task's unit", names)
	}
	if _, has := run["gates"]; has {
		t.Errorf("the run still has gates: %v", run["gates"])
	}
	if got := prepStrings(run["required_reviews"]); !slices.Equal(got, model.DefaultReviews) {
		t.Errorf("required_reviews = %v, want the two default review roles", got)
	}
}

func TestAProfileOrTaskThatStillSaysGatesIsRefused(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"gates": []any{map[string]any{"name": "suite", "command": []any{"true"}}}})
	e.refuses("`gates` was renamed `static`")
	e.untouched("demo-1")

	e = newPrep(t)
	e.setTask(map[string]any{"gates": []any{map[string]any{"name": "suite", "command": []any{"true"}}}})
	e.refuses("`gates` was renamed `static`")
	e.untouched("demo-1")

	e = newPrep(t)
	e.setProfile(map[string]any{"products": map[string]any{"a": map[string]any{"paths": []any{"a/**"},
		"gates": []any{map[string]any{"name": "suite", "command": []any{"true"}}}}}, "tiers": nil})
	e.setTask(map[string]any{"product": "a"})
	e.refuses("`gates` was renamed `static`")
	e.untouched("demo-1")
}

func TestTheProfileSuppliesTheTddSettings(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{
		"tiers": map[string]any{
			"unit": map[string]any{"command": []any{"go", "test", "./u"}, "globs": []any{"tests/**", "spec/**"}},
			"e2e":  map[string]any{"command": []any{"go", "test", "./e"}, "globs": []any{"e/**"}},
		},
		"assertion_pattern": "AssertionError|FAIL", "red_stub_max_lines": 3, "refactor_skip_max_lines": 2,
		"lint_command": []any{"python3", "-c", "pass"}, "test_build_command": []any{"go", "build", "./..."}, "build_timeout_s": 50,
		"static": []any{map[string]any{"name": "suite", "command": []any{"true"}}},
	})
	e.setTask(map[string]any{"static": nil})
	e.mustPrepare()
	run := e.run("demo-1")
	var tdd map[string]any
	if err := json.Unmarshal([]byte(prepJSON(t, run["tdd"])), &tdd); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"tiers.unit.command":      []any{"go", "test", "./u"},
		"tiers.unit.globs":        []any{"tests/**", "spec/**"},
		"tiers.e2e.command":       []any{"go", "test", "./e"},
		"tiers.e2e.globs":         []any{"e/**"},
		"assertion_pattern":       "AssertionError|FAIL",
		"red_stub_max_lines":      3.0,
		"refactor_skip_max_lines": 2.0,
		"lines_since_refactor":    0.0,
		"lint_command":            []any{"python3", "-c", "pass"},
		"test_build_command":      []any{"go", "build", "./..."},
		"build_timeout_s":         50.0,
		"qc_timeout_s":            1800.0,
		"test_report":             "text",
		"last_good_commit":        run["base_commit"],
		"step":                    "analyzer",
		"max_lanes":               3.0,
	}
	for path, expected := range want {
		if got := prepGet(tdd, strings.Split(path, ".")...); !reflect.DeepEqual(got, expected) {
			t.Errorf("tdd.%s = %#v, want %#v", path, got, expected)
		}
	}
}

func TestPrepareRefusesAPermissionBypassFlagInAnyCommand(t *testing.T) {
	t.Parallel()
	bad := []any{"agy", "--dangerously-skip-permissions"}
	tier := func(extra map[string]any) map[string]any {
		t := map[string]any{"command": []any{"true"}, "globs": []any{"t/**"}}
		maps.Copy(t, extra)
		return t
	}
	cases := []struct {
		name    string
		profile map[string]any
		task    map[string]any
		want    string
	}{
		{"unit command", map[string]any{"tiers": map[string]any{"unit": tier(map[string]any{"command": bad})}}, nil, "tiers.unit.command rejected at admission"},
		{"unit command in the profile and an unknown tier key", map[string]any{"tiers": map[string]any{"unit": tier(map[string]any{"select_command": bad})}}, nil, "tiers must be an object of tiers"},
		{"e2e command", map[string]any{"tiers": map[string]any{"unit": tier(nil), "e2e": tier(map[string]any{"command": bad})}}, nil, "tiers.e2e.command rejected at admission"},
		{"build command", map[string]any{"test_build_command": bad}, nil, "test_build_command rejected at admission"},
		{"profile lint command", map[string]any{"lint_command": bad}, nil, "lint_command rejected at admission"},
		{"task lint command", nil, map[string]any{"lint_command": bad}, "lint_command rejected at admission"},
		{"task tiers", map[string]any{"tiers": nil}, map[string]any{"tiers": map[string]any{"unit": tier(map[string]any{"command": bad})}}, "tiers.unit.command rejected at admission"},
		{"profile static check", map[string]any{"static": []any{map[string]any{"name": "suite", "command": []any{"x", "--no-sandbox"}}}}, nil, "static check 'suite' rejected at admission"},
		{"task static check", nil, map[string]any{"static": []any{map[string]any{"name": "unit", "order": 1, "command": bad}}}, "static check 'unit' rejected at admission"},
		{"task static check with an unknown key", nil, map[string]any{"static": []any{map[string]any{"name": "unit", "advisory": true, "command": []any{"true"}}}}, "static check 'unit': unknown keys ['advisory']; a static check takes only name and command"},
		{"profile static check with a retired key", map[string]any{"static": []any{map[string]any{"name": "suite", "command": []any{"true"}, "reruns": 2}}}, nil, "static check 'suite': unknown keys ['reruns']"},
		{"static check without a command", nil, map[string]any{"static": []any{map[string]any{"name": "unit"}}}, "static check 'unit' must have a non-empty argv command"},
	}
	for _, c := range cases {
		e := newPrep(t)
		e.setProfile(c.profile)
		e.setTask(c.task)
		e.refuses(c.want)
		if !strings.Contains(c.name, "static") && len(e.tiers.runs) != 0 {
			t.Errorf("%s: a tier ran before the refusal", c.name)
		}
		e.untouched("demo-1")
	}
}

func TestPrepareRefusesAProfileAndTaskWithoutTiers(t *testing.T) {
	t.Parallel()
	for _, noProfile := range []bool{false, true} {
		e := newPrep(t)
		if noProfile {
			e.noProfile()
		} else {
			e.setProfile(map[string]any{"tiers": nil})
		}
		e.refuses("tiers is required")
		e.untouched("demo-1")
	}
}

func TestPrepareRefusesARepoWithUncommittedChanges(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.dirty = true
	e.refuses("product repo has uncommitted changes: " + e.repo)
	e.untouched("demo-1")
}

func TestVerifyDepsMustStayInsideTheWorktree(t *testing.T) {
	t.Parallel()
	for _, bad := range []any{[]any{"../outside"}, []any{"/abs"}, []any{".git"}, "vendor"} {
		e := newPrep(t)
		e.noProfile()
		e.setTask(map[string]any{"verify_deps": bad, "tiers": map[string]any{"unit": map[string]any{"command": []any{"true"}, "globs": []any{"t/**"}}}})
		e.refuses("verify_deps")
		e.untouched("demo-1")
	}
}

func TestVerifyDepsMayNotOverlap(t *testing.T) {
	t.Parallel()
	for _, bad := range [][]any{{"vendor", "vendor/sub"}, {"vendor", "vendor"}, {"vendor/sub", "vendor"}} {
		e := newPrep(t)
		e.noProfile()
		e.setTask(map[string]any{"verify_deps": bad, "tiers": map[string]any{"unit": map[string]any{"command": []any{"true"}, "globs": []any{"t/**"}}}})
		e.refuses("overlap")
		e.untouched("demo-1")
	}
}

func TestPrepareRefusesTheDockerSandboxWhenItCannotRun(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		host  fakeHost
		image any
		want  string
	}{
		{"daemon down", fakeHost{landlock: true}, nil, "Docker is unavailable"},
		{"image missing", fakeHost{landlock: true, docker: true, images: map[string]bool{}}, "missing:latest", "not present locally"},
	}
	for _, c := range cases {
		e := newPrep(t)
		e.host = c.host
		e.setTask(map[string]any{"sandbox_adapter": "docker", "sandbox_image": c.image})
		e.refuses(c.want)
		if len(e.tiers.runs) != 0 {
			t.Errorf("%s: a tier ran under a sandbox that cannot run", c.name)
		}
		e.untouched("demo-1")
	}
}
