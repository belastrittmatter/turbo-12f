package metrics

import (
	"strconv"
	"time"
)

// Wait kinds.
const (
	WaitQuestion    = "question"     // the factory asked and waits for an answer
	WaitBlocked     = "blocked"      // a lane is blocked until a person answers
	WaitPlanConfirm = "plan-confirm" // the plan is written and waits for the person to confirm or change it
	WaitApproval    = "approval"     // a command waits for an approval decision
)

// WaitID is the stable key of the wait that the event at seq opened.
func WaitID(conversation string, seq int, kind string) string {
	return "w:" + conversation + ":" + strconv.Itoa(seq) + ":" + kind
}

// WaitsFromEvents derives the waits on a person from a conversation's events: a question (or a batch of
// questions asked together) until the next answer or input, a blocked lane until its answer, and a written plan
// until the person confirms it or asks for a change. A lane's question or block also ends when the lane starts a
// step again: a person's Try again resumes the factory without an answer, and from then on nothing waits on them.
// A wait with no end yet is returned open.
func WaitsFromEvents(conversation, project string, events []Event) []Wait {
	var waits []Wait
	open := map[int]bool{}

	closeWhere := func(at Event, match func(Wait) bool) {
		for i := range waits {
			if !open[i] || !match(waits[i]) {
				continue
			}
			waits[i].Answered = at.Time()
			if by := str(at.Detail["by"]); by != "" {
				waits[i].Attrs["answered_by"] = by
			}
			delete(open, i)
		}
	}
	find := func(kind, lane string) int {
		for i := range waits {
			if open[i] && waits[i].Kind == kind && waits[i].Lane == lane {
				return i
			}
		}
		return -1
	}
	add := func(e Event, kind, on string) int {
		w := Wait{ID: WaitID(conversation, e.Seq, kind), Conversation: conversation, Project: project, Lane: e.Lane,
			Kind: kind, WaitingOn: on, Asked: e.Time(), Attrs: map[string]any{"seq": e.Seq}}
		if e.Role != "" {
			w.Attrs["role"] = e.Role
		}
		waits = append(waits, w)
		open[len(waits)-1] = true
		return len(waits) - 1
	}

	for _, e := range events {
		switch e.Type {
		case EvQuestion:
			if i := find(WaitQuestion, e.Lane); i >= 0 {
				waits[i].Attrs["questions"] = int(num(waits[i].Attrs["questions"])) + 1
				continue
			}
			waits[add(e, WaitQuestion, "person")].Attrs["questions"] = 1
		case EvRequestBlocked:
			if find(WaitBlocked, e.Lane) < 0 && find(WaitQuestion, e.Lane) < 0 {
				add(e, WaitBlocked, "person")
			}
		case EvSpecWritten:
			if gate, ok := e.Detail["gate_open"].(bool); ok && !gate && find(WaitPlanConfirm, "") < 0 {
				add(e, WaitPlanConfirm, "acceptor")
			}
		case EvInput:
			closeWhere(e, func(w Wait) bool { return w.Lane == "" })
		case EvAnswer:
			closeWhere(e, func(w Wait) bool {
				return w.Kind != WaitPlanConfirm && (w.Lane == e.Lane || e.Lane == "")
			})
		case EvConfirmed:
			closeWhere(e, func(w Wait) bool { return w.Kind == WaitPlanConfirm })
		case EvStepStarted:
			closeWhere(e, func(w Wait) bool {
				return (w.Kind == WaitBlocked || w.Kind == WaitQuestion) && w.Lane != "" && w.Lane == e.Lane
			})
		}
	}
	return waits
}

// ApprovalWait is the wait of a command that needs an approval decision, keyed by the approval's id so that
// asking and deciding are two upserts of one row. answered is zero while the approval is open.
func ApprovalWait(id, conversation, lane, role string, asked, answered time.Time, decision string) Wait {
	w := Wait{ID: "approval:" + id, Conversation: conversation, Lane: lane, Kind: WaitApproval, WaitingOn: "operator",
		Asked: asked, Answered: answered, Attrs: map[string]any{"role": role}}
	if decision != "" {
		w.Attrs["decision"] = decision
	}
	return w
}
