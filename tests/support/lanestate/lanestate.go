// Package lanestate builds the state-layer fixtures of the lane tests: a state home, a run at the
// lanes step, lane records and a lock another holder takes. They live in a test schema of the database, driven
// through internal/model.
package lanestate

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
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

// Home is a state home on a fresh test schema.
func Home(t *testing.T) record.Home {
	t.Helper()
	return recordtest.New(t)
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
func Lane(home record.Home, run model.Run, unit, status string, fields map[string]any) map[string]any {
	lane := model.NewLane(home.Dir, run, Spec(unit), status)
	maps.Copy(lane, fields)
	return lane
}

// Save writes the lane record of the Task run.
func Save(t *testing.T, home record.Home, lane map[string]any) {
	t.Helper()
	if err := model.SaveLane(home, Task, lane); err != nil {
		t.Fatal(err)
	}
}

// Hold takes the lease name as another command would hold it, and frees it when the test ends.
func Hold(t *testing.T, home record.Home, name string) {
	t.Helper()
	l, err := home.DB.AcquireLease(context.Background(), name, db.NewOwner("other"), time.Minute)
	if err != nil {
		t.Fatalf("lease %s: %v", name, err)
	}
	t.Cleanup(func() { _ = l.Release(context.Background()) })
}
