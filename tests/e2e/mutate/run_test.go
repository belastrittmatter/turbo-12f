package mutate_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

const calc = `package calc

func Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func Sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}

func Untested() int { return 1 }

func Sink(n int) {
	v := n * 2
	keep(v)
}

func keep(int) {}
`

const calcTests = `package unit

import (
	"testing"

	"toy/calc"
)

func TestMaxPicksTheLarger(t *testing.T) {
	if calc.Max(2, 1) != 2 || calc.Max(1, 2) != 2 {
		t.Fatal("wrong max")
	}
}

func TestMaxPicksTheLargerAgain(t *testing.T) {
	if calc.Max(5, 3) != 5 || calc.Max(3, 5) != 5 {
		t.Fatal("wrong max")
	}
}

func TestMaxRefusesNothingButGuardsTheSameThing(t *testing.T) {
	if calc.Max(9, 1) != 9 || calc.Max(1, 9) != 9 {
		t.Fatal("wrong max")
	}
}

func TestSignOfANegative(t *testing.T) {
	if calc.Sign(-4) != -1 || calc.Sign(4) == -1 {
		t.Fatal("wrong sign")
	}
}
`

// toy writes a one-package module whose tests leave exactly known gaps.
func toy(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":                  "module toy\n\ngo 1.21\n",
		"calc/calc.go":            calc,
		"tests/unit/calc_test.go": calcTests,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func run(t *testing.T, root, reportFile, day string, retest ...bool) string {
	t.Helper()
	var out bytes.Buffer
	now := func() time.Time { d, _ := time.Parse("2006-01-02", day); return d }
	err := mutate.Run(context.Background(), mutate.Config{
		Module: root, Pkgs: []string{"./calc"}, Tests: [][]string{{"./tests/unit"}},
		Report: reportFile, Jobs: 2, Retest: len(retest) > 0 && retest[0], Out: &out, Now: now,
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String()
}

func byLine(r *mutate.Report, kind string, line int) *mutate.Entry {
	for _, e := range r.Entries {
		if e.Kind == kind && e.Line == line {
			return e
		}
	}
	return nil
}

func TestARunKillsWhatTheTestsCatchAndReportsTheGaps(t *testing.T) {
	root := toy(t)
	reportFile := filepath.Join(t.TempDir(), "r.json")
	out := run(t, root, reportFile, "2026-11-01")
	first, err := mutate.LoadReport(reportFile)
	if err != nil {
		t.Fatal(err)
	}
	if e := byLine(first, mutate.KindIfNegate, 4); e == nil || e.Status != mutate.StatusKilled || len(e.KilledBy) == 0 || !strings.HasPrefix(e.KilledBy[0].Test, "tests/unit.TestMax") {
		t.Errorf("if-negate in Max: %+v", e)
	}
	if e := byLine(first, mutate.KindGtToGe, 4); e == nil || e.Status != mutate.StatusSurvived || e.Uncovered {
		t.Errorf("a > to >= that no test tells apart must survive, covered: %+v", e)
	}
	if e := byLine(first, mutate.KindOneToZero, 17); e == nil || e.Status != mutate.StatusSurvived || !e.Uncovered {
		t.Errorf("code no test reaches must survive as uncovered: %+v", e)
	}
	if e := byLine(first, mutate.KindOneToZero, 14); e == nil || e.Status != mutate.StatusSurvived || e.Uncovered {
		t.Errorf("return 1 in Sign is reached but never checked: %+v", e)
	}
	if e := byLine(first, mutate.KindCallDelete, 21); e == nil || e.Status != mutate.StatusBuildFailed {
		t.Errorf("deleting keep(v) leaves v unused and must not compile: %+v", e)
	}
	if !strings.Contains(out, "calc: ") || !strings.Contains(out, "survived calc/calc.go:4 Max [gt-to-ge]") {
		t.Errorf("summary lacks the package score or the survivor:\n%s", out)
	}

	// A second run on the same code updates every entry in place.
	run(t, root, reportFile, "2026-11-02")
	second, _ := mutate.LoadReport(reportFile)
	if len(first.Entries) == 0 || len(first.Entries) != len(second.Entries) {
		t.Fatalf("%d entries, then %d", len(first.Entries), len(second.Entries))
	}
	for fp, e := range first.Entries {
		if g := second.Entries[fp]; g == nil || g.FirstSeen != "2026-11-01" || g.LastRun != "2026-11-02" || g.Status != e.Status {
			t.Errorf("entry %s (%s:%d) not updated in place: %+v", fp, e.File, e.Line, g)
		}
	}

	// A test that checks Sign(4) kills the survivor; the old kills keep their date.
	extra := "\nfunc TestSignOfAPositive(t *testing.T) {\n\tif calc.Sign(4) != 1 {\n\t\tt.Fatal(\"wrong sign\")\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(root, "tests/unit/calc_test.go"), []byte(calcTests+extra), 0o644); err != nil {
		t.Fatal(err)
	}
	survivors := 0
	for _, e := range second.Entries {
		if e.Status != mutate.StatusKilled {
			survivors++
		}
	}
	retestOut := run(t, root, reportFile, "2026-11-09", true)
	if want := fmt.Sprintf("%d mutants to run", survivors); !strings.Contains(retestOut, want) {
		t.Errorf("a retest must run only the %d mutants that are not killed, output:\n%s", survivors, retestOut)
	}
	third, _ := mutate.LoadReport(reportFile)
	if len(third.Entries) != len(first.Entries) {
		t.Errorf("a new test changed the number of entries: %d to %d", len(first.Entries), len(third.Entries))
	}
	if e := byLine(third, mutate.KindOneToZero, 14); e.Status != mutate.StatusKilled || e.KilledAt != "2026-11-09" {
		t.Errorf("return 1 in Sign now has a test: %+v", e)
	}
	if e := byLine(third, mutate.KindIfNegate, 4); e.Status != mutate.StatusKilled || e.KilledAt != "2026-11-01" {
		t.Errorf("a mutant killed on every run keeps its first killed date: %+v", e)
	}
}

func TestPruneListsTwinTestsButNeverTheProtectedOne(t *testing.T) {
	root := toy(t)
	var out bytes.Buffer
	err := mutate.Prune(context.Background(), mutate.PruneConfig{
		Module: root, Pkgs: []string{"./calc"}, Tests: [][]string{{"./tests/unit"}},
		Report: filepath.Join(t.TempDir(), "none.json"), Jobs: 2, Out: &out,
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	var listed []string
	for line := range strings.SplitSeq(out.String(), "\n") {
		if strings.HasPrefix(line, "tests/unit.") {
			listed = append(listed, strings.Fields(line)[0])
		}
	}
	// The three Max tests cover the same blocks. The one with "Refuses" in its name is
	// never listed, so it can stand in for the other two, which are. Sign's test reaches
	// code no other test reaches.
	if !slices.Equal(listed, []string{"tests/unit.TestMaxPicksTheLarger", "tests/unit.TestMaxPicksTheLargerAgain"}) {
		t.Errorf("want the two plain Max twins, got %v\n%s", listed, out.String())
	}
	if !strings.Contains(out.String(), "1 protected") {
		t.Errorf("the protected count is missing:\n%s", out.String())
	}
}
