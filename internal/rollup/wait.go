package rollup

import (
	"fmt"
	"strings"
	"time"
)

// A conversation that waits on a person for longer than a limit is paused: it stops showing as waiting on them and
// stops costing resources until someone acts on it. Nothing is written to pause it: it is the log's last event, the
// time and the limit that say so, and any new event (an answer, Resume, Try again, a sign-off) ends the pause.

// WaitsOnPerson reports whether the log leaves a conversation stopped for a person: it is blocked, still asking
// its questions, or has a part that is stuck or waits for an OK. A conversation the factory is working on, or one
// that is done, waits on nobody. A sign-off is not in the log's states: the release gate decides it, and the caller
// adds it.
func WaitsOnPerson(state string, tasks []Task, running bool) bool {
	if running || strings.HasPrefix(state, "done") || state == "release PR open" {
		return false
	}
	if state == "blocked" || state == "asking" {
		return true
	}
	for _, t := range tasks {
		if t.State == StateStuck || t.State == StateYourOK {
			return true
		}
	}
	return false
}

// WaitPaused reports whether a conversation that waits on a person (waits) has had no event for longer than limit.
// lastEvent is the time of its last log event in Unix seconds; a limit of zero or less never pauses.
func WaitPaused(waits bool, lastEvent int64, now time.Time, limit time.Duration) bool {
	return waits && limit > 0 && lastEvent > 0 && now.Sub(time.Unix(lastEvent, 0)) > limit
}

// PausedNow is the one line a paused conversation says in place of what it was doing. It names the limit, not the
// time since the last event, so it does not change while the conversation stays paused.
func PausedNow(limit time.Duration) string {
	return "No answer in " + wordsOfLimit(limit) + ", so the factory stopped."
}

func wordsOfLimit(limit time.Duration) string {
	hours := int(limit / time.Hour)
	unit, n := "hour", max(hours, 1)
	if hours >= 24 && hours%24 == 0 {
		unit, n = "day", hours/24
	}
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
