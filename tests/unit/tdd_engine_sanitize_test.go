package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

var engSanitizeOutput = strings.Join([]string{
	"FAIL: test_add (tests.test_add.AddTest.test_add)",
	"----------------------------------------------------------------------",
	"Traceback (most recent call last):",
	`  File "/w/tests/test_add.py", line 8, in test_add`,
	"    self.assertEqual(add(1, 2), 3)",
	"AssertionError: 0 != 3",
	"",
	"Ran 1 test in 0.001s",
	"FAILED (failures=1)",
}, "\n")

func engSanitize(t *testing.T, output string, globs, names []string, pattern string) []string {
	t.Helper()
	lines, err := tdd.SanitizeFailure(output, globs, names, pattern)
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestEngSanitizeKeepsTheAssertionLineAndDropsTestPathsAndNames(t *testing.T) {
	t.Parallel()
	lines := engSanitize(t, engSanitizeOutput, []string{"tests/**"}, []string{"test_add"}, "AssertionError")
	engEqual(t, "lines", lines, []string{"AssertionError: 0 != 3"})
}

func TestEngSanitizeKeepsTheLineAfterAnAssertionUnlessItNamesATest(t *testing.T) {
	t.Parallel()
	output := "AssertionError: 1 != 2\nactual: 1\nAssertionError: 3 != 4\nsee tests/test_x.py:3\n"
	lines := engSanitize(t, output, []string{"tests/**"}, nil, "AssertionError")
	engEqual(t, "lines", lines, []string{"AssertionError: 1 != 2", "actual: 1", "AssertionError: 3 != 4"})
}

func TestEngSanitizeDottedModulePathsCountAsTestPaths(t *testing.T) {
	t.Parallel()
	lines := engSanitize(t, "AssertionError: x\ntests.test_add.AddTest failed\n", []string{"tests/**"}, nil, "AssertionError")
	engEqual(t, "lines", lines, []string{"AssertionError: x"})
}

func TestEngSanitizeADottedModulePathNamesATestFileOfTheGlobsExtension(t *testing.T) {
	t.Parallel()
	lines := engSanitize(t, "AssertionError: x\ntests.test_add.AddTest failed\ntests.helpers.Setup failed\n", []string{"**/test_*.py"}, nil, "AssertionError")
	engEqual(t, "lines", lines, []string{"AssertionError: x"})
}

func TestEngSanitizeKeepsNothingWhenNothingMatches(t *testing.T) {
	t.Parallel()
	lines := engSanitize(t, "all fine\n", []string{"tests/**"}, nil, "AssertionError")
	engEqual(t, "lines", lines, []string{})
}

func TestEngSanitizeDropsBlankLinesAfterAnAssertion(t *testing.T) {
	t.Parallel()
	lines := engSanitize(t, "AssertionError: x\n\n\nmore\n", nil, nil, "AssertionError")
	engEqual(t, "lines", lines, []string{"AssertionError: x"})
}

func TestEngSanitizeAssertionPatternIsMatchedPerLine(t *testing.T) {
	t.Parallel()
	lines := engSanitize(t, "noise\nAssertionError: x\nnoise\n", nil, nil, "^AssertionError")
	engEqual(t, "lines", lines, []string{"AssertionError: x", "noise"})
}

func TestEngSanitizeABadPatternIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := tdd.SanitizeFailure("x", nil, nil, "("); err == nil {
		t.Fatal("a pattern that does not compile was accepted")
	}
}

func TestEngSanitizeATestNameHidesOnlyWholeWordMatches(t *testing.T) {
	t.Parallel()
	output := "AssertionError: x\n  test_add failed\nAssertionError: y\n  contest_added ok\n"
	lines := engSanitize(t, output, nil, []string{"test_add"}, "AssertionError")
	engEqual(t, "lines", lines, []string{"AssertionError: x", "AssertionError: y", "  contest_added ok"})
}

func TestEngSanitizeADottedOrColonTestNameIsShortenedToItsLastPart(t *testing.T) {
	t.Parallel()
	output := "AssertionError: x\n  ran test_add now\nAssertionError: y\n  ran AddTest now\nAssertionError: z\n  ran case_one now\n"
	lines := engSanitize(t, output, nil, []string{"tests.test_add.AddTest.test_add", "suite::sub::case_one"}, "AssertionError")
	engEqual(t, "lines", lines, []string{"AssertionError: x", "AssertionError: y", "  ran AddTest now", "AssertionError: z"})
}

// Go outputs: `--- FAIL: TestX` lines and file:line prefixes.

func TestEngSanitizeAGoFailLineHidesWhenItsNameIsATestName(t *testing.T) {
	t.Parallel()
	output := "--- FAIL: TestAdd (0.00s)\n--- FAIL: TestOther (0.00s)\nFAIL\n"
	lines := engSanitize(t, output, []string{"**/*_test.go"}, []string{"TestAdd"}, `^--- FAIL`)
	engEqual(t, "lines", lines, []string{"--- FAIL: TestOther (0.00s)", "FAIL"})
}

func TestEngSanitizeAGoSubtestFailLineHidesWhenItsFullNameIsATestName(t *testing.T) {
	t.Parallel()
	output := "--- FAIL: TestAdd (0.00s)\n    --- FAIL: TestAdd/neg (0.00s)\n"
	lines := engSanitize(t, output, []string{"**/*_test.go"}, []string{"TestAdd/neg"}, `FAIL: `)
	for _, l := range lines {
		engNotContains(t, "kept line", l, "TestAdd/neg")
	}
}

func TestEngSanitizeAGoFailLineOfTheParentTestDoesNotLeakTheNamedSubtest(t *testing.T) {
	t.Parallel()
	// The red role named the subtest; its parent's name is a part of that name and must not reach green.
	output := "--- FAIL: TestAdd (0.00s)\n    --- FAIL: TestAdd/neg (0.00s)\nFAIL\n"
	lines := engSanitize(t, output, []string{"**/*_test.go"}, []string{"TestAdd/neg"}, `FAIL: `)
	for _, l := range lines {
		engNotContains(t, "kept line", l, "TestAdd")
	}
}

func TestEngSanitizeAGoFileAndLinePrefixNamesATestFile(t *testing.T) {
	t.Parallel()
	output := "    add_test.go:8: Add(1, 2) = 0, want 3\nFAIL\nFAIL\texample.com/add\t0.003s\n"
	lines := engSanitize(t, output, []string{"**/*_test.go"}, []string{"TestAdd"}, `^\s+\S+_test\.go:\d+: `)
	for _, l := range lines {
		engNotContains(t, "kept line", l, "add_test.go")
	}
}

func TestEngSanitizeAGoAssertionLineAsAGreenRoleMayReadIt(t *testing.T) {
	t.Parallel()
	// The failing check of a green run is a plain `go test` output. The role must be told what the
	// code did wrong without learning which test, file or line it was.
	c := engGoCase(t, nil)
	if _, err := c.goRed(engGoFailing(engOneFailing()), nil); err != nil {
		t.Fatal(err)
	}
	c.override = engOutcomeFor("unit", engGoFailing("--- FAIL: TestAdd (0.00s)\n    add_test.go:8: Add(1, 2) = -1, want 3\nFAIL\nFAIL\texample.com/add\t0.003s\n"))
	_, err := c.eng.Green(patchOf(map[string]string{"add.go": "package add\n\nfunc Add(a, b int) int { return a - b }\n"}))
	c.wantRefused(err, "tests")
	engNotContains(t, "tail", c.tail(), "TestAdd")
	engNotContains(t, "tail", c.tail(), "add_test.go")
	engContains(t, "tail", c.tail(), "Add(1, 2) = -1, want 3")
}

func TestEngSanitizeFallsBackToTheLastLinesWhenNoAssertionLineMatches(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	c.override = engOutcomeFor("unit", failing("starting\nsegfault in app.py\nsee tests/test_add.py\n"))
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "tests")
	engContains(t, "tail", c.tail(), "segfault in app.py")
	engNotContains(t, "tail", c.tail(), "test_add")
}

func TestEngSanitizeTheFallbackIsTheLastTenNonBlankLines(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	var out strings.Builder
	for i := range 30 {
		out.WriteString("line " + strings.Repeat("x", i%3) + string(rune('A'+i%26)) + "\n\n")
	}
	c.override = engOutcomeFor("unit", failing(out.String()))
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "tests")
	engEqual(t, "tail lines", len(model.StringList(model.Obj(c.tdd["last_error"])["tail"])), 10)
}

func TestEngSanitizeTheTailKeepsAtMostFortyLines(t *testing.T) {
	t.Parallel()
	c, _ := engGreenCase(t)
	var out strings.Builder
	for i := range 100 {
		out.WriteString("AssertionError: case " + strings.Repeat("x", i) + "\nok\n")
	}
	c.override = engOutcomeFor("unit", failing(out.String()))
	_, err := c.eng.Green(c.greenPatch("a + b"))
	c.wantRefused(err, "tests")
	engEqual(t, "tail lines", len(model.StringList(model.Obj(c.tdd["last_error"])["tail"])), 40)
}

func engGoSanitize(t *testing.T, output string, names ...string) []string {
	t.Helper()
	return engSanitize(t, output, []string{"**/*_test.go"}, names, `^\s+\S+_test\.go:\d+(?::\d+)?: `)
}

func TestEngSanitizeAGoAssertionLineKeepsItsMessageWithoutTheLocation(t *testing.T) {
	t.Parallel()
	lines := engGoSanitize(t, "    add_test.go:8: Add(1, 2) = -1, want 3\n", "TestAdd")
	engEqual(t, "lines", lines, []string{"Add(1, 2) = -1, want 3"})
}

func TestEngSanitizeAGoAssertionLineWithAColumnAndADirectory(t *testing.T) {
	t.Parallel()
	lines := engGoSanitize(t, "        pkg/add_test.go:12:5: got 1, want 2\n", "TestAdd")
	engEqual(t, "lines", lines, []string{"got 1, want 2"})
}

func TestEngSanitizeAGoMessageThatNamesATestStaysHidden(t *testing.T) {
	t.Parallel()
	lines := engGoSanitize(t, "    add_test.go:8: TestAdd failed on 3\n", "TestAdd")
	engEqual(t, "lines", lines, []string{})
}

func TestEngSanitizeAGoMessageThatNamesATestFileStaysHidden(t *testing.T) {
	t.Parallel()
	lines := engGoSanitize(t, "    add_test.go:8: see also other_test.go:20 for the setup\n", "TestAdd")
	engEqual(t, "lines", lines, []string{})
}

func TestEngSanitizeOnlyAnAssertionLineIsStrippedTheLineAfterItIsHiddenWhole(t *testing.T) {
	t.Parallel()
	output := "    add_test.go:8: Add(1, 2) = -1, want 3\n    add_test.go:9: second location\nFAIL\n"
	lines := engSanitize(t, output, []string{"**/*_test.go"}, []string{"TestAdd"}, `^\s+\S+_test\.go:8: `)
	engEqual(t, "lines", lines, []string{"Add(1, 2) = -1, want 3"})
}

func TestEngSanitizeAColonPrefixThatIsNoTestFileIsNotStripped(t *testing.T) {
	t.Parallel()
	// The location names a production file; the line only hides because it names a test.
	lines := engSanitize(t, "AssertionError: add.go:8: TestAdd broke\n", []string{"**/*_test.go"}, []string{"TestAdd"}, "AssertionError")
	engEqual(t, "lines", lines, []string{})
}
