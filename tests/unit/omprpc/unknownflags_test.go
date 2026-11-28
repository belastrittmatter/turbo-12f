package omprpc_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

func runFake(args ...string) (int, string) {
	var stdout, stderr bytes.Buffer
	code := fakeomp.Main(args, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
	return code, stderr.String() + stdout.String()
}

func TestTheFakeRefusesAFlagOmp18DoesNotHaveTheWayOmpDoes(t *testing.T) {
	t.Parallel()
	code, out := runFake("--mode", "rpc", "--no-context-files", "--max-cost", "2.5")
	if code != 2 || !strings.HasPrefix(out, "Error: unknown flags: --no-context-files, --max-cost\n") {
		t.Errorf("exit %d, output %q, want 2 and omp's \"Error: unknown flags: ...\"", code, out)
	}
	code, out = runFake("--bogus=1")
	if code != 2 || !strings.HasPrefix(out, "Error: unknown flag: --bogus\n") {
		t.Errorf("exit %d, output %q, want 2 and the singular \"Error: unknown flag: --bogus\"", code, out)
	}
}

func TestTheFakeTakesEveryFlagOmp18HasAndTheValuesTheyConsume(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--mode", "rpc", "--no-ui", "--no-skills", "--no-rules", "--no-extensions", "--no-tools"},
		{"--tools", "read,grep", "--profile", "p", "--model", "m", "--thinking", "high", "--system-prompt", "--not-a-flag"},
		{"--session-dir", "/s", "--max-time", "9", "--config", "/o.yml", "-e", "g.ts", "--extension=h.ts"},
		{"--resume", "--no-title", "-p", "a message", "--", "--looks-like-a-flag"},
	} {
		if code, out := runFake(args...); code == 2 {
			t.Errorf("%q refused as unknown: %s", args, out)
		}
	}
}

func TestASessionWhoseArgvHoldsARemovedFlagEndsAsAnErrorNamingIt(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.argv = append(omprpc.Argv([]string{"fakeomp"}, omprpc.Options{}), "--no-context-files", "--max-cost", "2.5")
	out := r.run(o)
	want := "omp exited with code 2 before a tool call was accepted: Error: unknown flags: --no-context-files, --max-cost"
	if out.Status != omprpc.StatusError || !strings.HasPrefix(out.Detail, want) {
		t.Errorf("outcome = %s %q, want an error starting %q", out.Status, out.Detail, want)
	}
}
