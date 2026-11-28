package tdd

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// pattern compiles a profile pattern so that ^ and $ match at every line: a pattern
// such as `^panic:` means a line that starts so, not the start of the whole output.
func pattern(p string) (*regexp.Regexp, error) { return regexp.Compile("(?m)" + p) }

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// hasWord is true when line holds word with no word character (or one of extra) on either side.
func hasWord(line, word string, extra ...rune) bool {
	if word == "" {
		return false
	}
	edge := func(r rune) bool {
		if isWord(r) {
			return true
		}
		for _, x := range extra {
			if r == x {
				return true
			}
		}
		return false
	}
	for from := 0; from <= len(line); {
		at := strings.Index(line[from:], word)
		if at < 0 {
			return false
		}
		start, end := from+at, from+at+len(word)
		before, after := []rune(line[:start]), []rune(line[end:])
		if (len(before) == 0 || !edge(before[len(before)-1])) && (len(after) == 0 || !edge(after[0])) {
			return true
		}
		from = start + 1
	}
	return false
}

func shortTestName(name string) string {
	name = strings.ReplaceAll(name, "::", ".")
	return name[strings.LastIndex(name, ".")+1:]
}

func namesTest(name, line string) bool { return hasWord(line, shortTestName(name)) }

var tokenRe = regexp.MustCompile(`[\w.\-/\\]+`)

func namesTestPath(line string, testGlobs []string) bool {
	for _, token := range tokenRe.FindAllString(line, -1) {
		parts := strings.Split(strings.ReplaceAll(token, "\\", "/"), "/")
		for i := range parts {
			if globs.Match(strings.Join(parts[i:], "/"), testGlobs) {
				return true
			}
		}
		dotted := strings.Split(token, ".")
		for start := range dotted {
			for end := start + 1; end <= len(dotted); end++ {
				if globs.Match(strings.Join(dotted[start:end], "/")+".py", testGlobs) {
					return true
				}
			}
		}
	}
	return false
}

func hidesTests(line string, testGlobs, testNames []string) bool {
	if namesTestPath(line, testGlobs) {
		return true
	}
	for _, n := range testNames {
		if namesTest(n, line) {
			return true
		}
		// a subtest's parent (`TestA` of `TestA/case`) is named in the run's own lines too
		for i := strings.LastIndex(n, "/"); i > 0; i = strings.LastIndex(n[:i], "/") {
			if namesTest(n[:i], line) {
				return true
			}
		}
	}
	return false
}

var locationRe = regexp.MustCompile(`^\s*([^\s:]+):\d+(?::\d+)?:\s+(.*\S.*)$`)

// stripTestLocation drops a leading `<test file>:<line>: ` from a line; ok is false when the line has none.
func stripTestLocation(line string, testGlobs []string) (string, bool) {
	m := locationRe.FindStringSubmatch(line)
	if m == nil || !namesTestPath(m[1], testGlobs) {
		return "", false
	}
	return m[2], true
}

// SanitizeFailure is the lines of a failing test run a blind role may see: every line
// matching assertionPattern and the line after it, minus any line that names a test
// path (matching testGlobs) or a test name.
func SanitizeFailure(output string, testGlobs, testNames []string, assertionPattern string) ([]string, error) {
	re, err := pattern(assertionPattern)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(output, "\n")
	if strings.HasSuffix(output, "\n") {
		lines = lines[:len(lines)-1]
	}
	keep := map[int]bool{}
	for i, line := range lines {
		if re.MatchString(line) {
			keep[i], keep[i+1] = true, true
		}
	}
	indexes := make([]int, 0, len(keep))
	for i := range keep {
		indexes = append(indexes, i)
	}
	sort.Ints(indexes)
	out := []string{}
	for _, i := range indexes {
		if i >= len(lines) || strings.TrimSpace(lines[i]) == "" {
			continue
		}
		line := lines[i]
		if hidesTests(line, testGlobs, testNames) {
			// An assertion line may lead with where it failed (`add_test.go:8: Add(1, 2) = -1, want 3`):
			// the message is what the role needs, the location is what it must not see.
			stripped, ok := stripTestLocation(line, testGlobs)
			if !re.MatchString(line) || !ok || hidesTests(stripped, testGlobs, testNames) {
				continue
			}
			line = stripped
		}
		out = append(out, line)
	}
	return out, nil
}

func testNames(tdd map[string]any) []string {
	var names []string
	for _, i := range model.List(tdd["items"]) {
		if n := model.Str(model.Obj(i)["test_name"]); n != "" {
			names = append(names, n)
		}
	}
	if n := model.Str(model.Obj(tdd["red"])["test_name"]); n != "" {
		names = append(names, n)
	}
	return names
}

func nonBlank(lines []string) []string {
	var out []string
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

func splitLines(output string) []string {
	if output == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(output, "\n"), "\n")
}

// failureLines are the lines of a failing run a blind role may see.
func failureLines(output string, tdd map[string]any) ([]string, error) {
	names, testGlobs := testNames(tdd), TestGlobs(tdd)
	lines, err := SanitizeFailure(output, testGlobs, names, model.Str(tdd["assertion_pattern"]))
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		fallback := nonBlank(splitLines(output))
		fallback = fallback[max(0, len(fallback)-FallbackLines):]
		for _, l := range fallback {
			if !hidesTests(l, testGlobs, names) {
				lines = append(lines, l)
			}
		}
	}
	return lines[:min(len(lines), FailureLines)], nil
}

// productionLines are the last lines of a run that name no test file.
func productionLines(output string, testGlobs []string) []string {
	var lines []string
	for _, l := range splitLines(output) {
		if strings.TrimSpace(l) != "" && !namesTestPath(l, testGlobs) {
			lines = append(lines, l)
		}
	}
	if lines == nil {
		return []string{}
	}
	return lines[max(0, len(lines)-FailureLines):]
}
