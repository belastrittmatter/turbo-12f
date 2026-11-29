package unit

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestUIPropagatesExitCode3(t *testing.T) {
	binDir := t.TempDir()
	stub := filepath.Join(binDir, "t12-ui")
	if err := exefile.Write(stub, []byte("#!/bin/sh\necho '{\"idle\":false}'\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	var out, errOut bytes.Buffer
	code := cli.Main([]string{"ui", "--drain"}, &out, &errOut, realDeps(recordtest.New(t)))
	if code != 3 {
		t.Fatalf("t12 ui --drain exit = %d, want 3 (out=%q err=%q)", code, out.String(), errOut.String())
	}
	if strings.Contains(errOut.String(), "error:") {
		t.Fatalf("unexpected error prefix in stderr: %q", errOut.String())
	}
}

func TestMutatingCommandsWaitForExclusiveActivityLock(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	homeDir := h.Dir
	rel, busy, err := h.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		t.Fatalf("TryExclusiveActivity = (%v, %v, %v)", rel != nil, busy, err)
	}

	done := make(chan int, 1)
	var out, errOut bytes.Buffer
	go func() {
		done <- cli.Main([]string{"access", "set-password", "--home", homeDir, "--email", "op@example.com", "--password", "cli-secret-123", "--operator"}, &out, &errOut, realDeps(h))
	}()

	select {
	case code := <-done:
		rel()
		t.Fatalf("access set-password finished with %d while the exclusive activity lease was held", code)
	case <-time.After(50 * time.Millisecond):
	}

	rel()
	if code := <-done; code != 0 {
		t.Fatalf("access set-password after lock release = %d (%s)", code, errOut.String())
	}
}

func TestPauseWithDashHReasonWaitsForExclusiveActivityLock(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	homeDir := h.Dir
	rel, busy, err := h.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		t.Fatalf("TryExclusiveActivity = (%v, %v, %v)", rel != nil, busy, err)
	}

	done := make(chan int, 1)
	var out, errOut bytes.Buffer
	go func() {
		done <- cli.Main([]string{"pause", "--home", homeDir, "--task-id", "t12-missing", "--reason", "-h"}, &out, &errOut, realDeps(h))
	}()

	select {
	case code := <-done:
		rel()
		t.Fatalf("pause with --reason -h finished with %d while the exclusive activity lease was held", code)
	case <-time.After(50 * time.Millisecond):
	}

	rel()
	if code := <-done; code == 0 {
		t.Fatalf("pause for missing task unexpectedly succeeded")
	}
}

func TestAccessSetPasswordInvalidUsageDoesNotBlockOnExclusiveActivityLock(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	homeDir := h.Dir
	rel, busy, err := h.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		t.Fatalf("TryExclusiveActivity = (%v, %v, %v)", rel != nil, busy, err)
	}
	defer rel()

	done := make(chan int, 1)
	var out, errOut bytes.Buffer
	go func() {
		done <- cli.Main([]string{"access", "set-password", "--home", homeDir}, &out, &errOut, realDeps(h))
	}()

	select {
	case code := <-done:
		if code != 2 {
			t.Fatalf("invalid set-password exit = %d, want 2 (%s)", code, errOut.String())
		}
	case <-time.After(time.Second):
		t.Fatal("invalid set-password blocked on the exclusive activity lease")
	}
}

type signalingReader struct {
	r    io.Reader
	once sync.Once
	ch   chan struct{}
}

func (s *signalingReader) Read(p []byte) (int, error) {
	s.once.Do(func() { close(s.ch) })
	return s.r.Read(p)
}

func TestAccessSetPasswordStdinPromptDoesNotHoldActivityLockWhileReading(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	homeDir := h.Dir

	pr, pw := io.Pipe()
	reading := make(chan struct{})
	deps := realDeps(h)
	deps.Stdin = &signalingReader{r: pr, ch: reading}

	done := make(chan int, 1)
	var out, errOut bytes.Buffer
	go func() {
		done <- cli.Main([]string{"access", "set-password", "--home", homeDir, "--email", "op@example.com", "--operator"}, &out, &errOut, deps)
	}()

	select {
	case <-reading:
	case <-time.After(time.Second):
		_ = pw.Close()
		t.Fatal("set-password did not start reading stdin")
	}
	rel, busy, err := h.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		_ = pw.Close()
		t.Fatalf("TryExclusiveActivity while waiting for stdin = (rel=%v, busy=%v, err=%v), want lock free", rel != nil, busy, err)
	}
	rel()

	if _, err := pw.Write([]byte("cli-secret-123\n")); err != nil {
		t.Fatal(err)
	}
	_ = pw.Close()

	if code := <-done; code != 0 {
		t.Fatalf("set-password via stdin = %d (%s)", code, errOut.String())
	}
}

// realDeps is cli.Real over the home's database.
func realDeps(h record.Home) cli.Deps {
	deps := cli.Real()
	deps.DB = h.DB
	return deps
}

// requestLease is the lease a request lock of the kind is held under.
func requestLease(kind record.RequestLock, req string) string {
	return "req:" + string(kind) + ":" + req
}

// holdLease takes the lease as another command would hold it, until release (or the end of the test).
func holdLease(t *testing.T, h record.Home, name string) func() {
	t.Helper()
	l, err := h.DB.AcquireLease(context.Background(), name, db.NewOwner("other"), time.Minute)
	if err != nil {
		t.Fatalf("lease %s: %v", name, err)
	}
	var once sync.Once
	release := func() { once.Do(func() { _ = l.Release(context.Background()) }) }
	t.Cleanup(release)
	return release
}

func TestConfirmAndRunAcquirePerRequestLocks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		lockKind record.RequestLock
		args     func(homeDir, req string) []string
	}{
		{"ask-context", record.LockContext, func(homeDir, req string) []string {
			return []string{"ask", "--home", homeDir, "--request", req, "--answer", "hi"}
		}},
		{"ask-ask", record.LockAsk, func(homeDir, req string) []string {
			return []string{"ask", "--home", homeDir, "--request", req, "--answer", "hi"}
		}},
		{"confirm", record.LockConfirm, func(homeDir, req string) []string {
			return []string{"confirm", "--home", homeDir, "--request", req, "--acceptor", "op", "--name", "bakery"}
		}},
		{"run-merge-lock", record.LockRunMerge, func(homeDir, req string) []string {
			return []string{"run", "--home", homeDir, "--request", req}
		}},
		{"run", record.LockRun, func(homeDir, req string) []string {
			return []string{"run", "--home", homeDir, "--request", req}
		}},
		{"release-signoff", record.LockRelease, func(homeDir, req string) []string {
			return []string{"release", "signoff", "--home", homeDir, "--request", req}
		}},
		{"release-hold", record.LockRelease, func(homeDir, req string) []string {
			return []string{"release", "hold", "--home", homeDir, "--request", req, "--why", "waiting"}
		}},
		{"release-merge-release", record.LockRelease, func(homeDir, req string) []string {
			return []string{"release", "merge", "--home", homeDir, "--request", req}
		}},
		{"release-merge-run-merge", record.LockRunMerge, func(homeDir, req string) []string {
			return []string{"release", "merge", "--home", homeDir, "--request", req}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := recordtest.New(t)
			homeDir := h.Dir
			const req = "r-20261125-212436-7ecd"
			unlock := holdLease(t, h, requestLease(tc.lockKind, req))

			done := make(chan int, 1)
			cliDone := make(chan struct{})
			var out, errOut bytes.Buffer
			go func() {
				defer close(cliDone)
				done <- cli.Main(tc.args(homeDir, req), &out, &errOut, realDeps(h))
			}()
			t.Cleanup(func() {
				unlock()
				<-cliDone
			})

			select {
			case code := <-done:
				t.Fatalf("command finished with %d while %s lock was held", code, tc.lockKind.Name(req))
			case <-time.After(50 * time.Millisecond):
			}

			unlock()
			if code := <-done; code == 0 {
				t.Fatalf("expected missing request failure after lock release, got 0")
			}
		})
	}
}

func TestAskHoldsContextAndAskLocksAndReleaseMergeDoesNotAcquireRunLock(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	homeDir := h.Dir
	const req = "r-20261125-212436-7ecf"
	prodDir := filepath.Join(t.TempDir(), "bakery-blog")
	cat, err := project.Embedded("web-app")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devops.InitProject(prodDir, cat, "bakery-blog", ""); err != nil {
		t.Fatal(err)
	}

	var sawContext, sawAsk, sawConfirm bool
	deps := realDeps(h)
	deps.AskSession = func(omprpc.Spec) omprpc.Outcome {
		sawContext = h.RequestLocked(record.LockContext, req)
		sawAsk = h.RequestLocked(record.LockAsk, req)
		sawConfirm = h.RequestLocked(record.LockConfirm, req)
		return omprpc.Outcome{Status: "error", Detail: "stop"}
	}

	for _, args := range [][]string{
		{"ask", "--home", homeDir, "--id", req, "--project-dir", prodDir, "A bakery blog"},
		{"ask", "--home", homeDir, "--request", req, "--answer", "Warm and calm"},
	} {
		sawContext, sawAsk, sawConfirm = false, false, false
		var out, errOut bytes.Buffer
		if code := cli.Main(args, &out, &errOut, deps); code == 0 {
			t.Fatalf("%v unexpectedly succeeded", args)
		}
		if !sawContext || !sawAsk || sawConfirm {
			t.Fatalf("%v locks inside session: context=%v ask=%v confirm=%v", args, sawContext, sawAsk, sawConfirm)
		}
		if h.RequestLocked(record.LockContext, req) || h.RequestLocked(record.LockAsk, req) {
			t.Fatalf("%v left ask locks held after return", args)
		}
	}

	unlockRun := holdLease(t, h, requestLease(record.LockRun, req))
	defer unlockRun()
	done := make(chan int, 1)
	cliDone := make(chan struct{})
	var out, errOut bytes.Buffer
	go func() {
		defer close(cliDone)
		done <- cli.Main([]string{"release", "merge", "--home", homeDir, "--request", req}, &out, &errOut, realDeps(h))
	}()
	t.Cleanup(func() {
		<-cliDone
	})
	select {
	case code := <-done:
		if code == 0 {
			t.Fatalf("expected missing request failure for release merge, got 0")
		}
	case <-time.After(time.Second):
		t.Fatal("release merge blocked on LockRun")
	}
}

func TestReleaseGateDoesNotAcquireLocks(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	homeDir := h.Dir
	rel, busy, err := h.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		t.Fatalf("TryExclusiveActivity = (%v, %v, %v)", rel != nil, busy, err)
	}
	defer rel()

	const req = "r-20261125-212436-7ecd"
	unlockRelease := holdLease(t, h, requestLease(record.LockRelease, req))
	unlockRunMerge := holdLease(t, h, requestLease(record.LockRunMerge, req))
	unlockRun := holdLease(t, h, requestLease(record.LockRun, req))
	defer unlockRun()
	defer unlockRunMerge()
	defer unlockRelease()

	done := make(chan int, 1)
	cliDone := make(chan struct{})
	var out, errOut bytes.Buffer
	go func() {
		defer close(cliDone)
		done <- cli.Main([]string{"release", "gate", "--home", homeDir, "--request", req}, &out, &errOut, realDeps(h))
	}()
	t.Cleanup(func() {
		<-cliDone
	})

	select {
	case code := <-done:
		if code == 0 {
			t.Fatalf("expected missing request failure for release gate, got 0")
		}
	case <-time.After(time.Second):
		t.Fatal("release gate blocked on locks")
	}
}
