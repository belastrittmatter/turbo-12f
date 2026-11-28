package system

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

// A docker client killed at the timeout leaves its container running; the run removes it by the
// name it gave it.
func TestRunRemovesTheNamedContainerWhenADockerRunTimesOut(t *testing.T) {
	// Not parallel: the fake docker is found through the process PATH.
	bin := t.TempDir()
	runArgv, rmArgv := filepath.Join(bin, "run.txt"), filepath.Join(bin, "rm.txt")
	script := "#!/bin/sh\nif [ \"$1\" = run ]; then for a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + runArgv + "'; exec sleep 30; fi\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + rmArgv + "'\n"
	if err := exefile.Write(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	root := t.TempDir()
	obs, err := runner.Run(runner.Spec{Argv: []string{"true"}, Dir: root, Timeout: 500 * time.Millisecond,
		Sandbox: &runner.Sandbox{Worktree: root, VerifyHome: root, Adapter: "docker", Image: "img"}})
	if err != nil || !obs.TimedOut {
		t.Fatalf("observation %+v, err %v", obs, err)
	}
	raw, _ := os.ReadFile(runArgv)
	run := strings.Split(strings.TrimSpace(string(raw)), "\n")
	i := slices.Index(run, "--name")
	if i < 0 || i+1 >= len(run) || !strings.HasPrefix(run[i+1], "t12-verify-") {
		t.Fatalf("docker run has no container name: %v", run)
	}
	raw, _ = os.ReadFile(rmArgv)
	if got := strings.Split(strings.TrimSpace(string(raw)), "\n"); !slices.Equal(got, []string{"rm", "-f", run[i+1]}) {
		t.Errorf("docker was asked %v after the timeout, want rm -f %s", got, run[i+1])
	}
}
