package rollup_test

import (
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

var waitStart = time.Date(2026, 12, 1, 18, 34, 36, 0, time.UTC)

func atHours(h float64, e record.Event) record.Event {
	e.TS = float64(waitStart.Unix()) + h*3600
	return e
}

// stuckAfterOneHour is a conversation whose only part stopped for a person an hour after it began.
func stuckAfterOneHour() []record.Event {
	return []record.Event{
		atHours(0, record.Event{Type: record.EvRequestOpened}),
		atHours(0.1, record.Event{Type: record.EvConfirmed}),
		atHours(0.2, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Layout"}}),
		atHours(1, record.Event{Lane: "t1", Type: record.EvProblem, Step: orchestrator.Engineer, Detail: map[string]any{"reason": "- [blocking] question for a person: Which port?"}}),
	}
}

func pausedAt(events []record.Event, hours float64, limit time.Duration) bool {
	sum := rollup.SummarizeEvents("r-1", events)
	waits := rollup.WaitsOnPerson(sum.State, sum.Tasks, false)
	return rollup.WaitPaused(waits, sum.Updated, waitStart.Add(time.Duration(hours*float64(time.Hour))), limit)
}

func TestAConversationThatWaitedOnAPersonPastTheLimitIsPaused(t *testing.T) {
	events := stuckAfterOneHour()
	day := 24 * time.Hour
	if pausedAt(events, 1+23.9, day) {
		t.Fatal("paused before the limit")
	}
	if !pausedAt(events, 1+24.1, day) {
		t.Fatal("not paused after waiting longer than the limit")
	}
	if pausedAt(events, 1+24.1, 0) {
		t.Fatal("a limit of zero must never pause")
	}
	if !pausedAt(events, 1+24.1, 6*time.Hour) || pausedAt(events, 1+5, 6*time.Hour) {
		t.Fatal("a shorter limit did not apply")
	}
}

func TestAnAnswerEndsThePause(t *testing.T) {
	events := stuckAfterOneHour()
	if !pausedAt(events, 30, 24*time.Hour) {
		t.Fatal("setup: the conversation should be paused after 30 hours")
	}
	answered := append(events, atHours(30, record.Event{Lane: "t1", Type: record.EvAnswer, Detail: map[string]any{"by": "person:lan@example.com", "text": "8080"}}))
	if pausedAt(answered, 30.5, 24*time.Hour) {
		t.Fatal("still paused half an hour after the answer")
	}
	resumed := append(answered, atHours(30.1, record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer}))
	sum := rollup.SummarizeEvents("r-1", resumed)
	if rollup.WaitsOnPerson(sum.State, sum.Tasks, false) {
		t.Fatalf("a part being built waits on nobody: state %q, tasks %+v", sum.State, sum.Tasks)
	}
}

func TestWhatWaitsOnAPerson(t *testing.T) {
	asking := rollup.SummarizeEvents("r-1", []record.Event{atHours(0, record.Event{Type: record.EvRequestOpened})})
	if asking.State != "asking" || !rollup.WaitsOnPerson(asking.State, asking.Tasks, false) {
		t.Fatalf("a conversation with open questions waits on a person: %+v", asking)
	}
	if rollup.WaitsOnPerson(asking.State, asking.Tasks, true) {
		t.Fatal("a conversation the factory is working on waits on nobody")
	}
	parked := append(stuckAfterOneHour()[:3], atHours(1, record.Event{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"waiting_for": "auth OK"}}))
	sum := rollup.SummarizeEvents("r-1", parked)
	if sum.State == "blocked" || !rollup.WaitsOnPerson(sum.State, sum.Tasks, false) {
		t.Fatalf("a part that waits for an OK is a wait on a person, not a block: %+v", sum)
	}
	for _, state := range []string{"done: on staging", "done: release PR open", "release PR open"} {
		if rollup.WaitsOnPerson(state, []rollup.Task{{State: rollup.StateStuck}}, false) {
			t.Fatalf("%q waits on nobody", state)
		}
	}
}

func TestPausedLineNamesTheLimitNotTheAge(t *testing.T) {
	for limit, want := range map[time.Duration]string{
		24 * time.Hour: "No answer in 1 day, so the factory stopped.",
		72 * time.Hour: "No answer in 3 days, so the factory stopped.",
		36 * time.Hour: "No answer in 36 hours, so the factory stopped.",
		time.Hour:      "No answer in 1 hour, so the factory stopped.",
	} {
		if got := rollup.PausedNow(limit); got != want {
			t.Errorf("PausedNow(%v) = %q, want %q", limit, got, want)
		}
	}
}
