package record

import (
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
)

// metricEvents are the event types that change what the metrics derive from a conversation: its waits on a
// person and its question and code samples.
var metricEvents = map[string]bool{
	EvQuestion: true, EvInput: true, EvAnswer: true, EvSpecWritten: true, EvConfirmed: true, EvRequestBlocked: true,
	EvStepDone: true, EvRoleReport: true, EvBugReported: true, EvLaneDone: true, EvMerged: true, EvDelivered: true,
	"send-back": true, // orchestrator.EvSendBack
}

// observe tells the metrics recorder about an event that was appended to req's log. It never blocks and never
// fails: a session event becomes an agent span, any other event that matters schedules a read of the
// conversation on the recorder's own goroutine (coalesced, so a burst of events reads the log once). It does
// nothing in a process that did not turn recording on.
func (h Home) observe(req string, e Event) {
	rec := metrics.Default()
	if rec == nil {
		return
	}
	if e.Type == EvSession {
		metrics.RecordSession(req, e.Lane, e.Role, e.Step, e.Detail)
		return
	}
	if !metricEvents[e.Type] {
		return
	}
	rec.Observe(req, func() (metrics.Snapshot, error) { return h.metricsSnapshot(req) })
}

// metricsSnapshot is the conversation as the metrics derivations read it.
func (h Home) metricsSnapshot(req string) (metrics.Snapshot, error) {
	events, err := h.Events(req)
	if err != nil {
		return metrics.Snapshot{}, err
	}
	snap := metrics.Snapshot{Conversation: req, Events: make([]metrics.Event, len(events))}
	for i, e := range events {
		snap.Events[i] = metrics.Event{Seq: e.Seq, TS: e.TS, Lane: e.Lane, Role: e.Role, Step: e.Step, Type: e.Type, Detail: e.Detail}
	}
	reports, err := h.Reports(req)
	if err != nil {
		return metrics.Snapshot{}, err
	}
	for _, r := range reports {
		out := metrics.Report{Role: r.Role, Lane: r.Lane, Step: r.Step, Verdict: string(r.Verdict), Started: r.Started, Ended: r.Ended}
		for _, c := range r.Checks {
			out.Checks = append(out.Checks, metrics.Check{Name: c.Name, Status: c.Status, Detail: c.Detail})
		}
		for _, f := range r.Findings {
			out.Findings = append(out.Findings, metrics.Finding{ID: f.ID, Severity: f.Severity, Rule: f.Rule, Message: f.Message})
		}
		snap.Reports = append(snap.Reports, out)
	}
	return snap, nil
}
