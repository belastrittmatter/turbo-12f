package orchestrator

import (
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// TryAgainText is the answer "Try again" carries when the person wrote no note: it restarts a stopped lane and says nothing.
const TryAgainText = "Try again."

// stopBeforeAnswer returns the lane's stopping event (a block, or a pause as a Problem) when that was the last word
// before the answer and not a question: the answer is then a note on that stop, not the reply to a question.
func stopBeforeAnswer(before []record.Event, lane string) (record.Event, bool) {
	for _, e := range slices.Backward(before) {
		if e.Lane != lane {
			continue
		}
		switch e.Type {
		case record.EvRequestBlocked:
			return e, true
		case record.EvProblem:
			_, isWait := DependencyWait(e)
			if isWait {
				return record.Event{}, false
			}
			return e, true
		case record.EvQuestion, record.EvAnswer, record.EvStepDone, EvSendBack:
			return record.Event{}, false
		}
	}
	return record.Event{}, false
}

func stopContext(e record.Event) string {
	findings, _ := e.Detail["findings"].(string)
	reason, _ := e.Detail["reason"].(string)
	findings = strings.TrimSpace(findings)
	reason = strings.TrimSpace(reason)
	var body string
	switch {
	case reason == "":
		body = findings
	case findings == "":
		body = reason
	case strings.Contains(reason, findings):
		body = reason
	case strings.Contains(findings, reason):
		body = findings
	default:
		body = reason + "\n" + findings
	}
	if body == "" {
		return ""
	}
	if e.Step != "" {
		return "Why the lane stopped (" + e.Step + "):\n" + body
	}
	return "Why the lane stopped:\n" + body
}

// hearPerson turns a person's answer into the lane's instructions. A note on a stopped lane whose Engineer already
// built something sends the lane back to the Engineer with both the failing check's findings and the note as the fix
// to make: the checks after it would only run again on the same tree and stop the same way. The plain "Try again" and
// the reply to a question keep the lane where it is.
func (st *lane) hearPerson(flow Flow, before []record.Event, id, text string) string {
	stopEv, stopped := stopBeforeAnswer(before, id)
	note := strings.TrimSpace(text)
	if note == "" || note == TryAgainText || !stopped {
		return "A person answered your question: " + text
	}
	if from := flow.Index(Engineer); from >= 0 && st.done[Engineer] {
		for _, s := range flow.Steps[from:] {
			delete(st.done, s)
		}
	}
	instruction := "A person looked at why the lane stopped and left this note on how to fix it. Follow it:\n" + note
	if ctx := stopContext(stopEv); ctx != "" {
		return ctx + "\n\n" + instruction
	}
	return instruction
}
