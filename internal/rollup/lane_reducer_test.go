package rollup

import (
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type laneRow struct {
	typ, step string
	ts        float64
	by        string
}

// laneLog is a team-flow request whose lane t1 logged rows.
func laneLog(rows ...laneRow) []record.Event {
	events := []record.Event{
		{Type: orchestrator.EvFlowChosen, Detail: map[string]any{"flow": "team"}},
		{Type: orchestrator.EvTaskAdded, Lane: "t1", Detail: map[string]any{"title": "Part"}},
	}
	for _, r := range rows {
		e := record.Event{Type: r.typ, Lane: "t1", Step: r.step, TS: r.ts}
		if r.by != "" {
			e.Detail = map[string]any{"by": r.by}
		}
		events = append(events, e)
	}
	for i := range events {
		events[i].Seq = i + 1
	}
	return events
}

func runningSpans(events []record.Event, now float64) []metrics.TimelineSpan {
	page := WithRunningSpans(metrics.TimelinePage{Spans: []metrics.TimelineSpan{}}, events, time.Unix(int64(now), 0))
	var out []metrics.TimelineSpan
	for _, s := range page.Spans {
		if s.EndMs == nil {
			out = append(out, s)
		}
	}
	return out
}

// The agent's session starts once the lane's dependencies are installed, which in the logged run was up to half a
// minute after the step began. A running bar drawn from the step's start is replaced by the finished session, which
// starts later, so it shows as jumping right: it starts where the session can.
func TestRunningSpanStartsWhenTheAgentCouldStart(t *testing.T) {
	events := laneLog(
		laneRow{record.EvStepStarted, "engineer", 1000, ""},
		laneRow{record.EvStepStarted, "install-deps", 1001, ""},
		laneRow{record.EvStepDone, "install-deps", 1023, ""},
	)
	got := runningSpans(events, 1060)
	if len(got) != 1 || got[0].Role != "engineer" {
		t.Fatalf("running spans %+v", got)
	}
	if got[0].StartMs != 1023_000 {
		t.Fatalf("running span starts at %d, want the end of the install at 1023000", got[0].StartMs)
	}
}

// A step that installs nothing of its own (the check right after the build) starts at its own start event, even
// though an install ended earlier in the lane.
func TestRunningSpanOfAStepWithoutInstallStartsAtTheStep(t *testing.T) {
	events := laneLog(
		laneRow{record.EvStepStarted, "install-deps", 1001, ""},
		laneRow{record.EvStepDone, "install-deps", 1023, ""},
		laneRow{record.EvStepStarted, "qa", 1200, ""},
	)
	got := runningSpans(events, 1210)
	if len(got) != 1 || got[0].Role != "code-review" || got[0].StartMs != 1200_000 {
		t.Fatalf("running spans %+v", got)
	}
}
