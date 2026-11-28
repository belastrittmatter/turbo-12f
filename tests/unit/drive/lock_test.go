package drive_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
)

func envFor(stdout, stderr *bytes.Buffer) drive.Env {
	return drive.Env{Stdout: stdout, Stderr: stderr, BinDir: "/no/such/install", Getenv: os.Getenv,
		Files: fstest.MapFS{"adapters/omp/guard.ts": {Data: []byte("//")}, "prompts/omp-worker.md": {Data: []byte("#")}}}
}

// A second runner on one state home is refused while the first holds runner.lock, and the lock
// is the real file lock: it is free again the moment its holder lets go.
func TestASecondRunnerOnTheSameHomeIsRefused(t *testing.T) {
	home := t.TempDir()
	holder, err := os.OpenFile(filepath.Join(home, "runner.lock"), os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := drive.Main([]string{"--home", home}, envFor(&stdout, &stderr)); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if got := stderr.String(); got != "error: another runner is driving this state home\n" {
		t.Errorf("stderr = %q", got)
	}
	if stdout.Len() != 0 {
		t.Errorf("a refused runner printed %q", stdout.String())
	}

	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := drive.Main([]string{"--home", home}, envFor(&stdout, &stderr)); code != 1 {
		t.Errorf("exit code = %d, want 1 (no board: nothing is installed)", code)
	}
	if !strings.HasPrefix(stdout.String(), "worker: omp profile t12-worker; the final answer is a host tool call\n") ||
		!strings.Contains(stderr.String(), "error: board failed:") {
		t.Errorf("a runner that holds the lock goes on: stdout %q stderr %q", stdout.String(), stderr.String())
	}
	holder2, err := os.OpenFile(filepath.Join(home, "runner.lock"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer holder2.Close()
	if err := syscall.Flock(int(holder2.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Errorf("the runner kept its lock after it ended: %v", err)
	}
}

func TestAUsageErrorExitsTwoBeforeTheLockIsTaken(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := drive.Main([]string{"--home", home, "--role-model", "reviewer"}, envFor(&stdout, &stderr)); code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "t12-runner: error: --role-model 'reviewer': expected ROLE=VALUE") {
		t.Errorf("stderr = %q", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(home, "runner.lock")); err == nil || stdout.Len() != 0 {
		t.Errorf("a refused command line took the lock (%v) or printed %q", err, stdout.String())
	}
}
