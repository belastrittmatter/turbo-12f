package mutate_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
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

// gapModelBBlockArchiveTargets makes every archive name the next few seconds could pick a run that already
// exists, so the archive's rename of the run record collides and its transaction fails.
func gapModelBBlockArchiveTargets(t *testing.T, h record.Home, taskID string) {
	t.Helper()
	now := time.Now().Unix()
	for ts := now - 1; ts <= now+10; ts++ {
		if _, err := h.DB.Exec(context.Background(), `INSERT INTO runs (id, doc) VALUES ($1, '{}'::jsonb)`, model.ArchiveDirName(taskID, ts)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArchiveRunKeepsTheRunRecordTheLogAndTheLanesWhenTheArchiveCannotBeMade(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	run := model.Run{"task_id": "t", "phase": "tdd"}
	if err := model.SaveRun(h, run); err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(h, run, "x", nil); err != nil {
		t.Fatal(err)
	}
	if err := model.SaveLane(h, "t", map[string]any{"unit": "u1"}); err != nil {
		t.Fatal(err)
	}
	gapModelBBlockArchiveTargets(t, h, "t")
	base, err := model.ArchiveRun(h, run)
	if err == nil {
		t.Fatalf("a run whose archive name was taken was archived as %q", base)
	}
	if base != "" {
		t.Errorf("got archive name %q with the error", base)
	}
	if events, err := model.ReadEvents(h, "t"); err != nil || len(events) != 1 {
		t.Errorf("the live log after the failed archive: %v, %v", events, err)
	}
	if _, err := model.LoadLane(h, "t", "u1"); err != nil {
		t.Errorf("the lane moved with a failed archive: %v", err)
	}
	if got, err := model.ReadRun(h, "t"); err != nil || got["phase"] != "tdd" {
		t.Errorf("the run record after the failed archive: %v, %v", got, err)
	}
}

func TestArchiveRunReportsARunThatHasNoRecord(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	base, err := model.ArchiveRun(h, model.Run{"task_id": "t", "phase": "tdd"})
	if err == nil || !strings.Contains(err.Error(), "no run for task") {
		t.Fatalf("got %q, %v, want the no-run error", base, err)
	}
	if base != "" {
		t.Errorf("got archive name %q with the error", base)
	}
}
