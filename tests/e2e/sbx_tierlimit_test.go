package e2e

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// The time limits are real: a tier whose tests outlast the limit is killed at
// the limit, the result says it overran, and the build before it is untimed.
// This runs the real runner for the full 10 s and 20 s, so it lives in e2e.

func sbxTier(t *testing.T, tier string, spec runner.TierSpec) (runner.TierResult, time.Duration) {
	t.Helper()
	spec.Tier, spec.Dir = tier, t.TempDir()
	started := time.Now()
	res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}}.RunTier(spec)
	if err != nil {
		t.Fatal(err)
	}
	return res, time.Since(started)
}

func TestSbxUnitTierIsKilledAtTenSeconds(t *testing.T) {
	t.Parallel()
	res, took := sbxTier(t, "unit", runner.TierSpec{Command: []string{"sh", "-c", "sleep 12"}})
	if !res.Test.TimedOut || !res.Overran("unit") || res.Test.ExitCode != -9 {
		t.Errorf("test = %+v", res.Test)
	}
	if took < 9900*time.Millisecond || took > 10600*time.Millisecond {
		t.Errorf("killed after %v, want about 10 s", took)
	}
}

func TestSbxFastTierFinishesAndDoesNotOverran(t *testing.T) {
	t.Parallel()
	res, _ := sbxTier(t, "unit", runner.TierSpec{Command: []string{"sh", "-c", "sleep 1"}})
	if res.Test.TimedOut || res.Overran("unit") || res.Test.ExitCode != 0 {
		t.Errorf("test = %+v", res.Test)
	}
}

func TestSbxBuildLongerThanTheTestLimitIsNotTimed(t *testing.T) {
	t.Parallel()
	res, _ := sbxTier(t, "unit", runner.TierSpec{
		BuildCommand: []string{"sh", "-c", "sleep 12"}, BuildTimeoutS: 60,
		Command: []string{"sh", "-c", "sleep 1"},
	})
	if res.Build == nil || res.Build.TimedOut || res.Build.ExitCode != 0 || res.BuildFailed() {
		t.Errorf("build = %+v", res.Build)
	}
	if res.Build.DurationS < 12 {
		t.Errorf("build took %v s, want 12 or more", res.Build.DurationS)
	}
	if res.Test.TimedOut || res.Test.ExitCode != 0 || res.Overran("unit") {
		t.Errorf("test = %+v: the long build must not count against the tier limit", res.Test)
	}
}
