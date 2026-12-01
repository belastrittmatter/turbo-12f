package procgroup_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/procgroup"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const helperEnv = "PROCGROUP_TEST_HELPER"

// TestMain lets the test binary stand in for t12: it starts a session the way t12 does and then waits for a signal.
func TestMain(m *testing.M) {
	if how := os.Getenv(helperEnv); how != "" {
		var hooks []func()
		if marker := os.Getenv("PROCGROUP_TEST_MARKER"); marker != "" {
			hooks = append(hooks, func() { _ = os.WriteFile(marker, []byte("saved"), 0o600) })
		}
		stop := procgroup.ExitOnSignal(2*time.Second, hooks...)
		pidFile := os.Getenv("PROCGROUP_TEST_PIDFILE")
		argv := []string{"sh", "-c", "echo $$ > '" + pidFile + "'; exec sleep 60"}
		switch how {
		case "hook":
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o600) // listening now
			time.Sleep(time.Minute)
		case "omprpc":
			p, err := omprpc.OSStarter{}.Start(argv, "", nil)
			if err != nil {
				os.Exit(3)
			}
			p.Wait()
		case "runner":
			_, _ = runner.Run(runner.Spec{Argv: argv})
		}
		stop()
		os.Exit(4)
	}
	os.Exit(m.Run())
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		raw, _ := os.ReadFile(path)
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("the session never wrote its pid to %s", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func gone(pid int, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A session started in a group of its own, and what it started, end when KillAll runs.
func TestKillAllEndsEveryTrackedGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	p, err := omprpc.OSStarter{}.Start([]string{"sh", "-c", "sleep 60 & echo $! > '" + pidFile + "'; wait"}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	child := readPID(t, pidFile)
	waited := make(chan int, 1)
	go func() { waited <- p.Wait() }()
	procgroup.KillAll(2 * time.Second)
	select {
	case code := <-waited:
		if code != -int(syscall.SIGTERM) {
			t.Errorf("the session ended with %d, want SIGTERM", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the session outlived KillAll")
	}
	if !gone(child, 3*time.Second) {
		t.Errorf("the session's child %d outlived KillAll", child)
	}
}

// SIGTERM to a t12 that started a session ends the session too, and t12 exits 143.
func TestSignalEndsTheSessionsATwelveStarted(t *testing.T) {
	for _, how := range []string{"omprpc", "runner"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			pidFile := filepath.Join(t.TempDir(), "pid")
			helper := exec.Command(os.Args[0], "-test.run=^$")
			helper.Env = append(os.Environ(), helperEnv+"="+how, "PROCGROUP_TEST_PIDFILE="+pidFile)
			if err := helper.Start(); err != nil {
				t.Fatal(err)
			}
			session := readPID(t, pidFile)
			if err := helper.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			_ = helper.Wait()
			if code := helper.ProcessState.ExitCode(); code != 143 {
				t.Errorf("the helper exited %d, want 143", code)
			}
			if !gone(session, 3*time.Second) {
				_ = syscall.Kill(session, syscall.SIGKILL)
				t.Errorf("the session %d outlived the signal", session)
			}
		})
	}
}

// What the process has to save before it is gone is saved after the sessions end and before it exits.
func TestSignalRunsTheExitHooks(t *testing.T) {
	dir := t.TempDir()
	pidFile, marker := filepath.Join(dir, "pid"), filepath.Join(dir, "marker")
	helper := exec.Command(os.Args[0], "-test.run=^$")
	helper.Env = append(os.Environ(), helperEnv+"=hook", "PROCGROUP_TEST_PIDFILE="+pidFile, "PROCGROUP_TEST_MARKER="+marker)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	readPID(t, pidFile)
	if err := helper.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	_ = helper.Wait()
	if code := helper.ProcessState.ExitCode(); code != 143 {
		t.Errorf("the helper exited %d, want 143", code)
	}
	if saved, _ := os.ReadFile(marker); string(saved) != "saved" {
		t.Errorf("the exit hook did not run before the exit: %q", saved)
	}
}
