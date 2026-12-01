package engineer

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
)

const (
	ToolDone     = "engineer_done"
	ToolEscalate = "escalate"
)

type Final struct {
	Summary      string
	Tests        []string
	Requirements []string
	Scenarios    []string
}

type FinalContext struct {
	Brief          string
	Worktree       string
	TestGlobs      []string
	RequirementIDs []string
	ScenarioIDs    []string
}

func stringList(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		if ss, isStrings := v.([]string); isStrings {
			return ss, true
		}
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// scenarioLine matches a scenario the brief lists ("- Scenario BLK-SC-002, …" or "#### Scenario: SLUG-1-S1"),
// not a passing mention of the word: a split part whose scenarios went to a sibling has none to claim.
var scenarioLine = regexp.MustCompile(`(?im)^[-#\s]*scenario:?\s+[a-z0-9]+(-[a-z0-9]+)+`)

func mentions(brief, id string) bool {
	re, err := regexp.Compile(`(?i)(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(strings.TrimSpace(id)) + `($|[^A-Za-z0-9_-])`)
	return err == nil && re.MatchString(brief)
}

func CheckFinal(args map[string]any, c FinalContext) (Final, error) {
	var problems []string
	var f Final
	if s, ok := args["summary"].(string); !ok || strings.TrimSpace(s) == "" {
		problems = append(problems, "summary must be a non-empty string")
	} else {
		f.Summary = strings.TrimSpace(s)
	}
	field := func(name string) []string {
		list, ok := stringList(args[name])
		if !ok {
			problems = append(problems, name+" must be a list of strings")
		}
		return list
	}
	f.Tests, f.Requirements, f.Scenarios = field("tests"), field("requirements"), field("scenarios")
	if len(f.Tests) == 0 {
		problems = append(problems, "tests must name the new test files you wrote")
	}
	for _, t := range f.Tests {
		clean := filepath.ToSlash(filepath.Clean(t))
		info, err := os.Lstat(filepath.Join(c.Worktree, clean))
		switch {
		case filepath.IsAbs(t) || clean == ".." || strings.HasPrefix(clean, "../"):
			problems = append(problems, fmt.Sprintf("tests entry %q must be a path relative to the worktree", t))
		case err != nil || !info.Mode().IsRegular():
			problems = append(problems, fmt.Sprintf("tests entry %q is not a file in the worktree", t))
		case len(c.TestGlobs) > 0 && !globs.Match(clean, c.TestGlobs):
			problems = append(problems, fmt.Sprintf("tests entry %q does not match the test globs %s", t, strings.Join(c.TestGlobs, ", ")))
		}
	}
	problems = append(problems, idProblems("requirements", f.Requirements, c.RequirementIDs, c.Brief)...)
	problems = append(problems, idProblems("scenarios", f.Scenarios, c.ScenarioIDs, c.Brief)...)
	if len(problems) > 0 {
		return Final{}, fmt.Errorf("engineer_done refused:\n- %s", strings.Join(problems, "\n- "))
	}
	return f, nil
}

func idProblems(name string, claimed, known []string, brief string) []string {
	var problems []string
	if len(claimed) == 0 && (len(known) > 0 || name == "requirements" || name == "scenarios" && scenarioLine.MatchString(brief)) {
		problems = append(problems, name+" must list the ids your tests cover")
	}
	for _, id := range claimed {
		switch {
		case len(known) > 0 && !slices.Contains(known, id):
			problems = append(problems, fmt.Sprintf("%s entry %q is not one of: %s", name, id, strings.Join(known, ", ")))
		case len(known) == 0 && !mentions(brief, id):
			problems = append(problems, fmt.Sprintf("%s entry %q does not appear in the brief", name, id))
		}
	}
	for _, id := range known {
		if !slices.Contains(claimed, id) {
			problems = append(problems, fmt.Sprintf("%s: %q is in the brief but no test covers it; write one or escalate", name, id))
		}
	}
	return problems
}

func doneArgs() map[string]any {
	list := map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}}
	return map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"summary", "tests", "requirements", "scenarios"},
		"properties": map[string]any{
			"summary":      map[string]any{"type": "string", "minLength": 1},
			"tests":        list,
			"requirements": list,
			"scenarios":    list,
		},
	}
}

func escalateArgs() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"question"},
		"properties": map[string]any{
			"question":    map[string]any{"type": "string", "minLength": 1},
			"options":     map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}},
			"recommended": map[string]any{"type": "string"},
		},
	}
}

// agy enforces this schema on a session's last message.
func FinalSchema() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"tool", "args"},
		"properties": map[string]any{
			"tool": map[string]any{"type": "string", "enum": []string{ToolDone, ToolEscalate}},
			"args": map[string]any{"anyOf": []any{doneArgs(), escalateArgs()}},
		},
	}
}

func HostTools() []map[string]any {
	return []map[string]any{
		{"name": ToolDone, "label": ToolDone, "description": "Finish the change with `engineer_done`. Call it once, last.", "parameters": doneArgs()},
		{"name": ToolEscalate, "label": ToolEscalate, "description": "Finish with `escalate` when the brief cannot be met without a human decision.", "parameters": escalateArgs()},
	}
}
