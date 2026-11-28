// Package mutgate holds the unit tests of the mutation gate's pieces: which mutants a candidate
// gets and how long the gate keeps trying. Nothing here runs a process.
package mutgate

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

// grade has two mutable lines: the `if` on line 6 (a negated condition and a comparison turned
// into a strict one) and the `if` on line 12.
const grade = `package toy

// Grade says whether a score passes.
func Grade(score int) string {
	// line 5
	if score >= 50 {
		return "pass"
	}
	return "fail"
}

func Sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}
`

func lines(from, to int) func(string, int) bool {
	return func(file string, line int) bool { return file == "grade.go" && line >= from && line <= to }
}

func selectFrom(t *testing.T, changed func(string, int) bool, first ...string) []mutate.Mutant {
	t.Helper()
	got, err := mutate.Select(map[string][]byte{"grade.go": []byte(grade)}, changed, first)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestSelectKeepsOnlyMutantsOnChangedLines(t *testing.T) {
	t.Parallel()
	for _, m := range selectFrom(t, lines(6, 6)) {
		if m.Line != 6 {
			t.Errorf("mutant on line %d, but only line 6 changed: %s", m.Line, m.Describe())
		}
	}
	if n := len(selectFrom(t, lines(6, 6))); n != 2 {
		t.Errorf("%d mutants on the changed `if` of Grade, want 2 (negated, >= to >)", n)
	}
	if n := len(selectFrom(t, lines(7, 9))); n != 0 {
		t.Errorf("%d mutants on lines with no operator, want none", n)
	}
	if n := len(selectFrom(t, lines(1, 100))); n != 7 {
		t.Errorf("%d mutants when everything changed, want 7 (2 in Grade; 3 in Sign's `if` and 2 for the 1s it returns)", n)
	}
}

func TestSelectIgnoresFilesTheChangeDidNotTouch(t *testing.T) {
	t.Parallel()
	got, err := mutate.Select(map[string][]byte{"grade.go": []byte(grade), "other.go": []byte(grade)},
		func(file string, line int) bool { return file == "other.go" && line == 13 }, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range got {
		if m.File != "other.go" || m.Line != 13 {
			t.Errorf("mutant %s", m.Describe())
		}
	}
	if len(got) != 3 {
		t.Errorf("%d mutants, want the 3 of Sign's `if n < 0` (negated, < to <=, 0 to 1)", len(got))
	}
}

func TestSelectOrderDoesNotDependOnTheOrderOfTheSources(t *testing.T) {
	t.Parallel()
	all := func(string, int) bool { return true }
	a, _ := mutate.Select(map[string][]byte{"a.go": []byte(grade), "b.go": []byte(grade)}, all, nil)
	b, _ := mutate.Select(map[string][]byte{"b.go": []byte(grade), "a.go": []byte(grade)}, all, nil)
	fingerprints := func(ms []mutate.Mutant) []string {
		var out []string
		for _, m := range ms {
			out = append(out, m.Fingerprint())
		}
		return out
	}
	if !slices.Equal(fingerprints(a), fingerprints(b)) {
		t.Errorf("two orders of the same change: %v and %v", fingerprints(a), fingerprints(b))
	}
}

func TestSelectTriesTheSurvivorsOfEarlierCandidatesFirst(t *testing.T) {
	t.Parallel()
	all := selectFrom(t, lines(1, 100))
	last := all[len(all)-1]
	got := selectFrom(t, lines(1, 100), last.Fingerprint())
	if got[0].Fingerprint() != last.Fingerprint() {
		t.Errorf("first mutant is %s, want the survivor %s", got[0].Describe(), last.Describe())
	}
	if len(got) != len(all) {
		t.Errorf("%d mutants, want %d", len(got), len(all))
	}
}

func TestSelectSpreadsTheOrderOverTheChangeInsteadOfTakingTheFirstFile(t *testing.T) {
	t.Parallel()
	sources := map[string][]byte{}
	for i := range 6 {
		sources[fmt.Sprintf("f%d.go", i)] = []byte(grade)
	}
	got, err := mutate.Select(sources, func(string, int) bool { return true }, nil)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for _, m := range got[:6] {
		files[m.File] = true
	}
	if len(files) < 3 {
		t.Errorf("the first 6 mutants come from %d files; a cap should cut an even spread, not the first file", len(files))
	}
}

func TestExcludedKeepsTestsAndUncompiledFilesOut(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]bool{
		"grade.go": false, "internal/x/y.go": false, "grade_test.go": true, "README.md": true,
		"testdata/a.go": true, "x/testdata/a.go": true, "vendor/m/a.go": true, "_old/a.go": true, ".hidden/a.go": true,
	} {
		if got := mutate.Excluded(file); got != want {
			t.Errorf("Excluded(%q) = %v, want %v", file, got, want)
		}
	}
}

// clock is a CPU meter the test advances by hand.
type clock struct{ spent time.Duration }

func (c *clock) cpu() time.Duration { return c.spent }

func mutants(t *testing.T, n int) []mutate.Mutant {
	t.Helper()
	sources := map[string][]byte{}
	for i := range n {
		sources[fmt.Sprintf("f%02d.go", i)] = []byte("package p\n\nfunc F(a int) int {\n\tif a > 1 {\n\t\treturn 1\n\t}\n\treturn 0\n}\n")
	}
	got, err := mutate.Select(sources, func(_ string, line int) bool { return line == 4 }, nil)
	if err != nil {
		t.Fatal(err)
	}
	return got[:n]
}

func TestTryStopsAtTheFirstSurvivorAndSaysWhatWasNotRun(t *testing.T) {
	t.Parallel()
	ms, c := mutants(t, 10), &clock{}
	runs := 0
	tally, err := mutate.Try(ms, mutate.Limits{CPU: time.Minute, Mutants: 30}, c.cpu, func(mutate.Mutant) (mutate.Verdict, error) {
		runs++
		if runs == 4 {
			return mutate.Survived, nil
		}
		return mutate.Killed, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tally.Survivor == nil || tally.Survivor.Fingerprint() != ms[3].Fingerprint() {
		t.Fatalf("survivor %v, want the fourth mutant", tally.Survivor)
	}
	if tally.Killed != 3 || tally.NotRun() != 6 || tally.Found != 10 || tally.Capped != "" {
		t.Errorf("tally %+v: want 3 killed, 6 not run, 10 found, no cap", tally)
	}
}

func TestTryStopsAtTheMutantCapAndPassesWithTheShareKilled(t *testing.T) {
	t.Parallel()
	ms, c := mutants(t, 10), &clock{}
	tally, err := mutate.Try(ms, mutate.Limits{CPU: time.Minute, Mutants: 4}, c.cpu, func(mutate.Mutant) (mutate.Verdict, error) {
		return mutate.Killed, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tally.Survivor != nil || tally.Capped != mutate.CappedMutants {
		t.Fatalf("tally %+v: want the mutant cap and no survivor", tally)
	}
	if tally.Killed != 4 || tally.NotRun() != 6 || tally.Share() != 0.4 {
		t.Errorf("killed %d, not run %d, share %v: want 4, 6 and 0.4", tally.Killed, tally.NotRun(), tally.Share())
	}
}

func TestTryStopsWhenTheCPUCapIsSpent(t *testing.T) {
	t.Parallel()
	ms, c := mutants(t, 10), &clock{}
	tally, err := mutate.Try(ms, mutate.Limits{CPU: 25 * time.Second, Mutants: 30}, c.cpu, func(mutate.Mutant) (mutate.Verdict, error) {
		c.spent += 10 * time.Second
		return mutate.Killed, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tally.Capped != mutate.CappedCPU || tally.Killed != 3 || tally.NotRun() != 7 {
		t.Errorf("tally %+v: want the CPU cap after 3 mutants (30 s spent against 25 s)", tally)
	}
	if tally.CPU != 30*time.Second {
		t.Errorf("cpu %v, want 30s", tally.CPU)
	}
}

func TestTryStopsWhenTheRunsTimeIsSpentWhateverTheCPU(t *testing.T) {
	t.Parallel()
	ms, c := mutants(t, 10), &clock{}
	tried := 0
	lim := mutate.Limits{CPU: time.Hour, Mutants: 30, Expired: func() bool { return tried >= 2 }}
	tally, err := mutate.Try(ms, lim, c.cpu, func(mutate.Mutant) (mutate.Verdict, error) {
		tried++
		return mutate.Killed, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tally.Capped != mutate.CappedTime || tally.Killed != 2 || tally.NotRun() != 8 {
		t.Errorf("tally %+v: want the time cap after 2 mutants", tally)
	}
}

func TestTryCountsOnlyCPUItSpentItself(t *testing.T) {
	t.Parallel()
	ms, c := mutants(t, 3), &clock{spent: time.Hour}
	tally, err := mutate.Try(ms, mutate.Limits{CPU: time.Second, Mutants: 30}, c.cpu, func(mutate.Mutant) (mutate.Verdict, error) {
		return mutate.Killed, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tally.Capped != "" || tally.Killed != 3 {
		t.Errorf("tally %+v: CPU spent before the gate started must not count", tally)
	}
}

func TestTryDoesNotCountAnUnviableMutantAgainstTheMutantCap(t *testing.T) {
	t.Parallel()
	ms, c := mutants(t, 6), &clock{}
	n := 0
	tally, err := mutate.Try(ms, mutate.Limits{CPU: time.Minute, Mutants: 2}, c.cpu, func(mutate.Mutant) (mutate.Verdict, error) {
		n++
		if n%2 == 1 {
			return mutate.Unviable, nil
		}
		return mutate.Killed, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tally.Killed != 2 || tally.Unviable != 2 || tally.NotRun() != 2 || tally.Capped != mutate.CappedMutants {
		t.Errorf("tally %+v: want 2 killed, 2 unviable, 2 not run", tally)
	}
}

func TestTryWithNoMutantsFindsNothing(t *testing.T) {
	t.Parallel()
	tally, err := mutate.Try(nil, mutate.Limits{CPU: time.Minute, Mutants: 30}, (&clock{}).cpu, func(mutate.Mutant) (mutate.Verdict, error) {
		t.Error("a mutant was run")
		return mutate.Killed, nil
	})
	if err != nil || tally.Found != 0 || tally.Share() != 0 {
		t.Errorf("tally %+v, err %v", tally, err)
	}
}

func TestTryReportsARunnerErrorInsteadOfCountingTheMutant(t *testing.T) {
	t.Parallel()
	_, err := mutate.Try(mutants(t, 2), mutate.Limits{CPU: time.Minute, Mutants: 30}, (&clock{}).cpu, func(mutate.Mutant) (mutate.Verdict, error) {
		return 0, fmt.Errorf("cannot launch go")
	})
	if err == nil || !strings.Contains(err.Error(), "cannot launch go") {
		t.Errorf("err %v", err)
	}
}

func TestDescribeNamesTheSpotTheOperatorAndBothLines(t *testing.T) {
	t.Parallel()
	for _, m := range selectFrom(t, lines(6, 6)) {
		if m.Kind != mutate.KindGeToGt {
			continue
		}
		want := "grade.go:6 in Grade: operator ge-to-gt: `if score >= 50 {` became `if score > 50 {`"
		if got := m.Describe(); got != want {
			t.Errorf("Describe() = %q, want %q", got, want)
		}
		return
	}
	t.Error("no ge-to-gt mutant")
}
