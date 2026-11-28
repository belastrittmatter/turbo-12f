package mutate_test

import (
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// The cage tests skip on a kernel that reports no Landlock, so a detection
// that wrongly says "none" would let every one of them skip and pass. This
// asks the kernel the same question in a different way.
func TestLandlockABIIsWhatTheKernelReports(t *testing.T) {
	t.Parallel()
	const (
		sysLandlockCreateRuleset     = 444 // the same on every architecture
		landlockCreateRulesetVersion = 1
	)
	want := 0
	if v, _, errno := syscall.Syscall(sysLandlockCreateRuleset, 0, 0, landlockCreateRulesetVersion); errno == 0 {
		want = int(v)
	}
	if got := sandbox.LandlockABI(); got != want {
		t.Errorf("LandlockABI() = %d, the kernel says %d", got, want)
	}
	if got := sandbox.LandlockAvailable(); got != (want >= 4) {
		t.Errorf("LandlockAvailable() = %v with ABI %d, want %v", got, want, want >= 4)
	}
}
