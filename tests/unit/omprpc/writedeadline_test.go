package omprpc_test

import (
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// An omp that answers the setup and then stops reading its stdin must not hold the session past
// its timeout: a prompt bigger than the pipe buffer blocks the write, and the loop that would
// notice the timeout is the one writing.
func TestAnOmpThatStopsReadingStdinEndsTheSessionAtTheTimeoutNotNever(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	model := writeModel(t, dir, `printf '{"type":"ready"}\n'
read -r line
printf '{"type":"response","id":"h1","success":true}\n'
read -r line
printf '{"type":"response","id":"g1","success":true,"data":{}}\n'
sleep 60
`)
	done := make(chan omprpc.Outcome, 1)
	start := time.Now()
	go func() {
		done <- omprpc.RunWorker(omprpc.Spec{
			Argv: []string{"sh", "-c", model}, Dir: dir, Prompt: strings.Repeat("x", 4<<20),
			OnCall:   func(string, map[string]any) (bool, string, bool) { return true, "", true },
			MaxTurns: 5, Timeout: time.Second, Transcript: dir + "/t.jsonl", MaxRejections: 3,
		})
	}()
	select {
	case out := <-done:
		if out.Status != omprpc.StatusTimeout && out.Status != omprpc.StatusError {
			t.Errorf("outcome = %s %q, want timeout or error", out.Status, out.Detail)
		}
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("the session took %s with a 1s timeout", took)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the session hung on a write to an omp that stopped reading")
	}
}
