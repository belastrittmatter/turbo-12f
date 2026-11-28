// Package lanestate builds the state-layer fixtures of the lane tests: a state home, a run at the
// lanes step, lane records and a lock another holder takes. They are real files under a temporary
// home, driven through internal/model.
package lanestate

import (
	"maps"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Task is the id of the run Run makes.
const Task = "demo-1"

// Spec is the unit spec of the Python state tests.
func Spec(unit string) map[string]any {
	return map[string]any{"id": unit, "owns": []any{"src/a.py"}, "tests": []any{"tests/test_a.py"},
		"after": []any{}, "needed": ""}
}

// ItemSpec is the spec of a test-list item.
func ItemSpec() map[string]any {
	return map[string]any{"text": "greets", "kind": "behavior", "tier": "unit", "source": "AC 1", "needed": "",
		"criteria": []any{0}}
}

// Home is a state home with its runs folder.
func Home(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "runs"), 0o700); err != nil {
		t.Fatal(err)
	}
	return home
}

// Run is a run in phase tdd at the lanes step, its tdd record built by model.NewTDD from a
// profile and a task decoded as the factory decodes them (numbers are json.Number).
func Run(t *testing.T) model.Run {
	t.Helper()
	p, err := profile.Parse([]byte(`{"version": 3, "tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/unit/**"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var task map[string]any
	if err := store.Decode([]byte(`{"id": "demo-1", "refactor_skip_max_lines": 7, "red_stub_max_lines": 11}`), &task); err != nil {
		t.Fatal(err)
	}
	merged, err := profile.Apply(p, task)
	if err != nil {
		t.Fatal(err)
	}
	record, err := model.NewTDD(p, merged, "base", model.DefaultMaxLanes)
	if err != nil {
		t.Fatal(err)
	}
	record["step"], record["last_good_commit"] = "lanes", "abc"
	return model.Run{
		"version": model.Version, "task_id": Task, "phase": "tdd", "prior_phase": nil,
		"budgets": map[string]any{"time_limit_s": 3600, "op_limit": 100, "repair_cap": 3, "cycle_limit": 50,
			"attempt_limit": 3, "started_at": model.NowS(), "ops_used": 0, "repairs_used": 0},
		"static": []any{}, "escalations": []any{}, "lanes": []any{}, "tdd": record,
	}
}

// Lane is a lane record of the run with the fields set.
func Lane(home string, run model.Run, unit, status string, fields map[string]any) map[string]any {
	lane := model.NewLane(home, run, Spec(unit), status)
	maps.Copy(lane, fields)
	return lane
}

// Save writes the lane record of the Task run.
func Save(t *testing.T, home string, lane map[string]any) {
	t.Helper()
	if err := model.SaveLane(home, Task, lane); err != nil {
		t.Fatal(err)
	}
}

// Hold takes an exclusive lock on path through a file of its own, as another process would
// hold it, and releases it when the test ends.
func Hold(t *testing.T, path string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("flock %s: %v", path, err)
	}
	t.Cleanup(func() { f.Close() })
}
