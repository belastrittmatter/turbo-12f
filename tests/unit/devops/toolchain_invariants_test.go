package devops_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func TestAHostWithoutLandlockGetsNoToolchainDirsForItsCage(t *testing.T) {
	if sandbox.LandlockAvailable() {
		t.Skip("this host has Landlock, which is what reads T12_TOOLCHAIN_DIRS")
	}
	bin := filepath.Join(t.TempDir(), "node-install", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"node", "npm"} {
		if err := os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("T12_TOOLCHAIN_DIRS", "")
	dirs, err := devops.UseHostToolchain()
	if err != nil || dirs != "" || os.Getenv("T12_TOOLCHAIN_DIRS") != "" {
		t.Fatalf("UseHostToolchain = %q, %v; T12_TOOLCHAIN_DIRS = %q: only the Landlock cage reads it, a docker image brings its own node", dirs, err, os.Getenv("T12_TOOLCHAIN_DIRS"))
	}
}
