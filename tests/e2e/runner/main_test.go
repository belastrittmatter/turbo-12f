// Package runner holds the end-to-end tests of the omp runner: the built t12-runner drives queued
// tasks through the built t12 with the fake omp and the fake model (tests/support/bin) in a toy Go
// product repo (tests/support/runnerfix). TestMain builds every program once, into one folder.
package runner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

var (
	// bins holds the built programs; shared holds the folders of the runs tests share.
	bins, shared string
	// slots caps how many runs are built and driven at once: every run compiles Go and runs real
	// test processes, and the core refuses a unit tier that a busy machine slows past its 10 s.
	slots = make(chan struct{}, 4)
)

// slot holds one of the slots until the test ends.
func slot(t *testing.T) {
	t.Helper()
	slots <- struct{}{}
	t.Cleanup(func() { <-slots })
}

func TestMain(m *testing.M) {
	// The programs are built into the private folder: the fixtures hard link them, and a hard link
	// does not cross file systems.
	cleanup := privatetmp.Setup()
	dir, err := os.MkdirTemp("", "t12-runner-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bins, shared = filepath.Join(dir, "bin"), filepath.Join(dir, "shared")
	for _, d := range []string{bins, shared} {
		if err := os.Mkdir(d, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	runnerfix.TimedLock = filepath.Join(dir, "timed.lock")
	code := 1
	if err := runnerfix.Build(bins); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else {
		code = m.Run()
	}
	os.RemoveAll(dir)
	cleanup()
	os.Exit(code)
}

// fixture is a fixture in a folder of this test.
func fixture(t *testing.T, o runnerfix.Options) *runnerfix.Fixture {
	t.Helper()
	slot(t)
	return runnerfix.New(t, t.TempDir(), bins, o)
}

// driven is a fixture that the runner has driven once.
func driven(t *testing.T, o runnerfix.Options, d runnerfix.Drive) *runnerfix.Fixture {
	t.Helper()
	f := fixture(t, o)
	f.Drive(d)
	return f
}

// sharedRun builds a driven fixture once for the tests that only read what it left behind. Its folder
// is not the test's: the first test to ask would delete it when it ends.
func sharedRun(t *testing.T, s *runnerfix.Shared, o runnerfix.Options, d runnerfix.Drive) *runnerfix.Fixture {
	t.Helper()
	return s.Get(t, func(rt runnerfix.T) *runnerfix.Fixture {
		slot(t)
		root, err := os.MkdirTemp(shared, "run-")
		if err != nil {
			rt.Fatalf("%v", err)
		}
		f := runnerfix.New(rt, root, bins, o)
		f.Drive(d)
		return f
	})
}

// gitOutput runs git in dir.
func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}
