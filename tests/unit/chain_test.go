package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func newRun(t *testing.T) (record.Home, model.Run) {
	t.Helper()
	home := recordtest.New(t)
	run := model.Run{"version": model.Version, "task_id": "chain-1", "phase": "ready",
		"budgets": map[string]any{"started_at": 1763300000.25, "op_limit": 100}}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	return home, run
}

func appendEvents(t *testing.T, home record.Home, run model.Run, types ...string) {
	t.Helper()
	for _, typ := range types {
		if _, err := model.AppendEvent(home, run, typ, map[string]any{"a": 1}); err != nil {
			t.Fatal(err)
		}
	}
}

func rewriteEvents(t *testing.T, home record.Home, edit func([]model.Event) []model.Event) {
	t.Helper()
	events, err := model.ReadEvents(home, "chain-1")
	if err != nil {
		t.Fatal(err)
	}
	var lines [][]byte
	for _, e := range edit(events) {
		b, err := store.Canonical(e)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, b)
	}
	dbtest.RewriteEvents(t, home.DB, model.RunStream("chain-1"), lines)
}

func loadedProblems(t *testing.T, home record.Home) []string {
	t.Helper()
	run, err := model.LoadRun(home, "chain-1")
	if err != nil {
		t.Fatal(err)
	}
	return model.VerifyChain(home, run)
}

func wantProblem(t *testing.T, problems []string, fragment string) {
	t.Helper()
	for _, p := range problems {
		if strings.Contains(p, fragment) {
			return
		}
	}
	t.Errorf("no problem mentions %q: %q", fragment, problems)
}

func TestAnIntactChainOfASavedRunVerifies(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	appendEvents(t, home, run, "prepared", "tdd-red")
	if problems := loadedProblems(t, home); len(problems) != 0 {
		t.Errorf("intact chain reported %q", problems)
	}
}

func TestAnEditedEventIsCaught(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	appendEvents(t, home, run, "prepared", "tdd-red")
	rewriteEvents(t, home, func(es []model.Event) []model.Event {
		es[0]["detail"] = map[string]any{"a": 2}
		return es
	})
	wantProblem(t, loadedProblems(t, home), "event 1: hash mismatch")
}

func TestADeletedEventIsCaught(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	appendEvents(t, home, run, "prepared", "tdd-red", "tdd-green")
	rewriteEvents(t, home, func(es []model.Event) []model.Event { return append(es[:1], es[2:]...) })
	problems := loadedProblems(t, home)
	wantProblem(t, problems, "event 2: seq is 3, expected 2")
	wantProblem(t, problems, "event 2: prev link broken")
}

func TestARunRecordEditedAfterTheLastEventIsCaught(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	appendEvents(t, home, run, "prepared")
	run["phase"] = "local-verified"
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, loadedProblems(t, home), "state digest mismatch")
}

func TestARelinkedEventIsCaught(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	appendEvents(t, home, run, "prepared", "tdd-red")
	rewriteEvents(t, home, func(es []model.Event) []model.Event {
		es[1]["prev"] = strings.Repeat("0", 64)
		return es
	})
	wantProblem(t, loadedProblems(t, home), "event 2: prev link broken")
}

func TestAMissingOrEmptyLogFailsVerification(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	wantProblem(t, loadedProblems(t, home), `no event log for task "chain-1"`)
	appendEvents(t, home, run, "prepared")
	dbtest.ClearEvents(t, home.DB, model.RunStream("chain-1"))
	wantProblem(t, loadedProblems(t, home), `no event log for task "chain-1"`)
}

func TestARunWrittenByThePythonFactoryIsRefused(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	run["version"] = 3
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	_, err := model.LoadRun(home, "chain-1")
	if err == nil || !strings.Contains(err.Error(), "--supersede") {
		t.Errorf("version 3 run: got %v, want a refusal naming --supersede", err)
	}
}

func TestATaskIDThatCouldLeaveRunsIsRefused(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	for _, id := range []string{"../x", "", "-x", "a/b"} {
		if _, err := model.LoadRun(home, id); err == nil || !strings.Contains(err.Error(), "task id must match") {
			t.Errorf("task id %q: got %v", id, err)
		}
	}
}
