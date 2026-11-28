package model

import (
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// TDDSteps and AttemptSteps are the loop's steps and the ones that cost an attempt. `engineer`
// is the one step of the deep Engineer mode, which has no analyzer, red, green or refactor.
var (
	TDDSteps     = []string{"analyzer", "lanes", "red", "green", "refactor", "integration-green", "engineer", "final", "done"}
	AttemptSteps = []string{"analyzer", "red", "green", "refactor", "engineer"}
)

// The Engineer modes of a run: the TDD roles, or one deep Engineer session.
const (
	EngineerTDD  = "tdd"
	EngineerDeep = "deep"
)

// EngineerMode is the run's Engineer mode; a run that records none (one prepared before the mode
// existed) is a tdd run.
func EngineerMode(run Run) string {
	if Str(run["engineer"]) == EngineerDeep {
		return EngineerDeep
	}
	return EngineerTDD
}

// IsDeep says the run's Engineer is the one deep session.
func IsDeep(run Run) bool { return EngineerMode(run) == EngineerDeep }

// NewTDD is the tdd record at prepare, from the merged task (profile.Apply has
// already put the profile's values in it) and the profile's own settings. maxLanes
// is the calibrated default for this state home: the task's and the profile's own
// value win over it.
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

// loopSettings are the keys of a tdd record that come from the profile and the task, frozen at
// prepare: a lane's record copies them from the run's.
var loopSettings = []string{"tiers", "test_build_command", "build_timeout_s", "qc_timeout_s", "test_report", "not_red_pattern",
	"lint_command", "assertion_pattern", "failure_count_pattern", "red_stub_max_lines", "refactor_skip_max_lines"}

// newLoop is a tdd loop at the analyzer step with the given frozen settings and last good commit.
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
