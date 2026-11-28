package e2e

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// The tests of this file are not parallel: each asserts how long a killed tier ran, and the serial tests
// of a package finish before its parallel ones start, so these run alone on the machine. In parallel with
// the rest of the package they were killed late (14 to 27 s) at a load of 20.

// The unit tier is killed at 10 s of the test process. The act that runs it adds a checkout, the untimed
// `go vet` build and the untimed build of the test binaries, so the whole call lands some seconds after 10 s.
// The upper bound only catches a hang: each test proves the kill by the refusal ("ran past its limit") and
// the recorded last_error, and a loaded machine stretches the untimed builds (17.7 s once, beside a benchmark run).
const (
	killedAtLeast = 9500 * time.Millisecond
	killedAtMost  = 30 * time.Second
)

func killedNearTenSeconds(t *testing.T, what string, took time.Duration) {
	t.Helper()
	if took < killedAtLeast || took > killedAtMost {
		t.Errorf("%s took %v, want %v to %v (the tier is killed at 10 s)", what, took, killedAtLeast, killedAtMost)
	}
}

// lineOf is the 1-based line of the first line of src that contains text.
func lineOf(t *testing.T, src, text string) int {
	t.Helper()
	for i, line := range strings.Split(src, "\n") {
		if strings.Contains(line, text) {
			return i + 1
		}
	}
	t.Fatalf("no line with %q in:\n%s", text, src)
	return 0
}

const slowTest = `package toy

import (
	"testing"
	"time"
)

func TestAddIsSlow(t *testing.T) {
	time.Sleep(12 * time.Second)
	if got := Add(2, 3); got != 5 {
		t.Errorf("Add(2, 3) = %d, want 5", got)
	}
}
`

// A red whose test sleeps past the unit limit is killed at 10 s and refused red-slow. The refusal
// costs an attempt and leaves the branch where it was; at the attempt limit the run pauses.
func TestARedTestThatOutlastsTheUnitLimitIsRefusedRedSlowAndTheAttemptLimitPauses(t *testing.T) {
	r := flowRepo(t, toyrepo.Options{Task: map[string]any{"attempt_limit": 1}})
	toRed(t, r)
	base := model.Str(r.TDD()["last_good_commit"])
	r.Write("slow_test.go", slowTest)
	args := toyrepo.RedArgs("T1", "slow_test.go", "TestAddIsSlow", lineOf(t, slowTest, "t.Errorf"))

	res := r.Call("red", "red_test_ready", args)
	if res.Code != 1 || !strings.Contains(res.Stderr, "refusing red: the unit tier ran past its limit of 10s") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	killedNearTenSeconds(t, "the red act", res.Took)
	if r.LastError() != "red-slow" || r.Attempts("red") != 1 {
		t.Errorf("last_error %q, red attempts %d", r.LastError(), r.Attempts("red"))
	}
	loop := model.Obj(r.Status()["tdd"])
	if model.Obj(loop["attempts"])["red"] != model.Obj(r.TDD()["attempts"])["red"] || loop["step"] != "red" || loop["red_commit"] != nil {
		t.Errorf("status tdd = %v", loop)
	}
	text := r.Evidence("tdd-001-red.txt")
	if !strings.Contains(text, "timed_out=True") || !strings.Contains(text, "exit=-9") {
		t.Errorf("the observation does not say it was killed:\n%s", text)
	}
	// Only the test process is timed: the kill lands at 10 s of that process, however long the untimed build took.
	if m := regexp.MustCompile(`duration_s=([0-9.]+)`).FindStringSubmatch(text); m == nil {
		t.Errorf("the observation has no duration:\n%s", text)
	} else if d, _ := strconv.ParseFloat(m[1], 64); d < 9.9 || d > 10.6 {
		t.Errorf("the killed test process ran %.3f s, want 10 s", d)
	}
	if head := r.WT("rev-parse", "HEAD"); head != base {
		t.Errorf("a refused red moved the branch: HEAD %s, base %s", head, base)
	}

	// the second refusal passes the limit: the run pauses for a person instead of refusing again
	res = r.Call("red", "red_test_ready", args)
	if res.Code != 0 || !strings.HasPrefix(res.Stdout, "paused: red was refused 2 times (last check: red-slow); the attempt limit is 1") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	killedNearTenSeconds(t, "the second red act", res.Took)
	if status := r.Status(); status["phase"] != "paused" {
		t.Errorf("phase %v, want paused", status["phase"])
	}
	if res := r.Call("red", "red_test_ready", args); res.Code != 1 || !strings.Contains(res.Stderr, "run is paused") {
		t.Errorf("a paused run took a call: exit %d, %s", res.Code, res.Out())
	}
	r.Must(append([]string{"verify"}, r.Flags()...)...)
}

// slowAdd sleeps past the unit limit whenever it is called.
const slowAdd = `package toy

import "time"

// Add returns the sum of a and b.
func Add(a, b int) int {
	time.Sleep(12 * time.Second)
	return a + b
}
`

// A green patch that makes the tests outlast the unit limit is killed at 10 s and refused
// green-slow. The worktree is rolled back to the red commit and the step stays green.
func TestAGreenPatchThatMakesTheTestsOutlastTheUnitLimitIsRefusedGreenSlow(t *testing.T) {
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	r.Write("add_test.go", addTest)
	mustAct(t, r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", addTestLine)))
	redCommit := model.Str(r.TDD()["red_commit"])

	patch := r.Diff(map[string]*string{"add.go": new(slowAdd)})
	res := r.CallPatch("green", "green_ready", map[string]any{"summary": "add, slowly"}, patch)
	if res.Code != 1 || !strings.Contains(res.Stderr, "refusing green: the unit tier ran past its limit of 10s on the green commit") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	killedNearTenSeconds(t, "the green act", res.Took)
	if r.LastError() != "green-slow" || r.Attempts("green") != 1 {
		t.Errorf("last_error %q, green attempts %d", r.LastError(), r.Attempts("green"))
	}
	if head := r.WT("rev-parse", "HEAD"); head != redCommit || r.WT("status", "--porcelain") != "" {
		t.Errorf("the refused green was not rolled back: HEAD %s, red commit %s, status %q", head, redCommit, r.WT("status", "--porcelain"))
	}
	if step := model.Obj(r.Status()["tdd"])["step"]; step != "green" {
		t.Errorf("step %v, want green", step)
	}
	for _, event := range r.Events() {
		if event == "tdd-green" {
			t.Error("a refused green was recorded as accepted")
		}
	}
}

// markerAdd is fast the first time the tests run and sleeps past the unit limit on every later
// run: the marker lives in the cache dir of the task's verification home, which persists between runs.
const markerAdd = `package toy

import (
	"os"
	"path/filepath"
	"time"
)

// Add returns the sum of a and b.
func Add(a, b int) int {
	dir, _ := os.UserCacheDir()
	marker := filepath.Join(dir, "toy-ran")
	if _, err := os.Stat(marker); err == nil {
		time.Sleep(12 * time.Second)
	}
	_ = os.WriteFile(marker, nil, 0o644)
	return a + b
}
`

// The final run is the unit tier on the tip commit again. When it runs past the limit, the
// candidate is not pinned and the loop goes back to green.
func TestAFinalRunThatOutlastsTheUnitLimitIsRefusedFinalSlowAndSendsTheRunBackToGreen(t *testing.T) {
	r := flowRepo(t, toyrepo.Options{Task: map[string]any{"refactor_skip_max_lines": 100}})
	toRed(t, r)
	r.Write("add_test.go", addTest)
	mustAct(t, r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", addTestLine)))
	patch := r.Diff(map[string]*string{"add.go": new(markerAdd)})
	res := mustAct(t, r.CallPatch("green", "green_ready", map[string]any{"summary": "add, with a marker"}, patch))
	if !strings.Contains(res.Stdout, "refactor skipped") {
		t.Fatalf("green said %q", res.Stdout)
	}
	mustAct(t, r.Call("red", "no_cheat_left", map[string]any{"reason": "covered"}))

	res = r.T12(append([]string{"tdd-step"}, r.Flags()...)...)
	if res.Code != 1 || !strings.Contains(res.Stderr, "refusing green: the unit tier ran past its limit of 10s on the tip") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	killedNearTenSeconds(t, "tdd-step", res.Took)
	if r.LastError() != "final-slow" || r.Attempts("green") != 1 {
		t.Errorf("last_error %q, green attempts %d", r.LastError(), r.Attempts("green"))
	}
	status := r.Status()
	if status["phase"] != "tdd" || status["candidate"] != nil || model.Obj(status["tdd"])["step"] != "green" {
		t.Errorf("phase %v, candidate %v, tdd %v", status["phase"], status["candidate"], status["tdd"])
	}
	if text := r.Evidence("tdd-003-final-tests.txt"); !strings.Contains(text, "timed_out=True") {
		t.Errorf("the final observation does not say it was killed:\n%s", text)
	}
}
