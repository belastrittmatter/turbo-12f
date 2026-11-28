package ui_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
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

type fakeTimerEntry struct {
	fn      func()
	stopped bool
	fired   bool
}

type fakeTimers struct {
	mu      sync.Mutex
	entries []*fakeTimerEntry
}

func (ft *fakeTimers) afterFunc(_ time.Duration, fn func()) func() bool {
	ft.mu.Lock()
	e := &fakeTimerEntry{fn: fn}
	ft.entries = append(ft.entries, e)
	ft.mu.Unlock()
	return func() bool {
		ft.mu.Lock()
		defer ft.mu.Unlock()
		if e.stopped || e.fired {
			return false
		}
		e.stopped = true
		return true
	}
}

func (ft *fakeTimers) snapshot() []*fakeTimerEntry {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return append([]*fakeTimerEntry(nil), ft.entries...)
}

func (ft *fakeTimers) isStopped(e *fakeTimerEntry) bool {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return e.stopped
}

func (ft *fakeTimers) fireEntry(e *fakeTimerEntry) bool {
	ft.mu.Lock()
	if e.stopped || e.fired {
		ft.mu.Unlock()
		return false
	}
	e.fired = true
	ft.mu.Unlock()
	e.fn()
	return true
}

func (ft *fakeTimers) fireAll(t *testing.T) {
	t.Helper()
	fired := 0
	for _, e := range ft.snapshot() {
		if ft.fireEntry(e) {
			fired++
		}
	}
	if fired == 0 {
		t.Fatal("expected at least one pending fake timer")
	}
}

func waitSignal(t *testing.T, ch <-chan struct{}, timeout time.Duration, msg string) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatal(msg)
	}
}

func TestAdminShutdownRequiresDrain(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	shutdownCh := make(chan struct{}, 1)
	srv := &ui.Server{
		Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing"),
		OnShutdown: func() {
			select {
			case shutdownCh <- struct{}{}:
			default:
			}
		},
	}
	a.srv = srv.Handler()
	sock := startAdminServer(t, srv)

	if err := ui.RequestAdminShutdown(context.Background(), sock); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("shutdown before drain = %v, want 409", err)
	}
	if st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second); err != nil || !drained {
		t.Fatalf("drain = (%+v, %v, %v)", st, drained, err)
	}
	if err := ui.RequestAdminShutdown(context.Background(), sock); err != nil {
		t.Fatalf("shutdown after drain: %v", err)
	}
	waitSignal(t, shutdownCh, 2*time.Second, "OnShutdown was not called")
}

func TestAdminStartBeforeHandlerRace(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	if _, err := a.home.Append(bakeryReq, record.Event{Type: record.EvConfirmed, Detail: map[string]any{"acceptor": "lan@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(a.acc.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.acc.Dir, "agent.json"), []byte(`{"harness":"omp","model":"fake/model"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := observer.WriteSetting(a.acc.Dir, observer.Setting{On: true, By: "op@example.com", Since: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	fakeT12 := filepath.Join(t.TempDir(), "t12")
	if err := exefile.Write(fakeT12, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var sessions, ticks atomic.Int32
	tickCh := make(chan struct{}, 1)
	srv := &ui.Server{
		Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: fakeT12,
		Observer: ui.Observer{
			Every: 5 * time.Millisecond,
			Session: func(_ omprpc.Spec) omprpc.Outcome {
				sessions.Add(1)
				return omprpc.Outcome{Status: "error", Detail: "unexpected"}
			},
			OnTick: func() {
				ticks.Add(1)
				select {
				case tickCh <- struct{}{}:
				default:
				}
			},
		},
	}
	sock := startAdminServer(t, srv)

	var wg sync.WaitGroup
	wg.Go(func() {
		_ = srv.Handler()
	})
	wg.Go(func() {
		_, _ = ui.FetchAdminStatus(t.Context(), sock, false)
	})
	wg.Go(func() {
		_, _, _ = ui.RequestAdminDrain(t.Context(), sock, false, 2*time.Second)
	})
	wg.Wait()

	for {
		_, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if drained {
			break
		}
		waitSignal(t, tickCh, 2*time.Second, "drain did not succeed after observer tick")
	}
	before := sessions.Load()
	targetTicks := ticks.Load() + 3
	for ticks.Load() < targetTicks {
		waitSignal(t, tickCh, 2*time.Second, "observer ticks stopped while drained")
	}
	if after := sessions.Load(); after != before {
		t.Fatalf("observer ran new session while drained: before=%d after=%d", before, after)
	}
}

func TestAdminDrainTimerRaceWithRenewAndShutdown(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	shutdownCh := make(chan struct{}, 1)
	timers := &fakeTimers{}
	srv := &ui.Server{
		Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing"),
		AfterFunc: timers.afterFunc,
		OnShutdown: func() {
			select {
			case shutdownCh <- struct{}{}:
			default:
			}
		},
	}
	a.srv = srv.Handler()
	sock := startAdminServer(t, srv)

	if _, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 40*time.Millisecond); err != nil || !drained {
		t.Fatalf("initial drain = (%v, %v)", drained, err)
	}
	snap := timers.snapshot()
	if len(snap) != 1 {
		t.Fatalf("expected 1 armed timer after initial drain, got %d", len(snap))
	}
	t1 := snap[0]
	if _, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 2*time.Second); err != nil || !drained {
		t.Fatalf("renewed drain = (%v, %v)", drained, err)
	}
	if !timers.isStopped(t1) {
		t.Fatal("initial drain timer was not stopped on renew")
	}
	t1.fn()
	st, err := ui.FetchAdminStatus(t.Context(), sock, false)
	if err != nil || st.Phase != "draining" {
		t.Fatalf("phase reverted after old timer expired: st=%+v err=%v", st, err)
	}

	if err := ui.RequestAdminShutdown(context.Background(), sock); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if _, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, time.Second); err == nil || drained {
		t.Fatalf("drain after shutdown = (%v, %v), want closing error", drained, err)
	}
	waitSignal(t, shutdownCh, 2*time.Second, "OnShutdown not called")
}

func TestAdminReDrainChecksWaitPreview(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := a.scriptedT12(t, "")
	sock := startAdminServer(t, srv)
	op := a.operator()

	if rec := a.post("/api/r/"+bakeryReq+"/preview", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	a.lastCall(t, 1)

	if _, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 5*time.Second); err != nil || !drained {
		t.Fatalf("drain without waitPreview = (%v, %v)", drained, err)
	}
	st, drained, err := ui.RequestAdminDrain(t.Context(), sock, true, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if drained || st.Idle || !st.PreviewRunning {
		t.Fatalf("re-drain with waitPreview=true = (%+v, %v), want busy", st, drained)
	}
}

func TestAdminTryDrainZeroRequiresOnShutdown(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: filepath.Join(t.TempDir(), "missing")}
	srv.Handler()
	sock := startAdminServer(t, srv)

	if _, _, err := srv.TryDrain(false, 0); err == nil {
		t.Fatal("TryDrain(false, 0) succeeded with nil OnShutdown")
	}
	if _, _, err := ui.RequestAdminDrain(t.Context(), sock, false, 0); err == nil {
		t.Fatal("RequestAdminDrain(0) succeeded with nil OnShutdown")
	}
	if st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 2*time.Second); err != nil || !drained || st.Phase != "draining" {
		t.Fatalf("drain(2s) = (phase=%q drained=%v err=%v), want draining/true", st.Phase, drained, err)
	}
	if err := ui.RequestAdminShutdown(t.Context(), sock); err == nil {
		t.Fatal("RequestAdminShutdown succeeded with nil OnShutdown")
	}
	st, err := ui.FetchAdminStatus(t.Context(), sock, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != "draining" || !st.Idle {
		t.Fatalf("status after rejected shutdown = (phase=%q idle=%v), want draining/idle (not wedged in closing)", st.Phase, st.Idle)
	}

	h2, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	called := make(chan struct{})
	srv2 := &ui.Server{Home: h2, OnShutdown: func() { close(called) }}
	if st2, drained2, err := srv2.TryDrain(false, 0); err != nil || !drained2 || st2.Phase != "closing" {
		t.Fatalf("direct TryDrain(0) = (%+v, %v, %v)", st2, drained2, err)
	}
	defer srv2.Close()
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("direct TryDrain(false, 0) did not invoke OnShutdown")
	}
}

func TestAdminCancelDrainExpiryConcurrentNoSpuriousExternalBusy(t *testing.T) {
	t.Parallel()
	h, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	timers := &fakeTimers{}
	srv := &ui.Server{Home: h, AfterFunc: timers.afterFunc, OnShutdown: func() {}}
	sock := startAdminServer(t, srv)

	if st, drained, err := ui.RequestAdminDrain(t.Context(), sock, false, 20*time.Millisecond); err != nil || !drained || st.Phase != "draining" {
		t.Fatalf("initial drain(20ms) = (phase=%q drained=%v err=%v)", st.Phase, drained, err)
	}
	snap := timers.snapshot()
	if len(snap) != 1 {
		t.Fatalf("expected 1 armed timer, got %d", len(snap))
	}
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	firstProbes := make(chan struct{}, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var once sync.Once
			signal := func() { once.Do(func() { firstProbes <- struct{}{} }) }
			defer signal()
			for i := range 12 {
				st, err := ui.FetchAdminStatus(t.Context(), sock, false)
				if err != nil {
					errs <- err
					return
				}
				if i == 0 {
					signal()
				}
				if st.ExternalBusy {
					errs <- fmt.Errorf("spurious ExternalBusy during timer expiry: %+v", st)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 4 {
			<-firstProbes
		}
		if !timers.fireEntry(snap[0]) {
			errs <- errors.New("fake timer was not pending")
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	st, err := ui.FetchAdminStatus(t.Context(), sock, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != "serving" {
		t.Fatalf("drain hold did not expire back to serving: %+v", st)
	}
}

func TestWaitAdminShutdownTimesOutOnHungServer(t *testing.T) {
	t.Parallel()
	startFakeShutdownServer := func(statusHandler http.HandlerFunc) string {
		t.Helper()
		sock := shortAdminSocket(t)
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		mux := http.NewServeMux()
		mux.HandleFunc("POST /shutdown", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, `{"ok":true,"pid":%d}`, os.Getpid())
		})
		mux.HandleFunc("GET /status", statusHandler)
		srv := &http.Server{Handler: mux}
		go func() { _ = srv.Serve(ln) }()
		t.Cleanup(func() { _ = srv.Close() })
		return sock
	}

	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var hungHits atomic.Int32
	sockHung := startFakeShutdownServer(func(w http.ResponseWriter, r *http.Request) {
		hungHits.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})

	start := time.Now()
	err := ui.WaitAdminShutdown(t.Context(), sockHung, 750*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "did not stop") {
		t.Fatalf("WaitAdminShutdown on hung /status = %v, want timeout error", err)
	}
	if hits := hungHits.Load(); hits < 2 {
		t.Fatalf("WaitAdminShutdown hung /status probes = %d, want >= 2 (probe timeout must retry)", hits)
	}
	if elapsed := time.Since(start); elapsed < 650*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("WaitAdminShutdown hung /status took %s, expected ~750ms", elapsed)
	}

	sockErr := startFakeShutdownServer(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusInternalServerError)
	})
	if err := ui.WaitAdminShutdown(t.Context(), sockErr, 150*time.Millisecond); err == nil || !strings.Contains(err.Error(), "did not stop") {
		t.Fatalf("WaitAdminShutdown on HTTP 500 /status = %v, want timeout error", err)
	}

	statusSeen := make(chan struct{}, 1)
	sockCancel := startFakeShutdownServer(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"idle":false,"phase":"serving","pid":%d}`, os.Getpid())
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		select {
		case statusSeen <- struct{}{}:
		default:
		}
	})
	for range 10 {
		select {
		case <-statusSeen:
		default:
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			select {
			case <-statusSeen:
				cancel()
			case <-done:
			}
		}()
		err := ui.WaitAdminShutdown(ctx, sockCancel, 5*time.Second)
		close(done)
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("WaitAdminShutdown on canceled ctx = %v, want context.Canceled", err)
		}
	}
}
