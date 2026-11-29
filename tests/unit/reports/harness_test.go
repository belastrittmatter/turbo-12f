package reports_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

// newHome is a state home on its own test schema, bound to a project repo. The report, board and retro commands
// only read it, so no git is needed.
func newHome(t *testing.T) record.Home {
	t.Helper()
	home := recordtest.New(t)
	if err := home.SaveConfig(map[string]any{"repo": "/work/project", "trunk": "main"}); err != nil {
		t.Fatal(err)
	}
	return home
}

// writeRun stores a run record under name (a file name, as the old layout had it: a task id, or <task>.superseded-<unix>).
func writeRun(t *testing.T, home record.Home, file string, run map[string]any) {
	t.Helper()
	name := strings.TrimSuffix(file, ".json")
	data, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	phase, _ := run["phase"].(string)
	if _, err := home.DB.Exec(context.Background(), `INSERT INTO runs (id, version, phase, doc) VALUES ($1, $2, $3, $4::jsonb)`,
		name, model.Int(run["version"]), phase, json.RawMessage(data)); err != nil {
		t.Fatal(err)
	}
}

// writeRaw stores a run row whose document is any JSON text (a record that is no object is unreadable to the reports).
func writeRaw(t *testing.T, home record.Home, name, doc string) {
	t.Helper()
	if _, err := home.DB.Exec(context.Background(), `INSERT INTO runs (id, doc) VALUES ($1, $2::jsonb)`, name, doc); err != nil {
		t.Fatal(err)
	}
}

// event is one line of a run's event log, as the factory writes it (the chain fields do not matter to a reader).
type event struct {
	Type   string
	Detail map[string]any
}

func eventLine(task string, e event) []byte {
	line, err := json.Marshal(map[string]any{"type": e.Type, "task_id": task, "detail": e.Detail})
	if err != nil {
		panic(err)
	}
	return line
}

// writeEvents stores a run's event log: one row per event, chained in name only (a reader of the log does not check the chain).
func writeEvents(t *testing.T, home record.Home, task string, events ...event) {
	t.Helper()
	for i, e := range events {
		line := eventLine(task, e)
		if _, err := home.DB.Exec(context.Background(),
			`INSERT INTO events (stream, seq, prev_hash, hash, line, doc) VALUES ($1, $2, '', '', $3::bytea, convert_from($3::bytea, 'UTF8')::jsonb)`,
			model.RunStream(task), i+1, line); err != nil {
			t.Fatal(err)
		}
	}
}

var defaultBudgets = map[string]any{"time_limit_s": 3600, "op_limit": 300, "repair_cap": 3,
	"cycle_limit": 50, "attempt_limit": 3, "ops_used": 0, "repairs_used": 0}

// budgetRun is a run record as the budget report reads it.
func budgetRun(task, phase string, measurements map[string]any) map[string]any {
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
func t12(home record.Home, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = cli.Main(args, &out, &errOut, cli.Deps{DB: home.DB})
	return code, out.String(), errOut.String()
}

// runRecordV4 is a prepared run as `board` reads it.
func runRecordV4(task, phase string) model.Run {
	return model.Run{"version": model.Version, "task_id": task, "phase": phase, "candidate": nil, "static": []any{},
		"budgets": map[string]any{"time_limit_s": 600, "op_limit": 50, "repair_cap": 2, "ops_used": 2, "repairs_used": 0,
			"started_at": model.NowS(), "paused_s": 0}}
}

func saveRun(t *testing.T, home record.Home, run model.Run) {
	t.Helper()
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
}

func collect(t *testing.T, home record.Home) limits.Data {
	t.Helper()
	data, err := limits.Collect(home)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
