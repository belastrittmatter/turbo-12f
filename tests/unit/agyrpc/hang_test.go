package agyrpc_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

// progress collects a session's progress lines.
type progress struct {
	mu    sync.Mutex
	lines []string
}

func (p *progress) add(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lines = append(p.lines, line)
}

func (p *progress) all() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.lines...)
}

func (p *progress) text() string { return strings.Join(p.all(), "\n") }

func accept(string, map[string]any) (bool, string, bool) { return true, "ok", true }

func errorStep(p *fakeProc, index int) {
	emit(p, map[string]any{"event": "step_update", "step_update": map[string]any{
		"step_index": index, "state": "DONE", "step_type": "error_message"}})
}

const quotaLog = `I1130 17:03:58.016271      53 server.go:1332] Language server will attempt to listen on host localhost
I1130 17:03:58.079235     261 run.go:308] Run: attempt 1 failed (Error 429, Message: You exceeded your current quota, please check your plan and billing details. Please retry in 20s., Status: RESOURCE_EXHAUSTED, Details: [map[@type:type.googleapis.com/google.rpc.RetryInfo retryDelay:20s]]), retrying in 20.1s
`

func TestLastModelErrorReadsTheLatestFailedRequest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got := agyrpc.LastModelError(filepath.Join(dir, "missing.log")); got != "" {
		t.Fatalf("missing log gave %q", got)
	}
	if got := agyrpc.LastModelError(""); got != "" {
		t.Fatalf("no path gave %q", got)
	}
	path := filepath.Join(dir, "agy.log")
	log := "I1 run.go:308] Run: attempt 1 failed (Error 503, Message: The model is overloaded., Status: UNAVAILABLE), retrying in 4s\n" + quotaLog
	if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	got := agyrpc.LastModelError(path)
	if want := "HTTP 429 RESOURCE_EXHAUSTED: You exceeded your current quota, please check your plan and billing details. Please retry in 20s."; got != want {
		t.Fatalf("LastModelError = %q, want %q", got, want)
	}
	// agy's lines are sometimes run together without a newline; the later error still wins.
	joined := "I1 run.go:308] Run: attempt 2 failed (Error 404, Message: models/x is not found, Status: NOT_FOUND), retrying" + "I2 run.go:308] Run: attempt 3 failed (Error 503, Message: The model is overloaded., Status: UNAVAILABLE)"
	if err := os.WriteFile(path, []byte(joined), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := agyrpc.LastModelError(path); !strings.HasPrefix(got, "HTTP 503 UNAVAILABLE: The model is overloaded.") {
		t.Fatalf("LastModelError of run-together lines = %q", got)
	}
}

func TestArgvPassesAgysLogFileSoItsRetriedErrorsCanBeRead(t *testing.T) {
	t.Parallel()
	argv := agyrpc.Argv([]string{"agy"}, agyrpc.Options{Model: "m", SchemaPath: "/s.json", LogFile: "/tmp/agy.log"})
	if n := len(argv); n < 2 || argv[n-2] != "--log-file" || argv[n-1] != "/tmp/agy.log" {
		t.Fatalf("argv %q does not end with --log-file /tmp/agy.log", argv)
	}
	if strings.Contains(strings.Join(agyrpc.Argv([]string{"agy"}, agyrpc.Options{}), " "), "--log-file") {
		t.Fatal("an empty LogFile still passed --log-file")
	}
}

// agy that keeps retrying a refused model request prints one error_message step per attempt and no result. The
// session must say so within a few attempts, with the reason from agy's log, instead of waiting out its timeout.
func TestAModelThatKeepsRefusingEndsTheSessionWithTheLoggedReason(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "agy.log")
	if err := os.WriteFile(logPath, []byte(quotaLog), 0o600); err != nil {
		t.Fatal(err)
	}
	var prog progress
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		emit(p, map[string]any{"event": "init", "init": map[string]any{"model": "gemini-4-neon"}})
		<-in
		for i := range 20 {
			errorStep(p, i+1)
		}
		<-p.killedCh
	}}
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy", "--model", "gemini-4-neon", "--log-file", logPath}, Dir: dir, Prompt: "Go", MaxTurns: 10,
		Timeout: time.Hour, Transcript: filepath.Join(dir, "t.jsonl"), MaxRejections: 3, Starter: st, Clock: fakeomp.NewClock(),
		OnCall: accept, Label: "agy (Gemini API key)", Progress: prog.add,
	})
	if out.Status != omprpc.StatusRateLimited {
		t.Fatalf("outcome = %s: %s, want rate-limited", out.Status, out.Detail)
	}
	for _, want := range []string{"agy (Gemini API key) could not get an answer from the model", "HTTP 429 RESOURCE_EXHAUSTED", "You exceeded your current quota", "gemini-4-neon"} {
		if !strings.Contains(out.Detail, want) {
			t.Errorf("detail %q lacks %q", out.Detail, want)
		}
	}
	lines := prog.all()
	if len(lines) == 0 || lines[0] != "Starting agy (Gemini API key)..." {
		t.Fatalf("the first progress line = %q, want the start line; all: %q", lines, lines)
	}
	if !strings.Contains(prog.text(), "a model request failed (3 in a row)") || !strings.Contains(prog.text(), "agy (Gemini API key) is ready (model gemini-4-neon)") {
		t.Errorf("progress lacks the failed requests or the ready line:\n%s", prog.text())
	}
}

// A model error that is not a quota or overload (a missing model, a bad key) is an error, not a retry later.
func TestARefusalThatIsNotALoadLimitIsAnError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "agy.log")
	if err := os.WriteFile(logPath, []byte("run.go:308] Run: attempt 1 failed (Error 404, Message: models/gemini-4-neon is not found for API version v1beta, Status: NOT_FOUND)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		for i := range 20 {
			errorStep(p, i+1)
		}
		<-p.killedCh
	}}
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy", "--log-file", logPath}, Dir: dir, Prompt: "Go", Timeout: time.Hour,
		Transcript: filepath.Join(dir, "t.jsonl"), Starter: st, Clock: fakeomp.NewClock(), OnCall: accept,
	})
	if out.Status != omprpc.StatusError || !strings.Contains(out.Detail, "HTTP 404 NOT_FOUND: models/gemini-4-neon is not found") {
		t.Fatalf("outcome = %s: %s", out.Status, out.Detail)
	}
}

// One failed request that agy recovers from is not a stall: any real step resets the count.
func TestARecoveredModelErrorDoesNotEndTheSession(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		for round := range 4 {
			for i := range 3 {
				errorStep(p, round*10+i)
			}
			emit(p, map[string]any{"event": "step_update", "step_update": map[string]any{"step_type": "agent_response", "state": "DONE"}})
		}
		emit(p, map[string]any{"event": "result", "result": map[string]any{
			"status": "SUCCESS", "structured_output": map[string]any{"tool": "t", "args": map[string]any{}}}})
	}}
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy"}, Dir: dir, Prompt: "Go", MaxTurns: 10, Timeout: time.Hour,
		Transcript: filepath.Join(dir, "t.jsonl"), MaxRejections: 3, Starter: st, Clock: fakeomp.NewClock(), OnCall: accept,
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %s: %s, want accepted", out.Status, out.Detail)
	}
}

// The whole-session timeout is the hard stop; when agy was retrying a refused request it says which.
func TestTheSessionTimeoutNamesTheRetriedModelError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "agy.log")
	if err := os.WriteFile(logPath, []byte(quotaLog), 0o600); err != nil {
		t.Fatal(err)
	}
	clock := fakeomp.NewClock()
	st := &fakeStarter{t: t, script: func(t *testing.T, p *fakeProc, in <-chan map[string]any) {
		<-in
		errorStep(p, 1)
		clock.Advance(11 * time.Minute)
		<-p.killedCh
	}}
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"agy", "--log-file", logPath}, Dir: dir, Prompt: "Go", Timeout: 10 * time.Minute,
		Transcript: filepath.Join(dir, "t.jsonl"), Starter: st, Clock: clock, OnCall: accept, Label: "agy (Gemini API key)",
	})
	if out.Status != omprpc.StatusRateLimited {
		t.Fatalf("outcome = %s: %s", out.Status, out.Detail)
	}
	for _, want := range []string{"worker session exceeded 10m0s", "agy (Gemini API key) was still retrying a failed model request", "HTTP 429 RESOURCE_EXHAUSTED"} {
		if !strings.Contains(out.Detail, want) {
			t.Errorf("detail %q lacks %q", out.Detail, want)
		}
	}
}

// A process that prints nothing at all (a sign-in or prompt it cannot show, a network that does not answer) fails
// at the startup limit with a message that says so; this runs a real process, so nothing is faked about the silence.
func TestASilentProcessFailsAtTheStartupLimitWithAClearError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var prog progress
	began := time.Now()
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"sh", "-c", "echo 'Open this URL to sign in' >&2; sleep 30"}, Dir: dir, Prompt: "Go",
		Timeout: time.Minute, StartupTimeout: 400 * time.Millisecond, Transcript: filepath.Join(dir, "t.jsonl"),
		OnCall: accept, Label: "agy (Gemini API key)", Progress: prog.add,
	})
	if time.Since(began) > 10*time.Second {
		t.Fatalf("the silent process was waited for %s", time.Since(began))
	}
	if out.Status != omprpc.StatusError {
		t.Fatalf("outcome = %s: %s, want error", out.Status, out.Detail)
	}
	for _, want := range []string{"agy (Gemini API key) printed nothing in the 400ms after it started", "waiting for a sign-in", "Open this URL to sign in"} {
		if !strings.Contains(out.Detail, want) {
			t.Errorf("detail %q lacks %q", out.Detail, want)
		}
	}
	if lines := prog.all(); len(lines) != 1 || lines[0] != "Starting agy (Gemini API key)..." {
		t.Errorf("progress = %q, want only the start line", lines)
	}
}

// The first line of output ends the startup watch: a slow model is the session timeout's business, not the startup's.
func TestAProcessThatHasSpokenIsNotCutOffByTheStartupLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := `echo '{"event":"init","init":{"model":"m"}}'; sleep 1; echo '{"event":"result","result":{"status":"SUCCESS","structured_output":{"tool":"t","args":{}}}}'; sleep 5`
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"sh", "-c", script}, Dir: dir, Prompt: "Go", Timeout: time.Minute, StartupTimeout: 300 * time.Millisecond,
		Transcript: filepath.Join(dir, "t.jsonl"), OnCall: accept,
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %s: %s, want accepted", out.Status, out.Detail)
	}
}

// The driver owns the process's stdin: a pipe it writes the protocol to, never the terminal, so no prompt can wait
// for a person. A child that asks reads the driver's frames and gets end of input when the driver is done.
func TestTheProcessGetsAPipeNotATerminalOnStdin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := `if [ -t 0 ]; then echo '{"event":"result","result":{"status":"ERROR","error":"stdin is a terminal"}}'; else read line; echo '{"event":"result","result":{"status":"ERROR","error":"stdin is a pipe"}}'; fi`
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv: []string{"sh", "-c", script}, Dir: dir, Prompt: "Go", Timeout: time.Minute, Transcript: filepath.Join(dir, "t.jsonl"),
		OnCall: accept,
	})
	if out.Status != omprpc.StatusError || out.Detail != "stdin is a pipe" {
		t.Fatalf("outcome = %s: %s", out.Status, out.Detail)
	}
}
