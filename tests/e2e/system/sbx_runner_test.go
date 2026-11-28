package system

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// sbxGone is true once pid no longer runs: reaped, or (where /proc says so) a zombie waiting for init.
func sbxGone(pid int) bool {
	if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		return true
	}
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	rest := string(stat[strings.LastIndexByte(string(stat), ')')+1:])
	return strings.HasPrefix(strings.TrimSpace(rest), "Z")
}

func TestSbxRunKillsTheWholeProcessGroupAtTheTimeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	// The shell starts a grandchild that holds stdout open, then waits for it.
	obs, err := runner.Run(runner.Spec{
		Argv:    []string{"sh", "-c", `sleep 30 & echo $! > "$1"; wait`, "sh", pidFile},
		Dir:     dir,
		Timeout: 400 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the grandchild never started: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if !obs.TimedOut || obs.ExitCode != -int(syscall.SIGKILL) {
		t.Errorf("TimedOut=%t ExitCode=%d, want true and -9", obs.TimedOut, obs.ExitCode)
	}
	if obs.DurationS < 0.4 || obs.DurationS > 1.8 {
		t.Errorf("duration %.3f s: killed at the timeout, not before and not after the wait delay", obs.DurationS)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !sbxGone(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !sbxGone(pid) {
		t.Errorf("the grandchild %d survived the timeout", pid)
	}
}

func TestSbxRunRecordsWhatTheCommandDid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	argv := []string{"sh", "-c", `pwd; echo "$T12_X"; echo oops >&2; sleep 0.2; exit 3`}
	obs, err := runner.Run(runner.Spec{Argv: argv, Dir: dir, Timeout: 10 * time.Second, Env: map[string]string{"T12_X": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	realDir, _ := filepath.EvalSymlinks(dir)
	if !slices.Equal(obs.Argv, argv) {
		t.Errorf("argv = %v", obs.Argv)
	}
	if want := realDir + "\nv\n"; obs.Stdout != want && obs.Stdout != dir+"\nv\n" {
		t.Errorf("stdout = %q, want the cwd and the env value", obs.Stdout)
	}
	if obs.Stderr != "oops\n" || obs.ExitCode != 3 || obs.TimedOut || obs.Sandbox != "none" {
		t.Errorf("observation = %+v", obs)
	}
	if obs.DurationS < 0.2 || obs.DurationS > 2 {
		t.Errorf("duration = %v, want about 0.2", obs.DurationS)
	}
	if ms := obs.DurationS * 1000; math.Abs(ms-math.Round(ms)) > 1e-6 {
		t.Errorf("duration %v is not rounded to a millisecond", obs.DurationS)
	}
	// The observation owns its argv: changing the caller's slice later changes nothing.
	argv[0] = "changed"
	if obs.Argv[0] != "sh" {
		t.Error("the observation shares the caller's argv slice")
	}
}
