package drive

import (
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// sessionSpan is the agent span of one worker session of a run. Its project is the run's when the run has one.
func (d *Driver) sessionSpan(record model.Run, taskID, lane, kind, session, modelName string, began, ended time.Time, out omprpc.Outcome) metrics.Span {
	harness := d.Harness
	if harness == "" {
		harness = "omp"
	}
	project, _ := record["project"].(string)
	r := metrics.RunSession{Run: taskID, Lane: lane, Role: kind, Mode: model.EngineerMode(record), Session: session, Project: project,
		Harness: harness, Model: modelName, Started: began, Ended: ended, Status: out.Status, Detail: out.Detail, Turns: out.Turns}
	for _, u := range out.Usage {
		r.Usage = append(r.Usage, metrics.Usage{Model: u.Model, Input: int64(u.Input), Output: int64(u.Output),
			CacheRead: int64(u.CacheRead), CacheWrite: int64(u.CacheWrite), CostUSD: u.CostUSD})
	}
	if out.ToolCalls != nil {
		r.ToolFailed = make([]bool, 0, len(out.ToolCalls))
		for _, c := range out.ToolCalls {
			r.ToolFailed = append(r.ToolFailed, c.Failed)
		}
	}
	return metrics.RunSpan(r)
}
