// Package lanes holds the integration tests of the state layer of parallel lanes: real files and
// real file locks under a temporary state home, driven through internal/model and the `status`,
// `context`, `tool-schema` and `verify` commands of internal/cli. The command-level lane flows,
// which run real git and real processes for seconds, are in the e2e tier.
package lanes

import (
	"encoding/json"
	"testing"
	"time"
)

// mdJSON is a value as JSON text, to compare values whose numbers are ints in one and json.Number in the other.
func mdJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// mdEventually fails the test unless cond turns true within a second. A lock is released when the
// last copy of its file is closed, and a process another test forks at that moment holds a copy
// until it execs, so "no longer held" is checked by polling; "held" never needs it.
func mdEventually(t *testing.T, failure string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Error(failure)
			return
		}
	}
}
