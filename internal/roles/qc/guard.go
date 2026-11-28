package qc

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var (
	skipPattern = regexp.MustCompile(`\b(?:it|test|describe|suite)\.(?:skip|skipIf|only|todo|fails)\b|(?:^|[^.\w$])(?:xit|xtest|xdescribe|fit|fdescribe)(?:\.each)?\s*[(` + "`" + `]|\bt\.Skip(?:Now|f)?\(|@\s*pytest\.mark\.(?:skip|skipif|xfail)\b|\bpytest\.skip\s*\(|@\s*unittest\.skip(?:If|Unless)?\b|\bself\.skipTest\s*\(|#\[\s*ignore\s*(?:\]|=)`)
	jsCaseName  = regexp.MustCompile("\\b(?:it|test)(?:\\.\\w+)*(?:\\((?:[^()]|\\([^()]*\\))*\\))*\\(\\s*(?:\"((?:\\\\.|[^\"\\\\])*)\"|'((?:\\\\.|[^'\\\\])*)'|`([^`]*)`)")
	goCaseName  = regexp.MustCompile(`(?m)^func (Test\w+)\(|\bt\.Run\("([^"]*)"`)
	pyCaseName  = regexp.MustCompile(`(?m)^[ \t]*(?:async[ \t]+)?def[ \t]+(test_\w+)\s*(?:\[[^\]]*\]\s*)?\(`)
)

func TestCases(file, text string) []string {
	var names []string
	switch path.Ext(file) {
	case ".go":
		for _, m := range goCaseName.FindAllStringSubmatch(text, -1) {
			names = append(names, m[1]+m[2])
		}
		return names
	case ".py":
		for _, m := range pyCaseName.FindAllStringSubmatch(text, -1) {
			names = append(names, m[1])
		}
		return names
	case ".rs":
		return rustTestCases(text)
	default:
		for _, m := range jsCaseName.FindAllStringSubmatch(text, -1) {
			names = append(names, m[1]+m[2]+m[3])
		}
		return names
	}
}

func SkipsTest(line string) bool { return skipPattern.MatchString(line) }

type nameStatus struct{ status, path string }

func nameStatuses(dir, base, commit string) ([]nameStatus, error) {
	out, err := gitio.Run(dir, "diff", "--name-status", "--no-renames", "-z", base, commit)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(out, "\x00")
	var list []nameStatus
	for i := 0; i+1 < len(parts); i += 2 {
		list = append(list, nameStatus{status: parts[i], path: parts[i+1]})
	}
	return list, nil
}

func stableID(prefix string, parts ...string) string {
	return prefix + "-" + shortHash(parts...)
}

func GuardTests(dir, base, commit string, testGlobs []string, added []AddedLine) ([]record.Finding, string, error) {
	var findings []record.Finding
	var log strings.Builder
	statuses, err := nameStatuses(dir, base, commit)
	if err != nil {
		return nil, "", err
	}
	checked := 0
	for _, s := range statuses {
		if !globs.Match(s.path, testGlobs) {
			continue
		}
		checked++
		switch s.status {
		case "D":
			findings = append(findings, record.Finding{ID: stableID("qc-test-deleted", s.path), Severity: record.Blocking,
				Rule: "existing-test-guard", Path: s.path, Message: fmt.Sprintf("existing test file %s was deleted", s.path)})
			fmt.Fprintf(&log, "deleted: %s\n", s.path)
		case "M", "T":
			before, err := gitio.Exec.FileAt(dir, base, s.path)
			if err != nil {
				return nil, "", err
			}
			after, err := gitio.Exec.FileAt(dir, commit, s.path)
			if err != nil {
				return nil, "", err
			}
			for _, name := range removedCases(TestCases(s.path, string(before)), TestCases(s.path, string(after))) {
				findings = append(findings, record.Finding{ID: stableID("qc-test-removed", s.path, name), Severity: record.Blocking,
					Rule: "existing-test-guard", Path: s.path,
					Message: fmt.Sprintf("existing test case %q in %s was removed or renamed", name, s.path)})
				fmt.Fprintf(&log, "removed case: %s: %s\n", s.path, name)
			}
		}
	}
	for _, line := range added {
		if !globs.Match(line.Path, testGlobs) || !SkipsTest(line.Text) {
			continue
		}
		findings = append(findings, record.Finding{ID: stableID("qc-test-skipped", line.Path, strings.TrimSpace(line.Text)),
			Severity: record.Blocking, Rule: "existing-test-guard", Path: line.Path, Line: line.Line,
			Message: fmt.Sprintf("%s:%d disables a test: %s", line.Path, line.Line, strings.TrimSpace(line.Text))})
		fmt.Fprintf(&log, "disabled test: %s:%d: %s\n", line.Path, line.Line, strings.TrimSpace(line.Text))
	}
	fmt.Fprintf(&log, "changed test files checked: %d\nfindings: %d\n", checked, len(findings))
	return findings, log.String(), nil
}

func removedCases(before, after []string) []string {
	left := map[string]int{}
	for _, n := range after {
		left[n]++
	}
	var gone []string
	for _, n := range before {
		if left[n] > 0 {
			left[n]--
			continue
		}
		gone = append(gone, n)
	}
	slices.Sort(gone)
	return gone
}

func rustTestCases(text string) []string {
	var names []string
	hasTestAttr := false
	for i := 0; i < len(text); {
		i = skipRustIgnorable(text, i)
		if i >= len(text) {
			break
		}
		if strings.HasPrefix(text[i:], "#![") {
			i = skipRustBalanced(text, i+2, '[', ']')
			continue
		}
		if strings.HasPrefix(text[i:], "#[") {
			end := skipRustBalanced(text, i+1, '[', ']')
			attr := text[i+2 : max(i+2, end-1)]
			if isRustTestAttr(attr) {
				hasTestAttr = true
			}
			i = end
			continue
		}
		if next, ok := skipRustLiteral(text, i); ok {
			hasTestAttr = false
			i = next
			continue
		}
		if word, next, ok := readRustIdent(text, i); ok {
			if hasTestAttr {
				switch word {
				case "pub":
					i = skipRustIgnorable(text, next)
					if i < len(text) && text[i] == '(' {
						i = skipRustBalanced(text, i, '(', ')')
					}
					continue
				case "async", "unsafe", "const":
					i = next
					continue
				case "extern":
					i = skipRustIgnorable(text, next)
					if after, ok := skipRustQuoted(text, i); ok {
						i = after
					}
					continue
				case "fn":
					j := skipRustIgnorable(text, next)
					if fnName, after, ok := readRustIdent(text, j); ok {
						names = append(names, fnName)
						i = after
					} else {
						i = j
					}
					hasTestAttr = false
					continue
				}
			}
			hasTestAttr = false
			i = next
			continue
		}
		hasTestAttr = false
		i++
	}
	return names
}

func isRustTestAttr(raw string) bool {
	head := raw
	for _, sep := range []string{"(", "=", ","} {
		if idx := strings.Index(head, sep); idx >= 0 {
			head = head[:idx]
		}
	}
	head = strings.Join(strings.Fields(head), "")
	return head == "test" || head == "tokio::test" || head == "async_std::test"
}

func skipRustIgnorable(s string, i int) int {
	for i < len(s) {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
			i++
			continue
		}
		if next, ok := skipRustComment(s, i); ok {
			i = next
			continue
		}
		break
	}
	return i
}

func skipRustComment(s string, i int) (int, bool) {
	if strings.HasPrefix(s[i:], "//") {
		if nl := strings.IndexByte(s[i:], '\n'); nl >= 0 {
			return i + nl + 1, true
		}
		return len(s), true
	}
	if strings.HasPrefix(s[i:], "/*") {
		depth, j := 1, i+2
		for j < len(s) && depth > 0 {
			if strings.HasPrefix(s[j:], "/*") {
				depth++
				j += 2
			} else if strings.HasPrefix(s[j:], "*/") {
				depth--
				j += 2
			} else {
				j++
			}
		}
		return j, true
	}
	return i, false
}

func skipRustLiteral(s string, i int) (int, bool) {
	if next, ok := skipRustRawString(s, i); ok {
		return next, true
	}
	if next, ok := skipRustQuoted(s, i); ok {
		return next, true
	}
	if s[i] == 'b' && i+1 < len(s) && s[i+1] == '\'' {
		if next, ok := skipRustChar(s, i+1); ok {
			return next, true
		}
	}
	if s[i] == '\'' {
		return skipRustChar(s, i)
	}
	return i, false
}

func skipRustRawString(s string, i int) (int, bool) {
	j := i
	if strings.HasPrefix(s[j:], "br") || strings.HasPrefix(s[j:], "cr") {
		j += 2
	} else if j < len(s) && s[j] == 'r' {
		j++
	} else {
		return i, false
	}
	hashes := 0
	for j < len(s) && s[j] == '#' {
		hashes++
		j++
	}
	if j >= len(s) || s[j] != '"' {
		return i, false
	}
	j++
	closing := `"` + strings.Repeat("#", hashes)
	if idx := strings.Index(s[j:], closing); idx >= 0 {
		return j + idx + len(closing), true
	}
	return len(s), true
}

func skipRustQuoted(s string, i int) (int, bool) {
	j := i
	if (s[j] == 'b' || s[j] == 'c') && j+1 < len(s) && s[j+1] == '"' {
		j += 2
	} else if s[j] == '"' {
		j++
	} else {
		return i, false
	}
	for j < len(s) {
		if s[j] == '\\' {
			j += 2
			continue
		}
		if s[j] == '"' {
			return j + 1, true
		}
		j++
	}
	return len(s), true
}

func skipRustChar(s string, i int) (int, bool) {
	if i+1 >= len(s) {
		return i, false
	}
	if s[i+1] == '\\' {
		j := i + 2
		if j < len(s) {
			j++
		}
		for j < len(s) && s[j] != '\n' {
			if s[j] == '\'' {
				return j + 1, true
			}
			j++
		}
		return i, false
	}
	_, w := utf8.DecodeRuneInString(s[i+1:])
	if w > 0 && i+1+w < len(s) && s[i+1+w] == '\'' {
		return i + 1 + w + 1, true
	}
	return i, false
}

func skipRustBalanced(s string, i int, open, closeCh byte) int {
	if i >= len(s) || s[i] != open {
		return i
	}
	depth := 1
	i++
	for i < len(s) && depth > 0 {
		if next, ok := skipRustComment(s, i); ok {
			i = next
			continue
		}
		if next, ok := skipRustLiteral(s, i); ok {
			i = next
			continue
		}
		switch s[i] {
		case open:
			depth++
		case closeCh:
			depth--
		}
		i++
	}
	return i
}

func readRustIdent(s string, i int) (string, int, bool) {
	if strings.HasPrefix(s[i:], "r#") && i+2 < len(s) && isIdentStart(s[i+2]) {
		j := i + 3
		for j < len(s) && isIdentCont(s[j]) {
			j++
		}
		return s[i+2 : j], j, true
	}
	if i >= len(s) || !isIdentStart(s[i]) {
		return "", i, false
	}
	j := i + 1
	for j < len(s) && isIdentCont(s[j]) {
		j++
	}
	return s[i:j], j, true
}

func isIdentStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isIdentCont(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}
