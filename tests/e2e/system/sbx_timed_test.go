package system

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// sbxStamped is the command that appends "<tag> start|end <ns>" lines to file around a pause.
func sbxStamped(file, tag string) []string {
	return []string{"sh", "-c",
		`echo "$1 start $(date +%s%N)" >> "$2"; sleep 0.3; echo "$1 end $(date +%s%N)" >> "$2"`, "sh", tag, file}
}

func TestSbxTimedLockSerialisesTwoTimedRuns(t *testing.T) {
	t.Parallel()
	lock := runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}
	log := filepath.Join(t.TempDir(), "log")
	var wg sync.WaitGroup
	for _, tag := range []string{"A", "B"} {
		wg.Go(func() {
			res, err := runner.Tiers{Lock: lock}.RunTier(runner.TierSpec{Tier: "unit", Command: sbxStamped(log, tag), Dir: t.TempDir()})
			if err != nil || res.Test.ExitCode != 0 {
				t.Errorf("%s: %+v, %v", tag, res.Test, err)
			}
		})
	}
	wg.Wait()
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 4 {
		t.Fatalf("log has %d lines: %q", len(lines), raw)
	}
	var last int64
	for i, line := range lines {
		f := strings.Fields(line)
		ns, _ := strconv.ParseInt(f[2], 10, 64)
		wantKind := []string{"start", "end"}[i%2]
		if f[1] != wantKind || f[0] != strings.Fields(lines[i-i%2])[0] || ns < last {
			t.Fatalf("the two timed runs overlapped:\n%s", raw)
		}
		last = ns
	}
}

func TestSbxTimedWaitingForTheLockIsNotCountedInTheRun(t *testing.T) {
	t.Parallel()
	lock := runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}
	held, release := make(chan struct{}), make(chan struct{})
	holder := make(chan error, 1)
	go func() {
		holder <- lock.Hold(func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	time.AfterFunc(900*time.Millisecond, func() { close(release) })
	started := time.Now()
	res, err := runner.Tiers{Lock: lock}.RunTier(runner.TierSpec{Tier: "unit", Command: []string{"sleep", "0.2"}, Dir: t.TempDir()})
	waited := time.Since(started)
	if err != nil || res.Test.ExitCode != 0 {
		t.Fatalf("%+v, %v", res.Test, err)
	}
	if err := <-holder; err != nil {
		t.Fatal(err)
	}
	if waited < 800*time.Millisecond {
		t.Fatalf("the run did not wait for the lock (%v)", waited)
	}
	if res.Test.DurationS < 0.2 || res.Test.DurationS > 0.7 {
		t.Errorf("duration_s = %v: the lock wait of %v leaked into the timed run", res.Test.DurationS, waited)
	}
	if res.Overran("unit") {
		t.Error("a run that waited for the lock overran")
	}
}

func TestSbxTierBuildIsKilledAtItsOwnTimeoutAndSkipsTheTests(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	marker := filepath.Join(dir, "tests-ran")
	res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(dir, "lock")}}.RunTier(runner.TierSpec{
		Tier: "e2e", Timeout: 30 * time.Second, BuildCommand: []string{"sleep", "20"}, BuildTimeoutS: 1,
		Command: []string{"touch", marker}, Dir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Build == nil || !res.Build.TimedOut || res.Build.DurationS > 1.9 || !res.BuildFailed() {
		t.Errorf("build = %+v", res.Build)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the tests ran after a build timeout")
	}
}
