package rollup

import (
	"fmt"
	"strings"
	"time"
)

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

func WaitPaused(waits bool, lastEvent int64, now time.Time, limit time.Duration) bool {
	return waits && limit > 0 && lastEvent > 0 && now.Sub(time.Unix(lastEvent, 0)) > limit
}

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
