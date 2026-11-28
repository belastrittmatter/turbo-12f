package unit

import (
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func TestSbxTierLimitsAreCoreConstants(t *testing.T) {
	t.Parallel()
	if runner.UnitLimit != 10*time.Second {
		t.Errorf("unit limit is %v, want 10s", runner.UnitLimit)
	}
	if got, ok := runner.Limit("unit"); !ok || got != 10*time.Second {
		t.Errorf("Limit(unit) = %v, %t, want 10s", got, ok)
	}
	for _, tier := range []string{"integration", "e2e", "", "Unit", "smoke"} {
		if got, ok := runner.Limit(tier); ok || got != 0 {
			t.Errorf("Limit(%q) = %v, %t, want no limit", tier, got, ok)
		}
	}
}

func TestSbxRunTierRefusesATierWithoutAFixedLimit(t *testing.T) {
	t.Parallel()
	// The command does not exist: a refusal must come before anything runs.
	tiers := runner.Tiers{Lock: runner.TimedLock{Path: t.TempDir() + "/lock"}}
	for _, tier := range []string{"e2e", "", "nightly", "integration"} {
		_, err := tiers.RunTier(runner.TierSpec{Tier: tier, Command: []string{"/nonexistent/t12-tests"}, Dir: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "no fixed time limit") {
			t.Errorf("RunTier(%q) = %v, want the no-limit refusal", tier, err)
		}
	}
}

func sbxObserved(seconds float64, timedOut bool) runner.Observation {
	return runner.Observation{DurationS: seconds, TimedOut: timedOut}
}

func TestSbxOverranMeansKilledOrPastTheLimit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		tier string
		obs  runner.Observation
		want bool
	}{
		{"unit just under", "unit", sbxObserved(9.999, false), false},
		{"unit exactly at the limit", "unit", sbxObserved(10, false), false},
		{"unit just over", "unit", sbxObserved(10.001, false), true},
		{"unit killed by the timer", "unit", sbxObserved(9.5, true), true},
		{"the retired integration tier has no limit", "integration", sbxObserved(3600, false), false},
		{"e2e has no limit", "e2e", sbxObserved(3600, false), false},
		{"e2e timed out is still no tier overrun", "e2e", sbxObserved(3600, true), false},
	} {
		if got := (runner.TierResult{Test: c.obs}).Overran(c.tier); got != c.want {
			t.Errorf("%s: Overran = %t, want %t", c.name, got, c.want)
		}
	}
}

func TestSbxBuildFailedMeansTheBuildRanAndDidNotSucceed(t *testing.T) {
	t.Parallel()
	ok, failed, killed := runner.Observation{}, runner.Observation{ExitCode: 2}, runner.Observation{TimedOut: true} // exit 0: it finished as the timer fired
	for _, c := range []struct {
		name  string
		build *runner.Observation
		want  bool
	}{
		{"no build step", nil, false},
		{"build succeeded", &ok, false},
		{"build exited non-zero", &failed, true},
		{"build timed out", &killed, true},
	} {
		if got := (runner.TierResult{Build: c.build}).BuildFailed(); got != c.want {
			t.Errorf("%s: BuildFailed = %t, want %t", c.name, got, c.want)
		}
	}
}
