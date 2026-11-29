package ui_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func shortAdminSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "t12a-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "admin.sock")
}

func startAdminServer(t *testing.T, srv *ui.Server) string {
	t.Helper()
	sock := shortAdminSocket(t)
	closeAdmin, err := srv.StartAdmin(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeAdmin()
		srv.Close()
	})
	return sock
}

func TestAdminStatusIdleAndCommit(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := &ui.Server{
		Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing"),
		BuildCommit: "deadbeef1234", BuildTime: "2026-11-25T10:00:00Z", StartedAt: time.Now().UTC(),
	}
	a.srv = srv.Handler()
	sock := startAdminServer(t, srv)

	st, err := ui.FetchAdminStatus(t.Context(), sock, false)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Idle || st.Phase != "serving" || st.Commit != "deadbeef1234" || len(st.ActiveJobs) != 0 || st.PreviewRunning || st.ExternalBusy {
		t.Fatalf("unexpected idle status: %+v", st)
	}
}

func TestAdminSocketPathRespectsEnvOverride(t *testing.T) {
	t.Setenv("T12_ADMIN_SOCKET", "")
	if got := ui.AdminSocketPath("/tmp/home"); got != filepath.Join("/tmp/home", "admin.sock") {
		t.Fatalf("default AdminSocketPath = %q", got)
	}
	t.Setenv("T12_ADMIN_SOCKET", "/run/t12-admin.sock")
	if got := ui.AdminSocketPath("/tmp/home"); got != "/run/t12-admin.sock" {
		t.Fatalf("overridden AdminSocketPath = %q", got)
	}
}

func TestAdminDrainBlocksOnActiveBuild(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := a.scriptedT12(t, "")
	sock := startAdminServer(t, srv)
	op := a.operator()
	const req = "r-20261122-100000-aaaa"

	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("build: %d %s", rec.Code, rec.Body.String())
	}
	a.lastCall(t, 1)

	st, err := ui.FetchAdminStatus(t.Context(), sock, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Idle || len(st.ActiveJobs) != 1 || st.ActiveJobs[0].Kind != "run" {
		t.Fatalf("status while building = %+v", st)
	}

	drainedSt, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if drained || drainedSt.Idle || len(drainedSt.ActiveJobs) != 1 {
		t.Fatalf("drain while building = (%+v, %v), want busy", drainedSt, drained)
	}
	c := a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return c.Job == "run" })
	if !c.Working {
		t.Fatalf("build stopped after refused drain: %+v", c)
	}
}

func TestAdminPreviewHandling(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := a.scriptedT12(t, "")
	sock := startAdminServer(t, srv)
	op := a.operator()

	if rec := a.post("/api/r/"+bakeryReq+"/preview", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	a.lastCall(t, 1)

	st, err := ui.FetchAdminStatus(t.Context(), sock, false)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Idle || !st.PreviewRunning || len(st.ActiveJobs) != 0 {
		t.Fatalf("status with preview (waitPreview=false) = %+v", st)
	}

	stWait, drainedWait, err := ui.RequestAdminDrain(t.Context(), sock, true, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if drainedWait || stWait.Idle || !stWait.PreviewRunning {
		t.Fatalf("drain with waitPreview=true = (%+v, %v), want busy", stWait, drainedWait)
	}

	stNoWait, drainedNoWait, err := ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !drainedNoWait || stNoWait.Phase != "draining" {
		t.Fatalf("drain with waitPreview=false = (%+v, %v), want drained", stNoWait, drainedNoWait)
	}
}

func TestAdminDrainRejectsNewWorkAndExpiresHold(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := a.scriptedT12(t, "")
	timers := &fakeTimers{}
	srv.AfterFunc = timers.afterFunc
	sock := startAdminServer(t, srv)
	op := a.operator()

	st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 150*time.Millisecond)
	if err != nil || !drained || st.Phase != "draining" {
		t.Fatalf("drain(150ms) = (%+v, %v, %v)", st, drained, err)
	}

	rec := a.post("/api/r/"+bakeryReq+"/build", nil, op)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "restarting for an update") {
		t.Fatalf("build while draining = %d %s", rec.Code, rec.Body.String())
	}

	timers.fireAll(t)
	if rec = a.post("/api/r/"+bakeryReq+"/build", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("drain hold did not expire: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAdminDrainBlocksOnExternalActivityLock(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := a.scriptedT12(t, "")
	sock := startAdminServer(t, srv)

	entered := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := a.home.WithActivity(func() error {
			close(entered)
			<-release
			return nil
		}); err != nil {
			t.Error(err)
		}
	})
	<-entered

	st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if drained || !st.ExternalBusy || st.Idle {
		t.Fatalf("drain while external activity held = (%+v, %v)", st, drained)
	}

	close(release)
	wg.Wait()

	st, drained, err = ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second)
	if err != nil || !drained || st.ExternalBusy {
		t.Fatalf("drain after external activity released = (%+v, %v, %v)", st, drained, err)
	}
}

func TestAdminDrainBlocksOnActiveObserverTurn(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	if _, err := a.home.Append(bakeryReq, record.Event{Type: record.EvConfirmed, Detail: map[string]any{"acceptor": "lan@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(a.acc.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.acc.Dir, "agent.json"), []byte(`{"harness":"omp","model":"fake/model"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeT12 := filepath.Join(t.TempDir(), "t12")
	if err := exefile.Write(fakeT12, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var sessionDone atomic.Bool
	doneTick := make(chan struct{}, 1)
	tickCh := make(chan struct{}, 1)
	var once sync.Once
	srv := &ui.Server{
		Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: fakeT12,
		Observer: ui.Observer{
			Every: 20 * time.Millisecond,
			Session: func(_ omprpc.Spec) omprpc.Outcome {
				once.Do(func() { close(started) })
				<-release
				sessionDone.Store(true)
				return omprpc.Outcome{Status: "error", Detail: "cancelled"}
			},
			OnTick: func() {
				select {
				case tickCh <- struct{}{}:
				default:
				}
				if sessionDone.Load() {
					select {
					case doneTick <- struct{}{}:
					default:
					}
				}
			},
		},
	}
	a.srv = srv.Handler()
	sock := startAdminServer(t, srv)

	if rec := a.post("/api/observer", url.Values{"on": {"true"}, "conversations": {bakeryReq}}, op); rec.Code != http.StatusOK {
		t.Fatalf("switch observer on: %d %s", rec.Code, rec.Body.String())
	}
	waitSignal(t, started, 10*time.Second, "observer never started deciding")

	st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if drained || st.Idle || st.ObserverState != string(observer.Deciding) {
		t.Fatalf("drain during observer decision = (%+v, %v), want busy deciding", st, drained)
	}

	close(release)
	waitSignal(t, doneTick, 5*time.Second, "observer tick never finished after session release")
	for {
		select {
		case <-tickCh:
		default:
		}
		st, drained, err = ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if drained {
			break
		}
		if st.ObserverState == string(observer.Deciding) {
			t.Fatalf("drain did not succeed after observer finished: %+v", st)
		}
		waitSignal(t, tickCh, 5*time.Second, "observer tick never settled before drain")
	}
}

func TestAdminDrainRejectsStartRequestWith409(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := a.scriptedT12(t, "")
	sock := startAdminServer(t, srv)
	op := a.operator()

	if st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second); err != nil || !drained {
		t.Fatalf("drain = (%+v, %v, %v)", st, drained, err)
	}
	rec := a.post("/api/requests", url.Values{"text": {"Create a bakery site"}, "project": {"bakery-blog"}}, op)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "restarting for an update") {
		t.Fatalf("POST /api/requests while draining = %d %s, want 409", rec.Code, rec.Body.String())
	}
}

func TestAdminDrainNegativeAndZeroHold(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	shutdownCh := make(chan struct{}, 1)
	srv := &ui.Server{
		Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing"),
		AfterFunc: func(d time.Duration, _ func()) func() bool {
			t.Errorf("unexpected AfterFunc(%v) for negative or zero hold", d)
			return func() bool { return false }
		},
		OnShutdown: func() {
			select {
			case shutdownCh <- struct{}{}:
			default:
			}
		},
	}
	a.srv = srv.Handler()
	sock := startAdminServer(t, srv)

	if _, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, -5*time.Second); err == nil || drained {
		t.Fatalf("negative hold drain = (%v, %v), want error", drained, err)
	}
	select {
	case <-shutdownCh:
		t.Fatalf("negative hold triggered shutdown")
	default:
	}

	st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 0)
	if err != nil || !drained || st.Phase != "closing" {
		t.Fatalf("zero hold drain = (%+v, %v, %v), want closing", st, drained, err)
	}
	waitSignal(t, shutdownCh, 2*time.Second, "zero hold drain did not call OnShutdown")
}

func TestAdminStartRefusesNonSocketAndPreservesReplacementSocket(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv1 := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing")}
	srv1.Handler()

	dir, err := os.MkdirTemp("/tmp", "t12sock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	regular := filepath.Join(dir, "regular")
	if err := os.WriteFile(regular, []byte("keep-me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := srv1.StartAdmin(regular); err == nil {
		t.Fatal("StartAdmin succeeded over regular file")
	}
	data, err := os.ReadFile(regular)
	if err != nil || string(data) != "keep-me" {
		t.Fatalf("StartAdmin overwrote non-socket file: %q err=%v", data, err)
	}

	sock := filepath.Join(dir, "admin.sock")
	close1, err := srv1.StartAdmin(sock)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(sock); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %v err=%v, want 0600", info.Mode().Perm(), err)
	}

	if err := os.Remove(sock); err != nil {
		t.Fatal(err)
	}
	srv2 := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing")}
	srv2.Handler()
	close2, err := srv2.StartAdmin(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer close2()

	close1()
	if _, err := ui.FetchAdminStatus(t.Context(), sock, false); err != nil {
		t.Fatalf("close1 unlinked replacement server socket: %v", err)
	}
}

func TestAdminSocketPathShortensLongHome(t *testing.T) {
	t.Setenv("T12_ADMIN_SOCKET", "")
	longHome := filepath.Join("/tmp", strings.Repeat("a", 120))
	got := ui.AdminSocketPath(longHome)
	if len(got) >= 100 {
		t.Fatalf("AdminSocketPath(%d bytes) = %q (%d bytes), want < 100", len(longHome), got, len(got))
	}
	if ui.AdminSocketPath(longHome) != got {
		t.Fatal("AdminSocketPath is not deterministic")
	}
}

func TestAdminStartCreatesPrivateSocket(t *testing.T) {
	t.Parallel()
	sock := filepath.Join(filepath.Dir(shortAdminSocket(t)), "sub", "admin.sock")
	srv := &ui.Server{T12: filepath.Join(t.TempDir(), "missing")}
	srv.Handler()
	stop, err := srv.StartAdmin(sock)
	if err != nil {
		t.Fatalf("StartAdmin: %v", err)
	}
	defer stop()

	info, err := os.Stat(sock)
	if err != nil {
		t.Fatalf("stat socket: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("socket mode = %#o, want 0600", perm)
	}
	dirInfo, err := os.Stat(filepath.Dir(sock))
	if err != nil {
		t.Fatalf("stat socket dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("socket dir mode = %#o, want 0700", perm)
	}
}

func TestAdminStatusNotIdleWhileClosingAndClosed(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	entering := make(chan struct{})
	release := make(chan struct{})
	srv := &ui.Server{
		Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing"),
		OnShutdown: func() {
			close(entering)
			<-release
		},
	}
	srv.Handler()
	sock := shortAdminSocket(t)
	closeAdmin, err := srv.StartAdmin(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAdmin()
	finish := sync.OnceFunc(func() {
		close(release)
		srv.Close()
	})
	t.Cleanup(finish)

	st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 0)
	if err != nil || !drained || st.Phase != "closing" || st.Idle {
		t.Fatalf("drain(0) = (phase=%q idle=%v, drained=%v, err=%v)", st.Phase, st.Idle, drained, err)
	}
	<-entering

	closingSt, err := ui.FetchAdminStatus(t.Context(), sock, false)
	if err != nil {
		t.Fatal(err)
	}
	if closingSt.Phase != "closing" || closingSt.Idle {
		t.Fatalf("closing status = (phase=%q idle=%v), want closing/not-idle", closingSt.Phase, closingSt.Idle)
	}
	finish()

	closedSt, err := ui.FetchAdminStatus(t.Context(), sock, false)
	if err != nil {
		t.Fatal(err)
	}
	if closedSt.Phase != "closed" || closedSt.Idle {
		t.Fatalf("closed status = (phase=%q idle=%v), want closed/not-idle", closedSt.Phase, closedSt.Idle)
	}
}

func TestAdminStatusAndDrainConcurrentNoSpuriousExternalBusy(t *testing.T) {
	t.Parallel()
	h, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &ui.Server{Home: h, OnShutdown: func() {}}
	sock := startAdminServer(t, srv)

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			st, err := ui.FetchAdminStatus(t.Context(), sock, false)
			if err != nil {
				errs <- fmt.Errorf("status error: %w", err)
				return
			}
			if st.ExternalBusy {
				errs <- fmt.Errorf("spurious ExternalBusy in status: %+v", st)
			}
		}()
	}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 2*time.Second)
			if err != nil {
				errs <- fmt.Errorf("drain error: %w", err)
				return
			}
			if !drained || st.ExternalBusy {
				errs <- fmt.Errorf("unexpected drain result drained=%v status=%+v", drained, st)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestAdminSocketPathIgnoresUnsafeXDGRuntimeDir(t *testing.T) {
	longHome := filepath.Join("/tmp", strings.Repeat("b", 120))

	t.Setenv("T12_ADMIN_SOCKET", "")
	t.Setenv("XDG_RUNTIME_DIR", "/tmp")
	if got := ui.AdminSocketPath(longHome); !strings.HasPrefix(got, "/tmp/t12-") || strings.Count(strings.TrimPrefix(got, "/tmp/"), "/") != 1 {
		t.Fatalf("AdminSocketPath with XDG_RUNTIME_DIR=/tmp = %q, want /tmp/t12-<uid>/ fallback", got)
	}

	sharedDir, err := os.MkdirTemp("/tmp", "t12-xdg755-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sharedDir) })
	if err := os.Chmod(sharedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", sharedDir)
	if got := ui.AdminSocketPath(longHome); filepath.Dir(got) == sharedDir {
		t.Fatalf("AdminSocketPath used 0755 XDG_RUNTIME_DIR %q", got)
	}

	privDir, err := os.MkdirTemp("/tmp", "t12-xdgpriv-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(privDir) })
	symRoot, err := os.MkdirTemp("/tmp", "t12-xdgsym-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(symRoot) })
	symDir := filepath.Join(symRoot, "xdg")
	if err := os.Symlink(privDir, symDir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", symDir)
	if got := ui.AdminSocketPath(longHome); filepath.Dir(got) == symDir {
		t.Fatalf("AdminSocketPath used symlinked XDG_RUNTIME_DIR %q", got)
	}
	t.Setenv("XDG_RUNTIME_DIR", symDir+"/")
	if got := ui.AdminSocketPath(longHome); filepath.Dir(got) == symDir {
		t.Fatalf("AdminSocketPath used trailing-slash symlinked XDG_RUNTIME_DIR %q", got)
	}
}

func TestStartAdminRejectsUnsafeSocketParentDirs(t *testing.T) {
	a := newApp(t)
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing")}

	badPermDir, err := os.MkdirTemp("/tmp", "t12-perm-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(badPermDir) })
	if err := os.Chmod(badPermDir, 0o775); err != nil {
		t.Fatal(err)
	}
	if closeFn, err := srv.StartAdmin(filepath.Join(badPermDir, "admin.sock")); err == nil {
		closeFn()
		t.Fatal("StartAdmin succeeded inside 0775 dir under /tmp")
	}
	t.Chdir(badPermDir)
	if closeFn, err := srv.StartAdmin("./admin.sock"); err == nil {
		closeFn()
		t.Fatal("StartAdmin succeeded for relative ./admin.sock inside 0775 dir under /tmp")
	}
	if varTmpDir, err := os.MkdirTemp("/var/tmp", "t12-world-"); err == nil {
		t.Cleanup(func() { _ = os.RemoveAll(varTmpDir) })
		if err := os.Chmod(varTmpDir, 0o777); err != nil {
			t.Fatal(err)
		}
		if closeFn, err := srv.StartAdmin(filepath.Join(varTmpDir, "admin.sock")); err == nil {
			closeFn()
			t.Fatal("StartAdmin succeeded inside 0777 dir under /var/tmp")
		}
	}

	targetDir, err := os.MkdirTemp("/tmp", "t12-symtarget-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(targetDir) })
	symRoot, err := os.MkdirTemp("/tmp", "t12-symroot-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(symRoot) })
	symDir := filepath.Join(symRoot, "link")
	if err := os.Symlink(targetDir, symDir); err != nil {
		t.Fatal(err)
	}
	if closeFn, err := srv.StartAdmin(filepath.Join(symDir, "admin.sock")); err == nil {
		closeFn()
		t.Fatal("StartAdmin succeeded inside symlinked parent dir under /tmp")
	}
}
