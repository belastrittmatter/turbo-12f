package mutate_test

import (
	"fmt"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

const sample = `package p

import "errors"

const limit = 0

func Check(a, b int) error {
	if a == b && a < 10 {
		return errors.New("same")
	}
	return nil
}

func Load(n int) (int, error) {
	_, err := f(n)
	if err != nil {
		return 1, err
	}
	notify(n)
	panic("never")
}

type T struct{}

func (t *T) Run() { x := 0; _ = x }
func (t T) Show() { x := 1; _ = x }
`

func find(t *testing.T, src string) []mutate.Mutant {
	t.Helper()
	ms, err := mutate.Find("p/p.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func kinds(ms []mutate.Mutant, fn string) []string {
	var out []string
	for _, m := range ms {
		if m.Function == fn {
			out = append(out, m.Kind)
		}
	}
	return out
}

func TestEveryOperatorFindsItsSpot(t *testing.T) {
	t.Parallel()
	ms := find(t, sample)
	got := kinds(ms, "Check")
	for _, want := range []string{mutate.KindEqToNe, mutate.KindAndToOr, mutate.KindLtToLe, mutate.KindIfNegate} {
		if !slices.Contains(got, want) {
			t.Errorf("Check lacks %s: %v", want, got)
		}
	}
	got = kinds(ms, "Load")
	for _, want := range []string{mutate.KindNeToEq, mutate.KindReturnNil, mutate.KindCallDelete, mutate.KindOneToZero, mutate.KindIfNegate} {
		if !slices.Contains(got, want) {
			t.Errorf("Load lacks %s: %v", want, got)
		}
	}
}

func TestMethodsAreNamedWithTheirReceiver(t *testing.T) {
	t.Parallel()
	ms := find(t, sample)
	if got := kinds(ms, "(*T).Run"); !slices.Equal(got, []string{mutate.KindZeroToOne}) {
		t.Errorf("(*T).Run: %v", got)
	}
	if got := kinds(ms, "(T).Show"); !slices.Equal(got, []string{mutate.KindOneToZero}) {
		t.Errorf("(T).Show: %v", got)
	}
}

func TestConstantsAndPanicsAreLeftAlone(t *testing.T) {
	t.Parallel()
	for _, m := range find(t, sample) {
		if m.Function == "(package)" {
			t.Errorf("mutant in the const declaration: %+v", m)
		}
		if strings.Contains(m.Original, "panic") {
			t.Errorf("mutant on a panic: %+v", m)
		}
	}
}

func TestEachMutantAppliesToValidSourceThatDiffersOnlyAtItsSpot(t *testing.T) {
	t.Parallel()
	for _, m := range find(t, sample) {
		out := m.Apply([]byte(sample))
		if _, err := parser.ParseFile(token.NewFileSet(), "p.go", out, 0); err != nil {
			t.Errorf("%s at line %d does not parse: %v", m.Kind, m.Line, err)
		}
		if string(out) == sample {
			t.Errorf("%s at line %d changed nothing", m.Kind, m.Line)
		}
		if strings.Count(string(out), "\n") != strings.Count(sample, "\n") {
			t.Errorf("%s at line %d moved lines", m.Kind, m.Line)
		}
	}
}

func TestMutantsShowTheLineBeforeAndAfter(t *testing.T) {
	t.Parallel()
	for _, m := range find(t, "package p\n\nfunc F(a, b int) bool {\n\treturn a == b\n}\n") {
		if m.Kind != mutate.KindEqToNe {
			continue
		}
		if m.Line != 4 || m.Original != "return a == b" || m.Mutated != "return a != b" {
			t.Errorf("got line %d %q -> %q", m.Line, m.Original, m.Mutated)
		}
		return
	}
	t.Error("no eq-to-ne mutant")
}

func TestReturnErrOnlyMatchesALastResultNamedErr(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc F() (int, error) {\n\terr := g()\n\tif err != nil {\n\t\treturn 0, err\n\t}\n\treturn err2, nil\n}\n"
	n := 0
	for _, m := range find(t, src) {
		if m.Kind == mutate.KindReturnNil {
			n++
			if m.Original != "return 0, err" || m.Mutated != "return 0, nil" {
				t.Errorf("got %q -> %q", m.Original, m.Mutated)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d return-err-nil mutants, want 1", n)
	}
}

func TestBrokenSourceIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := mutate.Find("p/p.go", []byte("package p\nfunc (")); err == nil {
		t.Error("broken source accepted")
	}
}

func fingerprints(t *testing.T, src string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, m := range find(t, src) {
		fp := m.Fingerprint()
		if prev, dup := out[fp]; dup {
			t.Fatalf("fingerprint %s used twice: %s and %s line %d", fp, prev, m.Kind, m.Line)
		}
		out[fp] = fmt.Sprintf("%s:%s:%s", m.Function, m.Kind, m.Original)
	}
	return out
}

func TestFingerprintsSurviveMovedAndReindentedCode(t *testing.T) {
	t.Parallel()
	before := fingerprints(t, sample)
	moved := strings.Replace(sample, "const limit = 0\n", "const limit = 0\n\n// a new comment\n\nvar unrelated = 7\n", 1)
	moved = strings.ReplaceAll(moved, "\t\treturn errors.New", "\t\t\t\treturn errors.New")
	after := fingerprints(t, moved)
	for fp, what := range before {
		if after[fp] != what {
			t.Errorf("fingerprint of %s lost after moving code", what)
		}
	}
	if len(after) < len(before) {
		t.Errorf("%d mutants after the move, %d before", len(after), len(before))
	}
}

func TestFingerprintsChangeWithTheLineFunctionAndKind(t *testing.T) {
	t.Parallel()
	before := fingerprints(t, sample)
	edited := fingerprints(t, strings.Replace(sample, "a == b && a < 10", "a == b && a < 11", 1))
	same := 0
	for fp := range before {
		if _, ok := edited[fp]; ok {
			same++
		}
	}
	if same == len(before) {
		t.Error("editing a line kept every fingerprint")
	}
	for fp, what := range before {
		if strings.HasPrefix(what, "Check:") && strings.Contains(what, "a == b") {
			if _, ok := edited[fp]; ok {
				t.Errorf("fingerprint of %s survived an edit of its own line", what)
			}
		}
	}
	seen := map[string]bool{}
	for _, what := range before {
		if seen[what] {
			t.Errorf("two mutants share %s", what)
		}
		seen[what] = true
	}
}

func TestTwoMutantsOfOneKindOnIdenticalLinesGetDistinctFingerprints(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc F(a, b int) {\n\tif a == b {\n\t\tg()\n\t}\n\tif a == b {\n\t\tg()\n\t}\n}\n"
	ms := find(t, src)
	eq := map[string]int{}
	for _, m := range ms {
		if m.Kind == mutate.KindEqToNe {
			eq[m.Fingerprint()] = m.Ordinal
		}
	}
	if len(eq) != 2 {
		t.Fatalf("want two distinct eq-to-ne fingerprints, got %v", eq)
	}
}
