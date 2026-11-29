package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestOperatorSetupEndpointsPermissionsMaskingAndLiveJobEnv(t *testing.T) {
	for _, k := range []string{"GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "ANTHROPIC_API_KEY", ccrpc.AuthModeEnv, "CLAUDE_CONFIG_DIR"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	dir := t.TempDir()
	h, err := record.Open(dbtest.New(t), filepath.Join(dir, "home"))
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "bakery-blog")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "config.json"), []byte(`{"name":"bakery-blog"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(bakeryReq, map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(bakeryReq, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	realHome := filepath.Join(dir, "real-home")
	if err := os.MkdirAll(realHome, 0o700); err != nil {
		t.Fatal(err)
	}
	envPath := filepath.Join(dir, "config", "t12", "env")
	seenFile := filepath.Join(dir, "seen-job-env.txt")
	fakeT12 := filepath.Join(dir, "t12")
	if err := exefile.Write(fakeT12, []byte("#!/bin/sh\nprintf '%s|%s|%s\\n' \"$GEMINI_API_KEY\" \"$T12_CLAUDE_AUTH\" \"$ANTHROPIC_API_KEY\" > '"+seenFile+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	failTestWithSecret := false

	mgr := &setup.Manager{
		EnvFile:         envPath,
		RealHome:        realHome,
		FlowTimeout:     2 * time.Second,
		AgyPollInterval: 10 * time.Millisecond,
		LookPath: func(bin string) (string, error) {
			return "/usr/bin/" + bin, nil
		},
		CheckGitHubAuth: func(context.Context) (ghrepo.AuthStatus, error) {
			return ghrepo.AuthStatus{Authenticated: false, Host: "github.com", Error: "not logged into GitHub"}, nil
		},
		ListGitHubRepos: func(context.Context, int) ([]ghrepo.Repo, error) {
			return []ghrepo.Repo{{FullName: "lan/one"}, {FullName: "lan/two"}}, nil
		},
		RunCmd: func(_ context.Context, name string, args []string, _ []string) (string, string, error) {
			if name == "claude" && slices.Equal(args, []string{"auth", "status", "--json"}) {
				return `{"loggedIn":false}`, "", nil
			}
			mu.Lock()
			fail := failTestWithSecret
			mu.Unlock()
			if name == "agy" && fail {
				return "", "failed using GEMINI_API_KEY AIzaLiveSecret9876", errors.New("exit 1")
			}
			return "ready", "", nil
		},
		StartFlowCmd: func(ctx context.Context, name string, _ []string, _ []string, _ string) (io.ReadCloser, io.ReadCloser, func() error, error) {
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			go func() {
				if name == "gh" {
					_, _ = io.WriteString(errW, "code: WXYZ-1234 https://github.com/login/device\n")
				} else {
					_, _ = io.WriteString(outW, "https://claude.ai/oauth/authorize?s=1\n")
				}
				<-ctx.Done()
				_ = outW.Close()
				_ = errW.Close()
			}()
			return outR, errR, func() error {
				<-ctx.Done()
				return ctx.Err()
			}, nil
		},
	}

	clk := &clock{t: time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC)}
	acc := access.Store{DB: h.DB, Now: clk.now}
	log := &syncLog{}
	srvObj := &ui.Server{
		Home:    h,
		Access:  acc,
		BaseURL: base,
		Log:     log,
		T12:     fakeT12,
		Setup:   mgr,
	}
	a := &app{
		t:      t,
		srv:    srvObj.Handler(),
		acc:    acc,
		home:   h,
		log:    log,
		clk:    clk,
		origin: base,
	}
	t.Cleanup(srvObj.Close)

	op := a.operator()
	editor := a.member(op, "editor@example.com", "bakery-blog", "editor")

	if unauth := a.get("/api/setup/status", ""); unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/setup/status = %d, want 401", unauth.Code)
	}
	if unauthPost := a.post("/api/setup/agy/apikey", url.Values{"apiKey": {"x"}}, ""); unauthPost.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /api/setup/agy/apikey = %d, want 401", unauthPost.Code)
	}
	if edGet := a.get("/api/setup/status", editor); edGet.Code != http.StatusNotFound {
		t.Fatalf("editor GET /api/setup/status = %d, want 404", edGet.Code)
	}

	for _, ep := range []struct {
		path string
		form url.Values
	}{
		{"/api/setup/github/start", nil},
		{"/api/setup/github/cancel", nil},
		{"/api/setup/agy/oauth/start", nil},
		{"/api/setup/agy/oauth/cancel", nil},
		{"/api/setup/agy/apikey", url.Values{"apiKey": {"AIzaForbidden"}}},
		{"/api/setup/agy/mode", url.Values{"mode": {"oauth"}}},
		{"/api/setup/omp/profile", url.Values{"profile": {"default"}}},
		{"/api/setup/omp/login/start", nil},
		{"/api/setup/omp/login/cancel", nil},
		{"/api/setup/claude/oauth/start", nil},
		{"/api/setup/claude/oauth/cancel", nil},
		{"/api/setup/claude/apikey", url.Values{"apiKey": {"sk-ant-forbidden"}}},
		{"/api/setup/claude/mode", url.Values{"mode": {"oauth"}}},
		{"/api/setup/test", url.Values{"provider": {"github"}}},
	} {
		rec := a.post(ep.path, ep.form, editor)
		if rec.Code != http.StatusForbidden {
			t.Errorf("non-operator POST %s = %d %s, want 403", ep.path, rec.Code, rec.Body.String())
		}
	}
	if _, err := os.Stat(envPath); !os.IsNotExist(err) {
		t.Fatalf("non-operator attempts touched envfile: %v", err)
	}

	rawKey := "AIzaLiveSecret9876"
	if badRec := a.post("/api/setup/agy/apikey", url.Values{"apiKey": {"   "}}, op); badRec.Code != http.StatusBadRequest {
		t.Fatalf("blank agy key = %d, want 400", badRec.Code)
	}
	saveAgy := a.post("/api/setup/agy/apikey", url.Values{"apiKey": {rawKey}, "baseUrl": {"https://generativelanguage.googleapis.com"}}, op)
	if saveAgy.Code != http.StatusOK {
		t.Fatalf("save agy key = %d %s", saveAgy.Code, saveAgy.Body.String())
	}
	if strings.Contains(saveAgy.Body.String(), rawKey) {
		t.Fatalf("POST /api/setup/agy/apikey leaked raw secret")
	}

	stRec := a.get("/api/setup/status", op)
	if stRec.Code != http.StatusOK {
		t.Fatalf("GET /api/setup/status = %d %s", stRec.Code, stRec.Body.String())
	}
	if strings.Contains(stRec.Body.String(), rawKey) {
		t.Fatalf("GET /api/setup/status leaked raw Gemini API key")
	}
	var st setup.StatusResponse
	if err := json.Unmarshal(stRec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Agy.Connected || st.Agy.Mode != "api_key" || st.Agy.APIKeyMask != "••••9876" {
		t.Fatalf("unexpected agy setup status: %+v", st.Agy)
	}

	mu.Lock()
	failTestWithSecret = true
	mu.Unlock()
	testRec := a.post("/api/setup/test", url.Values{"provider": {"agy"}}, op)
	if testRec.Code != http.StatusOK {
		t.Fatalf("POST /api/setup/test = %d %s", testRec.Code, testRec.Body.String())
	}
	if strings.Contains(testRec.Body.String(), rawKey) || !strings.Contains(testRec.Body.String(), "[REDACTED]") {
		t.Fatalf("test error failed to redact raw key: %s", testRec.Body.String())
	}

	claudeKey := "sk-ant-live-key-4321"
	if saveClaude := a.post("/api/setup/claude/apikey", url.Values{"apiKey": {claudeKey}}, op); saveClaude.Code != http.StatusOK || strings.Contains(saveClaude.Body.String(), claudeKey) {
		t.Fatalf("save claude key = %d %s", saveClaude.Code, saveClaude.Body.String())
	}

	if conv := a.post("/api/conversations", url.Values{"text": {"Build a status page"}, "project": {"bakery-blog"}}, op); conv.Code != http.StatusOK {
		t.Fatalf("start conversation after credential update = %d %s", conv.Code, conv.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(seenFile); err == nil && len(raw) > 0 {
			got := strings.TrimSpace(string(raw))
			if got != rawKey+"|api_key|"+claudeKey {
				t.Fatalf("child t12 saw env %q, want %q", got, rawKey+"|api_key|"+claudeKey)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(seenFile); err != nil {
		t.Fatalf("child t12 did not run: %v", err)
	}

	if swClaude := a.post("/api/setup/claude/mode", url.Values{"mode": {"oauth"}}, op); swClaude.Code != http.StatusOK {
		t.Fatalf("switch claude to oauth = %d %s", swClaude.Code, swClaude.Body.String())
	}
	mEnv, err := envfile.ReadMap(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if mEnv[ccrpc.AuthModeEnv] != "oauth" || mEnv["ANTHROPIC_API_KEY"] != "" {
		t.Fatalf("expected ANTHROPIC_API_KEY cleared after switching to oauth: %+v", mEnv)
	}

	if startGH := a.post("/api/setup/github/start", nil, op); startGH.Code != http.StatusOK {
		t.Fatalf("start github = %d %s", startGH.Code, startGH.Body.String())
	}
	if cancelGH := a.post("/api/setup/github/cancel", nil, op); cancelGH.Code != http.StatusOK {
		t.Fatalf("cancel github = %d %s", cancelGH.Code, cancelGH.Body.String())
	}
	if startClaude := a.post("/api/setup/claude/oauth/start", nil, op); startClaude.Code != http.StatusOK {
		t.Fatalf("start claude oauth = %d %s", startClaude.Code, startClaude.Body.String())
	}
	if cancelClaude := a.post("/api/setup/claude/oauth/cancel", nil, op); cancelClaude.Code != http.StatusOK {
		t.Fatalf("cancel claude oauth = %d %s", cancelClaude.Code, cancelClaude.Body.String())
	}
	if swAgy := a.post("/api/setup/agy/mode", url.Values{"mode": {"oauth"}}, op); swAgy.Code != http.StatusOK {
		t.Fatalf("switch agy to oauth = %d %s", swAgy.Code, swAgy.Body.String())
	}

	if badProf := a.post("/api/setup/omp/profile", url.Values{"profile": {"../bad"}}, op); badProf.Code != http.StatusBadRequest {
		t.Fatalf("invalid omp profile = %d, want 400", badProf.Code)
	}
	if setProf := a.post("/api/setup/omp/profile", url.Values{"profile": {"default"}}, op); setProf.Code != http.StatusOK {
		t.Fatalf("set omp profile default = %d %s", setProf.Code, setProf.Body.String())
	}
	if startOmp := a.post("/api/setup/omp/login/start", nil, op); startOmp.Code != http.StatusOK {
		t.Fatalf("start omp login = %d %s", startOmp.Code, startOmp.Body.String())
	}
	if cancelOmp := a.post("/api/setup/omp/login/cancel", nil, op); cancelOmp.Code != http.StatusOK {
		t.Fatalf("cancel omp login = %d %s", cancelOmp.Code, cancelOmp.Body.String())
	}
	ompAuth := filepath.Join(realHome, ".omp", "agent", "auth.json")
	if err := os.MkdirAll(filepath.Dir(ompAuth), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ompAuth, []byte(`{"anthropic":{"token":"ok"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if testOmp := a.post("/api/setup/test", url.Values{"provider": {"omp"}}, op); testOmp.Code != http.StatusOK || !strings.Contains(testOmp.Body.String(), `"ok":true`) {
		t.Fatalf("POST /api/setup/test omp = %d %s", testOmp.Code, testOmp.Body.String())
	}
}
