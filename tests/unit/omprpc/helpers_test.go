package omprpc_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

var doneTool = map[string]any{
	"name": "done", "label": "Done", "description": "Finish the task.",
	"parameters": map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "integer"}}},
}

// checker refuses a call that carries "wrong" and accepts anything else as final.
func checker(_ string, arguments map[string]any) (bool, string, bool) {
	if _, bad := arguments["wrong"]; bad {
		return false, "unexpected argument: wrong", false
	}
	return true, "accepted", true
}

func step(args map[string]any) map[string]any { return map[string]any{"tool": "done", "args": args} }

// opts are the knobs of one session; defaults() gives the usual ones.
type opts struct {
	mode          string
	steps         []map[string]any
	env           map[string]string
	onCall        omprpc.OnCall
	maxTurns      int
	timeout       time.Duration
	prompt        string
	maxRejections int
	nudge         string
	argv          []string
	hostTools     []map[string]any
	maxCost       *float64
	// tick, when set, moves the session's clock forward by it on every Now, so tool durations count reads.
	tick time.Duration
	// progress receives the session's progress lines.
	progress func(string)
}

func defaults() opts {
	return opts{
		onCall: checker, maxTurns: 50, timeout: 10 * time.Second, prompt: "Do the task.",
		maxRejections: omprpc.DefaultMaxRejections, hostTools: []map[string]any{doneTool},
		argv: omprpc.Argv([]string{"fakeomp"}, omprpc.Options{Tools: []string{"read"}}),
	}
}

// rig is one session against the in-process fake; its clock moves only when the fake spins.
type rig struct {
	t          *testing.T
	dir        string
	log        string
	transcript string
	starter    *fakeomp.Starter
}

func newRig(t *testing.T) *rig {
	dir := t.TempDir()
	return &rig{t: t, dir: dir, log: filepath.Join(dir, "fake.log"),
		transcript: filepath.Join(dir, "out", "transcript.jsonl")}
}

func (r *rig) run(o opts) omprpc.Outcome {
	r.t.Helper()
	clock := fakeomp.NewClock()
	r.starter = fakeomp.InProcess(clock.Advance)
	var sessionClock omprpc.Clock = clock
	if o.tick > 0 {
		sessionClock = tickClock{clock, o.tick}
	}
	env := []string{"FAKE_OMP_MODE=" + o.mode, "FAKE_OMP_LOG=" + r.log}
	for k, v := range o.env {
		env = append(env, k+"="+v)
	}
	if len(o.steps) > 0 {
		script := filepath.Join(r.dir, "script.json")
		data, err := json.Marshal(o.steps)
		if err == nil {
			err = os.WriteFile(script, data, 0o644)
		}
		if err != nil {
			r.t.Fatal(err)
		}
		env = append(env, "FAKE_OMP_SCRIPT="+script)
	}
	return omprpc.RunWorker(omprpc.Spec{
		Argv: o.argv, Dir: r.dir, Env: env, Prompt: o.prompt, HostTools: o.hostTools, OnCall: o.onCall,
		MaxTurns: o.maxTurns, Timeout: o.timeout, Transcript: r.transcript, MaxCost: o.maxCost,
		MaxRejections: o.maxRejections, Nudge: o.nudge, Starter: r.starter, Clock: sessionClock, Progress: o.progress,
	})
}

// tickClock is a fake clock that advances by tick each time it is read.
type tickClock struct {
	*fakeomp.Clock
	tick time.Duration
}

func (c tickClock) Now() time.Time {
	c.Advance(c.tick)
	return c.Clock.Now()
}

// records are the fake's log: {"argv", "pid"} once and {"frame"} per frame it received.
func (r *rig) records() []map[string]any {
	r.t.Helper()
	return readJSONLines(r.t, r.log)
}

func readJSONLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad JSON line %q: %v", line, err)
		}
		lines = append(lines, m)
	}
	return lines
}

// frames are the frames the fake received, all or of one type.
func (r *rig) frames(kind string) []map[string]any {
	r.t.Helper()
	var found []map[string]any
	for _, rec := range r.records() {
		if f, ok := rec["frame"].(map[string]any); ok && (kind == "" || f["type"] == kind) {
			found = append(found, f)
		}
	}
	return found
}

func (r *rig) launches() int {
	n := 0
	for _, rec := range r.records() {
		if _, ok := rec["argv"]; ok {
			n++
		}
	}
	return n
}

func (r *rig) killed() bool {
	r.t.Helper()
	procs := r.starter.Procs()
	if len(procs) != 1 {
		r.t.Fatalf("%d fakes started, want 1", len(procs))
	}
	return procs[0].Killed()
}

func text(t *testing.T, result map[string]any) string {
	t.Helper()
	content := result["result"].(map[string]any)["content"].([]any)
	return content[0].(map[string]any)["text"].(string)
}

func types(frames []map[string]any) []string {
	var out []string
	for _, f := range frames {
		out = append(out, f["type"].(string))
	}
	return out
}
