package model

import (
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

var (
	TDDSteps     = []string{"analyzer", "lanes", "red", "green", "refactor", "integration-green", "engineer", "final", "done"}
	AttemptSteps = []string{"analyzer", "red", "green", "refactor", "engineer"}
)

const (
	EngineerTDD  = "tdd"
	EngineerDeep = "deep"
)

func EngineerMode(run Run) string {
	if Str(run["engineer"]) == EngineerDeep {
		return EngineerDeep
	}
	return EngineerTDD
}

func IsDeep(run Run) bool { return EngineerMode(run) == EngineerDeep }

func NewTDD(p profile.Profile, task map[string]any, baseCommit string, maxLanes int) (map[string]any, error) {
	tiers, ok := task["tiers"]
	if !ok || tiers == nil {
		return nil, fmt.Errorf("tiers is required: set it in %s or the task file", profile.Path)
	}
	if v, ok := toInt(task["max_lanes"]); ok {
		maxLanes = v
	}
	settings := map[string]any{
		"tiers":                   tiers,
		"test_build_command":      nullIfEmpty(p.TestBuildCommand),
		"build_timeout_s":         p.BuildTimeoutS,
		"qc_timeout_s":            p.QCTimeoutS,
		"test_report":             p.TestReport,
		"not_red_pattern":         nullIfEmptyString(p.NotRedPattern),
		"lint_command":            task["lint_command"],
		"assertion_pattern":       task["assertion_pattern"],
		"failure_count_pattern":   task["failure_count_pattern"],
		"red_stub_max_lines":      task["red_stub_max_lines"],
		"refactor_skip_max_lines": task["refactor_skip_max_lines"],
	}
	loop := newLoop(settings, baseCommit)
	if Str(task["engineer"]) == EngineerDeep {
		loop["step"] = "engineer"
	}
	loop["max_lanes"], loop["integrations"], loop["integration_failures"] = maxLanes, 0, []any{}
	return loop, nil
}

var loopSettings = []string{"tiers", "test_build_command", "build_timeout_s", "qc_timeout_s", "test_report", "not_red_pattern",
	"lint_command", "assertion_pattern", "failure_count_pattern", "red_stub_max_lines", "refactor_skip_max_lines"}

func newLoop(settings map[string]any, baseCommit string) map[string]any {
	attempts := map[string]any{}
	for _, step := range AttemptSteps {
		attempts[step] = 0
	}
	loop := map[string]any{
		"step": "analyzer", "mode": "initial", "cycle": 0,
		"attempts": attempts, "attempts_peak": 0,
		"items": []any{}, "gaps": []any{}, "directives": []any{}, "current": nil,
		"lines_since_refactor": 0,
		"locked":               map[string]any{},
		"last_good_commit":     baseCommit,
		"red_commit":           nil, "green_commit": nil, "red": nil,
		"history": []any{}, "final": nil, "last_error": nil, "findings": nil, "mutant": nil,
	}
	for _, key := range loopSettings {
		loop[key] = settings[key]
	}
	return loop
}

func nullIfEmpty(v []string) any {
	if len(v) == 0 {
		return nil
	}
	return v
}

func nullIfEmptyString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
