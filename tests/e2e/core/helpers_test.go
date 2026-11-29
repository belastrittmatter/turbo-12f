package core

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// goRoot is the install dir of the go that runs the tests. Real `go` runs inside the Landlock cage,
// which can read only the system dirs and what T12_TOOLCHAIN_DIRS names (the fake docker reads it
// too: its container has the toolchain the way a real image has).
func goRoot(t testing.TB) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// A scenario is a toy project and the one change that takes it from red to green.
type scenario struct {
	options  toyrepo.Options
	item     string // the analyzer's one test-list item
	testFile string
	testName string
	testText string
	testLine int // the line of the failing assertion
	fixFile  string
	fixText  string
}

// warmTest imports what the Go toy's test imports, so the untimed build at prepare fills the
// task's build cache with it.
const warmTest = "package toy\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestWarm(t *testing.T) {\n\t_, _ = os.Stat(filepath.Join(\"a\", \"b\"))\n\t_ = time.Second\n}\n"

// goAdd is a Go module whose Add is wrong, tested by real `go test`.
var goAdd = scenario{
	options:  toyrepo.Options{Extra: map[string]string{"warm_test.go": warmTest}},
	item:     "Add sums two numbers",
	testFile: "add_test.go",
	testName: "TestAddSumsTwoNumbers",
	testText: "package toy\n\nimport \"testing\"\n\nfunc TestAddSumsTwoNumbers(t *testing.T) {\n\tgot := Add(2, 3)\n\tif got != 5 {\n\t\tt.Errorf(\"Add(2, 3) = %d, want 5\", got)\n\t}\n}\n",
	testLine: 8,
	fixFile:  "add.go",
	fixText:  "package toy\n\n// Add returns the sum of a and b.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n",
}

// shGreet is a shell project whose greet says v1, tested by a script: it needs nothing but `sh`.
var shGreet = scenario{
	options: toyrepo.Options{
		Files:   map[string]string{"app.sh": "greet() { echo v1; }\n"},
		Tiers:   map[string]any{"unit": toyrepo.Tier([]string{"tests/unit/**"}, "sh", "-c", `for f in tests/unit/*.sh; do [ -e "$f" ] || continue; sh "$f" || exit 1; done`)},
		Profile: map[string]any{"assertion_pattern": "FAIL"},
	},
	item:     "greet says v2",
	testFile: "tests/unit/t.sh",
	testName: "t.sh",
	testText: ". ./app.sh\n[ \"$(greet)\" = v2 ] && exit 0\necho \"FAIL t.sh:3: greet is not v2\" >&2\nexit 1\n",
	testLine: 3,
	fixFile:  "app.sh",
	fixText:  "greet() { echo v2; }\n",
}

// newRepo is the scenario's repo; its commands run the built t12 with a timed-run lock of its own
// and the toolchain the cage may read. task is merged over the task file, env added to the
// environment of every command.
func newRepo(t *testing.T, sc scenario, task map[string]any, env ...string) *toyrepo.Repo {
	t.Helper()
	return newRepoWith(t, t12Bin, sc, task, env...)
}

// newRepoWith is newRepo with another t12 binary.
func newRepoWith(t *testing.T, bin string, sc scenario, task map[string]any, env ...string) *toyrepo.Repo {
	t.Helper()
	o := sc.options
	if o.Home.DB == nil {
		o.Home = recordtest.New(t)
	}
	environ := append(append(os.Environ(), recordtest.Env(o.Home)...), "T12_TIMED_LOCK="+filepath.Join(t.TempDir(), "timed.lock"), "T12_TOOLCHAIN_DIRS="+goRoot(t))
	environ = append(environ, env...)
	run := func(args ...string) (int, string, string) {
		cmd := exec.Command(bin, args...)
		cmd.Env = environ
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
	o.Task = task
	return toyrepo.New(t, run, o)
}

// toVerified drives a prepared task through red, green, refactor, final, QC (static, verification),
// both approving reviews and check to local-verified, then writes its manifest. It never stops the test, so
// two tasks can be driven from two goroutines; the error names the step that refused.
func toVerified(r *toyrepo.Repo, sc scenario) error {
	step := func(name string, res toyrepo.Result) error {
		if res.Code != 0 {
			return fmt.Errorf("%s: %s exited %d:\n%s", r.ID, name, res.Code, res.Out())
		}
		return nil
	}
	flags := r.Flags()
	if err := step("analyzer", r.Analyze(toyrepo.Item(sc.item, "unit", 0, 1))); err != nil {
		return err
	}
	r.Write(sc.testFile, sc.testText)
	if err := step("red", r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", sc.testFile, sc.testName, sc.testLine))); err != nil {
		return err
	}
	green := r.Diff(map[string]*string{sc.fixFile: &sc.fixText})
	if err := step("green", r.CallPatch("green", "green_ready", map[string]any{"summary": "make the test pass"}, green)); err != nil {
		return err
	}
	if err := step("refactor", r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "nothing to tidy", "changed": false}, "")); err != nil {
		return err
	}
	if err := step("no_cheat_left", r.Call("red", "no_cheat_left", map[string]any{"reason": "the list is covered"})); err != nil {
		return err
	}
	if err := step("tdd-step", r.T12(append([]string{"tdd-step"}, flags...)...)); err != nil {
		return err
	}
	for i := 0; r.Run()["phase"] == "qc" && model.QCStepOf(r.Run()) != "review"; i++ {
		if i == 10 {
			return fmt.Errorf("%s: QC did not reach its review step", r.ID)
		}
		if model.QCStepOf(r.Run()) == "verifier" {
			if err := step("verifier", r.Verify("pass")); err != nil {
				return err
			}
			continue
		}
		if err := step("qc", r.T12(append([]string{"qc"}, flags...)...)); err != nil {
			return err
		}
	}
	report := filepath.Join(filepath.Dir(r.TaskFile), "review-"+r.ID+".md")
	if err := os.WriteFile(report, []byte("reviewed the candidate\n"), 0o600); err != nil {
		return err
	}
	for _, role := range []string{"reviewer-bugs", "reviewer-quality"} {
		if err := step(role, r.T12(append([]string{"review"}, append(flags, "--role", role, "--session", role+"-session", "--verdict", "approve", "--report", report)...)...)); err != nil {
			return err
		}
	}
	for _, name := range []string{"check", "manifest"} {
		if err := step(name, r.T12(append([]string{name}, flags...)...)); err != nil {
			return err
		}
	}
	if phase := model.Str(r.Run()["phase"]); phase != "local-verified" {
		return fmt.Errorf("%s: the run ended in phase %s", r.ID, phase)
	}
	return nil
}

// leftNoRun fails the test when the repo's task has a run record in the home's database.
func leftNoRun(t *testing.T, r *toyrepo.Repo, msg string) {
	t.Helper()
	if _, err := model.ReadRun(r.H, r.ID); err == nil {
		t.Error(msg)
	}
}
