package reports_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/tests/support/jobfix"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

var t12Bin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-reports-e2e-")
	if err != nil {
		panic(err)
	}
	if t12Bin, err = jobfix.Build(dir, "t12", "./cmd/t12"); err != nil {
		panic(err)
	}
	code := privatetmp.Run(m)
	os.RemoveAll(dir)
	os.Exit(code)
}

var (
	goRootOnce sync.Once
	goRoot     string
)

// toolchainDir is the install dir of the go that runs the tests. Real `go` runs inside the
// Landlock cage, which can read only the system dirs and what T12_TOOLCHAIN_DIRS names.
func toolchainDir(t *testing.T) string {
	t.Helper()
	goRootOnce.Do(func() {
		out, err := exec.Command("go", "env", "GOROOT").Output()
		if err != nil {
			t.Fatalf("go env GOROOT: %v", err)
		}
		goRoot = strings.TrimSpace(string(out))
	})
	return goRoot
}

// warmTest imports what the red test imports, so the untimed build at prepare fills the build
// cache with it and the first timed red does not pay for compiling it.
const warmTest = "package toy\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestWarm(t *testing.T) {\n\t_, _ = os.Stat(filepath.Join(\"a\", \"b\"))\n\t_ = time.Second\n}\n"

// flowRepo is a toy repo whose commands run the built t12 with this repo's own timed-run lock
// and the toolchain the cage may read.
func flowRepo(t *testing.T, o toyrepo.Options) *toyrepo.Repo {
	t.Helper()
	lock := filepath.Join(t.TempDir(), "timed.lock")
	toolchain := toolchainDir(t)
	if o.Home.DB == nil {
		o.Home = recordtest.New(t)
	}
	dbEnv := recordtest.Env(o.Home)
	run := func(args ...string) (int, string, string) {
		cmd := exec.Command(t12Bin, args...)
		cmd.Env = append(append(os.Environ(), dbEnv...), "T12_TIMED_LOCK="+lock, "T12_TOOLCHAIN_DIRS="+toolchain)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		code := 0
		if err := cmd.Run(); err != nil {
			exit, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("t12 %v: %v", args, err)
			}
			code = exit.ExitCode()
		}
		return code, stdout.String(), stderr.String()
	}
	return toyrepo.New(t, run, o)
}

const addTest = `package toy

import "testing"

func TestAddSumsTwoNumbers(t *testing.T) {
	got := Add(2, 3)
	if got != 5 {
		t.Errorf("Add(2, 3) = %d, want 5", got)
	}
}
`

const addTestLine = 8

const addFixed = "package toy\n\n// Add returns the sum of a and b.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"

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

// toRed prepares the run and takes the analyzer's one-item list.
func toRed(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	if res := r.Analyze(toyrepo.Item("Add sums two numbers", "unit", 0, 1)); res.Code != 0 {
		t.Fatalf("analyzer refused:\n%s", res.Out())
	}
}

func mustAct(t *testing.T, res toyrepo.Result) {
	t.Helper()
	if res.Code != 0 {
		t.Fatalf("act exited %d:\n%s", res.Code, res.Out())
	}
}

// toVerified takes a prepared-from-scratch task through red, green, refactor and final, the
// QC (the static checks, a skipped verification: no e2e tier), both approving reviews and check.
func toVerified(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	toRed(t, r)
	r.Write("add_test.go", addTest)
	mustAct(t, r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", addTestLine)))
	mustAct(t, r.CallPatch("green", "green_ready", map[string]any{"summary": "add instead of subtract"},
		r.Diff(map[string]*string{"add.go": new(addFixed)})))
	refactored := strings.Replace(addFixed, "// Add returns the sum of a and b.", "// Add returns a plus b.", 1)
	mustAct(t, r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "reword the comment", "changed": true},
		r.Diff(map[string]*string{"add.go": new(refactored)})))
	mustAct(t, r.Call("red", "no_cheat_left", map[string]any{"reason": "the one criterion list is covered"}))
	r.Must(append([]string{"tdd-step"}, r.Flags()...)...)
	r.Must(append([]string{"qc"}, r.Flags()...)...)
	r.Must(append([]string{"qc"}, r.Flags()...)...)
	mustAct(t, r.Verify("pass"))
	report := filepath.Join(t.TempDir(), "review.md")
	if err := os.WriteFile(report, []byte("reviewed the candidate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"reviewer-bugs", "reviewer-quality"} {
		r.Must(append([]string{"review"}, append(r.Flags(), "--role", role, "--session", role+"-session", "--verdict", "approve", "--report", report)...)...)
	}
	r.Must(append([]string{"check"}, r.Flags()...)...)
	if phase := r.Status()["phase"]; phase != "local-verified" {
		t.Fatalf("run %s ended in phase %v", r.ID, phase)
	}
}

// unitRepo has a unit tier and the toy's one static check.
func unitRepo(t *testing.T) *toyrepo.Repo {
	t.Helper()
	return flowRepo(t, toyrepo.Options{
		Extra: map[string]string{"warm_test.go": warmTest},
		Tiers: map[string]any{
			"unit": toyrepo.Tier([]string{"*_test.go"}, "go", "test", "-count=1", "."),
		},
	})
}

// withoutBudgets writes the task file again without the three budgets a task may set.
func withoutBudgets(t *testing.T, r *toyrepo.Repo, extra map[string]any) {
	t.Helper()
	var task map[string]any
	if err := store.LoadJSON(r.TaskFile, &task); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"time_limit_s", "op_limit", "repair_cap"} {
		delete(task, key)
	}
	maps.Copy(task, extra)
	data, _ := json.Marshal(task)
	if err := os.WriteFile(r.TaskFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// THE STEP-9 ACCEPTANCE (the Python test_report_and_calibrate_end_to_end, with the tier times of
// the plan): three real runs finish; report, retro and calibrate read them; calibrate --apply
// writes the home's defaults; the next run prepared without budgets gets them.
func TestReportAndCalibrateEndToEndAndRetroShowsTheTierTimes(t *testing.T) {
	t.Parallel()
	base := unitRepo(t)
	for _, id := range []string{"r1", "r2", "r3"} {
		toVerified(t, base.Another(id))
	}
	home := base.Home

	res := base.Must("report", "--home", home)
	for _, want := range []string{"3 verified", "calibration: from 3 completed runs"} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("report lacks %q:\n%s", want, res.Stdout)
		}
	}
	tiers := regexp.MustCompile(`unit tier: median \d+\.\ds, max \d+\.\ds over 3 runs \(limit 10s\)\n-slow refusals: none`)
	if !tiers.MatchString(res.Stdout) {
		t.Errorf("report lacks the tier times:\n%s", res.Stdout)
	}

	// retro on a home with finished runs: tier times and the -slow count
	res = base.Must("retro", "--home", home)
	tiers = regexp.MustCompile(`Tiers:\n  unit tier: median \d+\.\ds, max \d+\.\ds over 3 runs \(limit 10s\)\n  -slow refusals: none`)
	if !tiers.MatchString(res.Stdout) || !strings.Contains(res.Stdout, "unit: failed in 0 of 3 runs") {
		t.Errorf("retro:\n%s", res.Stdout)
	}

	board := base.Must("board", "--home", home).Stdout
	for _, id := range []string{"r1", "r2", "r3"} {
		if !regexp.MustCompile(`(?m)^` + id + `\s+local-verified\s+\S{12}\s+-\s+-\s+-\s+human: merge$`).MatchString(board) {
			t.Errorf("the board has no verified row for %s:\n%s", id, board)
		}
	}

	res = base.Must("calibrate", "--home", home)
	if !strings.Contains(res.Stdout, "recommended defaults") || !strings.Contains(res.Stdout, "dry run") {
		t.Errorf("calibrate:\n%s", res.Stdout)
	}
	if _, err := base.H.DB.GetDoc(context.Background(), limits.Kind, limits.Key); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("a dry run wrote the limits document (error %v)", err)
	}
	if res = base.Must("calibrate", "--home", home, "--apply"); !strings.Contains(res.Stdout, "wrote") {
		t.Errorf("calibrate --apply:\n%s", res.Stdout)
	}
	doc, err := base.H.DB.GetDoc(context.Background(), limits.Kind, limits.Key)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := store.Decode(doc.Data, &saved); err != nil {
		t.Fatal(err)
	}
	if model.Int(saved["time_limit_s"]) != 600 || model.Int(saved["op_limit"]) != 20 || model.Int(saved["repair_cap"]) != 2 ||
		model.Int(model.Obj(saved["calibrated_from"])["runs"]) != 3 {
		t.Errorf("limits document = %v", saved)
	}

	// a task without budgets gets the calibrated ones; a task that sets its own keeps it
	r4 := base.Another("r4")
	withoutBudgets(t, r4, nil)
	if res := r4.Prepare(); res.Code != 0 {
		t.Fatalf("prepare r4 exited %d:\n%s", res.Code, res.Out())
	}
	run := r4.Run()
	budgets := model.Obj(run["budgets"])
	if model.Int(budgets["time_limit_s"]) != 600 || model.Int(budgets["op_limit"]) != 20 || model.Int(budgets["repair_cap"]) != 2 || run["budget_source"] != "calibrated" {
		t.Errorf("r4 budgets %v, source %v", budgets, run["budget_source"])
	}
	r5 := base.Another("r5")
	withoutBudgets(t, r5, map[string]any{"time_limit_s": 123})
	if res := r5.Prepare(); res.Code != 0 {
		t.Fatalf("prepare r5 exited %d:\n%s", res.Code, res.Out())
	}
	run = r5.Run()
	if model.Int(model.Obj(run["budgets"])["time_limit_s"]) != 123 || run["budget_source"] != "task" {
		t.Errorf("r5 budgets %v, source %v", run["budgets"], run["budget_source"])
	}
}

// A red whose test outlasts the unit limit is refused red-slow: retro and report count it, and the
// unit tier's time of that run is the time it was killed at.
func TestRetroAndReportCountASlowRefusalAndShowTheTimeItWasKilledAt(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	r.Write("slow_test.go", slowTest)
	lines := strings.Split(slowTest, "\n")
	line := 0
	for i, l := range lines {
		if strings.Contains(l, "t.Errorf") {
			line = i + 1
		}
	}
	res := r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "slow_test.go", "TestAddIsSlow", line))
	if res.Code != 1 || !strings.Contains(res.Stderr, "ran past its limit of 10s") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	killed := regexp.MustCompile(`unit tier: median 1[01]\.\ds, max 1[01]\.\ds over 1 runs \(limit 10s\)`)
	for _, command := range []string{"retro", "report"} {
		out := r.Must(command, "--home", r.Home).Stdout
		if !killed.MatchString(out) || !strings.Contains(out, "-slow refusals: red-slow 1") {
			t.Errorf("%s:\n%s", command, out)
		}
	}
}
