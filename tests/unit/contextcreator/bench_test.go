package contextcreator_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/tests/support/ccfake"
)

// benchMovesOfTheBenchmark are the moves of FactoryBench's protocol (internal/contextbench/protocol): every move of
// t12-cc must be one of them.
var benchMovesOfTheBenchmark = []string{"capture", "mirror", "show", "suggest", "expand", "sharpen", "challenge", "narrow", "ask", "confirm"}

type benchRun struct {
	code           int
	stdout, stderr string
}

// bench runs `t12-cc bench-turn --state state` with one JSON input on stdin.
func bench(t *testing.T, g *rig, state string, in map[string]any, flags ...string) benchRun {
	t.Helper()
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return benchRaw(g, state, string(data), flags...)
}

func benchRaw(g *rig, state, stdin string, flags ...string) benchRun {
	g.useDB()
	var stdout, stderr bytes.Buffer
	env := g.Env
	env.Stdin, env.Stdout, env.Stderr = strings.NewReader(stdin), &stdout, &stderr
	args := append(append([]string{}, flags...), "bench-turn", "--state", state)
	code := contextcreator.Main(args, env)
	return benchRun{code, stdout.String(), stderr.String()}
}

// benchConversation is the id the state folder names, and the store that holds its conversation.
func benchConversation(t *testing.T, g *rig, state string) (string, contextcreator.Store) {
	t.Helper()
	id, ok, err := contextcreator.BenchConversation(state)
	if err != nil || !ok {
		t.Fatalf("the state folder %s names no conversation: %v", state, err)
	}
	return id, contextcreator.Store{DB: g.H.DB, Home: state, Root: state}
}

// benchState reads the state of the conversation the state folder names.
func benchState(t *testing.T, g *rig, state string) contextcreator.State {
	t.Helper()
	id, store := benchConversation(t, g, state)
	st, err := store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	return *st
}

func benchInput(turn, left int, reply string, extra map[string]any) map[string]any {
	in := map[string]any{"version": 1, "turn": turn, "turns_left": left, "final": false, "brief": "Reps want to untick chats",
		"attachments": []any{}, "project": "", "living_specs": []any{}, "person_reply": reply}
	maps.Copy(in, extra)
	return in
}

func decodeReply(t *testing.T, out string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	var reply map[string]any
	if err := dec.Decode(&reply); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, out)
	}
	if dec.More() || strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Fatalf("stdout is more than one JSON object:\n%s", out)
	}
	return reply
}

func TestEveryMoveOfTheContextCreatorIsAMoveOfTheBenchmark(t *testing.T) {
	t.Parallel()
	for _, m := range contextcreator.Moves {
		if !slices.Contains(benchMovesOfTheBenchmark, m) {
			t.Errorf("move %q is not a move of the benchmark", m)
		}
	}
}

func TestBenchTurnsDriveOneConversationAcrossTurnsOnOneStateFolderAndEndWithDoneAndAChangeFolder(t *testing.T) {
	g := newRig(t, rigOptions{})
	state := filepath.Join(t.TempDir(), "subject-state")
	extra := map[string]any{"attachments": []any{map[string]any{"path": "notes.md", "content": "# Notes\nreps use phones\n"},
		map[string]any{"path": "photo.png", "binary": true, "bytes": 2048}}}

	var moves []string
	replies := []string{"Reps want to untick chats", "Yes, tell me more.", "Right.", "Yes, drop them.", "Yes, hand it over."}
	var last map[string]any
	for i, reply := range replies {
		run := bench(t, g, state, benchInput(i+1, 11-i, reply, extra))
		if run.code != 0 {
			t.Fatalf("turn %d exited %d:\n%s", i+1, run.code, run.stderr)
		}
		last = decodeReply(t, run.stdout)
		moves = append(moves, last["move"].(string))
		usage := last["usage"].(map[string]any)
		if usage["cost_usd"].(float64) <= 0 || usage["input_tokens"].(float64) <= 0 || usage["output_tokens"].(float64) <= 0 {
			t.Errorf("turn %d usage %v", i+1, usage)
		}
		if !strings.Contains(run.stderr, "bench turn: move "+last["move"].(string)) {
			t.Errorf("turn %d log:\n%s", i+1, run.stderr)
		}
	}
	if strings.Join(moves, ",") != "capture,mirror,ask,confirm,confirm" {
		t.Errorf("moves %v", moves)
	}
	if last["done"] != true || last["message"] != "Handing this over to be built." {
		t.Fatalf("the last reply: %v", last)
	}
	var paths []string
	for _, f := range last["change"].(map[string]any)["files"].([]any) {
		paths = append(paths, f.(map[string]any)["path"].(string))
	}
	want := "decisions.md,map.md,project.md,proposal.md,specs/chat-picker/spec.md,specs/outbox/spec.md"
	if strings.Join(paths, ",") != want {
		t.Errorf("change folder %v, want %s", paths, want)
	}
	// The conversation is the one the state folder names: its state, transcript, events, inputs and draft are in
	// the database, and the folder keeps the marker and the omp sessions.
	id, store := benchConversation(t, g, state)
	if _, err := os.Stat(filepath.Join(state, "sessions")); err != nil {
		t.Errorf("the state folder lacks sessions")
	}
	if turns, err := store.Transcript(id); err != nil || len(turns) == 0 {
		t.Errorf("the conversation has no transcript: %v", err)
	}
	if events, err := store.Events(id); err != nil || len(events) == 0 {
		t.Errorf("the conversation has no events: %v", err)
	}
	for _, name := range []string{"inputs/0-notes.md.txt", "draft/proposal.md"} {
		if _, ok, err := store.File(id, name); err != nil || !ok {
			t.Errorf("the conversation lacks %s (%v)", name, err)
		}
	}
	st := benchState(t, g, state)
	if st.Status != contextcreator.StatusReady || st.Source == nil || st.Source.Kind != "bench" || st.Turns != 5 || !st.FirstRun || st.MaxTurns != 12 {
		t.Errorf("state: %+v", st)
	}
	if len(st.Inputs) != 2 || !st.Inputs[1].Binary || st.Inputs[1].Bytes != 2048 {
		t.Errorf("inputs: %+v", st.Inputs)
	}
	first := g.S.of("-turn")[0].Prompt
	for _, want := range []string{"- attachments/notes.md (24 bytes): Notes", "- attachments/photo.png (binary, 2048 bytes: its content is not available)",
		"- project.md: none (this is a first run"} {
		if !strings.Contains(first, want) {
			t.Errorf("the first turn's input lacks %q:\n%s", want, first)
		}
	}
	events := eventsOf2(t, g, state)
	if events[0].Type != "start" || events[0].Channel != "bench" || events[1].Type != "person_reply" || events[1].Author != "person" {
		t.Errorf("events: %+v", events[:2])
	}
}

func eventsOf2(t *testing.T, g *rig, state string) []contextcreator.LogEvent {
	t.Helper()
	id, store := benchConversation(t, g, state)
	events, err := store.Events(id)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func TestTheProjectFrameAndTheLivingSpecsOfTheBenchmarkAreInTheTurnInputIndex(t *testing.T) {
	g := newRig(t, rigOptions{})
	state := filepath.Join(t.TempDir(), "s")
	extra := map[string]any{"project": "## Goal\nCopy chats.\n", "living_specs": []any{map[string]any{"path": "chat-picker/spec.md", "content": "# chat-picker\n\n## Requirements\n"}}}
	run := bench(t, g, state, benchInput(1, 5, "Reps want to untick chats", extra))
	if run.code != 0 {
		t.Fatal(run.stderr)
	}
	first := g.S.of("-turn")[0].Prompt
	for _, want := range []string{"<first_run>false</first_run>", "- project.md (", "- living-specs/chat-picker/spec.md ("} {
		if !strings.Contains(first, want) {
			t.Errorf("the input lacks %q:\n%s", want, first)
		}
	}
	if strings.Contains(first, "## Goal") {
		t.Error("the project frame is in the input in full")
	}
	// The spec writer gets them in full, and the folder it makes needs no project.md.
	for i, reply := range []string{"Yes, tell me more.", "Right.", "Yes, drop them.", "Yes, hand it over."} {
		run = bench(t, g, state, benchInput(i+2, 4-i, reply, extra))
		if run.code != 0 {
			t.Fatalf("turn %d: %s", i+2, run.stderr)
		}
	}
	reply := decodeReply(t, run.stdout)
	spec := g.S.of("-spec-writer")[0].Prompt
	if !reply["done"].(bool) || !strings.Contains(spec, "## Goal\nCopy chats.") || !strings.Contains(spec, "=== living-specs/chat-picker/spec.md ===") {
		t.Errorf("reply %v\nspec writer input:\n%s", reply["done"], spec)
	}
	for _, f := range reply["change"].(map[string]any)["files"].([]any) {
		if f.(map[string]any)["path"] == "project.md" {
			t.Error("a change folder with a project frame has project.md")
		}
	}
}

func TestTheLastTurnOfTheBenchmarkMustReplyDoneWithAChangeFolderEvenAfterASendBack(t *testing.T) {
	g := newRig(t, rigOptions{model: ccfake.Options{DisagreeOnce: true}})
	state := filepath.Join(t.TempDir(), "s")
	if run := bench(t, g, state, benchInput(1, 1, "Reps want to untick chats", nil)); run.code != 0 {
		t.Fatal(run.stderr)
	}
	// Turn 2 is final: the factory hands over what it has; the builders disagree, and the draft is still the reply.
	final := benchInput(2, 0, "Tell me more.", map[string]any{"final": true})
	run := bench(t, g, state, final)
	if run.code != 0 {
		t.Fatalf("the final turn exited %d:\n%s", run.code, run.stderr)
	}
	reply := decodeReply(t, run.stdout)
	if reply["done"] != true || len(reply["change"].(map[string]any)["files"].([]any)) != 6 {
		t.Errorf("reply %v", reply)
	}
	st := benchState(t, g, state)
	if st.Gates == nil || st.Gates.Gate4 != "disagree" || !st.Forced {
		t.Errorf("state: %+v %+v", st.Forced, st.Gates)
	}
}

func TestBenchTurnRefusesInputItCannotTrustWithExitTwoAndNeverStartsASession(t *testing.T) {
	g := newRig(t, rigOptions{})
	good := benchInput(1, 5, "Reps want to untick chats", nil)
	with := func(k string, v any) map[string]any {
		in := map[string]any{}
		maps.Copy(in, good)
		in[k] = v
		return in
	}
	for name, c := range map[string]struct {
		in   map[string]any
		want string
	}{
		"version":        {with("version", 2), "version is 2"},
		"no turn":        {with("turn", 0), "turn must be 1 or more"},
		"negative left":  {with("turns_left", -1), "turns_left must not be negative"},
		"no brief":       {with("brief", " "), "brief is empty"},
		"no reply":       {with("person_reply", ""), "person_reply is empty"},
		"unsafe path":    {with("attachments", []any{map[string]any{"path": "../x", "content": "x"}}), "attachments[0]"},
		"path twice":     {with("attachments", []any{map[string]any{"path": "a", "content": "x"}, map[string]any{"path": "a", "content": "y"}}), `"a" appears twice`},
		"binary content": {with("attachments", []any{map[string]any{"path": "a", "binary": true, "bytes": 1, "content": "x"}}), "is binary"},
		"later turn":     {with("turn", 3), "the state folder is new but this is turn 3"},
	} {
		run := bench(t, g, filepath.Join(t.TempDir(), "s"), c.in)
		if run.code != 2 || !strings.Contains(run.stderr, c.want) || run.stdout != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr:\n%s", name, run.code, run.stdout, run.stderr)
		}
	}
	if run := benchRaw(g, filepath.Join(t.TempDir(), "s"), "not json"); run.code != 2 || !strings.Contains(run.stderr, "not the benchmark's JSON object") {
		t.Errorf("not json: %d %s", run.code, run.stderr)
	}
	if len(g.S.specs) != 0 {
		t.Errorf("%d sessions started for refused input", len(g.S.specs))
	}
	// A turn out of sequence on a real state is refused too, and so is the state of a finished conversation.
	state := filepath.Join(t.TempDir(), "s")
	if run := bench(t, g, state, good); run.code != 0 {
		t.Fatal(run.stderr)
	}
	if run := bench(t, g, state, benchInput(3, 3, "x", nil)); run.code != 2 || !strings.Contains(run.stderr, "turn 3 is out of sequence") {
		t.Errorf("turn 3 after turn 1: %d %s", run.code, run.stderr)
	}
	// No --state is a usage error as well.
	var stderr bytes.Buffer
	env := g.Env
	env.Stdin, env.Stdout, env.Stderr = strings.NewReader("{}"), &bytes.Buffer{}, &stderr
	if code := contextcreator.Main([]string{"bench-turn"}, env); code != 2 || !strings.Contains(stderr.String(), "--state") {
		t.Errorf("no --state: %d %s", code, stderr.String())
	}
}

func TestBenchTurnAFailedSessionIsExitOneWithNothingOnStdout(t *testing.T) {
	g := newRig(t, rigOptions{})
	state := filepath.Join(t.TempDir(), "s")
	failing := true
	inner := g.S.inner
	g.S.inner = func(spec omprpcSpec) omprpcOutcome {
		if failing {
			return omprpcOutcome{Status: "rate-limited", Detail: "429"}
		}
		return inner(spec)
	}
	run := bench(t, g, state, benchInput(1, 5, "Reps want to untick chats", nil))
	if run.code != 1 || run.stdout != "" || !strings.Contains(run.stderr, "rate-limited") {
		t.Errorf("a rate limit: %d %q\n%s", run.code, run.stdout, run.stderr)
	}
	// The same turn again continues the state the failed run left: the conversation had no turn yet.
	failing = false
	run = bench(t, g, state, benchInput(1, 5, "Reps want to untick chats", nil))
	if run.code != 0 || decodeReply(t, run.stdout)["move"] != "capture" {
		t.Errorf("turn 1 again: %d\n%s%s", run.code, run.stdout, run.stderr)
	}
}

// A conversation paused for a problem has nobody to tell in a benchmark run: the turn resumes it once, and the
// problem is told in the reply; one that is still stuck fails the turn.
func TestBenchTurnResumesAConversationPausedForAProblemOnceAndTellsTheProblemInTheReply(t *testing.T) {
	g := newRig(t, rigOptions{})
	normal := g.S.inner
	broken := ccfake.Session(func(prompt, toolError string) ccfake.Step {
		return ccfake.Decide(prompt, toolError, ccfake.Options{Broken: true})
	}, ccfake.Options{Cost: 0.01})
	var specs int
	var mu sync.Mutex
	g.S.inner = func(spec omprpcSpec) omprpcOutcome {
		if spec.HostTools[0]["name"] == "change" {
			mu.Lock()
			specs++
			n := specs
			mu.Unlock()
			if n <= 3 {
				return broken(spec)
			}
		}
		return normal(spec)
	}
	state := filepath.Join(t.TempDir(), "s")
	var last benchRun
	for i, reply := range []string{"Reps want to untick chats", "Tell me more.", "Right.", "Yes, drop them.", "Yes, hand it over."} {
		last = bench(t, g, state, benchInput(i+1, 10-i, reply, nil))
		if last.code != 0 {
			t.Fatalf("turn %d exited %d:\n%s", i+1, last.code, last.stderr)
		}
	}
	reply := decodeReply(t, last.stdout)
	if reply["done"] != true || !strings.HasPrefix(reply["message"].(string), "Before we go on, something I could not solve on my own: I could not put what we agreed") {
		t.Errorf("reply: %v", reply)
	}
	if specs != 4 {
		t.Errorf("%d spec-writer sessions, want 3 refused and 1 good", specs)
	}

	// Stuck for good: every spec-writer session is refused, the one resume does not help, and the turn fails.
	g2 := newRig(t, rigOptions{model: ccfake.Options{Broken: true}})
	state2 := filepath.Join(t.TempDir(), "s")
	var run benchRun
	for i, reply := range []string{"Reps want to untick chats", "Tell me more.", "Right.", "Yes, drop them.", "Yes, hand it over."} {
		run = bench(t, g2, state2, benchInput(i+1, 10-i, reply, nil))
	}
	if run.code != 1 || run.stdout != "" || !strings.Contains(run.stderr, `paused for "problem"`) {
		t.Errorf("a conversation stuck on a problem: exit %d\n%s", run.code, run.stderr)
	}
}

func TestASendBackInsideABenchTurnDoesNotThrowTheNextBenchTurnOutOfSequence(t *testing.T) {
	g := newRig(t, rigOptions{model: ccfake.Options{DisagreeOnce: true}})
	state := filepath.Join(t.TempDir(), "s")
	// Bench turn 5 hands over, the builders disagree, and the conversation asks about the gap in the same bench
	// turn: it has had 6 turns, and the benchmark's next turn is 6.
	replies := []string{"Reps want to untick chats", "Yes, tell me more.", "Right.", "Yes, drop them.", "Yes, hand it over.", "Exactly 3 messages.", "Yes, hand it over."}
	var last map[string]any
	for i, reply := range replies {
		run := bench(t, g, state, benchInput(i+1, 10-i, reply, nil))
		if run.code != 0 {
			t.Fatalf("turn %d exited %d:\n%s", i+1, run.code, run.stderr)
		}
		last = decodeReply(t, run.stdout)
	}
	if last["done"] != true {
		t.Errorf("the last reply: %v", last)
	}
	st := benchState(t, g, state)
	if st.Turns != 8 || st.Source.BenchTurn != 7 {
		t.Errorf("the benchmark's 7 turns ran %d of the conversation's (last bench turn %d)", st.Turns, st.Source.BenchTurn)
	}
}
