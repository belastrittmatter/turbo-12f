package omprpc_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// An omp that prints nothing (a prompt it cannot show, a network that does not answer) fails at the startup limit
// with a message that says so, not at the session's whole timeout. A real silent process stands in for omp.
func TestASilentOmpFailsAtTheStartupLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var lines []string
	began := time.Now()
	out := omprpc.RunWorker(omprpc.Spec{
		Argv: []string{"sh", "-c", "sleep 30"}, Dir: dir, Prompt: "Go", Timeout: time.Minute, StartupTimeout: 300 * time.Millisecond,
		Transcript: filepath.Join(dir, "t.jsonl"), OnCall: checker, Label: "omp",
		Progress: func(l string) { lines = append(lines, l) },
	})
	if time.Since(began) > 10*time.Second {
		t.Fatalf("the silent omp was waited for %s", time.Since(began))
	}
	if out.Status != omprpc.StatusError || !strings.Contains(out.Detail, "omp printed nothing in the 300ms after it started") {
		t.Fatalf("outcome = %s: %q", out.Status, out.Detail)
	}
	if len(lines) != 1 || lines[0] != "Starting omp..." {
		t.Errorf("progress = %q, want the start line", lines)
	}
}

// Progress starts with the start line and goes on with the session's own events.
func TestOmpReportsItsProgress(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	var lines []string
	o.progress = func(l string) { lines = append(lines, l) }
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %s: %s", out.Status, out.Detail)
	}
	if len(lines) < 2 || lines[0] != "Starting omp..." || lines[1] != "omp is ready" {
		t.Fatalf("progress = %q, want the start and ready lines first", lines)
	}
}
