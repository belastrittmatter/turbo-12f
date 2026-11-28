package skills

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/workspace"
)

func TestTheDocumentedGlobRules(t *testing.T) {
	t.Parallel()
	match := workspace.Matcher([]string{"tests/**", "**/*.test.ts", "eslint.config.*"})
	for _, path := range []string{"tests/a", "tests/a/b/c.txt", "a.test.ts", "x/y/z.test.ts", "eslint.config.js"} {
		if !match(path) {
			t.Errorf("%q should match", path)
		}
	}
	for _, path := range []string{"src/a.ts", "test/a", "mytests/a", "tests", "a.test.tsx", "src/eslint.config"} {
		if match(path) {
			t.Errorf("%q should not match", path)
		}
	}
}

// table is the glob table of the Python test_globs, with the answer it expects.
var table = []struct {
	glob, path string
	want       bool
}{
	{"tests/**", "tests/test_a.py", true},
	{"tests/**", "tests/sub/test_a.py", true},
	{"tests/**", "tests", false},
	{"tests/**", "src/tests/test_a.py", false},
	{"tests/**", "tests_extra/a.py", false},
	{"**/*.test.ts", "a.test.ts", true},
	{"**/*.test.ts", "web/src/a.test.ts", true},
	{"**/*.test.ts", "a.test.tsx", false},
	{"**/tests/**", "tests/a.py", true},
	{"**/tests/**", "pkg/tests/a/b.py", true},
	{"**/tests/**", "pkg/mytests/a.py", false},
	{"*.py", "a.py", true},
	{"*.py", "pkg/a.py", true},
	{"*.py", "a.pyc", false},
	{"test_?.py", "test_a.py", true},
	{"test_?.py", "test_ab.py", false},
	{"test_[ab].py", "test_a.py", true},
	{"test_[ab].py", "test_c.py", false},
	{"test_[!ab].py", "test_c.py", true},
	{"test_[!ab].py", "test_a.py", false},
	{"a.b+c", "a.b+c", true},
	{"a.b+c", "aXb+c", false},
	{"[", "[", true},
	{"conf(1).ini", "conf(1).ini", true},
	{"docs/**/index.md", "docs/index.md", true},
	{"docs/**/index.md", "docs/a/index.md", true},
	{"src/*/x.py", "src/a/b/x.py", true},
}

func TestEveryPairMatchesAsInTheBlindWorktree(t *testing.T) {
	t.Parallel()
	paths := []string{"", "tests/", "a/b/c.py", "tests/a b.py", "tests/\u00e9.py", "tests/a\nb.py"}
	var globList []string
	for _, row := range table {
		paths = append(paths, row.path)
		if !slices.Contains(globList, row.glob) {
			globList = append(globList, row.glob)
		}
	}
	for _, glob := range globList {
		theirs := workspace.Matcher([]string{glob})
		for _, path := range paths {
			if got, want := theirs(path), globs.Match(path, []string{glob}); got != want {
				t.Errorf("%q vs %q: workspace %v, globs %v", glob, path, got, want)
			}
		}
	}
	for _, row := range table {
		if got := workspace.Matcher([]string{row.glob})(row.path); got != row.want {
			t.Errorf("%q vs %q: got %v, want %v", row.glob, row.path, got, row.want)
		}
	}
}

func TestTheMatcherUsesTheCompiledPatternOfEveryGlob(t *testing.T) {
	t.Parallel()
	for _, row := range table {
		re, err := globs.Regex(row.glob)
		if err != nil {
			t.Fatalf("%q: %v", row.glob, err)
		}
		if got := workspace.Matcher([]string{row.glob})(row.path); got != re.MatchString(row.path) {
			t.Errorf("%q vs %q: the matcher says %v, the compiled pattern %q says the opposite", row.glob, row.path, got, re)
		}
	}
	any := workspace.Matcher([]string{"tests/**", "[z-a]", "spec/**"})
	if !any("spec/a.rb") || !any("tests/a.rb") || any("lib/a.rb") {
		t.Error("a glob that does not compile must match nothing and leave the others working")
	}
	if workspace.Matcher(nil)("tests/a.py") {
		t.Error("no globs match nothing")
	}
}

// A `[` inside a character set is a plain character, as in Python's fnmatch reading; RE2
// would read `[:alpha:]` as a POSIX class and match every letter.
func TestABracketInsideASetIsAPlainCharacter(t *testing.T) {
	t.Parallel()
	if globs.Match("a", []string{"[[:alpha:]]"}) {
		t.Error(`"[[:alpha:]]" matched "a": the POSIX class leaked through`)
	}
	if !globs.Match("a]", []string{"[[:alpha:]]"}) || !globs.Match("[]", []string{"[[:alpha:]]"}) {
		t.Error(`"[[:alpha:]]" should match one of "[:alph" followed by "]"`)
	}
}
