package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// The one test that runs a real Vitest: the core's reporter flags must make Vitest print a
// report that ParseVitestJSON reads, and the line it finds must be the assertion's. It needs a
// `vitest` binary on PATH (npm i -g vitest, or node_modules/.bin on PATH) and no network.
func TestRealVitestPrintsAReportTheCoreReadsWithTheFailingLine(t *testing.T) {
	t.Parallel()
	bin, err := exec.LookPath("vitest")
	if err != nil {
		t.Skip("vitest is not on PATH; install it to run this test against a real Vitest")
	}
	dir := t.TempDir()
	test := "test('adds', () => {\n  expect(1 + 1).toBe(2)\n})\n\ntest('fails', () => {\n  expect(1 + 1).toBe(3)\n})\n"
	if err := os.WriteFile(filepath.Join(dir, "sum.test.ts"), []byte(test), 0o644); err != nil {
		t.Fatal(err)
	}
	argv, ok := tdd.WithVitestJSON([]string{bin, "run", "--globals", "--root", dir})
	if !ok {
		t.Fatalf("%v is not recognised as a Vitest command", argv)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput() // exit 1: a test failed
	report := tdd.ParseVitestJSON(string(out))
	if !report.Found || len(report.Unloaded) != 0 || len(report.Failed) != 1 {
		t.Fatalf("report %+v from:\n%s", report, out)
	}
	if f := report.Failed[0]; f.Name != "fails" || f.Line != 6 || filepath.Base(f.File) != "sum.test.ts" {
		t.Errorf("failure %+v, want the test 'fails' at sum.test.ts:6", f)
	}
}
