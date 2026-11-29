package mutate_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	gapModelBProfile "github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// gapModelBArchive stores the archived run record called name (a superseded run keeps its task_id and its run_id).
func gapModelBArchive(t *testing.T, h record.Home, name, runID string) {
	t.Helper()
	gapModelBArchiveDoc(t, h, name, model.Run{"task_id": "t", "run_id": runID, "phase": "stopped"})
}

func gapModelBArchiveDoc(t *testing.T, h record.Home, name string, doc any) {
	t.Helper()
	raw, err := store.Canonical(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.DB.Exec(context.Background(), `INSERT INTO runs (id, doc) VALUES ($1, $2::jsonb)`, name, json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestRejectSupersededLogsTheRejectionOnTheArchivedLogOfThatRun(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	gapModelBArchive(t, h, "t.superseded-100", "r1")
	gapModelBArchive(t, h, "t.superseded-200", "r2")
	err := model.RejectSuperseded(h, "t", "r1")
	if err == nil || err.Error() != "run r1 was superseded; its output is not accepted" {
		t.Fatalf("got %v", err)
	}
	events, readErr := model.ReadEvents(h, "t.superseded-100")
	if readErr != nil || len(events) != 1 {
		t.Fatalf("got %v, %v; want one event on the matching archive", events, readErr)
	}
	detail := events[0]["detail"].(map[string]any)
	if events[0]["type"] != "worker-output-rejected" || detail["run_id"] != "r1" || detail["error"] != "run r1 was superseded; its output is not accepted" {
		t.Errorf("event: %v", events[0])
	}
	if _, err := model.ReadEvents(h, "t.superseded-200"); err == nil {
		t.Error("another run's archived log took the rejection")
	}
	if _, err := model.ReadEvents(h, "t"); err == nil {
		t.Error("the live run's log took the rejection")
	}
}

func TestRejectSupersededRejectsEvenWhenNoArchiveMatches(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	gapModelBArchive(t, h, "t.superseded-100", "r2")
	err := model.RejectSuperseded(h, "t", "r9")
	if err == nil || err.Error() != "run r9 was superseded; its output is not accepted" {
		t.Errorf("got %v", err)
	}
	if _, err := model.ReadEvents(h, "t.superseded-100"); err == nil {
		t.Error("a non-matching archive took a rejection")
	}
}

func TestRejectSupersededRejectsAHomeWithoutRuns(t *testing.T) {
	t.Parallel()
	err := model.RejectSuperseded(recordtest.New(t), "t", "r1")
	if err == nil || err.Error() != "run r1 was superseded; its output is not accepted" {
		t.Errorf("got %v, want only the superseded message", err)
	}
}

func TestRejectSupersededSkipsRunsThatAreNotThisTasksArchivedRunRecords(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	for _, name := range []string{"other.superseded-100", "t", "tt.superseded-100", "u"} {
		gapModelBArchiveDoc(t, h, name, []any{"not a run"})
	}
	err := model.RejectSuperseded(h, "t", "r1")
	if err == nil || err.Error() != "run r1 was superseded; its output is not accepted" {
		t.Errorf("got %v, want only the superseded message", err)
	}
}

func TestRejectSupersededReportsAnArchivedRunRecordItCannotRead(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	gapModelBArchiveDoc(t, h, "t.superseded-100", []any{"not a run"})
	err := model.RejectSuperseded(h, "t", "r1")
	if err == nil || strings.Contains(err.Error(), "was superseded") {
		t.Errorf("got %v, want the decode error", err)
	}
}

func TestRejectSupersededReportsAnArchivedLogItCannotAppendTo(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	gapModelBArchive(t, h, "t.superseded-100", "r1")
	if _, err := h.DB.Exec(context.Background(), `DROP TABLE events`); err != nil {
		t.Fatal(err)
	}
	err := model.RejectSuperseded(h, "t", "r1")
	if err == nil || strings.Contains(err.Error(), "was superseded") {
		t.Errorf("got %v, want the database's own error", err)
	}
}

const gapModelBTask = `{"id": "t1", "acceptance_criteria": ["it works"], "static": [{"name": "unit", "command": ["true"]}]}`

func gapModelBNewRun(t *testing.T, mutate func(task map[string]any)) (model.Run, error) {
	t.Helper()
	var task map[string]any
	if err := store.Decode([]byte(gapModelBTask), &task); err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(task)
	}
	p, err := gapModelBProfile.Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	return model.NewRun(task, "/repo", "/home", "abc", p.Roles, model.NewRunOptions{})
}

func TestNewRunTakesTheDefaultBranchWhenTheTaskNamesNone(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(map[string]any){
		"absent":     nil,
		"empty":      func(task map[string]any) { task["branch"] = "" },
		"not-string": func(task map[string]any) { task["branch"] = 7 },
	} {
		run, err := gapModelBNewRun(t, set)
		if err != nil || run["branch"] != "task/t1" {
			t.Errorf("%s: got %v, %v; want task/t1", name, run["branch"], err)
		}
	}
	run, err := gapModelBNewRun(t, func(task map[string]any) { task["branch"] = "feature/x" })
	if err != nil || run["branch"] != "feature/x" {
		t.Errorf("named branch: got %v, %v", run["branch"], err)
	}
}

func TestNewRunRefusesATaskThatCannotBeDigested(t *testing.T) {
	t.Parallel()
	run, err := gapModelBNewRun(t, func(task map[string]any) { task["extra"] = make(chan int) })
	if err == nil || run != nil {
		t.Errorf("got %v, %v, want the encoding error", run, err)
	}
}
