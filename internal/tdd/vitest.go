package tdd

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// vitestReporterFlags are what the core adds to a Vitest command to get the JSON report on
// stdout. Vitest 5 writes the reporter's output to a file under the project when it is given
// no --outputFile, and prints only the file's name; /dev/stdout makes the report part of the
// run's output, where the core reads it as it reads `go test -json`.
var vitestReporterFlags = []string{"--reporter=json", "--outputFile=/dev/stdout"}

// isVitest says a command runs Vitest: `vitest ...`, `vp test ...` (Vite+), or one of those
// behind `npx`, `bunx` or `pnpx`.
func isVitest(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	first := func(want string) bool {
		for _, a := range argv[1:] {
			if !strings.HasPrefix(a, "-") {
				return a == want
			}
		}
		return false
	}
	switch path.Base(argv[0]) {
	case "vitest":
		return true
	case "vp", "vite-plus":
		return first("test")
	case "npx", "bunx", "pnpx":
		return first("vitest")
	}
	return false
}

// WithVitestJSON adds --reporter=json and --outputFile=/dev/stdout to a Vitest command, each
// unless the command already sets that flag. They go before a `--`, or at the end. ok is
// false for a command that does not run Vitest, which is then run as it is.
func WithVitestJSON(argv []string) (out []string, ok bool) {
	if !isVitest(argv) {
		return argv, false
	}
	var flags []string
	for _, flag := range vitestReporterFlags {
		name := flag[:strings.IndexByte(flag, '=')]
		if !slices.ContainsFunc(argv, func(a string) bool { return a == name || strings.HasPrefix(a, name+"=") }) {
			flags = append(flags, flag)
		}
	}
	at := slices.Index(argv, "--")
	if at < 0 {
		at = len(argv)
	}
	out = append(out, argv[:at]...)
	out = append(out, flags...)
	return append(out, argv[at:]...), true
}

// withReport asks the tier command for the structured report the profile's test_report names.
func withReport(kind string, argv []string) []string {
	switch kind {
	case "go-json":
		out, _ := WithJSON(argv)
		return out
	case "vitest-json":
		out, _ := WithVitestJSON(argv)
		return out
	}
	return argv
}

// vitestFailure is one failed test: the test file, the test's full name and where in the file
// it failed (0 when the report names no line inside the file).
type vitestFailure struct {
	File, Name string
	Line       int
}

func (f vitestFailure) String() string { return path.Base(f.File) + " > " + f.Name }

// vitestReport is a Vitest JSON report read from a run's output.
type vitestReport struct {
	// Found is true when the output holds a report.
	Found bool
	// Text is what the other red checks read: each failure's messages and stack, and each
	// suite that did not run, with the color codes removed. It names no test that passed.
	Text string
	// Failed are the assertion results with status failed.
	Failed []vitestFailure
	// Unloaded are the test files that failed without a failed test: a syntax error, a
	// missing import, a throwing setup. Such a run never reached its tests.
	Unloaded []string
}

type vitestJSON struct {
	TestResults []struct {
		Name             string `json:"name"`
		Status           string `json:"status"`
		Message          string `json:"message"`
		AssertionResults []struct {
			FullName        string   `json:"fullName"`
			Status          string   `json:"status"`
			FailureMessages []string `json:"failureMessages"`
			Location        *struct {
				Line int `json:"line"`
			} `json:"location"`
		} `json:"assertionResults"`
	} `json:"testResults"`
}

// vitestStart finds the report in the run's output: Vitest's report is the one JSON object
// that begins with its first counter.
var vitestStart = regexp.MustCompile(`\{\s*"numTotalTestSuites"`)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// ParseVitestJSON reads the report `vitest --reporter=json` printed. Text around the report
// (a banner, a warning) is ignored; output with no report gives Found false.
func ParseVitestJSON(output string) vitestReport {
	at := vitestStart.FindStringIndex(output)
	if at == nil {
		return vitestReport{}
	}
	var doc vitestJSON
	if err := json.NewDecoder(strings.NewReader(output[at[0]:])).Decode(&doc); err != nil {
		return vitestReport{}
	}
	report := vitestReport{Found: true}
	var text strings.Builder
	for _, file := range doc.TestResults {
		failed := 0
		for _, a := range file.AssertionResults {
			if a.Status != "failed" {
				continue
			}
			failed++
			f := vitestFailure{File: file.Name, Name: a.FullName}
			if a.Location != nil {
				f.Line = a.Location.Line
			}
			if f.Line == 0 {
				f.Line = stackLine(file.Name, a.FailureMessages)
			}
			report.Failed = append(report.Failed, f)
			fmt.Fprintf(&text, "FAIL %s > %s\n", file.Name, a.FullName)
			for _, m := range a.FailureMessages {
				text.WriteString(m + "\n")
			}
		}
		if file.Status == "failed" && failed == 0 {
			message := ansiRe.ReplaceAllString(file.Message, "")
			report.Unloaded = append(report.Unloaded, file.Name+": "+firstLine(message))
			fmt.Fprintf(&text, "FAIL %s (the suite failed to run)\n%s\n", file.Name, message)
		}
	}
	report.Text = text.String()
	return report
}

// stackLine is the line of the first stack frame inside the test file, 0 when there is none.
// Vitest maps frames back to the source, so the line is the one in the .ts file.
func stackLine(file string, messages []string) int {
	frame := regexp.MustCompile(`(?:^|[\s(/\\])` + regexp.QuoteMeta(path.Base(file)) + `:(\d+):\d+`)
	for _, m := range messages {
		if match := frame.FindStringSubmatch(m); match != nil {
			var line int
			_, _ = fmt.Sscan(match[1], &line)
			return line
		}
	}
	return 0
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

func joinFailed(failed []vitestFailure) string {
	names := make([]string, len(failed))
	for i, f := range failed {
		names[i] = f.String()
	}
	return strings.Join(names, ", ")
}
