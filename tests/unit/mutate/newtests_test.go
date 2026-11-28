package mutate_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

const toyTests = `package unit

import (
	"testing"

	"example.com/toy/internal/calc"
	other "example.com/toy/internal/other"
	"example.com/toy/tests/support"
)

func TestAdds(t *testing.T)  { _ = calc.Add(1, 2); support.Noop() }
func TestOther(t *testing.T) { _ = other.Name() }
func TestNothing(t *testing.T) {}
func helper() {}
`

func TestParseTestsListsEachTestWithTheProductionPackagesItUses(t *testing.T) {
	t.Parallel()
	got, err := mutate.ParseTests("x_test.go", []byte(toyTests), "example.com/toy")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"TestAdds": {"internal/calc"}, "TestOther": {"internal/other"}, "TestNothing": {}}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for name, pkgs := range want {
		if g, ok := got[name]; !ok || !slices.Equal(g, pkgs) {
			t.Errorf("%s: got %v (listed %v), want %v", name, g, ok, pkgs)
		}
	}
}

func TestUnkillingNamesTheTestsNoKilledMutantCredits(t *testing.T) {
	t.Parallel()
	r := &mutate.Report{Entries: map[string]*mutate.Entry{
		"a": {Status: mutate.StatusKilled, KilledBy: []mutate.Kill{{Test: "tests/unit.TestA"}, {Test: mutate.TimeoutTest}}},
		"b": {Status: mutate.StatusSurvived, KilledBy: []mutate.Kill{{Test: "tests/unit.TestB"}}},
		"c": {Status: mutate.StatusKilled, Stale: true, KilledBy: []mutate.Kill{{Test: "tests/unit.TestC"}}},
	}}
	got := mutate.Unkilling([]mutate.NewTest{{ID: "tests/unit.TestA"}, {ID: "tests/unit.TestB"}, {ID: "tests/unit.TestC"}, {ID: "tests/unit.TestD"}}, r)
	var ids []string
	for _, g := range got {
		ids = append(ids, g.ID)
	}
	if !slices.Equal(ids, []string{"tests/unit.TestB", "tests/unit.TestC", "tests/unit.TestD"}) {
		t.Errorf("got %v", ids)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func put(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChangedSinceFindsTheTestsAChangeAddsAndTheProductionPackagesItTouches(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := t.TempDir()
	mod := filepath.Join(repo, "factory")
	put(t, mod, "go.mod", "module example.com/toy\n\ngo 1.22\n")
	put(t, mod, "internal/calc/calc.go", "package calc\n\nfunc Add(a, b int) int { return a + b }\n")
	put(t, mod, "tests/unit/a_test.go", "package unit\n\nimport \"testing\"\n\nfunc TestOld(t *testing.T) {}\nfunc TestMoved(t *testing.T) {}\n")
	put(t, mod, "tests/unit/b_test.go", "package unit\n\nimport \"testing\"\n\nfunc TestGone(t *testing.T) {}\n")
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "base")
	gitIn(t, repo, "checkout", "-q", "-b", "change")

	put(t, mod, "internal/calc/calc.go", "package calc\n\nfunc Add(a, b int) int { return b + a }\n")
	put(t, mod, "tests/unit/a_test.go", "package unit\n\nimport \"testing\"\n\nfunc TestOld(t *testing.T) {}\n")
	put(t, mod, "tests/unit/b_test.go", "package unit\n\nimport \"testing\"\n\nfunc TestMoved(t *testing.T) {}\n")
	put(t, mod, "tests/unit/new_test.go", "package unit\n\nimport (\n\t\"testing\"\n\n\t\"example.com/toy/internal/calc\"\n)\n\nfunc TestNew(t *testing.T) { _ = calc.Add(1, 1) }\n")
	put(t, mod, "tests/e2e/e_test.go", "package e2e\n\nimport \"testing\"\n\nfunc TestE2E(t *testing.T) {}\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "change")

	got, err := mutate.ChangedSince(context.Background(), mod, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.NewTests) != 1 || got.NewTests[0].ID != "tests/unit.TestNew" {
		t.Errorf("new tests %+v, want only tests/unit.TestNew (TestMoved only moved to another file; TestE2E is not in the unit tier)", got.NewTests)
	}
	if !slices.Equal(got.Packages, []string{"internal/calc"}) {
		t.Errorf("packages %v, want [internal/calc]", got.Packages)
	}
}

func TestChangedSinceSkipsDirectoriesOfNestedModules(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := t.TempDir()
	mod := filepath.Join(repo, "factory")
	put(t, mod, "go.mod", "module example.com/toy\n\ngo 1.22\n")
	put(t, mod, "internal/calc/calc.go", "package calc\n\nfunc Add(a, b int) int { return a + b }\n")
	put(t, mod, "bench/product/go.mod", "module example.com/product\n\ngo 1.22\n")
	put(t, mod, "bench/product/ledger/ledger.go", "package ledger\n")
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "base")
	gitIn(t, repo, "checkout", "-q", "-b", "change")

	put(t, mod, "internal/calc/calc.go", "package calc\n\nfunc Add(a, b int) int { return b + a }\n")
	put(t, mod, "bench/product/ledger/ledger.go", "package ledger\n\nvar X = 1\n")
	put(t, mod, "bench/product/go.mod", "module example.com/product\n\ngo 1.22\n\n// changed\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "change")

	got, err := mutate.ChangedSince(context.Background(), mod, "main")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Packages, []string{"internal/calc"}) {
		t.Errorf("packages %v, want only [internal/calc]: bench/product is a separate module", got.Packages)
	}
}
