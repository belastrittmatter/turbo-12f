package record_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// One part landing on staging is not the conversation done while other planned parts have not landed.
func TestAConversationIsDoneOnlyWhenEveryPlannedPartHasLanded(t *testing.T) {
	tr := record.NewStatusTracker("r-1", true)
	steps := []record.Event{
		{Type: record.EvConfirmed},
		{Type: "task-added", Lane: "t1"},
		{Type: "task-added", Lane: "t2"},
		{Type: "task-added", Lane: "t3"},
		{Type: record.EvStepStarted, Lane: "t1", Step: "engineer"},
		{Type: record.EvLaneDone, Lane: "t1"},
	}
	for _, e := range steps {
		tr.Step(e)
	}
	if got := tr.Status.State; got != "building" {
		t.Fatalf("after the first of three parts landed: state %q, want building", got)
	}
	for _, e := range []record.Event{
		{Type: "lane-split", Lane: "t2"},
		{Type: "task-added", Lane: "t2-1"},
		{Type: record.EvLaneDone, Lane: "t3"},
	} {
		tr.Step(e)
	}
	if got := tr.Status.State; got != "building" {
		t.Fatalf("with the split part's child still open: state %q, want building", got)
	}
	tr.Step(record.Event{Type: record.EvLaneDone, Lane: "t2-1"})
	if got := tr.Status.State; got != "done: on staging" {
		t.Fatalf("after every part landed: state %q, want done: on staging", got)
	}
}

// A log with no planned parts (a single-lane flow) is done when its lane lands, as before.
func TestASingleLaneLogIsDoneWhenItsLaneLands(t *testing.T) {
	tr := record.NewStatusTracker("r-1", false)
	for _, e := range []record.Event{{Type: record.EvConfirmed}, {Type: record.EvStepStarted, Lane: "a"}, {Type: record.EvLaneDone, Lane: "a"}} {
		tr.Step(e)
	}
	if got := tr.Status.State; got != "done: on staging" {
		t.Fatalf("state %q, want done: on staging", got)
	}
}
