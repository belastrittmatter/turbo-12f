package system

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func TestSbxTimedLockIsReleasedWhenTheHolderFails(t *testing.T) {
	t.Parallel()
	lock := runner.TimedLock{Path: filepath.Join(t.TempDir(), "nested", "dir", "lock")}
	boom := errors.New("boom")
	if err := lock.Hold(func() error { return boom }); err != boom {
		t.Fatalf("Hold returned %v, want the function's error", err)
	}
	done := make(chan error, 1)
	go func() { done <- lock.Hold(func() error { return nil }) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the lock stayed held after its holder failed")
	}
}

func TestSbxTimedDefaultLockPath(t *testing.T) {
	// Not parallel: it reads the process environment.
	t.Setenv("T12_TIMED_LOCK", "")
	if got := runner.DefaultLock().Path; got != "/tmp/t12-timed-run.lock" {
		t.Errorf("default lock = %q", got)
	}
	t.Setenv("T12_TIMED_LOCK", "/tmp/elsewhere.lock")
	if got := runner.DefaultLock().Path; got != "/tmp/elsewhere.lock" {
		t.Errorf("T12_TIMED_LOCK was ignored: %q", got)
	}
}

func TestSbxTierFailingBuildSkipsTheTests(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	marker := filepath.Join(dir, "tests-ran")
	res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(dir, "lock")}}.RunTier(runner.TierSpec{
		Tier: "unit", BuildCommand: []string{"sh", "-c", "echo compile error >&2; exit 3"}, BuildTimeoutS: 30,
		Command: []string{"touch", marker}, Dir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Build == nil || res.Build.ExitCode != 3 || !strings.Contains(res.Build.Stderr, "compile error") || !res.BuildFailed() {
		t.Errorf("build = %+v", res.Build)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the tests ran after a failed build")
	}
	if res.Test.Argv != nil || res.Overran("unit") {
		t.Errorf("skipped tests left an observation: %+v", res.Test)
	}
}

func TestSbxTierPassingBuildRunsTheTestsAfterIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	order := filepath.Join(dir, "order")
	res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(dir, "lock")}}.RunTier(runner.TierSpec{
		Tier: "unit", BuildCommand: []string{"sh", "-c", `echo build >> "$1"`, "sh", order},
		Command: []string{"sh", "-c", `echo test >> "$1"`, "sh", order}, Dir: dir,
	})
	if err != nil || res.BuildFailed() || res.Overran("unit") {
		t.Fatalf("%+v, %v", res, err)
	}
	if got, _ := os.ReadFile(order); string(got) != "build\ntest\n" {
		t.Errorf("order = %q", got)
	}
	if res.Build == nil || res.Build.ExitCode != 0 || res.Test.ExitCode != 0 {
		t.Errorf("result = %+v", res)
	}
}

func TestSbxTierWithoutABuildStepRunsOnlyTheTests(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(dir, "lock")}}.RunTier(runner.TierSpec{
		Tier: "unit", Command: []string{"echo", "tested"}, Dir: dir,
	})
	if err != nil || res.Build != nil || res.BuildFailed() || strings.TrimSpace(res.Test.Stdout) != "tested" {
		t.Errorf("%+v, %v", res, err)
	}
}

func TestSbxTierMissingTestCommandIsALaunchError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(dir, "lock")}}.RunTier(runner.TierSpec{
		Tier: "unit", Command: []string{"t12-no-such-test-runner"}, Dir: dir,
	})
	if err == nil || !strings.Contains(err.Error(), "cannot launch") {
		t.Errorf("err = %v", err)
	}
}
