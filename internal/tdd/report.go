package tdd

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func WithJSON(argv []string) (out []string, ok bool) {
	at, ok := runner.GoTestIndex(argv)
	if !ok {
		return argv, false
	}
	for _, a := range argv[at+1:] {
		if a == "-json" {
			return argv, true
		}
	}
	out = append(out, argv[:at+1]...)
	out = append(out, "-json")
	return append(out, argv[at+1:]...), true
}

func GoJSONRun(report string, argv []string) bool {
	out, ok := WithJSON(argv)
	return report == "go-json" && ok && len(out) == len(argv)
}

type goReport struct {
	Text     string
	FailText string
	Events   int
	Failed   []string
}

type goEvent struct {
	Action  string
	Test    string
	Output  string
	Elapsed float64
}

func ParseGoJSON(output string) goReport {
	var report goReport
	var text strings.Builder
	failed := map[string]bool{}
	type piece struct{ test, text string }
	var pieces []piece
	for _, line := range strings.Split(output, "\n") {
		var ev goEvent
		if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &ev) == nil && ev.Action != "" {
			report.Events++
			text.WriteString(ev.Output)
			pieces = append(pieces, piece{ev.Test, ev.Output})
			if ev.Action == "fail" && ev.Test != "" {
				failed[ev.Test] = true
			}
			continue
		}
		if line != "" {
			text.WriteString(line + "\n")
			pieces = append(pieces, piece{"", line + "\n"})
		}
	}
	report.Text = text.String()
	var failText strings.Builder
	for _, p := range pieces {
		if p.test == "" || failed[p.test] {
			failText.WriteString(p.text)
		}
	}
	report.FailText = failText.String()
	for name := range failed {
		leaf := true
		for other := range failed {
			if strings.HasPrefix(other, name+"/") {
				leaf = false
				break
			}
		}
		if leaf {
			report.Failed = append(report.Failed, name)
		}
	}
	sort.Strings(report.Failed)
	return report
}

type redProblem struct{ check, message string }

func checkRed(tdd map[string]any, args map[string]any, tier string, out Outcome, addsItems bool) (*redProblem, string, error) {
	output := out.Output
	switch {
	case out.BuildFailed:
		return &redProblem{"red-build", fmt.Sprintf("test_build_command failed (exit %d), so the tests did not run; "+
			"a red test must build, then fail at its assertion", out.ExitCode)}, output, nil
	case out.Slow:
		return &redProblem{"red-slow", fmt.Sprintf("the %s tier ran past its limit of %ds (%s); a test that "+
			"needs that long does not belong in this tier", tier, limitS(tier), tookText(out))}, output, nil
	case out.TimedOut:
		return &redProblem{"red-timeout", "the test command timed out; a red test fails fast"}, output, nil
	case out.ExitCode == 0:
		if addsItems {
			return &redProblem{"red-tautology", "tautology: the new test passes against the current " +
				"production code, which already handles this case; the test proves " +
				"nothing. Call no_cheat_left if no other case fails unaided"}, output, nil
		}
		return &redProblem{"red-tautology", "tautology: the new test passes, so it proves nothing; " +
			"a proper red fails at its assertion"}, output, nil
	}
	var report goReport
	var vitest vitestReport
	kind := model.Str(tdd["test_report"])
	switch kind {
	case "go-json":
		report = ParseGoJSON(output)
		if report.Events == 0 {
			return &redProblem{"red-report", "test_report is go-json but the output holds no `go test -json` events; " +
				"the tier command must be `go test`, so the core can ask for them"}, output, nil
		}
		output = report.Text
	case "vitest-json":
		vitest = ParseVitestJSON(output)
		if !vitest.Found {
			return &redProblem{"red-report", "test_report is vitest-json but the output holds no Vitest JSON report; " +
				"the tier command must be `vp test` or `vitest`, so the core can ask for one " +
				"(--reporter=json --outputFile=/dev/stdout)"}, output, nil
		}
		output = vitest.Text
		if len(vitest.Unloaded) > 0 {
			return &redProblem{"red-not-red", "a test file did not run, so its tests never failed at an assertion: " +
				strings.Join(vitest.Unloaded, "; ")}, output, nil
		}
	}
	if p := model.Str(tdd["not_red_pattern"]); p != "" {
		re, err := pattern(p)
		if err != nil {
			return nil, output, err
		}
		if re.MatchString(output) {
			return &redProblem{"red-not-red", fmt.Sprintf("the output matches not_red_pattern /%s/: a panic or a build "+
				"failure is not a proper red", p)}, output, nil
		}
	}
	if kind == "vitest-json" && len(vitest.Failed) != 1 {
		return &redProblem{"red-count", fmt.Sprintf("exactly one test must fail; the run reports %d failing tests (%s)",
			len(vitest.Failed), joinFailed(vitest.Failed))}, output, nil
	}
	assertion := model.Str(tdd["assertion_pattern"])
	re, err := pattern(assertion)
	if err != nil {
		return nil, output, err
	}
	if !re.MatchString(output) {
		hint := ""
		if !addsItems {
			hint = fmt.Sprintf("; if the code under test does not exist yet, add the smallest stub "+
				"(at most %d lines outside the tests) so the test fails at its assertion", model.Int(tdd["red_stub_max_lines"]))
		}
		return &redProblem{"red-assertion", fmt.Sprintf("the failure does not match assertion_pattern /%s/: an exception, "+
			"compile or import error is not a proper red%s", assertion, hint)}, output, nil
	}
	base := path.Base(model.Str(args["test_file"]))
	line := model.Int(args["last_assertion_line"])
	if kind == "vitest-json" {
		if failed := vitest.Failed[0]; path.Base(failed.File) != base || failed.Line != line {
			shown := "no line inside " + path.Base(failed.File)
			if failed.Line > 0 {
				shown = fmt.Sprintf("%s:%d", path.Base(failed.File), failed.Line)
			}
			return &redProblem{"red-location", fmt.Sprintf("the report shows the failure at %s, not at %s:%d; "+
				"the test must fail at its last assertion", shown, base, line)}, output, nil
		}
	} else {
		where, err := regexp.Compile(fmt.Sprintf(`%s(?::|["']?,\s*line\s+)%d(?:\D|$)`, regexp.QuoteMeta(base), line))
		if err != nil {
			return nil, output, err
		}
		if !where.MatchString(output) {
			return &redProblem{"red-location", fmt.Sprintf("the output never shows a failure at %s:%d; "+
				"the test must fail at its last assertion", base, line)}, output, nil
		}
	}
	switch kind {
	case "go-json":
		if len(report.Failed) != 1 {
			return &redProblem{"red-count", fmt.Sprintf("exactly one test must fail; the run reports %d failing tests (%s)",
				len(report.Failed), strings.Join(report.Failed, ", "))}, output, nil
		}
	case "vitest-json":
	default:
		if p := model.Str(tdd["failure_count_pattern"]); p != "" {
			re, err := pattern(p)
			if err != nil {
				return nil, output, err
			}
			match := re.FindStringSubmatch(output)
			if len(match) < 2 || match[1] != "1" {
				found := "no match"
				if len(match) >= 2 {
					found = match[1]
				}
				return &redProblem{"red-count", "exactly one test must fail; failure_count_pattern gave " + found}, output, nil
			}
		}
	}
	return nil, output, nil
}

func tookText(o Outcome) string {
	if o.TimedOut {
		return "it was killed at the limit"
	}
	return fmt.Sprintf("it took %.1fs", o.DurationS)
}

var testLineRe = regexp.MustCompile(`--- (?:PASS|FAIL): (\S+) \((\d+(?:\.\d+)?)s\)`)

func SlowestTests(output string, n int) []map[string]any {
	seen := map[string]float64{}
	for _, line := range strings.Split(output, "\n") {
		var ev goEvent
		if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &ev) == nil && ev.Test != "" && ev.Elapsed > 0 &&
			(ev.Action == "pass" || ev.Action == "fail") {
			seen[ev.Test] = ev.Elapsed
			continue
		}
		if m := testLineRe.FindStringSubmatch(line); m != nil {
			elapsed, _ := strconv.ParseFloat(m[2], 64)
			seen[m[1]] = elapsed
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if seen[names[i]] != seen[names[j]] {
			return seen[names[i]] > seen[names[j]]
		}
		return names[i] < names[j]
	})
	slow := []map[string]any{}
	for _, name := range names[:min(n, len(names))] {
		slow = append(slow, map[string]any{"test": name, "elapsed_s": seen[name]})
	}
	return slow
}
