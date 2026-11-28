package omprpc_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

var fakeompBin string

// TestMain builds the fake omp once; every test starts it as a real process.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakeomp-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	code := func() int {
		defer os.RemoveAll(dir)
		root, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}").Output()
		if err != nil {
			fmt.Fprintln(os.Stderr, "go list:", err)
			return 2
		}
		fakeompBin = filepath.Join(dir, "fakeomp")
		build := exec.Command("go", "build", "-buildvcs=false", "-o", fakeompBin, "./tests/support/bin/fakeomp")
		build.Dir = strings.TrimSpace(string(root))
		if out, err := build.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "go build fakeomp: %v\n%s", err, out)
			return 2
		}
		return m.Run()
	}()
	os.Exit(code)
}

var doneToolIO = map[string]any{"name": "done", "label": "Done", "description": "Finish the task.",
	"parameters": map[string]any{"type": "object"}}

func checkerIO(_ string, arguments map[string]any) (bool, string, bool) {
	if _, bad := arguments["wrong"]; bad {
		return false, "unexpected argument: wrong", false
	}
	return true, "accepted", true
}

type rigIO struct {
	t   *testing.T
	dir string // the process's working directory, symlinks resolved
	log string
}

func newRigIO(t *testing.T) *rigIO {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &rigIO{t: t, dir: dir, log: filepath.Join(dir, "fake.log")}
}

// run starts the real fake with the environment of this process plus env.
func (r *rigIO) run(mode string, env map[string]string, adjust func(*omprpc.Spec)) omprpc.Outcome {
	r.t.Helper()
	full := append(os.Environ(), "FAKE_OMP_MODE="+mode, "FAKE_OMP_LOG="+r.log)
	for k, v := range env {
		full = append(full, k+"="+v)
	}
	spec := omprpc.Spec{
		Argv: omprpc.Argv([]string{fakeompBin}, omprpc.Options{Tools: []string{"read"}}),
		Dir:  r.dir, Env: full, Prompt: "Do the task.", HostTools: []map[string]any{doneToolIO},
		OnCall: checkerIO, MaxTurns: 50, Timeout: 10 * time.Second,
		Transcript:    filepath.Join(r.dir, "out", "transcript.jsonl"),
		MaxRejections: omprpc.DefaultMaxRejections,
	}
	if adjust != nil {
		adjust(&spec)
	}
	return omprpc.RunWorker(spec)
}

func (r *rigIO) script(steps ...map[string]any) map[string]string {
	path := filepath.Join(r.dir, "script.json")
	data, err := json.Marshal(steps)
	if err == nil {
		err = os.WriteFile(path, data, 0o644)
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return map[string]string{"FAKE_OMP_SCRIPT": path}
}

func done(args map[string]any) map[string]any { return map[string]any{"tool": "done", "args": args} }

func (r *rigIO) records() []map[string]any {
	r.t.Helper()
	data, err := os.ReadFile(r.log)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			r.t.Fatalf("bad log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

// pid is the process id the fake logged for itself.
func (r *rigIO) pid() int {
	r.t.Helper()
	return int(r.records()[0]["pid"].(float64))
}

func (r *rigIO) assertProcessGone() {
	r.t.Helper()
	if err := syscall.Kill(r.pid(), 0); !errors.Is(err, syscall.ESRCH) {
		r.t.Errorf("kill(%d, 0) = %v, want ESRCH: the process is still there", r.pid(), err)
	}
}

func TestAnAcceptedCallLeavesNoProcess(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	out := r.run("", r.script(done(map[string]any{"x": 1})), nil)
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %s %q, want accepted", out.Status, out.Detail)
	}
	r.assertProcessGone()
	launches := 0
	for _, rec := range r.records() {
		if _, ok := rec["argv"]; ok {
			launches++
		}
	}
	if launches != 1 {
		t.Errorf("%d launches, want 1", launches)
	}
}

func TestARejectedSessionLeavesNoProcess(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	out := r.run("", r.script(done(map[string]any{"wrong": 1})), func(s *omprpc.Spec) { s.MaxRejections = 2 })
	if out.Status != omprpc.StatusRejected || len(out.Calls) != 3 {
		t.Fatalf("outcome = %s with %d calls, want rejected after 3", out.Status, len(out.Calls))
	}
	r.assertProcessGone()
}

func TestATurnCapLeavesNoProcess(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	out := r.run("loop", nil, func(s *omprpc.Spec) { s.MaxTurns = 3 })
	if out.Status != omprpc.StatusTurnCap || out.Turns != 4 {
		t.Fatalf("outcome = %s turns %d, want turn-cap at 4", out.Status, out.Turns)
	}
	r.assertProcessGone()
}

func TestAWorkerThatNeverCallsLeavesNoProcess(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	out := r.run("never", nil, nil)
	if out.Status != omprpc.StatusNoCall {
		t.Fatalf("outcome = %s %q, want no-call", out.Status, out.Detail)
	}
	r.assertProcessGone()
}

func TestAnOmpThatGaveUpItsRetriesLeavesNoProcess(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	out := r.run("rate-limit", r.script(done(nil)), nil)
	if out.Status != omprpc.StatusRateLimited {
		t.Fatalf("outcome = %s %q, want rate-limited", out.Status, out.Detail)
	}
	r.assertProcessGone()
}

func TestACrashIsAnErrorWithTheExitCodeAndTheStderrTail(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	out := r.run("crash", nil, nil)
	if out.Status != omprpc.StatusError || len(out.Calls) != 0 {
		t.Fatalf("outcome = %s calls %v, want error", out.Status, out.Calls)
	}
	for _, want := range []string{"code 3", "fake omp crashed: no model configured"} {
		if !strings.Contains(out.Detail, want) {
			t.Errorf("detail %q lacks %q", out.Detail, want)
		}
	}
}

func TestTheSupersedeCommandRunsOnceAndTheFakeMayLoseItsDirectory(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	work := filepath.Join(r.dir, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(r.dir, "marker")
	env := r.script(done(map[string]any{}))
	env["FAKE_OMP_STATE"] = r.dir
	env["FAKE_OMP_BEFORE_CALL"] = "echo ran >> " + marker + "; rm -rf " + work
	adjust := func(s *omprpc.Spec) { s.Dir = work }
	for i := range 2 {
		if out := r.run("supersede", env, adjust); out.Status != omprpc.StatusAccepted {
			t.Fatalf("session %d: outcome = %s %q, want accepted", i, out.Status, out.Detail)
		}
		if i == 0 {
			if err := os.Mkdir(work, 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "ran\n" {
		t.Errorf("marker = %q (%v), want the command to have run once", data, err)
	}
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func writeModel(t *testing.T, dir, body string) string {
	path := filepath.Join(dir, "model.sh")
	if err := exefile.Write(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return "sh " + shellQuote(path)
}

func TestDelegateRunsACommandWithThePromptOnStdinAndUsesItsCall(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	delegate := writeModel(t, r.dir, `printf '{"tool":"done","args":{"prompt":"%s","cwd":"%s"}}\n' "$(cat)" "$(pwd -P)"`)
	type seen struct {
		name string
		args map[string]any
	}
	var calls []seen
	out := r.run("", map[string]string{"FAKE_OMP_DELEGATE": delegate}, func(s *omprpc.Spec) {
		s.Prompt = "Write the test."
		s.OnCall = func(name string, arguments map[string]any) (bool, string, bool) {
			calls = append(calls, seen{name, arguments})
			return true, "ok", true
		}
	})
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %s %q, want accepted", out.Status, out.Detail)
	}
	if len(calls) != 1 || calls[0].name != "done" ||
		calls[0].args["prompt"] != "Write the test." || calls[0].args["cwd"] != r.dir {
		t.Errorf("calls = %v, want done with the prompt and the directory %s", calls, r.dir)
	}
}

func TestADelegateIsAskedAgainWithTheToolErrorAfterARefusal(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	delegate := writeModel(t, r.dir, `input="$(cat)"
case "$input" in
"TOOL ERROR: "*) printf '{"tool":"done","args":{"fixed":"%s"}}\n' "${input#TOOL ERROR: }" ;;
*) printf '{"tool":"done","args":{"wrong":1}}\n' ;;
esac
`)
	out := r.run("", map[string]string{"FAKE_OMP_DELEGATE": delegate}, nil)
	if out.Status != omprpc.StatusAccepted || len(out.Calls) != 2 {
		t.Fatalf("outcome = %s %q with %d calls, want accepted after a refusal", out.Status, out.Detail, len(out.Calls))
	}
	if got := out.Calls[1].Args["fixed"]; got != "unexpected argument: wrong" {
		t.Errorf("second call args = %v, want the delegate to have been given the refusal", out.Calls[1].Args)
	}
}

func TestADelegateThatFailsEndsTheFakeWithItsStderr(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	delegate := writeModel(t, r.dir, "echo model is down >&2\nexit 7\n")
	out := r.run("", map[string]string{"FAKE_OMP_DELEGATE": delegate}, nil)
	if out.Status != omprpc.StatusError {
		t.Fatalf("outcome = %s %q, want error", out.Status, out.Detail)
	}
	for _, want := range []string{"code 4", "model is down", "delegate exited 7"} {
		if !strings.Contains(out.Detail, want) {
			t.Errorf("detail %q lacks %q", out.Detail, want)
		}
	}
}

func TestAProgramThatCannotStartIsAnError(t *testing.T) {
	t.Parallel()
	r := newRigIO(t)
	out := r.run("", nil, func(s *omprpc.Spec) { s.Argv = []string{filepath.Join(r.dir, "no-such-omp")} })
	if out.Status != omprpc.StatusError || !strings.Contains(out.Detail, "cannot start omp") {
		t.Errorf("outcome = %s %q, want error: cannot start omp", out.Status, out.Detail)
	}
}
