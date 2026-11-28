package e2e

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// tableTest has three cases against the stub `a - b`: only "positive" fails. The failing
// assertion is the one t.Errorf line, shared by every case.
const tableTest = `package toy

import "testing"

func TestAddTable(t *testing.T) {
	cases := []struct {
		name       string
		a, b, want int
	}{
		{"add zero", 5, 0, 5},
		{"zero", 0, 0, 0},
		{"positive", 2, 3, 5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Add(c.a, c.b); got != c.want {
				t.Errorf("Add(%d, %d) = %d, want %d", c.a, c.b, got, c.want)
			}
		})
	}
}
`

func redArgsFor(t *testing.T, source, name string) map[string]any {
	t.Helper()
	return toyrepo.RedArgs("T1", "add_test.go", name, lineOf(t, source, "t.Errorf"))
}

// With go-json the count is the failing tests that have no failing subtest: a table test with one
// failing case is one failure, though `go test` also marks the parent failed.
func TestAGoTableTestWithOneFailingCaseIsAcceptedAsRed(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	r.Write("add_test.go", tableTest)
	res := mustAct(t, r.Call("red", "red_test_ready", redArgsFor(t, tableTest, "TestAddTable")))
	if !strings.Contains(res.Stdout, "red verified for T1") {
		t.Errorf("red said %q", res.Stdout)
	}
	evidence := r.Evidence("tdd-001-red.txt")
	if !strings.Contains(evidence, `"Test":"TestAddTable/positive"`) || strings.Contains(evidence, `"Action":"fail","Package":"toy","Test":"TestAddTable/zero"`) {
		t.Errorf("the run did not fail exactly the positive case:\n%s", evidence)
	}
	if status := model.Obj(r.Status()["tdd"]); status["step"] != "green" {
		t.Errorf("tdd = %v", status)
	}
}

// Two failing cases are two failing tests: the red is refused red-count.
func TestAGoTableTestWithTwoFailingCasesIsRefusedRedCount(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	two := strings.Replace(tableTest, "\t\t{\"positive\", 2, 3, 5},\n", "\t\t{\"positive\", 2, 3, 5},\n\t\t{\"negative\", -2, -3, -5},\n", 1)
	r.Write("add_test.go", two)
	res := r.Call("red", "red_test_ready", redArgsFor(t, two, "TestAddTable"))
	if res.Code != 1 || !strings.Contains(res.Stderr, "exactly one test must fail; the run reports 2 failing tests (TestAddTable/negative, TestAddTable/positive)") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if r.LastError() != "red-count" || r.Attempts("red") != 1 {
		t.Errorf("last_error %q, red attempts %d", r.LastError(), r.Attempts("red"))
	}
}

// A panic is not a failed assertion: the code under test crashes, the output matches not_red_pattern
// and the red is refused red-not-red.
func TestAPanicInTheCodeUnderTestIsRefusedRedNotRed(t *testing.T) {
	t.Parallel()
	panicking := "package toy\n\n// Add is not written yet.\nfunc Add(a, b int) int {\n\tpanic(\"not implemented\")\n}\n"
	r := flowRepo(t, toyrepo.Options{Extra: map[string]string{"add.go": panicking, "warm_test.go": warmTest}})
	toRed(t, r)
	r.Write("add_test.go", addTest)
	res := r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", addTestLine))
	if res.Code != 1 || !strings.Contains(res.Stderr, "refusing red: the output matches not_red_pattern") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if r.LastError() != "red-not-red" {
		t.Errorf("last_error %q", r.LastError())
	}
	if text := r.Evidence("tdd-001-red.txt"); !strings.Contains(text, "panic: not implemented") {
		t.Errorf("the observation does not show the panic:\n%s", text)
	}
}

// brokenTest calls a function the module does not have.
const brokenTest = `package toy

import "testing"

func TestAddSumsTwoNumbers(t *testing.T) {
	if got := Sum(2, 3); got != 5 {
		t.Errorf("Sum(2, 3) = %d, want 5", got)
	}
}
`

// A test that does not compile never reached its assertion. When test_build_command catches it
// (go vet type-checks the test files), the red is refused red-build.
func TestATestThatDoesNotCompileIsRefusedRedBuildWhenTheBuildStepCatchesIt(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	r.Write("add_test.go", brokenTest)
	res := r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", 7))
	if res.Code != 1 || !strings.Contains(res.Stderr, "refusing red: test_build_command failed (exit 1), so the tests did not run") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if r.LastError() != "red-build" || r.Attempts("red") != 1 {
		t.Errorf("last_error %q, red attempts %d", r.LastError(), r.Attempts("red"))
	}
	if text := r.Evidence("tdd-001-red-build.txt"); !strings.Contains(text, "undefined: Sum") {
		t.Errorf("the build observation lacks the compile error:\n%s", text)
	}
}

// When test_build_command does not compile the tests (go build skips _test.go files), the untimed build of
// the tier's test binaries (`go test -c`) does, so the red is refused red-build and never reaches the timed
// run, where `go test` would have reported `[build failed]` (red-not-red) and counted the compile as test time.
func TestATestThatDoesNotCompileIsRefusedRedBuildWhenOnlyTheTestBinaryBuildSeesIt(t *testing.T) {
	t.Parallel()
	// the build step warms the cache with the test dependencies (output dropped) and then builds
	// without the test files, so it cannot see a compile error in one
	build := []any{"sh", "-c", "go test -count=1 -run NONE ./... >/dev/null 2>&1; go build ./..."}
	r := flowRepo(t, toyrepo.Options{Profile: map[string]any{"test_build_command": build}})
	toRed(t, r)
	r.Write("add_test.go", brokenTest)
	res := r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", 7))
	if res.Code != 1 || !strings.Contains(res.Stderr, "refusing red: test_build_command failed (exit 1), so the tests did not run") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if r.LastError() != "red-build" {
		t.Errorf("last_error %q", r.LastError())
	}
	if text := r.Evidence("tdd-001-red-build.txt"); !strings.Contains(text, "$ go test -c -o") || !strings.Contains(text, "undefined: Sum") {
		t.Errorf("the build observation lacks the test binary build and its compile error:\n%s", text)
	}
}
