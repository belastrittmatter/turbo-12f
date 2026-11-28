package unit

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// go test -json, in the shape the go tool prints it: one JSON object per line.

type goEv struct {
	Action  string
	Test    string
	Output  string
	Elapsed float64
}

const engGoPkg = "example.com/add"

func engGoLines(events ...goEv) string {
	var out strings.Builder
	for _, e := range events {
		obj := map[string]any{"Time": "2026-11-17T10:00:00.123456789Z", "Action": e.Action, "Package": engGoPkg}
		if e.Test != "" {
			obj["Test"] = e.Test
		}
		if e.Action == "output" {
			obj["Output"] = e.Output
		}
		if e.Action == "fail" || e.Action == "pass" {
			obj["Elapsed"] = e.Elapsed
		}
		data, _ := json.Marshal(obj)
		out.Write(data)
		out.WriteByte('\n')
	}
	return out.String()
}

func engRun(test string) goEv       { return goEv{Action: "run", Test: test} }
func engOut(test, text string) goEv { return goEv{Action: "output", Test: test, Output: text} }
func engFail(test string) goEv      { return goEv{Action: "fail", Test: test} }
func engPass(test string) goEv      { return goEv{Action: "pass", Test: test} }
func engPkgFail() goEv              { return goEv{Action: "fail", Elapsed: 0.003} }
func engPkgOut(text string) goEv    { return goEv{Action: "output", Output: text} }
func engAssertLine(file string, n int) string {
	return "    " + file + ":" + strconv.Itoa(n) + ": Add(1, 2) = 0, want 3\n"
}

// engOneFailing is a run of one top-level test failing at add_test.go:8.
func engOneFailing() string {
	return engGoLines(
		engRun("TestAdd"), engOut("TestAdd", "=== RUN   TestAdd\n"),
		engOut("TestAdd", engAssertLine("add_test.go", 8)),
		engOut("TestAdd", "--- FAIL: TestAdd (0.00s)\n"), engFail("TestAdd"),
		engPkgOut("FAIL\n"), engPkgOut("FAIL\t"+engGoPkg+"\t0.003s\n"), engPkgFail())
}

func TestEngGoJSONOneFailingTestCountsOne(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engOneFailing())
	engEqual(t, "failed", report.Failed, []string{"TestAdd"})
	engEqual(t, "events", report.Events, 8)
}

func TestEngGoJSONATableTestWithOneFailingCaseCountsOne(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engGoLines(
		engRun("TestAdd"), engRun("TestAdd/pos"), engPass("TestAdd/pos"),
		engRun("TestAdd/neg"), engOut("TestAdd/neg", engAssertLine("add_test.go", 12)),
		engOut("TestAdd/neg", "    --- FAIL: TestAdd/neg (0.00s)\n"), engFail("TestAdd/neg"),
		engOut("TestAdd", "--- FAIL: TestAdd (0.00s)\n"), engFail("TestAdd"), engPkgFail()))
	engEqual(t, "failed", report.Failed, []string{"TestAdd/neg"})
}

func TestEngGoJSONTwoFailingSubtestsCountTwo(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engGoLines(
		engRun("TestAdd/b"), engFail("TestAdd/b"), engRun("TestAdd/a"), engFail("TestAdd/a"), engFail("TestAdd"), engPkgFail()))
	engEqual(t, "failed, sorted", report.Failed, []string{"TestAdd/a", "TestAdd/b"})
}

func TestEngGoJSONAFailingParentWithNoFailingSubtestCountsOne(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engGoLines(
		engRun("TestAdd"), engRun("TestAdd/pos"), engPass("TestAdd/pos"),
		engOut("TestAdd", engAssertLine("add_test.go", 20)), engFail("TestAdd"), engPkgFail()))
	engEqual(t, "failed", report.Failed, []string{"TestAdd"})
}

func TestEngGoJSONPackageLevelFailEventsAreNotCounted(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engGoLines(engPkgOut("FAIL\n"), engPkgFail()))
	engEqual(t, "failed", len(report.Failed), 0)
	engEqual(t, "events", report.Events, 2)
}

func TestEngGoJSONATestNamePrefixIsNotAParent(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engGoLines(engFail("TestAdd"), engFail("TestAddMore"), engFail("TestAdd/sub"), engFail("TestAdd/sub/deep")))
	// TestAdd has a failing subtest; TestAdd/sub has one; TestAddMore is no subtest of TestAdd.
	engEqual(t, "failed", report.Failed, []string{"TestAdd/sub/deep", "TestAddMore"})
}

func TestEngGoJSONPassingAndSkippedEventsAreNotFailures(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engGoLines(engPass("TestAdd"), goEv{Action: "skip", Test: "TestSkip"}, engPass("")))
	engEqual(t, "failed", len(report.Failed), 0)
}

func TestEngGoJSONTheTextIsWhatGoTestPrintsWithoutTheFlag(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engOneFailing())
	want := "=== RUN   TestAdd\n    add_test.go:8: Add(1, 2) = 0, want 3\n--- FAIL: TestAdd (0.00s)\nFAIL\nFAIL\t" + engGoPkg + "\t0.003s\n"
	engEqual(t, "text", report.Text, want)
}

func TestEngGoJSONALineThatIsNotAnEventStaysInTheText(t *testing.T) {
	t.Parallel()
	output := "# example.com/add\n./add.go:3:9: undefined: x\n" + engGoLines(engPkgOut("FAIL\t"+engGoPkg+" [build failed]\n"), engPkgFail()) +
		"{not json}\n{\"foo\": 1}\n\n"
	report := tdd.ParseGoJSON(output)
	engEqual(t, "events", report.Events, 2)
	engEqual(t, "text", report.Text, "# example.com/add\n./add.go:3:9: undefined: x\nFAIL\t"+engGoPkg+" [build failed]\n{not json}\n{\"foo\": 1}\n")
}

func TestEngGoJSONNoEventsIsAnEmptyReport(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON("FAIL\nexit status 1\n")
	engEqual(t, "events", report.Events, 0)
	engEqual(t, "failed", len(report.Failed), 0)
	engEqual(t, "text", report.Text, "FAIL\nexit status 1\n")
	engEqual(t, "empty", tdd.ParseGoJSON("").Events, 0)
}

func TestEngGoJSONOutputWithoutNewlinesIsJoinedAsGoPrintsIt(t *testing.T) {
	t.Parallel()
	report := tdd.ParseGoJSON(engGoLines(engOut("TestAdd", "    add_test.go:8: part one, "), engOut("TestAdd", "part two\n")))
	engEqual(t, "text", report.Text, "    add_test.go:8: part one, part two\n")
}

func TestEngWithJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   []string
		want []string
		ok   bool
	}{
		{"plain", []string{"go", "test", "./..."}, []string{"go", "test", "-json", "./..."}, true},
		{"flags after test", []string{"go", "test", "-count=1", "-race", "./..."}, []string{"go", "test", "-json", "-count=1", "-race", "./..."}, true},
		{"-C dir", []string{"go", "-C", "factory", "test", "./..."}, []string{"go", "-C", "factory", "test", "-json", "./..."}, true},
		{"full path to go", []string{"/usr/local/go/bin/go", "test", "./x"}, []string{"/usr/local/go/bin/go", "test", "-json", "./x"}, true},
		{"already json", []string{"go", "test", "-json", "./..."}, []string{"go", "test", "-json", "./..."}, true},
		{"already json later", []string{"go", "test", "./...", "-json"}, []string{"go", "test", "./...", "-json"}, true},
		{"flag before test", []string{"go", "-x", "test", "./..."}, []string{"go", "-x", "test", "-json", "./..."}, true},
		{"go build is not a test", []string{"go", "build", "./..."}, []string{"go", "build", "./..."}, false},
		{"go vet", []string{"go", "vet", "./..."}, []string{"go", "vet", "./..."}, false},
		{"make", []string{"make", "test"}, []string{"make", "test"}, false},
		{"python", []string{"python3", "-m", "unittest"}, []string{"python3", "-m", "unittest"}, false},
		{"empty", nil, nil, false},
		{"bare go", []string{"go"}, []string{"go"}, false},
		{"gofmt is not go", []string{"gofmt", "test"}, []string{"gofmt", "test"}, false},
	} {
		got, ok := tdd.WithJSON(tc.in)
		if ok != tc.ok || !stringsEqual(got, tc.want) {
			t.Errorf("%s: WithJSON(%v) = %v, %v; want %v, %v", tc.name, tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestEngWithJSONDoesNotChangeItsInput(t *testing.T) {
	t.Parallel()
	in := []string{"go", "test", "./..."}
	spare := make([]string, 3, 10)
	copy(spare, in)
	tdd.WithJSON(spare)
	engEqual(t, "input", spare, in)
	engEqual(t, "spare capacity untouched", spare[:4][3], "")
}

func stringsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Red and green in go-json mode.

const engGoAssertion = `^\s+\S+_test\.go:\d+: `

func engGoCase(t *testing.T, over map[string]any) *engCase {
	t.Helper()
	merged := map[string]any{"test_report": "go-json", "assertion_pattern": engGoAssertion, "failure_count_pattern": nil,
		"not_red_pattern": `\[build failed\]|^panic:`}
	maps.Copy(merged, over)
	c := newEng(t, engOpts{
		tiers: `{"unit":{"command":["go","test","-count=1","./..."],"globs":["**/*_test.go"]}}`,
		files: map[string]string{"go.mod": "module example.com/add\n", "add.go": "package add\n"},
		over:  merged,
	})
	c.mustAnalyze()
	return c
}

// goRed writes add_test.go and calls red with the unit run observing out.
func (c *engCase) goRed(out tdd.Outcome, extra map[string]any) (string, error) {
	c.override = engOutcomeFor("unit", out)
	c.w.write("add_test.go", "package add\n")
	args := map[string]any{"test_file": "add_test.go", "test_name": "TestAdd"}
	maps.Copy(args, extra)
	return c.eng.Red(c.redArgs("T1", args))
}

func engGoFailing(output string) tdd.Outcome {
	return tdd.Outcome{ExitCode: 1, Output: output, DurationS: 0.01}
}

func TestEngGoRedAddsTheJSONFlagAndAcceptsOneFailingTest(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	if _, err := c.goRed(engGoFailing(engOneFailing()), nil); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "argv", c.lastRun().Argv, []string{"go", "test", "-json", "-count=1", "./..."})
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "tier record is untouched", c.tierArgv("unit"), []string{"go", "test", "-count=1", "./..."})
}

func TestEngGoRedATableTestWithOneFailingCaseIsOneFailure(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	out := engGoLines(
		engRun("TestAdd"), engRun("TestAdd/pos"), engPass("TestAdd/pos"),
		engRun("TestAdd/neg"), engOut("TestAdd/neg", engAssertLine("add_test.go", 8)),
		engFail("TestAdd/neg"), engFail("TestAdd"), engPkgFail())
	if _, err := c.goRed(engGoFailing(out), nil); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "green")
}

func TestEngGoRedTwoFailingSubtestsAreRefused(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	out := engGoLines(
		engRun("TestAdd/a"), engOut("TestAdd/a", engAssertLine("add_test.go", 8)), engFail("TestAdd/a"),
		engRun("TestAdd/b"), engOut("TestAdd/b", engAssertLine("add_test.go", 8)), engFail("TestAdd/b"),
		engFail("TestAdd"), engPkgFail())
	_, err := c.goRed(engGoFailing(out), nil)
	c.wantRefused(err, "red-count")
	engContains(t, "message", c.message(), "the run reports 2 failing tests (TestAdd/a, TestAdd/b)")
}

func TestEngGoRedTwoFailingTopLevelTestsAreRefused(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	out := engGoLines(
		engRun("TestA"), engOut("TestA", engAssertLine("add_test.go", 8)), engFail("TestA"),
		engRun("TestB"), engOut("TestB", engAssertLine("add_test.go", 9)), engFail("TestB"), engPkgFail())
	_, err := c.goRed(engGoFailing(out), nil)
	c.wantRefused(err, "red-count")
	engContains(t, "message", c.message(), "(TestA, TestB)")
}

func TestEngGoRedAFailingParentWithNoFailingSubtestIsOneFailure(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	out := engGoLines(
		engRun("TestAdd"), engRun("TestAdd/pos"), engPass("TestAdd/pos"),
		engOut("TestAdd", engAssertLine("add_test.go", 8)), engFail("TestAdd"), engPkgFail())
	if _, err := c.goRed(engGoFailing(out), nil); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "green")
}

func TestEngGoRedAPackageLevelFailureAloneIsNotAFailingTest(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	// The assertion line is printed outside any test (a helper goroutine) and no test event fails.
	out := engGoLines(engPkgOut(engAssertLine("add_test.go", 8)), engPkgOut("FAIL\n"), engPkgFail())
	_, err := c.goRed(engGoFailing(out), nil)
	c.wantRefused(err, "red-count")
	engContains(t, "message", c.message(), "the run reports 0 failing tests")
}

func TestEngGoRedAPanicIsNotRedEvenThoughATestFailed(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	out := engGoLines(
		engRun("TestAdd"), engOut("TestAdd", engAssertLine("add_test.go", 8)),
		engOut("TestAdd", "--- FAIL: TestAdd (0.00s)\n"),
		engOut("TestAdd", "panic: runtime error: index out of range [3] with length 3\n"), engFail("TestAdd"), engPkgFail())
	_, err := c.goRed(engGoFailing(out), nil)
	c.wantRefused(err, "red-not-red")
	engContains(t, "message", c.message(), "a panic or a build failure is not a proper red")
	engEqual(t, "step", c.step(), "red")
}

func TestEngGoRedABuildFailureInTheEventsIsNotRed(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	out := engGoLines(engPkgOut("# "+engGoPkg+"\n"), engPkgOut("./add_test.go:8:9: undefined: Add\n"),
		engPkgOut("FAIL\t"+engGoPkg+" [build failed]\n"), engPkgFail())
	_, err := c.goRed(engGoFailing(out), nil)
	c.wantRefused(err, "red-not-red")
}

func TestEngGoRedNotRedPatternIsMatchedPerLine(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	// `^panic:` holds only on a line that starts so; the word in the middle of a line is no panic.
	out := engGoLines(
		engRun("TestAdd"), engOut("TestAdd", engAssertLine("add_test.go", 8)),
		engOut("TestAdd", "    a message that mentions panic: but does not start so\n"), engFail("TestAdd"), engPkgFail())
	if _, err := c.goRed(engGoFailing(out), nil); err != nil {
		t.Fatalf("a mid-line mention of a panic is refused: %v", err)
	}
}

func TestEngGoRedOutputWithNoEventsIsAReportError(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	_, err := c.goRed(engGoFailing("--- FAIL: TestAdd (0.00s)\n    add_test.go:8: x\nFAIL\n"), nil)
	c.wantRefused(err, "red-report")
	engContains(t, "message", c.message(), "holds no `go test -json` events")
}

func TestEngGoRedTheAssertionPatternReadsTheReconstructedText(t *testing.T) {
	t.Parallel()
	// ^\s+\S+_test\.go:\d+:  can only match the reconstructed text, never a raw JSON line.
	c := engGoCase(t, nil)
	if _, err := c.goRed(engGoFailing(engOneFailing()), nil); err != nil {
		t.Fatal(err)
	}
	d := engGoCase(t, nil)
	out := engGoLines(engRun("TestAdd"), engOut("TestAdd", "    helper.go:8: Add(1, 2) = 0, want 3\n"), engFail("TestAdd"), engPkgFail())
	_, err := d.goRed(engGoFailing(out), nil)
	d.wantRefused(err, "red-assertion")
	engContains(t, "message", d.message(), "assertion_pattern")
}

func TestEngGoRedTheLocationIsReadFromTheReconstructedText(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	c.override = engOutcomeFor("unit", engGoFailing(engOneFailing()))
	c.w.write("add_test.go", "package add\n")
	args := c.redArgs("T1", map[string]any{"test_file": "add_test.go", "last_assertion_line": 9})
	_, err := c.eng.Red(args)
	c.wantRefused(err, "red-location")
	engContains(t, "message", c.message(), "add_test.go:9")
	d := engGoCase(t, nil)
	d.override = engOutcomeFor("unit", engGoFailing(strings.ReplaceAll(engOneFailing(), "add_test.go:8", "add_test.go:80")))
	d.w.write("add_test.go", "package add\n")
	_, err = d.eng.Red(d.redArgs("T1", map[string]any{"test_file": "add_test.go"}))
	d.wantRefused(err, "red-location")
}

func TestEngGoRedATestFileInASubdirectoryIsLocatedByItsBaseName(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	c.override = engOutcomeFor("unit", engGoFailing(engOneFailing()))
	c.w.write("pkg/add_test.go", "package add\n")
	if _, err := c.eng.Red(c.redArgs("T1", map[string]any{"test_file": "pkg/add_test.go"})); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "green")
}

func TestEngGoRedTheFailureCountPatternIsNotUsedInGoJSONMode(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, map[string]any{"failure_count_pattern": `NO SUCH (\d+)`})
	if _, err := c.goRed(engGoFailing(engOneFailing()), nil); err != nil {
		t.Fatalf("go-json counts failing tests itself: %v", err)
	}
}

func TestEngGoRedAPassingRunIsATautology(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	_, err := c.goRed(tdd.Outcome{ExitCode: 0, Output: engGoLines(engRun("TestAdd"), engPass("TestAdd"), engPkgFail())}, nil)
	c.wantRefused(err, "red-tautology")
}

func TestEngGoRedAFailureThatIsNotInTheEventsIsRefusedWhateverTheExitCode(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	_, err := c.goRed(tdd.Outcome{ExitCode: 2, Output: ""}, nil)
	c.wantRefused(err, "red-report")
}

func TestEngGoRedANonGoCommandIsRunAsItIsAndNeedsEvents(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{
		tiers: `{"unit":{"command":["make","test"],"globs":["**/*_test.go"]}}`,
		over:  map[string]any{"test_report": "go-json", "assertion_pattern": engGoAssertion},
	})
	c.mustAnalyze()
	_, err := c.goRed(engGoFailing("    add_test.go:8: x\nFAIL\n"), nil)
	c.wantRefused(err, "red-report")
	engEqual(t, "argv", c.lastRun().Argv, []string{"make", "test"})
}

func TestEngGoRedACommandThatAlreadyHasTheFlagIsNotChanged(t *testing.T) {
	t.Parallel()
	c := newEng(t, engOpts{
		tiers: `{"unit":{"command":["go","-C","factory","test","-json","./..."],"globs":["**/*_test.go"]}}`,
		over:  map[string]any{"test_report": "go-json", "assertion_pattern": engGoAssertion},
	})
	c.mustAnalyze()
	if _, err := c.goRed(engGoFailing(engOneFailing()), nil); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "argv", c.lastRun().Argv, []string{"go", "-C", "factory", "test", "-json", "./..."})
}

func TestEngGoRedATextReportKeepsTheCommandAsItIs(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, map[string]any{"test_report": "text", "not_red_pattern": nil, "failure_count_pattern": `(?m)^FAIL\s+(\d+)\b`})
	text := "--- FAIL: TestAdd (0.00s)\n    add_test.go:8: Add(1, 2) = 0, want 3\nFAIL\nFAIL\t" + engGoPkg + "\t0.003s\n"
	_, err := c.goRed(engGoFailing(text), nil)
	c.wantRefused(err, "red-count")
	engEqual(t, "argv", c.lastRun().Argv, []string{"go", "test", "-count=1", "./..."})
	engContains(t, "message", c.message(), "failure_count_pattern gave no match")
}

func TestEngGoRedATextReportWithoutAFailureCountPatternAcceptsTheFailure(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, map[string]any{"test_report": "text", "not_red_pattern": nil})
	text := "--- FAIL: TestAdd (0.00s)\n    add_test.go:8: Add(1, 2) = 0, want 3\nFAIL\n"
	if _, err := c.goRed(engGoFailing(text), nil); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "argv", c.lastRun().Argv, []string{"go", "test", "-count=1", "./..."})
}

func TestEngGoRedATextReportNotRedPatternStillApplies(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, map[string]any{"test_report": "text", "not_red_pattern": `^panic:`})
	text := "    add_test.go:8: Add(1, 2) = 0, want 3\npanic: boom\nFAIL\n"
	_, err := c.goRed(engGoFailing(text), nil)
	c.wantRefused(err, "red-not-red")
}

func TestEngGoGreenRunsThePlainCommandWithoutTheFlag(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	if _, err := c.goRed(engGoFailing(engOneFailing()), nil); err != nil {
		t.Fatal(err)
	}
	c.override = nil
	if _, err := c.eng.Green(patchOf(map[string]string{"add.go": "package add\n\nfunc Add(a, b int) int { return a + b }\n"})); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "green argv", c.lastRun().Argv, []string{"go", "test", "-count=1", "./..."})
}

func TestEngGoRedRecordsTheReconstructedTextAsTheRefusalTail(t *testing.T) {
	t.Parallel()
	c := engGoCase(t, nil)
	_, err := c.goRed(engGoFailing(engOneFailing()), map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	d := engGoCase(t, nil)
	out := engGoLines(engRun("TestAdd"), engOut("TestAdd", engAssertLine("add_test.go", 8)), engOut("TestAdd", "panic: boom\n"), engFail("TestAdd"), engPkgFail())
	_, err = d.goRed(engGoFailing(out), nil)
	d.wantRefused(err, "red-not-red")
	engContains(t, "tail", d.tail(), "panic: boom")
	engNotContains(t, "tail", d.tail(), `"Action"`)
	last := model.Obj(d.tdd["last_error"])
	engEqual(t, "exit_code", model.Int(last["exit_code"]), 1)
}
