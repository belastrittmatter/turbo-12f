package mutate_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func TestTransitionListsTheAllowedPhasesInAlphabeticalOrder(t *testing.T) {
	t.Parallel()
	for range 40 {
		run := model.Run{"task_id": "t", "phase": "paused"}
		err := model.Transition(run, "unadmitted")
		want := "cannot move t from paused to unadmitted; allowed: ['qc', 'ready', 'stopped', 'tdd']"
		if err == nil || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
}

func TestTransitionNamesTheOnePhaseAnUnadmittedRunMayEnter(t *testing.T) {
	t.Parallel()
	run := model.Run{"task_id": "t", "phase": "unadmitted"}
	err := model.Transition(run, "tdd")
	want := "cannot move t from unadmitted to tdd; allowed: ['ready']"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
	if run["phase"] != "unadmitted" {
		t.Errorf("a refused move changed the phase to %v", run["phase"])
	}
}

func TestTransitionSaysNoneFromAPhaseThatIsTerminal(t *testing.T) {
	t.Parallel()
	for _, from := range []string{"stopped", "local-verified"} {
		run := model.Run{"task_id": "t", "phase": from}
		err := model.Transition(run, "ready")
		want := fmt.Sprintf("cannot move t from %s to ready; allowed: ['none']", from)
		if err == nil || err.Error() != want {
			t.Errorf("from %s: got %v, want %q", from, err, want)
		}
	}
}

func TestTransitionOutOfPauseAddsThePausedTimeToTheBudget(t *testing.T) {
	t.Parallel()
	now := float64(time.Now().UnixMicro()) / 1e6
	run := model.Run{
		"task_id":   "t",
		"phase":     "paused",
		"paused_at": now - 100,
		"budgets":   map[string]any{"paused_s": float64(5)},
	}
	if err := model.Transition(run, "tdd"); err != nil {
		t.Fatal(err)
	}
	paused := run["budgets"].(map[string]any)["paused_s"].(float64)
	if paused < 105 || paused > 110 {
		t.Errorf("paused_s is %v, want about 105", paused)
	}
	if run["paused_at"] != nil || run["phase"] != "tdd" {
		t.Errorf("got paused_at %v, phase %v", run["paused_at"], run["phase"])
	}
}

func TestTransitionOutOfPauseWithoutAPauseStampLeavesTheBudgetAlone(t *testing.T) {
	t.Parallel()
	run := model.Run{
		"task_id": "t",
		"phase":   "paused",
		"budgets": map[string]any{"paused_s": float64(5)},
	}
	if err := model.Transition(run, "ready"); err != nil {
		t.Fatal(err)
	}
	if got := run["budgets"].(map[string]any)["paused_s"]; got != float64(5) {
		t.Errorf("paused_s is %v, want 5", got)
	}
}

func TestTransitionFromARunningPhaseIgnoresAStalePauseStamp(t *testing.T) {
	t.Parallel()
	run := model.Run{
		"task_id":   "t",
		"phase":     "ready",
		"paused_at": float64(1),
		"budgets":   map[string]any{"paused_s": float64(5)},
	}
	if err := model.Transition(run, "tdd"); err != nil {
		t.Fatal(err)
	}
	if got := run["budgets"].(map[string]any)["paused_s"]; got != float64(5) {
		t.Errorf("paused_s is %v, want 5", got)
	}
	if run["paused_at"] != float64(1) {
		t.Errorf("paused_at is %v, want it untouched", run["paused_at"])
	}
}

// gapModelBBlockArchiveTargets makes every archive name the next few seconds could pick
// a non-empty directory under the given suffix, so a rename onto it fails.
func gapModelBBlockArchiveTargets(t *testing.T, runs, taskID, suffix string) {
	t.Helper()
	now := time.Now().Unix()
	for ts := now - 1; ts <= now+10; ts++ {
		dir := filepath.Join(runs, model.ArchiveDirName(taskID, ts)+suffix)
		if err := os.MkdirAll(filepath.Join(dir, "keep"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArchiveRunKeepsTheRunRecordWhenTheEventLogCannotMove(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	runs := filepath.Join(home, "runs")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		t.Fatal(err)
	}
	run := model.Run{"task_id": "t", "phase": "tdd"}
	for _, p := range []string{model.RunPath(home, "t"), model.EventsPath(home, "t")} {
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gapModelBBlockArchiveTargets(t, runs, "t", ".events.jsonl")
	base, err := model.ArchiveRun(home, run)
	if err == nil {
		t.Fatalf("an event log that could not move was archived as %q", base)
	}
	if base != "" {
		t.Errorf("got archive name %q with the error", base)
	}
}

func TestArchiveRunReportsALaneDirectoryThatCannotMove(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	runs := filepath.Join(home, "runs")
	if err := os.MkdirAll(filepath.Join(runs, "t"), 0o700); err != nil {
		t.Fatal(err)
	}
	run := model.Run{"task_id": "t", "phase": "tdd"}
	if err := os.WriteFile(model.RunPath(home, "t"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gapModelBBlockArchiveTargets(t, runs, "t", "")
	base, err := model.ArchiveRun(home, run)
	if err == nil {
		t.Fatalf("a lane directory that could not move was archived as %q", base)
	}
	if base != "" {
		t.Errorf("got archive name %q with the error", base)
	}
}
