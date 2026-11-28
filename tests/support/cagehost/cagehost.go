// Package cagehost tells a test whether it runs inside a Landlock cage, as the factory's own tiers do
// when it verifies this repository. Every such cage denies TCP, so a test that needs a loopback
// connection, or a control run outside any cage, skips there. CI and a developer's shell run it.
package cagehost

import (
	"errors"
	"net"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// Inside is true when a loopback TCP connection to a listener of our own is refused with EACCES,
// the way Landlock refuses it. Every cage the factory builds denies TCP, so the probe finds each
// of them; nothing else answers that connection with EACCES.
var Inside = sync.OnceValue(func() bool {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return errors.Is(err, syscall.EACCES)
	}
	defer ln.Close()
	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		return errors.Is(err, syscall.EACCES)
	}
	conn.Close()
	return false
})

// SkipInside skips the test when it runs inside a cage; why says what the test needs.
func SkipInside(t testing.TB, why string) {
	t.Helper()
	if Inside() {
		t.Skip("inside a Landlock cage, which denies TCP: " + why)
	}
}

// SkipUnlessUnixSocketsDenied skips the test on a kernel whose Landlock cannot confine unix sockets
// (ABI < 9; older kernels get fewer rules). The cage then leaves the host's sockets reachable, which
// is the gap the probe reports, so a test that needs a passing probe or a denied connect cannot run.
func SkipUnlessUnixSocketsDenied(t testing.TB) {
	t.Helper()
	if abi := sandbox.LandlockABI(); abi < 9 {
		t.Skipf("Landlock ABI %d cannot confine unix sockets (needs 9)", abi)
	}
}
