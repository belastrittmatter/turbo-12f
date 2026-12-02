package orchestrator

import (
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// TryAgainText is the answer "Try again" carries when the person wrote no note: it restarts a stopped lane and says nothing.
const TryAgainText = "Try again."

// stoppedWithoutQuestion is true when the lane's last word before the answer was a stop (a block, or a pause as a
// Problem) and not a question: the answer is then a note on that stop, not the reply to a question.
func stoppedWithoutQuestion(before []record.Event, lane string) bool {
	for _, e := range slices.Backward(before) {
		if e.Lane != lane {
			continue
		}
		switch e.Type {
		case record.EvRequestBlocked:
			return true
		case record.EvProblem:
			_, isWait := DependencyWait(e)
			return !isWait
		case record.EvQuestion, record.EvAnswer, record.EvStepDone, EvSendBack:
			return false
		}
	}
	return false
}

// hearPerson turns a person's answer into the lane's instructions. A note on a stopped lane whose Engineer already
// built something sends the lane back to the Engineer with the note as the fix to make: the checks after it would
// only run again on the same tree and stop the same way. The plain "Try again" and the reply to a question keep
// the lane where it is.
func (st *lane) hearPerson(flow Flow, before []record.Event, id, text string) string {
	note := strings.TrimSpace(text)
	if note == "" || note == TryAgainText || !stoppedWithoutQuestion(before, id) {
		return "A person answered your question: " + text
	}
	if from := flow.Index(Engineer); from >= 0 && st.done[Engineer] {
		for _, s := range flow.Steps[from:] {
			delete(st.done, s)
		}
	}
	return "A person looked at why the lane stopped and left this note on how to fix it. Follow it:\n" + note
}
