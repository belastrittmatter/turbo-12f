package unit

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

func vitestFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "vitest", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestVitestOneFailingAssertionIsOneFailureWithItsFileAndLine(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"one-failure", "vp-one-failure"} {
		report := tdd.ParseVitestJSON(vitestFixture(t, name))
		if !report.Found || len(report.Unloaded) != 0 || len(report.Failed) != 1 {
			t.Fatalf("%s: %+v", name, report)
		}
		f := report.Failed[0]
		engEqual(t, name+" test", f.Name, "adds negatives")
		engEqual(t, name+" file", filepath.Base(f.File), "one-failure.test.ts")
		engEqual(t, name+" line", f.Line, 9)
		engContains(t, name+" text", report.Text, "AssertionError: expected -2 to be +0")
		engNotContains(t, name+" text", report.Text, "adds\n")
	}
}

func TestVitestTwoFailuresAreTwoFailures(t *testing.T) {
	t.Parallel()
	report := tdd.ParseVitestJSON(vitestFixture(t, "two-failures"))
	if len(report.Failed) != 2 {
		t.Fatalf("%+v", report)
	}
	engEqual(t, "lines", []int{report.Failed[0].Line, report.Failed[1].Line}, []int{5, 9})
}

func TestVitestATableWithOneFailingCaseIsOneFailureNamedAfterTheCase(t *testing.T) {
	t.Parallel()
	report := tdd.ParseVitestJSON(vitestFixture(t, "table-one-failing-case"))
	if len(report.Failed) != 1 {
		t.Fatalf("%+v", report)
	}
	engEqual(t, "test", report.Failed[0].Name, "add(2, 2) = 5")
	engEqual(t, "line", report.Failed[0].Line, 9)
}

func TestVitestASuiteThatFailedToLoadFailsNoTest(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"syntax-error": "syntax-error.test.ts: Transform failed", "missing-import": "Cannot find module './does-not-exist'"} {
		report := tdd.ParseVitestJSON(vitestFixture(t, name))
		if !report.Found || len(report.Failed) != 0 || len(report.Unloaded) != 1 {
			t.Fatalf("%s: %+v", name, report)
		}
		engContains(t, name+" unloaded", report.Unloaded[0], want)
		engNotContains(t, name+" text", report.Text, "\x1b[")
	}
}

func TestVitestAThrownErrorIsAFailureWithItsOwnMessage(t *testing.T) {
	t.Parallel()
	report := tdd.ParseVitestJSON(vitestFixture(t, "thrown-error"))
	if len(report.Failed) != 1 || report.Failed[0].Line != 4 {
		t.Fatalf("%+v", report)
	}
	engContains(t, "text", report.Text, "Error: boom")
	engNotContains(t, "text", report.Text, "AssertionError")
}

func TestVitestAPassingRunHasNoFailureAndNoUnloadedSuite(t *testing.T) {
	t.Parallel()
	report := tdd.ParseVitestJSON(vitestFixture(t, "passing"))
	if !report.Found || len(report.Failed) != 0 || len(report.Unloaded) != 0 || report.Text != "" {
		t.Fatalf("%+v", report)
	}
}

func TestVitestTheReportIsFoundAmongOtherOutput(t *testing.T) {
	t.Parallel()
	out := "banner line\n" + vitestFixture(t, "one-failure") + "JSON report written to /dev/stdout\n"
	if report := tdd.ParseVitestJSON(out); !report.Found || len(report.Failed) != 1 {
		t.Errorf("%+v", report)
	}
	for _, text := range []string{"", "FAIL  src/a.test.ts\n", "JSON report written to .vitest/json/output.json\n", `{"numTotalTestSuites": 1, `} {
		if report := tdd.ParseVitestJSON(text); report.Found {
			t.Errorf("%q: found a report in output that holds none", text)
		}
	}
}

// Vitest reports an assertion's `location` when includeTaskLocation is on; it wins over the stack.
func TestVitestAReportedLocationWinsOverTheStack(t *testing.T) {
	t.Parallel()
	doc := `{"numTotalTestSuites":1,"testResults":[{"name":"/p/a.test.ts","status":"failed","message":"","assertionResults":[` +
		`{"fullName":"x","status":"failed","location":{"line":42,"column":3},"failureMessages":["AssertionError: no\n    at /p/a.test.ts:7:1"]}]}]}`
	report := tdd.ParseVitestJSON(doc)
	if len(report.Failed) != 1 {
		t.Fatalf("%+v", report)
	}
	engEqual(t, "line", report.Failed[0].Line, 42)
}

func TestVitestCommandsGetTheReporterFlagsOnlyWhereTheyAreMissing(t *testing.T) {
	t.Parallel()
	flags := []string{"--reporter=json", "--outputFile=/dev/stdout"}
	for _, c := range []struct {
		name string
		argv []string
		want []string
		ok   bool
	}{
		{"vp test", []string{"vp", "test", "run"}, append([]string{"vp", "test", "run"}, flags...), true},
		{"vp with a flag first", []string{"/bin/vp", "--silent", "test"}, append([]string{"/bin/vp", "--silent", "test"}, flags...), true},
		{"vitest", []string{"vitest", "run", "src/a.test.ts"}, append([]string{"vitest", "run", "src/a.test.ts"}, flags...), true},
		{"npx vitest before --", []string{"npx", "vitest", "run", "--", "a"}, append(append([]string{"npx", "vitest", "run"}, flags...), "--", "a"), true},
		{"a reporter already chosen", []string{"vitest", "--reporter=json"}, []string{"vitest", "--reporter=json", "--outputFile=/dev/stdout"}, true},
		{"an output file already chosen", []string{"vitest", "--outputFile=r.json"}, []string{"vitest", "--outputFile=r.json", "--reporter=json"}, true},
		{"both chosen", []string{"vitest", "--reporter=json", "--outputFile=/dev/stdout"}, []string{"vitest", "--reporter=json", "--outputFile=/dev/stdout"}, true},
		{"vp build", []string{"vp", "build"}, []string{"vp", "build"}, false},
		{"vp run test", []string{"vp", "run", "test"}, []string{"vp", "run", "test"}, false},
		{"go test", []string{"go", "test", "./..."}, []string{"go", "test", "./..."}, false},
		{"empty", nil, nil, false},
	} {
		got, ok := tdd.WithVitestJSON(c.argv)
		engEqual(t, c.name+" argv", got, c.want)
		engEqual(t, c.name+" ok", ok, c.ok)
	}
}

// Red in vitest-json mode.

const (
	engVitestAssertion = `AssertionError`
	engVitestTier      = `{"unit":{"command":["vp","test","run"],"globs":["**/*.test.ts"]}}`
)

func engVitestCase(t *testing.T, over map[string]any) *engCase {
	t.Helper()
	merged := map[string]any{"test_report": "vitest-json", "assertion_pattern": engVitestAssertion, "failure_count_pattern": nil,
		"not_red_pattern": nil}
	maps.Copy(merged, over)
	c := newEng(t, engOpts{
		tiers: engVitestTier,
		files: map[string]string{"package.json": "{}\n", "src/math.ts": "export const add = (a: number, b: number): number => 0;\n"},
		over:  merged,
	})
	c.mustAnalyze()
	return c
}

// vitestRed writes the test file and calls red with the unit run observing out. The failing
// assertion is at line `line` of file (src/<file>).
func (c *engCase) vitestRed(out tdd.Outcome, file string, line int, extra map[string]any) (string, error) {
	c.override = engOutcomeFor("unit", out)
	c.w.write("src/"+file, "import { test } from \"vitest\";\n")
	args := map[string]any{"test_file": "src/" + file, "test_name": "adds", "last_assertion_line": line}
	maps.Copy(args, extra)
	return c.eng.Red(c.redArgs("T1", args))
}

func engVitestFailing(t *testing.T, fixture string) tdd.Outcome {
	t.Helper()
	return tdd.Outcome{ExitCode: 1, Output: vitestFixture(t, fixture), DurationS: 0.4}
}

func TestEngVitestRedAddsTheReporterFlagsAndAcceptsOneFailingTest(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, nil)
	if _, err := c.vitestRed(engVitestFailing(t, "one-failure"), "one-failure.test.ts", 9, nil); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "argv", c.lastRun().Argv, []string{"vp", "test", "run", "--reporter=json", "--outputFile=/dev/stdout"})
	engEqual(t, "step", c.step(), "green")
	engEqual(t, "tier record is untouched", c.tierArgv("unit"), []string{"vp", "test", "run"})
}

func TestEngVitestRedATableWithOneFailingCaseIsOneFailure(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, nil)
	if _, err := c.vitestRed(engVitestFailing(t, "table-one-failing-case"), "table.test.ts", 9, nil); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "step", c.step(), "green")
}

func TestEngVitestRedTwoFailuresAreRefused(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, nil)
	_, err := c.vitestRed(engVitestFailing(t, "two-failures"), "two-failures.test.ts", 9, nil)
	c.wantRefused(err, "red-count")
	engContains(t, "message", c.message(), "the run reports 2 failing tests (two-failures.test.ts > adds zero, two-failures.test.ts > adds ones)")
	engEqual(t, "step", c.step(), "red")
}

func TestEngVitestRedASuiteThatFailedToLoadIsNotRed(t *testing.T) {
	t.Parallel()
	for name, file := range map[string]string{"syntax-error": "syntax-error.test.ts", "missing-import": "missing-import.test.ts"} {
		c := engVitestCase(t, nil)
		_, err := c.vitestRed(engVitestFailing(t, name), file, 4, nil)
		c.wantRefused(err, "red-not-red")
		engContains(t, name+" message", c.message(), file)
	}
}

func TestEngVitestRedAThrownErrorIsNotAnAssertion(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, nil)
	_, err := c.vitestRed(engVitestFailing(t, "thrown-error"), "thrown.test.ts", 4, nil)
	c.wantRefused(err, "red-assertion")
}

func TestEngVitestRedAPassingRunIsATautology(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, nil)
	_, err := c.vitestRed(tdd.Outcome{ExitCode: 0, Output: vitestFixture(t, "passing")}, "passing.test.ts", 5, nil)
	c.wantRefused(err, "red-tautology")
}

func TestEngVitestRedTheFailureMustBeAtTheLastAssertionOfTheTestFile(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, nil)
	_, err := c.vitestRed(engVitestFailing(t, "one-failure"), "one-failure.test.ts", 7, nil)
	c.wantRefused(err, "red-location")
	engContains(t, "message", c.message(), "the report shows the failure at one-failure.test.ts:9, not at one-failure.test.ts:7")

	d := engVitestCase(t, nil)
	_, err = d.vitestRed(engVitestFailing(t, "one-failure"), "other.test.ts", 9, nil)
	d.wantRefused(err, "red-location")
	engContains(t, "message", d.message(), "not at other.test.ts:9")
}

func TestEngVitestRedOutputWithNoReportIsAReportError(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, nil)
	_, err := c.vitestRed(tdd.Outcome{ExitCode: 1, Output: "FAIL src/a.test.ts\nAssertionError: x\n    at a.test.ts:9:1\n"}, "a.test.ts", 9, nil)
	c.wantRefused(err, "red-report")
	engContains(t, "message", c.message(), "--reporter=json --outputFile=/dev/stdout")
}

func TestEngVitestRedNotRedPatternAppliesToTheFailureText(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, map[string]any{"not_red_pattern": `Object\.is equality`})
	_, err := c.vitestRed(engVitestFailing(t, "one-failure"), "one-failure.test.ts", 9, nil)
	c.wantRefused(err, "red-not-red")
}

func TestEngVitestRedTheFailureCountPatternIsNotUsed(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, map[string]any{"failure_count_pattern": `NO SUCH (\d+)`})
	if _, err := c.vitestRed(engVitestFailing(t, "one-failure"), "one-failure.test.ts", 9, nil); err != nil {
		t.Fatalf("vitest-json counts failing tests itself: %v", err)
	}
}

func TestEngVitestGreenRunsThePlainCommandWithoutTheFlags(t *testing.T) {
	t.Parallel()
	c := engVitestCase(t, nil)
	if _, err := c.vitestRed(engVitestFailing(t, "one-failure"), "one-failure.test.ts", 9, nil); err != nil {
		t.Fatal(err)
	}
	c.override = nil
	if _, err := c.eng.Green(patchOf(map[string]string{"src/math.ts": "export const add = (a: number, b: number): number => a + b;\n"})); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "green argv", c.lastRun().Argv, []string{"vp", "test", "run"})
	if strings.Contains(strings.Join(c.lastRun().Argv, " "), "reporter") {
		t.Error("green asked for the JSON report")
	}
}

func TestVitestSkippedAndTodoTestsAreNotFailures(t *testing.T) {
	t.Parallel()
	report := tdd.ParseVitestJSON(vitestFixture(t, "skipped-and-todo"))
	if len(report.Failed) != 1 || report.Failed[0].Name != "adds" || len(report.Unloaded) != 0 {
		t.Fatalf("%+v", report)
	}
	engNotContains(t, "text", report.Text, "skipped on purpose")
	engNotContains(t, "text", report.Text, "not written yet")
}

func TestFailureTextIsTheFailingTestsOwnTextForAStructuredReport(t *testing.T) {
	t.Parallel()
	vitest := vitestFixture(t, "one-failure")
	text := tdd.FailureText("vitest-json", vitest)
	engContains(t, "vitest text", text, "AssertionError: expected -2 to be +0")
	engNotContains(t, "vitest text", text, "numTotalTestSuites")
	engEqual(t, "vitest output with no report", tdd.FailureText("vitest-json", "boom\n"), "boom\n")
	engEqual(t, "a text report", tdd.FailureText("text", vitest), vitest)
	goText := tdd.FailureText("go-json", engOneFailing())
	engContains(t, "go text", goText, "add_test.go:8")
	engNotContains(t, "go text", goText, `"Action"`)
}
