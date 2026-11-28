package mutate_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

func TestRunDrainsWorkersAndFeederBeforeReturningOnEarlySaveError(t *testing.T) {
	mod := t.TempDir()
	pkgDir := filepath.Join(mod, "pkg")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte("module example.com/drain\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `package pkg

func Calc(a, b int) int {
	if a > b {
		return a + b
	}
	if a < b {
		return b - a
	}
	return a * b
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "calc.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	testSrc := `package pkg

import "testing"

func TestCalc(t *testing.T) {
	if Calc(3, 1) != 4 || Calc(1, 3) != 2 || Calc(2, 2) != 4 {
		t.Fatal("bad calc")
	}
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "calc_test.go"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	baseline := runtime.NumGoroutine()
	reportDir := t.TempDir()
	err := mutate.Run(context.Background(), mutate.Config{
		Module:    mod,
		Pkgs:      []string{"./pkg"},
		Tests:     [][]string{{"./pkg"}},
		Report:    reportDir,
		SaveEvery: 1,
		Jobs:      4,
		Timeout:   30 * time.Second,
		Out:       io.Discard,
		Now:       time.Now,
	})
	if err == nil {
		t.Fatal("expected error writing report to directory, got nil")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("goroutines leaked after Run returned: got %d, baseline %d", runtime.NumGoroutine(), baseline)
}
