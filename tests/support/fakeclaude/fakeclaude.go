// Package fakeclaude stands in for the `claude` program of a role's real session path: Install points
// ccrpc.Cmd at a script that records its argv and environment and exits before any call, so a test sees
// what the role would start Claude Code with. Tests that use it must not run in parallel (ccrpc.Cmd is global).
package fakeclaude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
)

// Install replaces ccrpc.Cmd until the test ends; the returned func reads what the last session started with.
func Install(t *testing.T) func() (argv []string, env map[string]string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+dir+"/argv'\nenv > '"+dir+"/env'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := ccrpc.Cmd
	ccrpc.Cmd = []string{script}
	t.Cleanup(func() { ccrpc.Cmd = old })
	return func() ([]string, map[string]string) {
		a, errA := os.ReadFile(filepath.Join(dir, "argv"))
		e, errE := os.ReadFile(filepath.Join(dir, "env"))
		if errA != nil || errE != nil {
			t.Fatalf("the fake claude never ran: %v %v", errA, errE)
		}
		env := map[string]string{}
		for _, kv := range strings.Split(string(e), "\n") {
			if k, v, ok := strings.Cut(kv, "="); ok {
				env[k] = v
			}
		}
		return strings.Split(strings.TrimSuffix(string(a), "\n"), "\n"), env
	}
}
