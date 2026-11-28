package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func putDockerOnPath(t *testing.T, runBody string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = run ]; then\n" + runBody + "\nfi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestOnlyADockerContainerMayGetTheNetwork(t *testing.T) {
	t.Parallel()
	for _, adapter := range []string{"", "none", "landlock"} {
		dir := t.TempDir()
		marker := filepath.Join(dir, "ran")
		_, err := runner.Run(runner.Spec{Argv: []string{"touch", marker}, Dir: dir, Timeout: 5 * time.Second,
			Sandbox: &runner.Sandbox{Worktree: dir, VerifyHome: t.TempDir(), Adapter: adapter, Network: true}})
		if err == nil {
			t.Errorf("adapter %q ran a networked command", adapter)
		}
		if _, statErr := os.Stat(marker); statErr == nil {
			t.Errorf("adapter %q launched the networked command on the host", adapter)
		}
	}
}

func TestACommandTimedInsideItsContainerReadsItsOwnTimeAndIsNotKilledForTheContainersTime(t *testing.T) {
	putDockerOnPath(t, "sleep 0.6\necho out\necho noise >&2\necho 't12-command-ns 200000000' >&2")
	dir := t.TempDir()
	sb := &runner.Sandbox{Worktree: dir, VerifyHome: t.TempDir(), Adapter: "docker", Image: "img"}
	obs, err := runner.Run(runner.Spec{Argv: []string{"true"}, Dir: dir, Sandbox: sb, Timeout: 300 * time.Millisecond, TimeInCage: true})
	if err != nil {
		t.Fatal(err)
	}
	if obs.TimedOut || obs.ExitCode != 0 {
		t.Fatalf("the container's start and stop counted against the limit: %+v", obs)
	}
	if obs.DurationS != 0.2 || obs.CageS < 0.3 {
		t.Errorf("duration %.3f cage %.3f: want the command's own 0.2 s and the rest as the cage's", obs.DurationS, obs.CageS)
	}
	if obs.Stdout != "out\n" || obs.Stderr != "noise\n" {
		t.Errorf("stdout %q stderr %q: the clock's line must not reach the output", obs.Stdout, obs.Stderr)
	}
}

func TestACommandWithoutTheCageClockLineKeepsTheWallTime(t *testing.T) {
	putDockerOnPath(t, "sleep 0.4\necho out")
	dir := t.TempDir()
	sb := &runner.Sandbox{Worktree: dir, VerifyHome: t.TempDir(), Adapter: "docker", Image: "img"}
	obs, err := runner.Run(runner.Spec{Argv: []string{"true"}, Dir: dir, Sandbox: sb, Timeout: 5 * time.Second, TimeInCage: true})
	if err != nil {
		t.Fatal(err)
	}
	if obs.DurationS < 0.4 || obs.CageS != 0 || obs.Stdout != "out\n" {
		t.Errorf("a killed command or an image whose date cannot print nanoseconds: %+v", obs)
	}
}

func TestAHostCommandTimedInCageIsStillKilledAtItsLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	obs, err := runner.Run(runner.Spec{Argv: []string{"sleep", "5"}, Dir: dir, Timeout: 300 * time.Millisecond, TimeInCage: true,
		Sandbox: &runner.Sandbox{Worktree: dir, VerifyHome: t.TempDir(), Adapter: "none"}})
	if err != nil {
		t.Fatal(err)
	}
	if !obs.TimedOut || obs.DurationS > 3 || obs.CageS != 0 {
		t.Errorf("only a docker command gets the cage allowance: %+v", obs)
	}
}
