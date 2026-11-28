//go:build linux

package unit

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// The cage is available from ABI 4, which has no ioctl right: a ruleset that handles it is refused
// by the kernel and every caged command would fail.
func TestSbxCageHandlesOnlyTheFilesystemRightsTheABIKnows(t *testing.T) {
	t.Parallel()
	const (
		ioctlDev    = 1 << 15
		refer       = 1 << 13
		truncate    = 1 << 14
		resolveUnix = 1 << 16
	)
	if sandbox.HandledFSAccess(4)&ioctlDev != 0 {
		t.Error("ABI 4 handles the ABI 5 ioctl right")
	}
	for _, abi := range []int{5, 6, 9} {
		if sandbox.HandledFSAccess(abi)&ioctlDev == 0 {
			t.Errorf("ABI %d leaves ioctl on devices unrestricted", abi)
		}
	}
	for _, abi := range []int{4, 5, 9} {
		if got := sandbox.HandledFSAccess(abi); got&truncate == 0 || got&refer == 0 {
			t.Errorf("ABI %d: refer or truncate is not handled: %#x", abi, got)
		}
	}
	if sandbox.HandledFSAccess(8)&resolveUnix != 0 || sandbox.HandledFSAccess(9)&resolveUnix == 0 {
		t.Error("the unix-socket right is handled from ABI 9 only")
	}
}
