package metrics

import "time"

// RunSession is one worker session of a run, as the runner saw it. A run has no conversation of its own.
type RunSession struct {
	Run, Lane, Role, Mode, Session string
	Project                        string
	Harness, Model                 string
	Started, Ended                 time.Time
	Status, Detail                 string
	Turns                          int
	Usage                          []Usage
	// ToolFailed has one entry per tool call, true when it failed; nil when the harness did not report tools.
	ToolFailed []bool
}

// RunSpan is the agent span of a run's worker session.
func RunSpan(r RunSession) Span {
	span := Span{
		ID: "run:" + r.Run + ":" + r.Session, Project: r.Project, Run: r.Run, Lane: r.Lane, Role: r.Role, Mode: r.Mode,
		Harness: r.Harness, Model: r.Model, Started: r.Started, Ended: r.Ended, Exit: r.Status, Error: clampText(r.Detail, 500),
		Attrs: map[string]any{"session": r.Session, "turns": r.Turns},
	}
	usage := make([]Usage, len(r.Usage))
	copy(usage, r.Usage)
	for i := range usage {
		if r.Harness == "agy" { // agy reports no cost
			usage[i].CostUSD = 0
		}
		span.TokensIn += usage[i].Input
		span.TokensOut += usage[i].Output
		span.CacheRead += usage[i].CacheRead
		span.CacheWrite += usage[i].CacheWrite
		if span.Model == "" {
			span.Model = usage[i].Model
		}
	}
	span.CostUSD, span.CostSource = CostOf(r.Started, usage)
	if r.ToolFailed == nil {
		span.Attrs["tools_reported"] = false
	}
	for _, failed := range r.ToolFailed {
		span.ToolCalls++
		if failed {
			span.ToolFailures++
		}
	}
	return span
}
