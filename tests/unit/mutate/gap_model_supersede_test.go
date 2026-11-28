package mutate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	gapModelBProfile "github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const gapModelBSuperseded = "run t was superseded; its output is not accepted"

// gapModelBHome is a state home with a runs directory.
func gapModelBHome(t *testing.T) (home, runs string) {
	t.Helper()
	home = t.TempDir()
	runs = filepath.Join(home, "runs")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		t.Fatal(err)
	}
	return home, runs
}

func gapModelBArchive(t *testing.T, runs, name, runID string) string {
	t.Helper()
	record := model.Run{"task_id": "t", "run_id": runID, "phase": "stopped"}
	if err := store.SaveJSON(filepath.Join(runs, name+".json"), record); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(runs, name+".events.jsonl")
}

func TestRejectSupersededLogsTheRejectionOnTheArchivedLogOfThatRun(t *testing.T) {
	t.Parallel()
	home, runs := gapModelBHome(t)
	mine := gapModelBArchive(t, runs, "t.superseded-100", "r1")
	theirs := gapModelBArchive(t, runs, "t.superseded-200", "r2")
	err := model.RejectSuperseded(home, "t", "r1")
	if err == nil || err.Error() != "run r1 was superseded; its output is not accepted" {
		t.Fatalf("got %v", err)
	}
	events, readErr := model.ReadEvents(mine, "t")
	if readErr != nil || len(events) != 1 {
		t.Fatalf("got %v, %v; want one event on the matching archive", events, readErr)
	}
	detail := events[0]["detail"].(map[string]any)
	if events[0]["type"] != "worker-output-rejected" || detail["run_id"] != "r1" || detail["error"] != "run r1 was superseded; its output is not accepted" {
		t.Errorf("event: %v", events[0])
	}
	if _, statErr := os.Stat(theirs); statErr == nil {
		t.Error("another run's archived log took the rejection")
	}
	if _, statErr := os.Stat(model.EventsPath(home, "t")); statErr == nil {
		t.Error("the live run's log took the rejection")
	}
}

func TestRejectSupersededRejectsEvenWhenNoArchiveMatches(t *testing.T) {
	t.Parallel()
	home, runs := gapModelBHome(t)
	other := gapModelBArchive(t, runs, "t.superseded-100", "r2")
	err := model.RejectSuperseded(home, "t", "r9")
	if err == nil || err.Error() != "run r9 was superseded; its output is not accepted" {
		t.Errorf("got %v", err)
	}
	if _, statErr := os.Stat(other); statErr == nil {
		t.Error("a non-matching archive took a rejection")
	}
}

func TestRejectSupersededReportsAStateHomeWithoutRuns(t *testing.T) {
	t.Parallel()
	err := model.RejectSuperseded(t.TempDir(), "t", "r1")
	if err == nil || strings.Contains(err.Error(), "was superseded") {
		t.Errorf("got %v, want the directory read error", err)
	}
}

func TestRejectSupersededSkipsFilesThatAreNotThisTasksArchivedRunRecords(t *testing.T) {
	t.Parallel()
	home, runs := gapModelBHome(t)
	for _, name := range []string{"t.superseded-100.events.jsonl", "other.superseded-100.json", "t.json"} {
		if err := os.WriteFile(filepath.Join(runs, name), []byte("not json"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	err := model.RejectSuperseded(home, "t", "r1")
	if err == nil || err.Error() != "run r1 was superseded; its output is not accepted" {
		t.Errorf("got %v, want only the superseded message", err)
	}
}

func TestRejectSupersededReportsAnArchivedRunRecordItCannotRead(t *testing.T) {
	t.Parallel()
	home, runs := gapModelBHome(t)
	if err := os.WriteFile(filepath.Join(runs, "t.superseded-100.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := model.RejectSuperseded(home, "t", "r1")
	if err == nil || strings.Contains(err.Error(), "was superseded") {
		t.Errorf("got %v, want the decode error", err)
	}
}

func TestRejectSupersededReportsAnArchivedLogItCannotAppendTo(t *testing.T) {
	t.Parallel()
	home, runs := gapModelBHome(t)
	log := gapModelBArchive(t, runs, "t.superseded-100", "r1")
	if err := os.WriteFile(log, []byte("garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := model.RejectSuperseded(home, "t", "r1")
	if err == nil || err.Error() != "event log line 1 is not a JSON object" {
		t.Errorf("got %v, want the log's own error", err)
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
