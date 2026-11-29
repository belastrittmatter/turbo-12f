package mutate_test

import (
	"context"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestWithLaneLockRefusesABadTaskIDOrUnitIDWithoutRunningTheCommand(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	for _, c := range []struct{ task, unit, kind string }{
		{"../escape", "u1", "task id must match"},
		{"task-1", "../escape", "unit id must match"},
	} {
		ran := false
		err := model.WithLaneLock(h, c.task, c.unit, func() error { ran = true; return nil })
		if err == nil || !strings.HasPrefix(err.Error(), c.kind) {
			t.Errorf("WithLaneLock(%q, %q) error = %v, want one starting %q", c.task, c.unit, err, c.kind)
		}
		if ran {
			t.Errorf("WithLaneLock(%q, %q) ran the command", c.task, c.unit)
		}
	}
}

func TestWithLaneLockRefusesALaneTheRunDoesNotHave(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	ran := false
	err := model.WithLaneLock(h, "task-1", "u1", func() error { ran = true; return nil })
	if err == nil || ran || !strings.Contains(err.Error(), "has no lane") {
		t.Errorf("got %v (ran=%v), want the no-lane refusal without running the command", err, ran)
	}
}

func TestSaveLaneFailsWhenTheDatabaseCannotStoreIt(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.DB.Exec(context.Background(), `DROP TABLE lanes`); err != nil {
		t.Fatal(err)
	}
	if err := model.SaveLane(h, "task-1", map[string]any{"unit": "u1"}); err == nil {
		t.Error("a lane was saved without a lanes table")
	}
	if lanes, err := model.ListLanes(h, "task-1"); err == nil {
		t.Errorf("listed %v without a lanes table", lanes)
	}
}

func TestListLanesFailsWhenALaneRecordIsNotAnObject(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if lanes, err := model.ListLanes(h, "task-1"); err != nil || len(lanes) != 0 {
		t.Fatalf("a run without lanes listed %v, %v", lanes, err)
	}
	if err := model.SaveLane(h, "task-2", map[string]any{"unit": "u1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DB.Exec(context.Background(), `UPDATE lanes SET doc = '[1]'::jsonb WHERE owner = 'task-2'`); err != nil {
		t.Fatal(err)
	}
	if lanes, err := model.ListLanes(h, "task-2"); err == nil {
		t.Errorf("listed %v despite a malformed lane record", lanes)
	}
}

func TestLaneNextSendsALaneToIntegrateWhenEitherItsStatusIsDoneOrItsStepIsFinal(t *testing.T) {
	t.Parallel()
	run := model.Run{}
	doneNotFinal := model.Run{"unit": "u1", "status": "done", "step": "refactor"}
	finalNotDone := model.Run{"unit": "u2", "status": "active", "step": "final"}
	for _, lane := range []model.Run{doneNotFinal, finalNotDone} {
		if got, want := model.LaneNext(run, lane, []model.Run{lane}), "tdd-step: integrate"; got != want {
			t.Errorf("LaneNext(%v, %v) = %q, want %q", lane["status"], lane["step"], got, want)
		}
	}
	working := model.Run{"unit": "u3", "status": "active", "step": "red"}
	if got, want := model.LaneNext(run, working, []model.Run{working}), "red: red"; got != want {
		t.Errorf("LaneNext of a lane at red = %q, want %q", got, want)
	}
}

func TestNextStepRoutesARunWhoseOnlyLaneIsMergedBackToTheTDDLoop(t *testing.T) {
	t.Parallel()
	run := model.Run{"phase": "tdd", "tdd": map[string]any{"step": "lanes"},
		"lanes": []any{map[string]any{"unit": "u1", "status": "merged"}}}
	if got, want := model.NextStep(run), "tdd-step"; got != want {
		t.Errorf("NextStep with its one lane merged = %q, want %q", got, want)
	}
	run["lanes"] = []any{map[string]any{"unit": "u1", "status": "merged"}, map[string]any{"unit": "u2", "status": "done"}}
	if got, want := model.NextStep(run), "lanes: in flight"; got != want {
		t.Errorf("NextStep with a lane unmerged = %q, want %q", got, want)
	}
	run["lanes"] = []any{}
	if got, want := model.NextStep(run), "lanes: in flight"; got != want {
		t.Errorf("NextStep with no lanes = %q, want %q", got, want)
	}
}
