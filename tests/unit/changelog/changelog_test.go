package changelog_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

const (
	maxEntryLines = 2
	maxLineChars  = 120
)

var (
	release = regexp.MustCompile(`^## (Unreleased|\d+\.\d+\.\d+( \(\d{4}-\d{2}-\d{2}\))?)$`)
	kind    = regexp.MustCompile(`^### (Breaking|Added|Changed|Fixed|Removed|Security)$`)
)

// Agents add to the changelog on every change and read it to do so: entries stay short so the file stays cheap to
// read, and the detail lives in the pull request.
func TestEveryChangelogEntryIsAtMostTwoShortLines(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems(string(data)) {
		t.Error(p)
	}
}

func TestTheChangelogCheckRefusesLongAndNestedEntries(t *testing.T) {
	t.Parallel()
	head := "# Changelog\n\nIntro.\n\n## Unreleased\n\n### Fixed\n\n"
	for name, c := range map[string]struct{ body, want string }{
		"short":     {"- One line.\n- Two\n  lines.\n", ""},
		"three":     {"- One\n  two\n  three.\n", "CHANGELOG.md:9: an entry has 3 lines"},
		"nested":    {"- One\n  - nested\n", "CHANGELOG.md:10: a nested bullet"},
		"long line": {"- " + strings.Repeat("x", 119) + "\n", "CHANGELOG.md:9: 121 characters"},
		"heading":   {"### Notes\n", "CHANGELOG.md:9: unexpected line"},
		"stray":     {"Some text.\n", "CHANGELOG.md:9: unexpected line"},
	} {
		got := strings.Join(problems(head+c.body), "\n")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want %q", name, got, c.want)
		}
	}
}

func problems(text string) []string {
	var out []string
	report := func(n int, format string, args ...any) {
		out = append(out, fmt.Sprintf("CHANGELOG.md:%d: ", n)+fmt.Sprintf(format, args...))
	}
	inReleases, start, lines := false, 0, 0
	end := func() {
		if lines > maxEntryLines {
			report(start, "an entry has %d lines; keep it to %d and put the detail in the pull request", lines, maxEntryLines)
		}
		lines = 0
	}
	for i, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		n := i + 1
		if len(line) > maxLineChars {
			report(n, "%d characters; wrap at %d", len(line), maxLineChars)
		}
		if !inReleases {
			if inReleases = strings.HasPrefix(line, "## "); !inReleases {
				continue
			}
		}
		switch {
		case strings.HasPrefix(line, "- "):
			end()
			start, lines = n, 1
		case strings.HasPrefix(line, "  - ") && lines > 0:
			report(n, "a nested bullet; write one short entry instead")
		case strings.HasPrefix(line, "  ") && strings.TrimSpace(line) != "" && lines > 0:
			lines++
		case line == "", release.MatchString(line), kind.MatchString(line):
			end()
		default:
			end()
			report(n, "unexpected line %q", line)
		}
	}
	end()
	return out
}
