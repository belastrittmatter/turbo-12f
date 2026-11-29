package ui

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestStartAdminChmodFallbackRequiresPrivateParentDir(t *testing.T) {
	prev := chmodSocket
	t.Cleanup(func() { chmodSocket = prev })

	base, err := os.MkdirTemp("", "t12u-")
	if err != nil {
		t.Fatal(err)
	}
	if len(filepath.Join(base, "shared", "admin.sock")) >= maxUnixSockLen {
		_ = os.RemoveAll(base)
		base, err = os.MkdirTemp("/tmp", "t12u-")
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })

	srv := &Server{Home: recordtest.New(t), T12: filepath.Join(t.TempDir(), "missing")}
	srv.Handler()

	sharedDir := filepath.Join(base, "shared")
	if err := os.MkdirAll(sharedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sharedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sharedSock := filepath.Join(sharedDir, "admin.sock")

	for _, symErr := range []error{syscall.EINVAL, syscall.ENOTSUP} {
		chmodCalled := false
		chmodSocket = func(string, os.FileMode) error {
			chmodCalled = true
			return symErr
		}
		if _, err := srv.StartAdmin(sharedSock); err == nil {
			t.Fatalf("expected StartAdmin to fail closed on %v in 0755 dir", symErr)
		}
		if !chmodCalled {
			t.Fatalf("StartAdmin failed before reaching chmodSocket on %s", sharedSock)
		}
		if _, statErr := os.Stat(sharedSock); !os.IsNotExist(statErr) {
			t.Fatalf("expected failed StartAdmin to remove %s, stat=%v", sharedSock, statErr)
		}
	}

	privDir := filepath.Join(base, "priv")
	if err := os.MkdirAll(privDir, 0o700); err != nil {
		t.Fatal(err)
	}
	privSock := filepath.Join(privDir, "admin.sock")

	chmodSocket = func(string, os.FileMode) error { return syscall.EINVAL }
	stop, err := srv.StartAdmin(privSock)
	if err != nil {
		t.Fatalf("expected EINVAL in 0700 dir to succeed: %v", err)
	}
	stop()

	chmodSocket = func(string, os.FileMode) error { return syscall.EPERM }
	if _, err := srv.StartAdmin(privSock); err == nil {
		t.Fatal("expected non-EINVAL/ENOTSUP error to fail even in 0700 dir")
	}
}
