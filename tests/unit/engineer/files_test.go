package engineer_test

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func TestExpandFilesSplicesThePathsInPlaceOfTheMarker(t *testing.T) {
	t.Parallel()
	got := engineer.ExpandFiles([]string{"npx", "vitest", "run", "{files}"}, []string{"a.test.ts", "b/c.test.ts"})
	if want := []string{"npx", "vitest", "run", "a.test.ts", "b/c.test.ts"}; !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
	got = engineer.ExpandFiles([]string{"sh", "-c", "run {files}"}, []string{"a", "b"})
	if want := []string{"sh", "-c", "run a b"}; !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestNewTestFilesKeepsOnlyTestsAndSortsThem(t *testing.T) {
	t.Parallel()
	got := engineer.NewTestFiles([]string{"src/z.test.ts", "src/a.ts", "src/b.test.ts"}, []string{"**/*.test.ts"})
	if want := []string{"src/b.test.ts", "src/z.test.ts"}; !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestObservationTextCarriesTheExitAndBothStreams(t *testing.T) {
	t.Parallel()
	text := engineer.ObservationText(runner.Observation{Argv: []string{"unit", "a"}, ExitCode: 1, Stdout: "out", Stderr: "err", Sandbox: "landlock", TimedOut: true})
	for _, want := range []string{"$ unit a", "exit 1 (timed out)", "sandbox landlock", "--- stdout ---\nout", "--- stderr ---\nerr"} {
		if !contains(text, want) {
			t.Errorf("lacks %q in %q", want, text)
		}
	}
}

func contains(s, sub string) bool { return len(sub) == 0 || indexOf(s, sub) >= 0 }

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
