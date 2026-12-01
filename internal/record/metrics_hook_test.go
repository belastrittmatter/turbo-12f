package record

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
)

// metrics keeps its own copies of the event names it derives from so that record can call it without a cycle;
// the copies must be the names record writes.
func TestMetricsEventNamesAreRecordsEventNames(t *testing.T) {
	for name, pair := range map[string][2]string{
		"input": {EvInput, metrics.EvInput}, "question": {EvQuestion, metrics.EvQuestion}, "answer": {EvAnswer, metrics.EvAnswer},
		"spec-written": {EvSpecWritten, metrics.EvSpecWritten}, "confirmed": {EvConfirmed, metrics.EvConfirmed},
		"role-report": {EvRoleReport, metrics.EvRoleReport}, "bug-reported": {EvBugReported, metrics.EvBugReported},
		"request-blocked": {EvRequestBlocked, metrics.EvRequestBlocked}, "session": {EvSession, metrics.EvSession},
		"step-done": {EvStepDone, metrics.EvStepDone}, "step-started": {EvStepStarted, metrics.EvStepStarted},
	} {
		if pair[0] != pair[1] || pair[0] != name {
			t.Errorf("%s: record has %q, metrics has %q", name, pair[0], pair[1])
		}
	}
}
