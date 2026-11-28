package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// Apply is the task as the run sees it: the profile's values merged under these rules.
//
//   - static: the profile's static checks run first; a task may append more.
//   - required_reviews: the union of both.
//   - require_probes: on if either turns it on.
//   - sandbox_adapter, sandbox_image, tiers, lint_command, assertion_pattern,
//     failure_count_pattern, red_stub_max_lines, refactor_skip_max_lines: a task may
//     set one only where the profile does not.
//   - verify_deps: a task may only narrow the profile's list, and no entry may
//     overlap a protected path, since static checks load deps from the worker's worktree.
//   - engineer: the task wins; the product's, then the profile's own value is the default.
//   - budgets (time_limit_s, op_limit, repair_cap, cycle_limit, attempt_limit) and
//     max_lanes: the task wins.
//   - everything else a profile holds (protected_paths, security_review_paths,
//     roles, the test build and report settings, name): profile only.
//
// A profile that declares products is merged as ForTask returns it: the task's product's
// tiers, static checks, test build command, report, patterns and timeouts stand where a profile
// without products keeps them at the top level, and every rule above applies to them.
//
// The task is JSON-shaped (as decoded with UseNumber); so is the result.
func Apply(p Profile, task map[string]any) (map[string]any, error) {
	if _, old := task["gates"]; old {
		return nil, fmt.Errorf("task: %s", GatesRenamed)
	}
	for _, key := range profileOnly {
		if _, ok := task[key]; ok {
			return nil, fmt.Errorf("%s belongs in %s, not in a task file", key, Path)
		}
	}
	merged := make(map[string]any, len(task))
	maps.Copy(merged, task)
	for _, rule := range taskKeys {
		value, inTask := task[rule.key]
		if inTask {
			if err := checkType("task", rule.key, value, rule.kind); err != nil {
				return nil, err
			}
		}
		if !p.Present[rule.key] {
			continue
		}
		fromProfile := rule.profile(p)
		if !inTask {
			merged[rule.key] = fromProfile
			continue
		}
		out, err := rule.merge(rule.key, fromProfile, value)
		if err != nil {
			return nil, err
		}
		merged[rule.key] = out
	}
	deps, _ := merged["verify_deps"].([]any)
	if err := rejectDepsOverlappingProtected(deps, p.protectedAndFolders()); err != nil {
		return nil, err
	}
	setDefault(merged, "lint_command", nil)
	setDefault(merged, "assertion_pattern", DefaultAssertionPattern)
	setDefault(merged, "failure_count_pattern", nil)
	setDefault(merged, "red_stub_max_lines", json.Number(fmt.Sprint(DefaultRedStubMaxLines)))
	setDefault(merged, "refactor_skip_max_lines", json.Number(fmt.Sprint(DefaultRefactorSkipMaxLines)))
	if merged["tiers"] == nil {
		return nil, fmt.Errorf("tiers is required: set it in %s or the task file", Path)
	}
	return merged, nil
}

func setDefault(m map[string]any, key string, value any) {
	if _, ok := m[key]; !ok {
		m[key] = value
	}
}

// profileOnly are the keys a task file may not carry.
var profileOnly = []string{"protected_paths", "security_review_paths", "roles", "intake", "skills",
	"delivery", "jobs", "name", "test_build_command", "build_timeout_s", "qc_timeout_s",
	"test_report", "not_red_pattern", "verify_skill"}

type rule struct {
	key     string
	kind    string
	profile func(Profile) any
	merge   func(key string, fromProfile, fromTask any) (any, error)
}

var taskKeys = []rule{
	{"static", "list", func(p Profile) any { return plain(p.Static) }, appendStatic},
	{"required_reviews", "list", func(p Profile) any { return plain(p.RequiredReviews) }, union},
	{"require_probes", "bool", func(p Profile) any { return p.RequireProbes }, either},
	{"sandbox_adapter", "str", func(p Profile) any { return p.SandboxAdapter }, fixed},
	{"sandbox_image", "str", func(p Profile) any { return p.SandboxImage }, fixed},
	{"tiers", "tiers", func(p Profile) any { return plain(p.Tiers) }, fixed},
	{"lint_command", "list or null", func(p Profile) any { return plain(p.LintCommand) }, fixed},
	{"assertion_pattern", "str", func(p Profile) any { return p.AssertionPattern }, fixed},
	{"failure_count_pattern", "str or null", func(p Profile) any { return nullable(p.FailureCountPattern) }, fixed},
	{"red_stub_max_lines", "int", func(p Profile) any { return json.Number(fmt.Sprint(p.RedStubMaxLines)) }, fixed},
	{"refactor_skip_max_lines", "int", func(p Profile) any { return json.Number(fmt.Sprint(p.RefactorSkipMaxLines)) }, fixed},
	{"verify_deps", "list", func(p Profile) any { return plain(p.VerifyDeps) }, subset},
	{"time_limit_s", "int", func(p Profile) any { return json.Number(fmt.Sprint(p.Budgets["time_limit_s"])) }, taskWins},
	{"op_limit", "int", func(p Profile) any { return json.Number(fmt.Sprint(p.Budgets["op_limit"])) }, taskWins},
	{"repair_cap", "int", func(p Profile) any { return json.Number(fmt.Sprint(p.Budgets["repair_cap"])) }, taskWins},
	{"cycle_limit", "int", func(p Profile) any { return json.Number(fmt.Sprint(p.Budgets["cycle_limit"])) }, taskWins},
	{"attempt_limit", "int", func(p Profile) any { return json.Number(fmt.Sprint(p.Budgets["attempt_limit"])) }, taskWins},
	{"max_lanes", "int", func(p Profile) any { return json.Number(fmt.Sprint(p.MaxLanes)) }, taskWins},
	{"engineer", "str", func(p Profile) any { return p.Engineer }, taskWins},
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// plain turns a typed value into the JSON-shaped value a task file would decode to.
func plain(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		panic(err)
	}
	return out
}

func appendStatic(_ string, fromProfile, fromTask any) (any, error) {
	names := map[string]bool{}
	for _, g := range fromProfile.([]any) {
		names[fmt.Sprint(g.(map[string]any)["name"])] = true
	}
	var clash []any
	for _, g := range fromTask.([]any) {
		if name := fmt.Sprint(g.(map[string]any)["name"]); names[name] {
			clash = append(clash, name)
		}
	}
	if len(clash) > 0 {
		sort.Slice(clash, func(i, j int) bool { return clash[i].(string) < clash[j].(string) })
		return nil, fmt.Errorf("task static checks %s clash with the project profile's static checks", Repr(clash))
	}
	return append(append([]any{}, fromProfile.([]any)...), fromTask.([]any)...), nil
}

func union(_ string, fromProfile, fromTask any) (any, error) {
	out := append([]any{}, fromProfile.([]any)...)
	for _, r := range fromTask.([]any) {
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out, nil
}

func either(_ string, fromProfile, fromTask any) (any, error) {
	return fromProfile.(bool) || fromTask.(bool), nil
}

func fixed(key string, fromProfile, fromTask any) (any, error) {
	if key == "tiers" {
		tiers, err := parseTaskTiers(fromTask)
		if err != nil {
			return nil, err
		}
		fromTask = plain(tiers)
	}
	if !reflect.DeepEqual(fromTask, fromProfile) {
		return nil, fmt.Errorf("task sets %s=%s but the project profile fixes it at %s", key, Repr(fromTask), Repr(fromProfile))
	}
	return fromProfile, nil
}

// Repr prints a value as Python's repr did: single-quoted strings, None, True.
func Repr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case string:
		return "'" + t + "'"
	case bool:
		if t {
			return "True"
		}
		return "False"
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = Repr(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case json.Number:
		return t.String()
	}
	data, _ := json.Marshal(v)
	return string(data)
}

func subset(_ string, fromProfile, fromTask any) (any, error) {
	allowed := map[string]bool{}
	for _, d := range fromProfile.([]any) {
		allowed[filepath.Clean(fmt.Sprint(d))] = true
	}
	var wider []string
	for _, d := range fromTask.([]any) {
		if c := filepath.Clean(fmt.Sprint(d)); !allowed[c] {
			wider = append(wider, c)
		}
	}
	if len(wider) > 0 {
		slices.Sort(wider)
		quoted := make([]string, len(wider))
		for i, w := range wider {
			quoted[i] = "'" + w + "'"
		}
		return nil, fmt.Errorf("task verify_deps [%s] are not in the project profile's list", strings.Join(quoted, ", "))
	}
	return fromTask, nil
}

func taskWins(_ string, _, fromTask any) (any, error) { return fromTask, nil }

func (p Profile) protectedAndFolders() []string {
	set := map[string]bool{}
	for _, path := range p.ProtectedPaths {
		set[path] = true
		if dir := filepath.Dir(path); dir != "." {
			set[dir] = true
		}
	}
	out := make([]string, 0, len(set))
	for path := range set {
		out = append(out, path)
	}
	slices.Sort(out)
	return out
}

func rejectDepsOverlappingProtected(deps []any, roots []string) error {
	sep := string(filepath.Separator)
	for _, dep := range deps {
		depPath := filepath.Clean(fmt.Sprint(dep))
		for _, root := range roots {
			if depPath == root || strings.HasPrefix(depPath, root+sep) || strings.HasPrefix(root, depPath+sep) {
				return fmt.Errorf("verify_deps entry '%v' overlaps protected path '%s'", dep, root)
			}
		}
	}
	return nil
}

func parseTaskTiers(value any) (map[string]Tier, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var tiers map[string]Tier
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&tiers); err != nil || tiers == nil {
		return nil, fmt.Errorf("task: tiers must be an object of tiers, each with a command and globs")
	}
	if err := checkTiers("task", tiers); err != nil {
		return nil, err
	}
	return tiers, nil
}

// checkType is the task's type check: the value's JSON kind, its elements, then its content.
func checkType(where, key string, value any, kind string) error {
	bad := func() error { return fmt.Errorf("%s: %s must be a %s", where, key, kind) }
	switch kind {
	case "tiers":
		_, err := parseTaskTiers(value)
		return err
	case "list", "list or null":
		if value == nil && kind == "list or null" {
			return nil
		}
		list, ok := value.([]any)
		if !ok {
			return bad()
		}
		return checkElements(where, key, list)
	case "str", "str or null":
		if value == nil && kind == "str or null" {
			return nil
		}
		s, ok := value.(string)
		if !ok {
			return bad()
		}
		switch key {
		case "assertion_pattern":
			return CheckPatterns(where, s, "", "")
		case "failure_count_pattern":
			return CheckPatterns(where, DefaultAssertionPattern, s, "")
		case "engineer":
			return CheckEngineer(where, s)
		}
	case "bool":
		if _, ok := value.(bool); !ok {
			return bad()
		}
	case "int":
		n, ok := value.(json.Number)
		if !ok {
			return bad()
		}
		i, err := n.Int64()
		if err != nil {
			return bad()
		}
		switch {
		case (key == "red_stub_max_lines" || key == "refactor_skip_max_lines") && i < 0:
			return fmt.Errorf("%s: %s must be >= 0", where, key)
		case (key == "cycle_limit" || key == "attempt_limit" || key == "max_lanes") && i <= 0:
			return fmt.Errorf("%s: %s must be > 0", where, key)
		}
	}
	return nil
}

func checkElements(where, key string, list []any) error {
	switch key {
	case "static":
		for _, e := range list {
			if _, ok := e.(map[string]any); !ok {
				return fmt.Errorf("%s: every static entry must be a dict", where)
			}
		}
		for _, e := range list {
			if name, ok := e.(map[string]any)["name"].(string); !ok || name == "" {
				return fmt.Errorf("%s: every static check needs a non-empty string name", where)
			}
		}
	case "required_reviews", "verify_deps", "lint_command":
		argv := make([]string, 0, len(list))
		for _, e := range list {
			s, ok := e.(string)
			if !ok {
				return fmt.Errorf("%s: every %s entry must be a str", where, key)
			}
			argv = append(argv, s)
		}
		if key == "lint_command" {
			return checkArgv(where+": "+key, argv)
		}
	}
	return nil
}
