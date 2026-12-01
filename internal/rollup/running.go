package rollup

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// agentRoleOf is the role whose session a lane step runs, named as the finished span names it. A step not listed runs
// no agent session of its own (tests, the merge policy, the merge).
var agentRoleOf = map[string]string{
	orchestrator.Analyze:    "analyzer",
	orchestrator.Engineer:   "engineer",
	orchestrator.CodeReview: "code-review",
	orchestrator.QA:         "code-review",
	orchestrator.Deslop:     "deslop",
	orchestrator.RedTeam:    "red-team",
}

// startSlack is how much earlier than its step's start event a finished span may begin and still be that step's:
// the event's time is kept in whole seconds.
const startSlack = 2 * time.Second

// WithRunningSpans adds to a conversation's timeline a running span (no end) for every lane step whose agent has
// started and not finished. Spans are written when a session ends, so without this a working agent would not show
// until it returned. The step's step-started event is the start; harness and model are those of the role's earlier
// spans, when it has any. A step whose finished span has arrived gets none, so a session never shows twice.
func WithRunningSpans(page metrics.TimelinePage, events []record.Event, now time.Time) metrics.TimelinePage {
	lr := reduceLanes(events)
	var running []metrics.TimelineSpan
	for _, id := range lr.order {
		lane := lr.byID[id]
		for _, st := range lane.steps {
			role, agent := agentRoleOf[st.id]
			if !agent || st.status != NodeRunning || st.started <= 0 {
				continue
			}
			startMs := st.started * 1000
			if slices.ContainsFunc(page.Spans, func(s metrics.TimelineSpan) bool {
				return s.Lane == id && s.Role == role && s.StartMs >= startMs-startSlack.Milliseconds()
			}) {
				continue
			}
			// The agent starts once the lane's dependencies are installed, up to half a minute after the step began; a
			// bar drawn from the step's start would jump right when the finished session replaces it.
			if lane.prepared > st.started {
				startMs = lane.prepared * 1000
			}
			sp := metrics.TimelineSpan{
				ID:      "running:" + id + ":" + st.id + ":" + strconv.FormatInt(st.started, 10),
				Role:    role,
				Lane:    id,
				StartMs: startMs,
			}
			if st.id != role {
				sp.Mode = st.id
			}
			for _, prev := range slices.Backward(page.Spans) {
				if prev.Role == role && prev.Harness != "" {
					sp.Harness, sp.Model = prev.Harness, prev.Model
					break
				}
			}
			running = append(running, sp)
		}
	}
	if len(running) == 0 {
		return page
	}
	page.Spans = append(slices.Clone(page.Spans), running...)
	slices.SortStableFunc(page.Spans, func(a, b metrics.TimelineSpan) int { return cmp.Compare(a.StartMs, b.StartMs) })
	page.Running = true
	page.Totals.Spans += len(running)
	page.Totals.Conversations = 1
	end := now.UnixMilli()
	page.EndMs = &end
	if first := page.Spans[0].StartMs; page.StartMs == nil || first < *page.StartMs {
		page.StartMs = &first
	}
	return page
}
