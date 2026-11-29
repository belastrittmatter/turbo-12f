// Package runner holds the end-to-end tests of the omp runner: the built t12-runner drives queued
// tasks through the built t12 with the fake omp and the fake model (tests/support/bin) in a toy Go
// project repo (tests/support/runnerfix). TestMain builds every program once, into one folder.
package runner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

var (
	// bins holds the built programs; shared holds the folders of the runs tests share.
	bins, shared string
	// slots caps how many runs are built and driven at once: every run compiles Go and runs real
	// test processes, and the core refuses a unit tier that a busy machine slows past its 10 s.
	slots = make(chan struct{}, 4)
	// schemas are the database schemas of the shared runs; they outlive their first test and TestMain drops them.
	schemas dbtest.Keep
	// sharedHomes is the folder and state home of every shared run, made once by the first test that asks.
	sharedMu    sync.Mutex
	sharedHomes = map[*runnerfix.Shared]sharedHome{}
)

type sharedHome struct {
	root string
	h    record.Home
}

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
	schemas.Drop()
	os.RemoveAll(dir)
	cleanup()
	os.Exit(code)
}

// fixture is a fixture in a folder of this test.
func fixture(t *testing.T, o runnerfix.Options) *runnerfix.Fixture {
	t.Helper()
	slot(t)
	if o.Home.DB == nil {
		o.Home = recordtest.New(t)
	}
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
	// The schema is made with the real t, before the once: a Skip inside the once would poison every test.
	sh := sharedHomeOf(t, s)
	return s.Get(t, func(rt runnerfix.T) *runnerfix.Fixture {
		slot(t)
		o.Home = sh.h
		f := runnerfix.New(rt, sh.root, bins, o)
		f.Drive(d)
		return f
	})
}

// sharedHomeOf is the folder and the state home (a kept schema) of a shared run; every shared run has its own
// schema because all of them hold the task demo-1.
func sharedHomeOf(t *testing.T, s *runnerfix.Shared) sharedHome {
	t.Helper()
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if sh, ok := sharedHomes[s]; ok {
		return sh
	}
	root, err := os.MkdirTemp(shared, "run-")
	if err != nil {
		t.Fatal(err)
	}
	sh := sharedHome{root: root, h: recordtest.Kept(t, &schemas, filepath.Join(root, "state"))}
	sharedHomes[s] = sh
	return sh
}

// gitOutput runs git in dir.
func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}
