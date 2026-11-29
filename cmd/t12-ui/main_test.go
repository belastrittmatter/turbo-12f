package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/docschat"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

// openHome opens a Home on a fresh test schema and points this process's environment at it, so the daemon the test
// runs in-process (run, runWithContext) talks to the same database as the Home the test holds.
func openHome(t *testing.T, dir string) record.Home {
	t.Helper()
	h, err := record.Open(dbtest.New(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range recordtest.Env(h) {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	return h
}

func shortTestSock(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "t12u-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "admin.sock")
}

func TestRunAdminClientFlagsAndExitCodes(t *testing.T) {
	homeDir := t.TempDir()
	h := openHome(t, homeDir)
	var shutdowns atomic.Int32
	srv := &ui.Server{
		Home: h, Access: access.Open(h.DB), BaseURL: "http://127.0.0.1:8790", Log: io.Discard,
		T12: filepath.Join(t.TempDir(), "missing"), BuildCommit: "abc1234",
		OnShutdown: func() { shutdowns.Add(1) },
	}
	srv.Handler()
	sock := shortTestSock(t)
	closeAdmin, err := srv.StartAdmin(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		closeAdmin()
		srv.Close()
	}()

	var out, errOut bytes.Buffer
	if code := run([]string{"--home", homeDir, "--admin-socket", sock, "--status", "--drain"}, &out, &errOut); code != 2 {
		t.Fatalf("conflicting admin flags exit = %d, want 2 (%s)", code, errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--home", homeDir, "--admin-socket", sock, "--status"}, &out, &errOut); code != 0 {
		t.Fatalf("--status exit = %d err=%s", code, errOut.String())
	}
	var st ui.AdminStatus
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || !st.Idle || st.Commit != "abc1234" {
		t.Fatalf("--status output = %q err=%v", out.String(), err)
	}

	rel, busy, err := h.TryExclusiveActivity()
	if err != nil || busy {
		t.Fatalf("TryExclusiveActivity = (%v, %v)", busy, err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--home", homeDir, "--admin-socket", sock, "--drain", "--hold", "5s"}, &out, &errOut); code != 3 {
		t.Fatalf("busy --drain exit = %d, want 3 (out=%s err=%s)", code, out.String(), errOut.String())
	}
	rel()

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--home", homeDir, "--admin-socket", sock, "--drain", "--hold", "5s"}, &out, &errOut); code != 0 {
		t.Fatalf("idle --drain exit = %d, want 0 (err=%s)", code, errOut.String())
	}

	shutdownDone := make(chan int, 1)
	go func() {
		var so, se bytes.Buffer
		shutdownDone <- run([]string{"--home", homeDir, "--admin-socket", sock, "--shutdown"}, &so, &se)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for shutdowns.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if shutdowns.Load() == 0 {
		t.Fatal("OnShutdown not triggered by --shutdown")
	}
	closeAdmin()
	if code := <-shutdownDone; code != 0 {
		t.Fatalf("--shutdown exit = %d, want 0", code)
	}
}

func TestRunCheckActivityExitCodes(t *testing.T) {
	homeDir := t.TempDir()
	h := openHome(t, homeDir)
	var out, errOut bytes.Buffer
	if code := run([]string{"--home", homeDir, "--check-activity"}, &out, &errOut); code != 0 {
		t.Fatalf("idle --check-activity exit = %d, want 0 (%s)", code, errOut.String())
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	go func() {
		_ = h.WithActivity(func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	if code := run([]string{"--home", homeDir, "--check-activity"}, &out, &errOut); code != 3 {
		close(release)
		t.Fatalf("busy --check-activity exit = %d, want 3", code)
	}
	close(release)
}

func waitStaticAddr(t *testing.T, out *syncBuffer, errOut *bytes.Buffer) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		line := out.String()
		if _, rest, ok := strings.Cut(line, "t12 docs on "); ok {
			addr, _, _ := strings.Cut(rest, " ")
			if addr != "" {
				return fmt.Sprintf("http://%s", strings.TrimSpace(addr))
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("static server did not start: out=%q err=%q", out.String(), errOut.String())
	return ""
}

func TestRunServeDirServesStaticAnd404(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>docs home</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "guide.html"), []byte("<p>guide</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "404.html"), []byte("not here"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	out := &syncBuffer{mu: &mu}
	var errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runWithContext(ctx, []string{"--serve-dir", dir, "--addr", "127.0.0.1:0"}, out, &errOut)
	}()

	baseURL := waitStaticAddr(t, out, &errOut)

	resp, err := http.Get(baseURL + "/guide")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "<p>guide</p>") {
		t.Fatalf("GET /guide = %d %q", resp.StatusCode, body)
	}

	resp404, err := http.Get(baseURL + "/missing")
	if err != nil {
		t.Fatal(err)
	}
	body404, _ := io.ReadAll(resp404.Body)
	resp404.Body.Close()
	if resp404.StatusCode != 404 || !strings.Contains(string(body404), "not here") {
		t.Fatalf("GET /missing = %d %q", resp404.StatusCode, body404)
	}
	respHead404, err := http.Head(baseURL + "/missing")
	if err != nil {
		t.Fatal(err)
	}
	bodyHead404, _ := io.ReadAll(respHead404.Body)
	respHead404.Body.Close()
	if respHead404.StatusCode != 404 || len(bodyHead404) != 0 {
		t.Fatalf("HEAD /missing = %d body=%q", respHead404.StatusCode, bodyHead404)
	}
	if err := os.MkdirAll(filepath.Join(dir, "empty-subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	respDir, err := http.Get(baseURL + "/empty-subdir/")
	if err != nil {
		t.Fatal(err)
	}
	bodyDir, _ := io.ReadAll(respDir.Body)
	respDir.Body.Close()
	if respDir.StatusCode != 404 || !strings.Contains(string(bodyDir), "not here") {
		t.Fatalf("GET /empty-subdir/ = %d %q, want 404 with 404.html", respDir.StatusCode, bodyDir)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested.html"), []byte("<p>nested</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	respNested, err := http.Get(baseURL + "/nested")
	if err != nil {
		t.Fatal(err)
	}
	bodyNested, _ := io.ReadAll(respNested.Body)
	respNested.Body.Close()
	if respNested.StatusCode != 200 || !strings.Contains(string(bodyNested), "<p>nested</p>") {
		t.Fatalf("GET /nested = %d %q, want 200 sibling nested.html", respNested.StatusCode, bodyNested)
	}
	respNestedSlash, err := http.Get(baseURL + "/nested/")
	if err != nil {
		t.Fatal(err)
	}
	respNestedSlash.Body.Close()
	if respNestedSlash.StatusCode != 404 {
		t.Fatalf("GET /nested/ = %d, want 404", respNestedSlash.StatusCode)
	}
	respChatDisabled, err := http.Get(baseURL + "/api/docs-chat/status")
	if err != nil {
		t.Fatal(err)
	}
	chatDisabledBody, _ := io.ReadAll(respChatDisabled.Body)
	respChatDisabled.Body.Close()
	if respChatDisabled.StatusCode != 200 {
		t.Fatalf("GET /api/docs-chat/status without corpus = %d, want 200 disabled payload", respChatDisabled.StatusCode)
	}
	var disabledSt docschat.StatusInfo
	if err := json.Unmarshal(chatDisabledBody, &disabledSt); err != nil {
		t.Fatal(err)
	}
	if disabledSt.Enabled || disabledSt.Pages != 0 {
		t.Fatalf("unexpected disabled status without corpus: %+v", disabledSt)
	}
	respChatPost, err := http.Post(baseURL+"/api/docs-chat", "application/json", strings.NewReader(`{"question":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	respChatPost.Body.Close()
	if respChatPost.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("POST /api/docs-chat without corpus = %d, want 503", respChatPost.StatusCode)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("serve-dir exit = %d, want 0 (%s)", code, errOut.String())
	}
}

func TestRunServeDirMountsDocsChatStatusWhenCorpusExists(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>docs</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "404.html"), []byte("missing"), 0o644); err != nil {
		t.Fatal(err)
	}
	docsDir := t.TempDir()
	corpus := "# Docs Home (/docs)\n\nWelcome.\n\n# CLI (/docs/reference/cli)\n\nRun `t12 ask`.\n"
	if err := os.WriteFile(filepath.Join(docsDir, "llms-full.txt"), []byte(corpus), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	out := &syncBuffer{mu: &mu}
	var errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runWithContext(ctx, []string{"--serve-dir", dir, "--docs-dir", docsDir, "--addr", "127.0.0.1:0"}, out, &errOut)
	}()

	baseURL := waitStaticAddr(t, out, &errOut)

	req, err := http.NewRequest(http.MethodGet, baseURL+"/api/docs-chat/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://localhost:3000")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/docs-chat/status = %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("Access-Control-Allow-Origin = %q", resp.Header.Get("Access-Control-Allow-Origin"))
	}
	var st docschat.StatusInfo
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Model != docschat.DefaultModel || st.Thinking != docschat.DefaultThinking || st.Pages != 2 || st.Provider != "gemini" {
		t.Fatalf("unexpected docs-chat status: %+v", st)
	}

	respHome, err := http.Get(baseURL + "/")
	if err != nil {
		t.Fatal(err)
	}
	homeBody, _ := io.ReadAll(respHome.Body)
	respHome.Body.Close()
	if respHome.StatusCode != 200 || !strings.Contains(string(homeBody), "<h1>docs</h1>") {
		t.Fatalf("GET / = %d %q", respHome.StatusCode, homeBody)
	}

	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("serve-dir exit = %d, want 0 (%s)", code, errOut.String())
	}
}

func TestDocsChatWrapRoutesAheadOfUIHandler(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("T12_DOCS_CHAT_PROVIDER", "off")

	h := openHome(t, filepath.Join(t.TempDir(), "home"))
	acc := access.Open(h.DB)
	sessionID, signedIn, err := acc.AskAccess("op@example.com", access.AskOptions{FirstOperator: true})
	if err != nil || !signedIn || sessionID == "" {
		t.Fatalf("AskAccess = (%q, %v, %v)", sessionID, signedIn, err)
	}
	srv := &ui.Server{Home: h, Access: acc, BaseURL: "https://t12.tailnet.ts.net", Log: io.Discard}
	defer srv.Close()

	docsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(docsDir, "llms-full.txt"), []byte("# Home (/docs)\n\nOverview.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrapped := uiHTTPHandler(srv, docsDir, io.Discard)

	unauthStatusRec := httptest.NewRecorder()
	wrapped.ServeHTTP(unauthStatusRec, httptest.NewRequest(http.MethodGet, "/api/docs-chat/status", nil))
	if unauthStatusRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/docs-chat/status = %d, want 401", unauthStatusRec.Code)
	}

	unauthPostRec := httptest.NewRecorder()
	wrapped.ServeHTTP(unauthPostRec, httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`)))
	if unauthPostRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated no-Origin POST /api/docs-chat = %d, want 401", unauthPostRec.Code)
	}

	badCookieReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`))
	badCookieReq.AddCookie(&http.Cookie{Name: ui.CookieName, Value: "invalid-session"})
	badCookieRec := httptest.NewRecorder()
	wrapped.ServeHTTP(badCookieRec, badCookieReq)
	if badCookieRec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid cookie POST /api/docs-chat = %d, want 401", badCookieRec.Code)
	}

	optReq := httptest.NewRequest(http.MethodOptions, "/api/docs-chat", nil)
	optReq.Host = "t12.tailnet.ts.net:8443"
	optReq.Header.Set("Origin", "https://t12.tailnet.ts.net:8443")
	optRec := httptest.NewRecorder()
	wrapped.ServeHTTP(optRec, optReq)
	if optRec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS /api/docs-chat = %d, want 204", optRec.Code)
	}

	stReq := httptest.NewRequest(http.MethodGet, "/api/docs-chat/status", nil)
	stReq.AddCookie(&http.Cookie{Name: ui.CookieName, Value: sessionID})
	stRec := httptest.NewRecorder()
	wrapped.ServeHTTP(stRec, stReq)
	if stRec.Code != http.StatusOK {
		t.Fatalf("signed-in GET /api/docs-chat/status = %d, want 200", stRec.Code)
	}

	httpsReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`))
	httpsReq.Host = "t12.tailnet.ts.net:8443"
	httpsReq.Header.Set("Origin", "https://t12.tailnet.ts.net:8443")
	httpsReq.AddCookie(&http.Cookie{Name: ui.CookieName, Value: sessionID})
	httpsRec := httptest.NewRecorder()
	wrapped.ServeHTTP(httpsRec, httpsReq)
	if httpsRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("signed-in proxied :8443 POST = %d, want 503", httpsRec.Code)
	}

	downgradeReq := httptest.NewRequest(http.MethodPost, "/api/docs-chat", strings.NewReader(`{"question":"hi"}`))
	downgradeReq.Host = "t12.tailnet.ts.net:8443"
	downgradeReq.Header.Set("Origin", "http://t12.tailnet.ts.net:8443")
	downgradeReq.AddCookie(&http.Cookie{Name: ui.CookieName, Value: sessionID})
	downgradeRec := httptest.NewRecorder()
	wrapped.ServeHTTP(downgradeRec, downgradeReq)
	if downgradeRec.Code != http.StatusForbidden {
		t.Fatalf("http scheme on https BaseURL = %d, want 403", downgradeRec.Code)
	}

	uiRec := httptest.NewRecorder()
	wrapped.ServeHTTP(uiRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if uiRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected ui headers on /, got %v", uiRec.Header())
	}
}

func TestRunRejectsConflictingModes(t *testing.T) {
	t.Parallel()
	cases := [][]string{
		{"--serve-dir", t.TempDir(), "--status"},
		{"--bootstrap", "--check-activity"},
		{"--check-activity", "--status"},
	}
	for _, argv := range cases {
		var out, errOut bytes.Buffer
		if code := run(argv, &out, &errOut); code != 2 {
			t.Fatalf("run(%v) = %d, want 2 (%s)", argv, code, errOut.String())
		}
	}
}

func TestDuplicateDaemonFailsBeforeInflightRecovery(t *testing.T) {
	binDir := t.TempDir()
	fakeT12 := filepath.Join(binDir, "t12")
	if err := os.WriteFile(fakeT12, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	homeDir := t.TempDir()
	h := openHome(t, homeDir)
	acc := access.Open(h.DB)
	if err := observer.WriteSetting(h, observer.Setting{On: true, By: "op@example.com", Conversations: []string{"req-1"}}); err != nil {
		t.Fatal(err)
	}
	wantInflight := `{"item":{"Kind":"gate","Request":"req-1","Source":"item-1"}}`
	if _, err := h.DB.PutDoc(t.Context(), observer.InflightKind, "", json.RawMessage(wantInflight), db.Any); err != nil {
		t.Fatal(err)
	}

	sock := shortTestSock(t)
	srv := &ui.Server{
		Home: h, Access: acc, BaseURL: "http://127.0.0.1:8790", Log: io.Discard, T12: fakeT12,
	}
	closeAdmin, err := srv.StartAdmin(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		closeAdmin()
		srv.Close()
	}()

	var out, errOut bytes.Buffer
	if code := run([]string{"--home", homeDir, "--admin-socket", sock, "--addr", "127.0.0.1:0"}, &out, &errOut); code != 1 {
		t.Fatalf("duplicate daemon exit = %d, want 1 (%s)", code, errOut.String())
	}
	if _, err := h.DB.GetDoc(t.Context(), observer.InflightKind, ""); err != nil {
		t.Fatalf("the duplicate daemon touched the in-flight record: %v", err)
	}
	if entries, err := observer.ReadLog(h); err != nil || len(entries) != 0 {
		t.Fatalf("the duplicate daemon wrote to the observer log: %v %v", entries, err)
	}

	srv.Handler()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, inflightErr := h.DB.GetDoc(t.Context(), observer.InflightKind, "")
		entries, logErr := observer.ReadLog(h)
		if errors.Is(inflightErr, db.ErrNotFound) && logErr == nil && len(entries) > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("live Handler did not recover the in-flight record; the duplicate check would be vacuous")
}

func TestStartupSweepsCheckoutsRespectingActivityLock(t *testing.T) {
	binDir := t.TempDir()
	fakeT12 := filepath.Join(binDir, "t12")
	if err := os.WriteFile(fakeT12, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	startAndStop := func(t *testing.T, homeDir string) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var mu sync.Mutex
		out := &syncBuffer{mu: &mu}
		var errOut bytes.Buffer
		sock := shortTestSock(t)
		done := make(chan int, 1)
		go func() {
			done <- runWithContext(ctx, []string{"--home", homeDir, "--admin-socket", sock, "--addr", "127.0.0.1:0"}, out, &errOut)
		}()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(out.String(), "t12 ui on ") {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !strings.Contains(out.String(), "t12 ui on ") {
			t.Fatalf("t12-ui did not start: out=%q err=%q", out.String(), errOut.String())
		}
		cancel()
		if code := <-done; code != 0 {
			t.Fatalf("t12-ui exit = %d, want 0 (%s)", code, errOut.String())
		}
	}

	t.Run("idle sweeps orphans immediately and keeps fresh job checkouts", func(t *testing.T) {
		homeDir := t.TempDir()
		openHome(t, homeDir)
		checkouts := filepath.Join(homeDir, "checkouts")
		orphanEng := filepath.Join(checkouts, "engineer-r1-l1-abc")
		orphanReq := filepath.Join(checkouts, "r-20261127-abcd", "install")
		freshJob := filepath.Join(checkouts, "job-checkout-live")
		staleJob := filepath.Join(checkouts, "job-checkout-old")
		for _, d := range []string{orphanEng, orphanReq, freshJob, staleJob} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		old := time.Now().Add(-25 * time.Hour)
		if err := os.Chtimes(staleJob, old, old); err != nil {
			t.Fatal(err)
		}

		startAndStop(t, homeDir)

		for _, gone := range []string{orphanEng, filepath.Dir(orphanReq), staleJob} {
			if _, err := os.Stat(gone); !os.IsNotExist(err) {
				t.Fatalf("expected %s to be swept on idle startup, err=%v", gone, err)
			}
		}
		if _, err := os.Stat(freshJob); err != nil {
			t.Fatalf("fresh job checkout %s was unexpectedly swept: %v", freshJob, err)
		}
	})

	t.Run("busy preserves fresh checkouts and sweeps stale ones", func(t *testing.T) {
		homeDir := t.TempDir()
		h := openHome(t, homeDir)
		checkouts := filepath.Join(homeDir, "checkouts")
		activeEng := filepath.Join(checkouts, "engineer-r1-l1-active")
		staleEng := filepath.Join(checkouts, "engineer-r0-l0-stale")
		for _, d := range []string{activeEng, staleEng} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		old := time.Now().Add(-25 * time.Hour)
		if err := os.Chtimes(staleEng, old, old); err != nil {
			t.Fatal(err)
		}

		release, err := h.AcquireActivity()
		if err != nil {
			t.Fatal(err)
		}
		defer release()

		startAndStop(t, homeDir)

		if _, err := os.Stat(activeEng); err != nil {
			t.Fatalf("active checkout %s was swept while active.lock was held: %v", activeEng, err)
		}
		if _, err := os.Stat(staleEng); !os.IsNotExist(err) {
			t.Fatalf("stale checkout %s was not swept: %v", staleEng, err)
		}
	})
}

type syncBuffer struct {
	mu  *sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
