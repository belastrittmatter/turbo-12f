package reports_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// newHome is a state home with a runs folder and a config naming the project repo. The report,
// board and retro commands only read it, so no git is needed.
func newHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "runs"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(home, "config.json"), map[string]any{"repo": "/work/project", "trunk": "main"})
	return home
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeRun(t *testing.T, home, file string, record map[string]any) {
	t.Helper()
	writeJSON(t, filepath.Join(home, "runs", file), record)
}

// event is one line of a run's event log, as the factory writes it (the chain fields do not matter to a reader).
type event struct {
	Type   string
	Detail map[string]any
}

func writeEvents(t *testing.T, home, task string, events ...event) {
	t.Helper()
	var log bytes.Buffer
	for _, e := range events {
		line, err := json.Marshal(map[string]any{"type": e.Type, "task_id": task, "detail": e.Detail})
		if err != nil {
			t.Fatal(err)
		}
		log.Write(append(line, '\n'))
	}
	if err := os.WriteFile(filepath.Join(home, "runs", task+".events.jsonl"), log.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

var defaultBudgets = map[string]any{"time_limit_s": 3600, "op_limit": 300, "repair_cap": 3,
	"cycle_limit": 50, "attempt_limit": 3, "ops_used": 0, "repairs_used": 0}

// record is a run record as the budget report reads it.
func record(task, phase string, measurements map[string]any) map[string]any {
	budgets := map[string]any{}
	maps.Copy(budgets, defaultBudgets)
	return map[string]any{"task_id": task, "phase": phase, "stop_reason": nil, "measurements": measurements,
		"budgets": budgets, "budget_source": "builtin", "escalations": []any{}}
}

func measurements(wall float64, ops, repairs, cycles, attempts int) map[string]any {
	return map[string]any{"wall_used_s": wall, "ops_used": ops, "repairs_used": repairs, "cycles": cycles,
		"tdd_attempts": attempts, "lint_runs": 0, "static": 1, "finished_at": 0.0}
}

// t12 runs one command in this process and returns its exit code and output.
func t12(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = cli.Main(args, &out, &errOut, cli.Deps{})
	return code, out.String(), errOut.String()
}

// runRecordV4 is a prepared run as `board` reads it.
func runRecordV4(task, phase string) model.Run {
	return model.Run{"version": model.Version, "task_id": task, "phase": phase, "candidate": nil, "static": []any{},
		"budgets": map[string]any{"time_limit_s": 600, "op_limit": 50, "repair_cap": 2, "ops_used": 2, "repairs_used": 0,
			"started_at": model.NowS(), "paused_s": 0}}
}

func saveRun(t *testing.T, home string, run model.Run) {
	t.Helper()
	if err := store.SaveJSON(model.RunPath(home, model.TaskID(run)), run); err != nil {
		t.Fatal(err)
	}
}
