package omprpc_test

import (
	"encoding/json"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

func num(s string) json.Number { return json.Number(s) }

func TestAnAcceptedCallEndsTheSession(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{"x": 1})}
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted || out.Detail != "accepted" {
		t.Fatalf("outcome = %s %q, want accepted \"accepted\"", out.Status, out.Detail)
	}
	want := []omprpc.Call{{Tool: "done", Args: map[string]any{"x": num("1")}, OK: true, Message: "accepted"}}
	if !reflect.DeepEqual(out.Calls, want) {
		t.Errorf("calls = %v, want %v", out.Calls, want)
	}
	if n := len(r.frames("abort")); n != 1 {
		t.Errorf("%d abort frames, want 1", n)
	}
	result := r.frames("host_tool_result")[0]
	if _, has := result["isError"]; has {
		t.Errorf("the accepted call was answered with isError: %v", result)
	}
	if got := text(t, result); got != "accepted" {
		t.Errorf("result text = %q, want accepted", got)
	}
	if n := r.launches(); n != 1 {
		t.Errorf("%d launches, want 1", n)
	}
	if r.killed() {
		t.Errorf("the session ended by abort and closed input; the fake should have exited by itself")
	}
}

func TestHostToolsAreMountedEssentialBeforeStateAndPrompt(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{})}
	r.run(o)
	order := types(r.frames(""))
	if !slices.Equal(order[:3], []string{"set_host_tools", "get_state", "prompt"}) {
		t.Errorf("first frames = %q, want set_host_tools get_state prompt", order[:3])
	}
	tool := r.frames("set_host_tools")[0]["tools"].([]any)[0].(map[string]any)
	if tool["name"] != "done" || tool["loadMode"] != "essential" {
		t.Errorf("tool = %v, want done mounted essential", tool)
	}
	if got := r.frames("prompt")[0]["message"]; got != "Do the task." {
		t.Errorf("prompt = %v, want the task", got)
	}
}

func TestAToolThatAsksForLoadmodeGetsEssentialAnyway(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	asking := map[string]any{}
	maps.Copy(asking, doneTool)
	asking["loadMode"] = "deferred"
	o.hostTools = []map[string]any{asking}
	r.run(o)
	tool := r.frames("set_host_tools")[0]["tools"].([]any)[0].(map[string]any)
	if tool["loadMode"] != "essential" {
		t.Errorf("loadMode = %v, want essential", tool["loadMode"])
	}
	if asking["loadMode"] != "deferred" {
		t.Errorf("the caller's tool definition was changed: %v", asking)
	}
}

func TestGetStateSystemPromptAndToolNamesAreCaptured(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{})}
	out := r.run(o)
	if !reflect.DeepEqual(out.SystemPrompt, []any{"fake omp system prompt"}) {
		t.Errorf("system prompt = %v", out.SystemPrompt)
	}
	if !slices.Equal(out.Tools, []string{"read", "done"}) {
		t.Errorf("tools = %v, want read done", out.Tools)
	}
}

func TestARejectedCallGetsIserrorAndTheModelFixesItInTheSameSession(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "bad-then-good"
	o.steps = []map[string]any{step(map[string]any{"x": 2})}
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("status = %s (%s), want accepted", out.Status, out.Detail)
	}
	want := []omprpc.Call{
		{Tool: "done", Args: map[string]any{"wrong": true}, OK: false, Message: "unexpected argument: wrong"},
		{Tool: "done", Args: map[string]any{"x": num("2")}, OK: true, Message: "accepted"},
	}
	if !reflect.DeepEqual(out.Calls, want) {
		t.Errorf("calls = %v, want %v", out.Calls, want)
	}
	results := r.frames("host_tool_result")
	if results[0]["isError"] != true || text(t, results[0]) != "unexpected argument: wrong" {
		t.Errorf("first result = %v, want isError with the reason", results[0])
	}
	if _, has := results[1]["isError"]; has {
		t.Errorf("second result = %v, want no isError", results[1])
	}
	if n := len(r.frames("prompt")); n != 1 {
		t.Errorf("%d prompts, want 1: the retry stays in the session", n)
	}
	if n := r.launches(); n != 1 {
		t.Errorf("%d launches, want 1", n)
	}
}

func TestMoreThanMaxRejectionsIsRejectedAndAborts(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{"wrong": 1})}
	o.maxRejections = 2
	out := r.run(o)
	if out.Status != omprpc.StatusRejected || out.Detail != "unexpected argument: wrong" {
		t.Errorf("outcome = %s %q, want rejected with the last message", out.Status, out.Detail)
	}
	if len(out.Calls) != 3 {
		t.Errorf("%d calls, want 3 (two forgiven, the third ends it)", len(out.Calls))
	}
	for _, c := range out.Calls {
		if c.OK {
			t.Errorf("call %v was accepted", c)
		}
	}
	if n := len(r.frames("abort")); n != 1 {
		t.Errorf("%d abort frames, want 1", n)
	}
}

func TestExactlyMaxRejectionsStillLetsTheNextCallThrough(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{"wrong": 1}), step(map[string]any{"x": 3})}
	o.maxRejections = 1
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("status = %s (%s), want accepted", out.Status, out.Detail)
	}
	if len(out.Calls) != 2 || out.Calls[0].OK || !out.Calls[1].OK {
		t.Errorf("calls = %v, want one refused then one accepted", out.Calls)
	}
}

func TestAFinalRefusalEndsTheSessionAtOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{})}
	o.onCall = func(string, map[string]any) (bool, string, bool) { return false, "not for you", true }
	out := r.run(o)
	if out.Status != omprpc.StatusRejected || out.Detail != "not for you" || len(out.Calls) != 1 {
		t.Errorf("outcome = %s %q with %d calls, want rejected at the first call", out.Status, out.Detail, len(out.Calls))
	}
}

func TestTurnsOverTheCapAbortTheSession(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns = "loop", 3
	out := r.run(o)
	if out.Status != omprpc.StatusTurnCap || out.Turns != 4 || len(out.Calls) != 0 {
		t.Errorf("outcome = %s turns %d calls %v, want turn-cap at turn 4 with no calls", out.Status, out.Turns, out.Calls)
	}
	if n := len(r.frames("abort")); n != 1 {
		t.Errorf("%d abort frames, want 1", n)
	}
}

func TestASilentTurnGetsOneNudgeAndTheCallAfterItIsAccepted(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.nudge = "silent", "Call done now."
	o.steps = []map[string]any{step(map[string]any{"x": 4})}
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("status = %s (%s), want accepted", out.Status, out.Detail)
	}
	prompts := r.frames("prompt")
	if len(prompts) != 2 || prompts[0]["message"] != "Do the task." || prompts[1]["message"] != "Call done now." {
		t.Fatalf("prompts = %v, want the task then the nudge", prompts)
	}
	if prompts[0]["id"] == prompts[1]["id"] {
		t.Errorf("both prompts have id %v", prompts[0]["id"])
	}
}

func TestTheDefaultNudgeIsUsedWhenNoneIsGiven(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "silent"
	r.run(o)
	prompts := r.frames("prompt")
	if len(prompts) != 2 || prompts[1]["message"] != omprpc.DefaultNudge {
		t.Errorf("prompts = %v, want the default nudge second", prompts)
	}
}

func TestAWorkerThatNeverCallsGetsExactlyOneNudgeThenNoCall(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "never"
	out := r.run(o)
	if out.Status != omprpc.StatusNoCall || len(out.Calls) != 0 {
		t.Errorf("outcome = %s calls %v, want no-call", out.Status, out.Calls)
	}
	if n := len(r.frames("prompt")); n != 2 {
		t.Errorf("%d prompts, want 2", n)
	}
	if r.killed() {
		t.Errorf("the fake had to be killed; a finished prompt ends the process by closed input")
	}
}

func TestUIDialogsAreCancelled(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "ui"
	o.steps = []map[string]any{step(map[string]any{})}
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("status = %s (%s), want accepted", out.Status, out.Detail)
	}
	want := []map[string]any{{"type": "extension_ui_response", "id": "ui_1", "cancelled": true}}
	if got := r.frames("extension_ui_response"); !reflect.DeepEqual(got, want) {
		t.Errorf("ui responses = %v, want %v", got, want)
	}
}

func TestACrashIsAnErrorWithTheStderrTail(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "crash"
	out := r.run(o)
	if out.Status != omprpc.StatusError || len(out.Calls) != 0 {
		t.Fatalf("outcome = %s calls %v, want error", out.Status, out.Calls)
	}
	for _, want := range []string{"code 3", "fake omp crashed: no model configured"} {
		if !strings.Contains(out.Detail, want) {
			t.Errorf("detail %q lacks %q", out.Detail, want)
		}
	}
}

func TestASessionThatOutlivesTheWallClockIsKilled(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns, o.timeout = "loop", 1_000_000_000, 500*time.Millisecond
	out := r.run(o)
	if out.Status != omprpc.StatusTimeout || out.Turns == 0 {
		t.Errorf("outcome = %s turns %d, want timeout after some turns", out.Status, out.Turns)
	}
	if out.Detail != "no outcome within 0.5s" {
		t.Errorf("detail = %q", out.Detail)
	}
	if !r.killed() {
		t.Errorf("the driver did not kill the fake at the deadline")
	}
}

func TestOmpGivingUpItsOwnRetriesIsRateLimited(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "rate-limit"
	o.steps = []map[string]any{step(map[string]any{})}
	out := r.run(o)
	if out.Status != omprpc.StatusRateLimited || len(out.Calls) != 0 {
		t.Fatalf("outcome = %s calls %v, want rate-limited", out.Status, out.Calls)
	}
	for _, want := range []string{"rate_limit_error", "gave up retrying"} {
		if !strings.Contains(out.Detail, want) {
			t.Errorf("detail %q lacks %q", out.Detail, want)
		}
	}
	if n := len(r.frames("abort")); n != 1 {
		t.Errorf("%d abort frames, want 1", n)
	}
}

func TestAPromptThatEndsOnAProviderErrorIsRateLimited(t *testing.T) {
	t.Parallel()
	for _, errText := range []string{
		`429 {"error": {"type": "rate_limit_error"}}`,
		`529 {"type":"overloaded_error","message":"Overloaded"}`,
		"Too Many Requests",
	} {
		t.Run(errText, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			o := defaults()
			o.mode = "rate-limit"
			o.env = map[string]string{"FAKE_OMP_RATE_STYLE": "stop", "FAKE_OMP_RATE_ERROR": errText}
			out := r.run(o)
			if out.Status != omprpc.StatusRateLimited || out.Detail != errText {
				t.Errorf("outcome = %s %q, want rate-limited with the provider's text", out.Status, out.Detail)
			}
			if n := len(r.frames("prompt")); n != 1 {
				t.Errorf("%d prompts, want 1: no nudge for a refused request", n)
			}
		})
	}
}

func TestOtherAssistantErrorsAreNotRateLimits(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "rate-limit"
	o.steps = []map[string]any{step(map[string]any{})}
	o.env = map[string]string{"FAKE_OMP_RATE_STYLE": "stop", "FAKE_OMP_RATE_ERROR": "401 invalid x-api-key"}
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted {
		t.Errorf("status = %s (%s), want accepted: a 401 is not a load refusal", out.Status, out.Detail)
	}
}

func TestASessionAfterTheScriptedLimitsRunsNormally(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	o := defaults()
	o.mode = "rate-limit"
	o.env = map[string]string{"FAKE_OMP_RATE_LIMITS": "1", "FAKE_OMP_STATE": state}
	o.steps = []map[string]any{step(map[string]any{"x": 6})}
	first := newRig(t).run(o)
	second := newRig(t).run(o)
	if first.Status != omprpc.StatusRateLimited || second.Status != omprpc.StatusAccepted {
		t.Errorf("statuses = %s then %s, want rate-limited then accepted", first.Status, second.Status)
	}
}

func TestARetryStillInFlightAtTheWallClockIsRateLimitedNotATimeout(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns, o.timeout = "rate-limit", 1_000_000_000, 500*time.Millisecond
	o.env = map[string]string{"FAKE_OMP_RATE_STYLE": "stall"}
	out := r.run(o)
	if out.Status != omprpc.StatusRateLimited || !strings.Contains(out.Detail, "rate_limit_error") {
		t.Errorf("outcome = %s %q, want rate-limited, not a timeout", out.Status, out.Detail)
	}
	if !r.killed() {
		t.Errorf("the driver did not kill the stalled fake")
	}
}

func TestARetryThatSucceededClearsTheRefusal(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "rate-limit"
	o.env = map[string]string{"FAKE_OMP_RATE_STYLE": "recovered"}
	o.steps = []map[string]any{step(map[string]any{})}
	out := r.run(o)
	// omp refused, retried to success and ended the prompt without a call: the refusal is over,
	// so the worker gets its nudge instead of being sent away as rate-limited.
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("status = %s (%s), want accepted", out.Status, out.Detail)
	}
	if n := len(r.frames("prompt")); n != 2 {
		t.Errorf("%d prompts, want 2 (the task and the nudge)", n)
	}
}

func TestTheTranscriptRecordsBothDirections(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{"x": 5})}
	r.run(o)
	lines := readJSONLines(t, r.transcript)
	var ins, outs []map[string]any
	dirs := map[string]bool{}
	for _, line := range lines {
		dirs[line["dir"].(string)] = true
		frame := line["frame"].(map[string]any)
		if line["dir"] == "in" {
			ins = append(ins, frame)
		} else {
			outs = append(outs, frame)
		}
	}
	if len(dirs) != 2 {
		t.Fatalf("directions = %v, want in and out", dirs)
	}
	if outs[0]["type"] != "ready" {
		t.Errorf("first frame out = %v, want ready", outs[0])
	}
	outTypes := types(outs)
	for _, want := range []string{"host_tool_call", "prompt_result"} {
		if !slices.Contains(outTypes, want) {
			t.Errorf("no %s frame out: %q", want, outTypes)
		}
	}
	inTypes := types(ins)
	if !slices.Equal(inTypes[:3], []string{"set_host_tools", "get_state", "prompt"}) {
		t.Errorf("frames in start %q", inTypes[:3])
	}
	if inTypes[len(inTypes)-1] != "abort" {
		t.Errorf("last frame in = %q, want abort", inTypes[len(inTypes)-1])
	}
}

func TestTheTranscriptKeepsAppendingAndRecordsRawLines(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if err := os.MkdirAll(r.dir+"/out", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.transcript, []byte("{\"dir\":\"in\",\"frame\":\"earlier\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{})}
	o.env = map[string]string{"FAKE_OMP_NOISE": "1"}
	r.run(o)
	lines := readJSONLines(t, r.transcript)
	if lines[0]["frame"] != "earlier" {
		t.Errorf("first line = %v, want the earlier one kept", lines[0])
	}
	var raw []any
	for _, line := range lines {
		if s, ok := line["frame"].(string); ok && line["dir"] == "out" {
			raw = append(raw, s)
		}
	}
	if !slices.Contains(raw, any("fake omp: warming up (not JSON)")) {
		t.Errorf("raw lines recorded = %v, want the fake's non-JSON line as a string", raw)
	}
}

func TestExtensionErrorsAreAppendedToTheDetail(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{})}
	o.env = map[string]string{"FAKE_OMP_NOISE": "1"}
	out := r.run(o)
	want := "; extension_error: tool_call in /ext/guard.ts: boom"
	if out.Status != omprpc.StatusAccepted || out.Detail != "accepted"+want {
		t.Errorf("outcome = %s %q, want accepted%s", out.Status, out.Detail, want)
	}
}

func TestTheStderrTailIsTheLast50Lines(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "crash"
	o.env = map[string]string{"FAKE_OMP_STDERR_NOISE": "60x0"}
	out := r.run(o)
	// 60 noise lines and the last words: the tail keeps the last 50, noise 011 onward.
	if strings.Contains(out.Detail, "noise 010") || !strings.Contains(out.Detail, "noise 011") ||
		!strings.Contains(out.Detail, "fake omp crashed: no model configured") {
		t.Errorf("detail = %q, want the last 50 stderr lines", out.Detail)
	}
}

func TestTheStderrTailIsAtMost2000Characters(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "crash"
	o.env = map[string]string{"FAKE_OMP_STDERR_NOISE": "40x100"}
	out := r.run(o)
	tail := out.Detail[strings.Index(out.Detail, ": ")+2:]
	if len([]rune(tail)) != 2000 || !strings.HasSuffix(tail, "fake omp crashed: no model configured") {
		t.Errorf("tail has %d characters and ends %q, want 2000 ending in the last words", len([]rune(tail)), tail[len(tail)-40:])
	}
}

// graceClock fires the one grace timer it is told to at once and leaves every other timer to the
// clock, so a test sees which grace ends the wait.
type graceClock struct {
	*fakeomp.Clock
	fire time.Duration
}

func (c graceClock) After(d time.Duration) <-chan time.Time {
	if d == c.fire {
		fired := make(chan time.Time, 1)
		fired <- c.Now()
		return fired
	}
	return c.Clock.After(d)
}

func TestAnOmpThatKeepsTalkingPastTheDrainGraceIsKilled(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	starter := fakeomp.InProcess(nil)
	env := []string{"FAKE_OMP_MODE=stubborn", "FAKE_OMP_LOG=" + r.log}
	o := defaults()
	out := omprpc.RunWorker(omprpc.Spec{
		Argv: o.argv, Dir: r.dir, Env: env, Prompt: o.prompt, HostTools: o.hostTools, OnCall: o.onCall,
		MaxTurns: 50, Timeout: time.Hour, Transcript: r.transcript, MaxRejections: 3,
		Starter: starter, Clock: graceClock{fakeomp.NewClock(), omprpc.DrainGrace},
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %s %q, want accepted", out.Status, out.Detail)
	}
	if !starter.Procs()[0].Killed() {
		t.Errorf("the driver waited for an omp that never ends instead of killing it after the grace")
	}
}

// lingering is an omp that closed its output and then does not exit.
type lingering struct {
	killed chan struct{}
	once   sync.Once
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func (l *lingering) Stdin() io.WriteCloser { return nopWriteCloser{io.Discard} }
func (l *lingering) Stdout() io.Reader     { return strings.NewReader("") }
func (l *lingering) Stderr() io.Reader     { return strings.NewReader("") }
func (l *lingering) Wait() int             { <-l.killed; return -9 }
func (l *lingering) Kill()                 { l.once.Do(func() { close(l.killed) }) }

type lingeringStarter struct{ proc *lingering }

func (s lingeringStarter) Start([]string, string, []string) (omprpc.Proc, error) { return s.proc, nil }

func TestAnOmpThatClosedItsOutputButDoesNotExitIsKilledAfterTheKillGrace(t *testing.T) {
	t.Parallel()
	proc := &lingering{killed: make(chan struct{})}
	o := defaults()
	out := omprpc.RunWorker(omprpc.Spec{
		Argv: o.argv, Dir: t.TempDir(), Prompt: o.prompt, OnCall: o.onCall, MaxTurns: 50,
		Timeout: time.Hour, Transcript: t.TempDir() + "/t.jsonl", MaxRejections: 3,
		Starter: lingeringStarter{proc}, Clock: graceClock{fakeomp.NewClock(), omprpc.KillGrace},
	})
	select {
	case <-proc.killed:
	default:
		t.Errorf("the driver did not kill an omp that never exited")
	}
	if out.Status != omprpc.StatusError || !strings.Contains(out.Detail, "code -9") {
		t.Errorf("outcome = %s %q, want error naming the killed exit code", out.Status, out.Detail)
	}
}

type rateLimitStderrProc struct {
	stderr string
}

func (p *rateLimitStderrProc) Stdin() io.WriteCloser { return nopWriteCloser{io.Discard} }
func (p *rateLimitStderrProc) Stdout() io.Reader     { return strings.NewReader("") }
func (p *rateLimitStderrProc) Stderr() io.Reader     { return strings.NewReader(p.stderr) }
func (p *rateLimitStderrProc) Wait() int             { return 1 }
func (p *rateLimitStderrProc) Kill()                 {}

type rateLimitStderrStarter struct{ stderr string }

func (s rateLimitStderrStarter) Start([]string, string, []string) (omprpc.Proc, error) {
	return &rateLimitStderrProc{stderr: s.stderr}, nil
}

func TestExitedOmpWithRateLimitStderrIsRateLimitedAndZeroMaxTurnsUnlimited(t *testing.T) {
	t.Parallel()
	o := defaults()
	out := omprpc.RunWorker(omprpc.Spec{
		Argv: o.argv, Dir: t.TempDir(), Prompt: o.prompt, OnCall: o.onCall, MaxTurns: 0,
		Timeout: time.Hour, Transcript: t.TempDir() + "/rate.jsonl", MaxRejections: 0,
		Starter: rateLimitStderrStarter{stderr: "HTTP 429 RESOURCE_EXHAUSTED"},
	})
	if out.Status != omprpc.StatusRateLimited {
		t.Fatalf("outcome = %s %q, want rate_limited", out.Status, out.Detail)
	}

	r := newRig(t)
	o.steps = []map[string]any{step(map[string]any{})}
	outZero := omprpc.RunWorker(omprpc.Spec{
		Argv: o.argv, Dir: r.dir, Env: []string{"FAKE_OMP_LOG=" + r.log, "FAKE_OMP_STEPS=2"},
		Prompt: o.prompt, HostTools: o.hostTools, OnCall: o.onCall,
		MaxTurns: 0, Timeout: time.Hour, Transcript: r.transcript, MaxRejections: 0, Starter: fakeomp.InProcess(nil),
	})
	if outZero.Status != omprpc.StatusAccepted {
		t.Fatalf("MaxTurns=0 outcome = %s %q, want accepted", outZero.Status, outZero.Detail)
	}
}
