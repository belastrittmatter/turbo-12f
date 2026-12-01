package rollup

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type reworkKey struct{ from, to, kind string }

type reducedStep struct {
	id       string
	status   NodeStatus
	attempts int
	// sentBack counts the times a later step sent the part back to this one; sentBackBy lists those steps in the order they first did.
	sentBack   int
	sentBackBy []string
	started    int64
	ended      int64
}

type reducedLane struct {
	id        string
	title     string
	kind      string
	state     string
	reason    string
	resumable bool
	merged    bool
	// prepared is when the lane's dependencies were last installed: the agent of the step running then starts after it.
	prepared  int64
	split     bool
	dependsOn []string
	parent    string
	splitInto []string
	steps     []reducedStep
	stepIndex map[string]int
	rework    map[reworkKey]int
}

func (l *reducedLane) ensureStep(id string) int {
	if idx, ok := l.stepIndex[id]; ok {
		return idx
	}
	idx := len(l.steps)
	l.stepIndex[id] = idx
	l.steps = append(l.steps, reducedStep{id: id, status: NodePending})
	return idx
}

type laneReducer struct {
	flow  orchestrator.Flow
	order []string
	byID  map[string]*reducedLane
}

func newLaneReducer(flow orchestrator.Flow) *laneReducer {
	return &laneReducer{flow: flow, byID: map[string]*reducedLane{}}
}

func reduceLanes(events []record.Event) *laneReducer {
	r := newLaneReducer(orchestrator.FlowOf(events))
	for _, e := range events {
		r.step(e)
	}
	return r
}

func (r *laneReducer) move(l *reducedLane, to string) {
	l.state = to
	l.reason = ""
	l.resumable = false
}

func (r *laneReducer) step(e record.Event) {
	switch {
	case e.Type == orchestrator.EvTaskAdded:
		if _, exists := r.byID[e.Lane]; exists {
			return
		}
		r.order = append(r.order, e.Lane)
		steps := make([]reducedStep, len(r.flow.Steps))
		stepIndex := make(map[string]int, len(r.flow.Steps))
		for i, s := range r.flow.Steps {
			stepIndex[s] = i
			steps[i] = reducedStep{id: s, status: NodePending}
		}
		r.byID[e.Lane] = &reducedLane{
			id:        e.Lane,
			title:     detailString(e.Detail, "title"),
			kind:      detailString(e.Detail, "type"),
			state:     StateWaiting,
			dependsOn: detailStrings(e.Detail["depends_on"]),
			parent:    detailString(e.Detail, "parent"),
			splitInto: []string{},
			steps:     steps,
			stepIndex: stepIndex,
			rework:    map[reworkKey]int{},
		}
	case e.Type == orchestrator.EvLaneSplit:
		l := r.byID[e.Lane]
		if l == nil {
			return
		}
		l.split = true
		l.splitInto = detailStrings(e.Detail["into"])
		r.move(l, StateSplit)
		for i := range l.steps {
			if l.steps[i].status == NodeRunning {
				l.steps[i].status = NodeDone
				if l.steps[i].ended == 0 {
					l.steps[i].ended = int64(e.TS)
				}
			}
		}
	default:
		l := r.byID[e.Lane]
		if e.Lane == "" || l == nil {
			return
		}
		switch {
		case e.Type == record.EvStepStarted:
			if e.Step != "" && e.Step != "install-deps" {
				idx := l.ensureStep(e.Step)
				st := &l.steps[idx]
				if st.status != NodeRunning {
					st.attempts++
				}
				st.status = NodeRunning
				st.started = int64(e.TS)
			}
			if l.state != StateFixing {
				switch e.Step {
				case orchestrator.Analyze, orchestrator.Engineer:
					r.move(l, StateBuilding)
				case orchestrator.Policy, orchestrator.Merge, orchestrator.DeployDryRun, orchestrator.SRE:
				default:
					r.move(l, StateChecking)
				}
			}
		case e.Type == orchestrator.EvRetried:
			if e.Step != "" && e.Step != "install-deps" {
				idx := l.ensureStep(e.Step)
				l.steps[idx].attempts++
			}
		case e.Type == record.EvStepDone && e.Step == "install-deps":
			l.prepared = int64(e.TS)
		case e.Type == record.EvStepDone && e.Detail["by"] == "orchestrator":
			if e.Step != "" {
				idx := l.ensureStep(e.Step)
				l.steps[idx].status = NodeDone
				l.steps[idx].ended = int64(e.TS)
			}
			if e.Step == orchestrator.Merge {
				r.move(l, StateOnTest)
				l.merged = true
			}
		case e.Type == orchestrator.EvSendBack:
			r.move(l, StateFixing)
			explicitTo := cmp.Or(e.Step, detailString(e.Detail, "to"))
			target := r.flow.SendBackTarget(e)
			from := detailString(e.Detail, "from")
			if idx, ok := l.stepIndex[target]; ok {
				for i := idx; i < len(l.steps); i++ {
					l.steps[i].status = NodePending
				}
				l.steps[idx].sentBack++
				if from != "" && !slices.Contains(l.steps[idx].sentBackBy, from) {
					l.steps[idx].sentBackBy = append(l.steps[idx].sentBackBy, from)
				}
			}
			if from != "" {
				if fromIdx, ok := l.stepIndex[from]; ok {
					l.steps[fromIdx].status = NodeSentBack
					kind := detailString(e.Detail, "kind")
					edgeTo := explicitTo
					if edgeTo == "" {
						if kind == "fix-attempt" {
							edgeTo = orchestrator.Engineer
						} else {
							edgeTo = orchestrator.Analyze
						}
					}
					if edgeTo != "" {
						l.rework[reworkKey{from: from, to: edgeTo, kind: kind}]++
					}
				}
			}
		case e.Type == orchestrator.EvParked:
			r.move(l, StateYourOK)
			l.reason = detailString(e.Detail, "waiting_for")
			step := cmp.Or(e.Step, orchestrator.Policy)
			idx := l.ensureStep(step)
			l.steps[idx].status = NodeParked
		case e.Type == mergepolicy.EvApproval:
			if idx, ok := l.stepIndex[orchestrator.Policy]; ok && l.steps[idx].status == NodeParked {
				r.move(l, StateChecking)
				l.steps[idx].status = NodeDone
			} else if idx, ok := l.stepIndex[orchestrator.Engineer]; ok && l.steps[idx].status == NodeParked {
				r.move(l, StateBuilding)
				l.steps[idx].status = NodePending
			} else {
				r.move(l, StateChecking)
			}
		case e.Type == record.EvProblem && isDependencyWait(e):
			r.move(l, StateWaiting)
			l.reason = detailString(e.Detail, "reason")
		case e.Type == record.EvProblem || e.Type == record.EvRequestBlocked:
			r.move(l, StateStuck)
			l.reason = detailString(e.Detail, "reason")
			// A person's Try again (or answer) reopens a lane paused as a Problem with fresh fix attempts.
			l.resumable = true
			if e.Step != "" {
				idx := l.ensureStep(e.Step)
				l.steps[idx].status = NodeStopped
			}
		case e.Type == record.EvAnswer && l.state == StateStuck && e.Detail["by"] != "factory":
			r.move(l, StateBuilding)
		}
	}
}

func isDependencyWait(e record.Event) bool {
	_, ok := orchestrator.DependencyWait(e)
	return ok
}

func (r *laneReducer) tasks() []Task {
	var out []Task
	for _, id := range r.order {
		l := r.byID[id]
		if l.split {
			continue
		}
		title := l.title
		if title == "" {
			title = fmt.Sprintf("Part %d of the request", len(out)+1)
		}
		out = append(out, Task{
			Lane:      l.id,
			Title:     title,
			State:     l.state,
			Reason:    l.reason,
			Resumable: l.resumable,
		})
	}
	return out
}

func (r *laneReducer) grid(lane string, steps []string) []string {
	out := make([]string, len(steps))
	l := r.byID[lane]
	if l == nil {
		return out
	}
	for i, s := range steps {
		idx, ok := l.stepIndex[s]
		if !ok {
			continue
		}
		out[i] = gridMark(l.steps[idx].status)
	}
	return out
}

// runs reports, per step, how many attempts it took and how often it was sent back.
func (r *laneReducer) runs(lane string, steps []string) []CellRun {
	out := make([]CellRun, len(steps))
	l := r.byID[lane]
	if l == nil {
		return out
	}
	for i, s := range steps {
		if idx, ok := l.stepIndex[s]; ok {
			st := l.steps[idx]
			out[i] = CellRun{Attempts: st.attempts, SentBack: st.sentBack, SentBackBy: slices.Clone(st.sentBackBy)}
		}
	}
	return out
}

func gridMark(status NodeStatus) string {
	switch status {
	case NodeDone:
		return "ok"
	case NodeRunning:
		return ".."
	case NodeSentBack:
		return "x"
	case NodeStopped:
		return "!"
	default:
		return ""
	}
}
