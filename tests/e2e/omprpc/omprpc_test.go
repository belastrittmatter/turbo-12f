package omprpc_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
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

var doneTool = map[string]any{"name": "done", "label": "Done", "description": "Finish the task.",
	"parameters": map[string]any{"type": "object"}}

func checker(_ string, arguments map[string]any) (bool, string, bool) {
	if _, bad := arguments["wrong"]; bad {
		return false, "unexpected argument: wrong", false
	}
	return true, "accepted", true
}

type rig struct {
	t   *testing.T
	dir string // the process's working directory, symlinks resolved
	log string
}

func newRig(t *testing.T) *rig {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &rig{t: t, dir: dir, log: filepath.Join(dir, "fake.log")}
}

// run starts the real fake with the environment of this process plus env.
func (r *rig) run(mode string, env map[string]string, adjust func(*omprpc.Spec)) omprpc.Outcome {
	r.t.Helper()
	full := append(os.Environ(), "FAKE_OMP_MODE="+mode, "FAKE_OMP_LOG="+r.log)
	for k, v := range env {
		full = append(full, k+"="+v)
	}
	spec := omprpc.Spec{
		Argv: omprpc.Argv([]string{fakeompBin}, omprpc.Options{Tools: []string{"read"}}),
		Dir:  r.dir, Env: full, Prompt: "Do the task.", HostTools: []map[string]any{doneTool},
		OnCall: checker, MaxTurns: 50, Timeout: 10 * time.Second,
		Transcript:    filepath.Join(r.dir, "out", "transcript.jsonl"),
		MaxRejections: omprpc.DefaultMaxRejections,
	}
	if adjust != nil {
		adjust(&spec)
	}
	return omprpc.RunWorker(spec)
}

func (r *rig) script(steps ...map[string]any) map[string]string {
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

func (r *rig) records() []map[string]any {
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
func (r *rig) pid() int {
	r.t.Helper()
	return int(r.records()[0]["pid"].(float64))
}

func (r *rig) assertProcessGone() {
	r.t.Helper()
	if err := syscall.Kill(r.pid(), 0); !errors.Is(err, syscall.ESRCH) {
		r.t.Errorf("kill(%d, 0) = %v, want ESRCH: the process is still there", r.pid(), err)
	}
}

func TestASessionThatOutlivesTheWallClockIsKilled(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	started := time.Now()
	out := r.run("loop", nil, func(s *omprpc.Spec) {
		s.MaxTurns, s.Timeout = 1_000_000_000, 500*time.Millisecond
	})
	if out.Status != omprpc.StatusTimeout || out.Turns == 0 {
		t.Fatalf("outcome = %s turns %d, want timeout after some turns", out.Status, out.Turns)
	}
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("took %v for a 0.5 s deadline", took)
	}
	r.assertProcessGone()
}

func TestARetryStillInFlightAtTheWallClockIsRateLimitedNotATimeout(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	out := r.run("rate-limit", map[string]string{"FAKE_OMP_RATE_STYLE": "stall"}, func(s *omprpc.Spec) {
		s.MaxTurns, s.Timeout = 1_000_000_000, 500*time.Millisecond
	})
	if out.Status != omprpc.StatusRateLimited {
		t.Fatalf("outcome = %s %q, want rate-limited", out.Status, out.Detail)
	}
	r.assertProcessGone()
}

// waitGone polls until kill(pid, 0) says there is no such process (a killed orphan is reaped by
// init a moment after the signal).
func waitGone(t *testing.T, pid int) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return
		}
	}
	t.Errorf("process %d is still there 3 s after the session ended", pid)
}

func TestASilentOmpIsKilledAtTheDeadlineWithEverythingItStarted(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	pidFile := filepath.Join(r.dir, "sleeper.pid")
	// The fake runs this before its first call and says nothing meanwhile; the sleeper is a
	// grandchild that only a kill of the whole process group reaches.
	before := "sleep 300 >/dev/null 2>&1 & echo $! > " + pidFile + "; sleep 60"
	env := r.script(done(nil))
	env["FAKE_OMP_STATE"] = r.dir
	env["FAKE_OMP_BEFORE_CALL"] = before
	started := time.Now()
	out := r.run("supersede", env, func(s *omprpc.Spec) { s.Timeout = 500 * time.Millisecond })
	if out.Status != omprpc.StatusTimeout {
		t.Fatalf("outcome = %s %q, want timeout", out.Status, out.Detail)
	}
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("took %v for a 0.5 s deadline: the clock did not hold while omp was silent", took)
	}
	r.assertProcessGone()
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	sleeper, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	waitGone(t, sleeper)
}
