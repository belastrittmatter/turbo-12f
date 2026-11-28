package setup_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
)

func hasEnvPrefix(env []string, key string) bool {
	return slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, key+"=") })
}

func envValue(env []string, key string) string {
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}
	return ""
}

func newTestManager(t *testing.T) (*setup.Manager, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	envMap := map[string]string{"PATH": "/usr/bin"}
	var mu sync.Mutex
	m := &setup.Manager{
		EnvFile:         filepath.Join(dir, "config", "t12", "env"),
		RealHome:        filepath.Join(dir, "home"),
		FlowTimeout:     2 * time.Second,
		AgyPollInterval: 10 * time.Millisecond,
		LookPath:        func(bin string) (string, error) { return "/usr/bin/" + bin, nil },
		CheckGitHubAuth: func(context.Context) (ghrepo.AuthStatus, error) {
			return ghrepo.AuthStatus{Authenticated: false, Host: "github.com"}, nil
		},
		ListGitHubRepos: func(context.Context, int) ([]ghrepo.Repo, error) {
			return nil, nil
		},
		RunCmd: func(context.Context, string, []string, []string) (string, string, error) {
			return "", "", nil
		},
		Environ: func() []string {
			mu.Lock()
			defer mu.Unlock()
			var out []string
			for k, v := range envMap {
				out = append(out, k+"="+v)
			}
			return out
		},
		SyncProcess: func(set map[string]string, unset []string) error {
			mu.Lock()
			defer mu.Unlock()
			for _, k := range unset {
				delete(envMap, k)
			}
			for k, v := range set {
				envMap[k] = v
			}
			return nil
		},
	}
	if err := os.MkdirAll(m.RealHome, 0o700); err != nil {
		t.Fatal(err)
	}
	return m, envMap
}

func waitFlowState(t *testing.T, fn func() setup.FlowState, want setup.FlowState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := fn(); got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("flow state = %q, want %q", fn(), want)
}

func TestStatusDetectsZeroStateExistingTerminalLoginsAndMissingBinaries(t *testing.T) {
	t.Parallel()
	m, _ := newTestManager(t)
	m.LookPath = func(bin string) (string, error) {
		return "", errors.New("not found: " + bin)
	}
	m.CheckGitHubAuth = func(context.Context) (ghrepo.AuthStatus, error) {
		return ghrepo.AuthStatus{Authenticated: false, Host: "github.com"}, nil
	}

	empty := m.Status(context.Background())
	if !empty.NeedsSetup || empty.GitHub.Connected || empty.Agy.Connected || empty.Claude.Connected {
		t.Fatalf("expected unconfigured needsSetup status: %+v", empty)
	}
	if empty.GitHub.Installed || empty.Agy.Installed || empty.Claude.ClaudeInstalled || empty.Agy.Mode != "none" || empty.Claude.Mode != "none" {
		t.Fatalf("expected missing binaries and mode=none: %+v", empty)
	}

	m.LookPath = func(bin string) (string, error) { return "/usr/bin/" + bin, nil }
	m.CheckGitHubAuth = func(context.Context) (ghrepo.AuthStatus, error) {
		return ghrepo.AuthStatus{Authenticated: true, Login: "lan", Host: "github.com"}, nil
	}
	m.ListGitHubRepos = func(context.Context, int) ([]ghrepo.Repo, error) {
		return []ghrepo.Repo{{FullName: "lan/one"}, {FullName: "lan/two"}}, nil
	}
	agyToken := filepath.Join(m.RealHome, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	if err := os.MkdirAll(filepath.Dir(agyToken), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agyToken, []byte("oauth-tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.RunCmd = func(_ context.Context, name string, args []string, _ []string) (string, string, error) {
		if name == "claude" && slices.Equal(args, []string{"auth", "status", "--json"}) {
			return `{"loggedIn":true,"email":"lan@example.com","authMethod":"claude.ai"}`, "", nil
		}
		return "", "", errors.New("unexpected command")
	}

	ready := m.Status(context.Background())
	if ready.NeedsSetup {
		t.Fatalf("expected NeedsSetup=false when GitHub, agy, and claude are connected: %+v", ready)
	}
	if !ready.GitHub.Connected || ready.GitHub.Login != "lan" || ready.GitHub.RepoCount != 2 {
		t.Fatalf("unexpected GitHub status: %+v", ready.GitHub)
	}
	if !ready.Agy.Connected || ready.Agy.Mode != "oauth" || !ready.Agy.OAuthPresent {
		t.Fatalf("unexpected agy status: %+v", ready.Agy)
	}
	if !ready.Omp.Installed || ready.Omp.Profile != "t12-worker" || ready.Omp.Connected {
		t.Fatalf("unexpected initial omp status: %+v", ready.Omp)
	}
	if !ready.Claude.Connected || ready.Claude.Mode != "oauth" || ready.Claude.Account != "lan@example.com" {
		t.Fatalf("unexpected claude status: %+v", ready.Claude)
	}
}

func TestGitHubDeviceFlowExtractionCompletionExpiryAndCancel(t *testing.T) {
	t.Parallel()
	m, _ := newTestManager(t)
	m.LookPath = func(string) (string, error) { return "/usr/bin/gh", nil }

	var releaseCh chan struct{}
	setupGitCalled := false
	m.RunCmd = func(_ context.Context, name string, args []string, _ []string) (string, string, error) {
		if name == "gh" && slices.Equal(args, []string{"auth", "setup-git"}) {
			setupGitCalled = true
		}
		return "", "", nil
	}
	m.StartFlowCmd = func(_ context.Context, name string, args []string, env []string, stdin string) (io.ReadCloser, io.ReadCloser, func() error, error) {
		if name != "gh" || stdin != "\n" || envValue(env, "BROWSER") != "false" {
			t.Fatalf("unexpected gh invocation: %s %v stdin=%q env=%v", name, args, stdin, env)
		}
		outR, outW := io.Pipe()
		errR, errW := io.Pipe()
		ch := make(chan struct{})
		releaseCh = ch
		go func() {
			_, _ = io.WriteString(errW, "\x1b[1m! First copy your one-time code: AB12-CD34\x1b[0m\nOpen https://github.com/login/device in your browser\n")
			_ = outW.Close()
			_ = errW.Close()
		}()
		return outR, errR, func() error {
			<-ch
			return nil
		}, nil
	}

	view, err := m.StartGitHubOAuth()
	if err != nil || view.State != setup.FlowPending {
		t.Fatalf("StartGitHubOAuth = %+v, err=%v", view, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := m.Status(context.Background()).GitHub.Flow
		if snap != nil && snap.UserCode == "AB12-CD34" && snap.VerificationURL == "https://github.com/login/device" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	snap := m.Status(context.Background()).GitHub.Flow
	if snap == nil || snap.UserCode != "AB12-CD34" || snap.VerificationURL != "https://github.com/login/device" {
		t.Fatalf("missing parsed device code / URL: %+v", snap)
	}
	close(releaseCh)
	waitFlowState(t, func() setup.FlowState { return m.Status(context.Background()).GitHub.Flow.State }, setup.FlowSucceeded)
	if !setupGitCalled {
		t.Fatalf("expected gh auth setup-git to run after login")
	}

	m.StartFlowCmd = func(_ context.Context, _ string, _ []string, _ []string, _ string) (io.ReadCloser, io.ReadCloser, func() error, error) {
		outR, outW := io.Pipe()
		errR, errW := io.Pipe()
		go func() {
			_ = outW.Close()
			_, _ = io.WriteString(errW, "device code expired\n")
			_ = errW.Close()
		}()
		return outR, errR, func() error { return errors.New("exit 1") }, nil
	}
	if _, err := m.StartGitHubOAuth(); err != nil {
		t.Fatal(err)
	}
	waitFlowState(t, func() setup.FlowState { return m.Status(context.Background()).GitHub.Flow.State }, setup.FlowExpired)

	cancelDone := make(chan struct{})
	m.StartFlowCmd = func(ctx context.Context, _ string, _ []string, _ []string, _ string) (io.ReadCloser, io.ReadCloser, func() error, error) {
		outR, outW := io.Pipe()
		errR, errW := io.Pipe()
		go func() {
			<-ctx.Done()
			_ = outW.Close()
			_ = errW.Close()
			close(cancelDone)
		}()
		return outR, errR, func() error {
			<-ctx.Done()
			return ctx.Err()
		}, nil
	}
	if _, err := m.StartGitHubOAuth(); err != nil {
		t.Fatal(err)
	}
	cancelled := m.CancelFlow("github")
	if cancelled.State != setup.FlowCancelled {
		t.Fatalf("CancelFlow = %+v, want cancelled", cancelled)
	}
	<-cancelDone
}

func TestAgyAPIKeyModeSwitchSSHStrippingAndOAuthPolling(t *testing.T) {
	t.Parallel()
	m, envMap := newTestManager(t)
	envMap["SSH_CONNECTION"] = "10.0.0.1 22 10.0.0.2 22"
	envMap["SSH_CLIENT"] = "10.0.0.1 22"
	envMap["SSH_TTY"] = "/dev/pts/0"
	m.LookPath = func(string) (string, error) { return "/usr/bin/agy", nil }

	if err := m.SaveAgyAPIKey("bad key with space", ""); !errors.Is(err, setup.ErrBadInput) {
		t.Fatalf("expected ErrBadInput on whitespace API key, got %v", err)
	}
	if err := m.SaveAgyAPIKey("AIzaSecretKey9876", "http://insecure.example.com"); !errors.Is(err, setup.ErrBadInput) {
		t.Fatalf("expected ErrBadInput on non-https base URL, got %v", err)
	}

	rawKey := "AIzaSyLiveKeyValue9876"
	if err := m.SaveAgyAPIKey(rawKey, "https://generativelanguage.googleapis.com"); err != nil {
		t.Fatalf("SaveAgyAPIKey: %v", err)
	}
	info, err := os.Stat(m.EnvFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("envfile mode = %v (%v), want 0600", info, err)
	}
	st := m.Status(context.Background())
	if !st.Agy.Connected || st.Agy.Mode != "api_key" || !st.Agy.APIKeySet || st.Agy.APIKeyMask != "••••9876" {
		t.Fatalf("unexpected agy status after key save: %+v", st.Agy)
	}
	if strings.Contains(st.Agy.APIKeyMask, "LiveKeyValue") {
		t.Fatalf("raw key leaked in mask: %q", st.Agy.APIKeyMask)
	}

	var testedSSH bool
	m.RunCmd = func(_ context.Context, name string, _ []string, env []string) (string, string, error) {
		if name == "agy" {
			testedSSH = hasEnvPrefix(env, "SSH_CONNECTION") || hasEnvPrefix(env, "SSH_CLIENT") || hasEnvPrefix(env, "SSH_TTY")
			return "", "request failed with key " + rawKey + " and extraBearerHeader Bearer tok-abc", errors.New("exit 1")
		}
		return "", "", nil
	}
	testRes, err := m.TestProvider(context.Background(), "agy")
	if err != nil || testRes.OK {
		t.Fatalf("expected agy test failure result, got %+v err=%v", testRes, err)
	}
	if testedSSH {
		t.Fatalf("TestProvider passed SSH_* variables to agy")
	}
	if strings.Contains(testRes.Error, rawKey) || strings.Contains(testRes.Error, "tok-abc") || !strings.Contains(testRes.Error, "[REDACTED]") {
		t.Fatalf("TestProvider error exposed secret: %q", testRes.Error)
	}

	var flowHadSSH bool
	var stopFakeAgy chan struct{}
	m.StartFlowCmd = func(ctx context.Context, name string, _ []string, env []string, _ string) (io.ReadCloser, io.ReadCloser, func() error, error) {
		flowHadSSH = hasEnvPrefix(env, "SSH_CONNECTION") || hasEnvPrefix(env, "SSH_CLIENT") || hasEnvPrefix(env, "SSH_TTY")
		if hasEnvPrefix(env, "GEMINI_API_KEY") {
			t.Fatalf("StartAgyOAuth leaked stale GEMINI_API_KEY")
		}
		outR, outW := io.Pipe()
		errR, errW := io.Pipe()
		stopCh := make(chan struct{})
		stopFakeAgy = stopCh
		go func() {
			_, _ = io.WriteString(outW, "Open https://accounts.google.com/o/oauth2/auth?x=1 to sign in\n")
			<-ctx.Done()
			_ = outW.Close()
			_ = errW.Close()
			close(stopCh)
		}()
		return outR, errR, func() error {
			<-ctx.Done()
			return ctx.Err()
		}, nil
	}
	if _, err := m.StartAgyOAuth(); err != nil {
		t.Fatalf("StartAgyOAuth: %v", err)
	}
	if flowHadSSH {
		t.Fatalf("StartAgyOAuth passed SSH_* variables to agy")
	}
	if prov, _ := agyrpc.ReadModelProvider(m.RealHome); prov != "" {
		t.Fatalf("expected modelProvider cleared when starting OAuth, got %q", prov)
	}
	fileMap, _ := envfile.ReadMap(m.EnvFile)
	if fileMap["GEMINI_API_KEY"] != "" {
		t.Fatalf("expected GEMINI_API_KEY removed from envfile, got %q", fileMap["GEMINI_API_KEY"])
	}

	tokenPath := filepath.Join(m.RealHome, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("oauth-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFlowState(t, func() setup.FlowState { return m.Status(context.Background()).Agy.Flow.State }, setup.FlowSucceeded)
	<-stopFakeAgy

	if err := m.SaveAgyAPIKey(rawKey, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.SetAgyMode("oauth"); err != nil {
		t.Fatalf("SetAgyMode(oauth): %v", err)
	}
	if prov, _ := agyrpc.ReadModelProvider(m.RealHome); prov != "" {
		t.Fatalf("expected modelProvider cleared on SetAgyMode(oauth), got %q", prov)
	}

	if _, err := m.StartAgyOAuth(); err != nil {
		t.Fatalf("reconnect StartAgyOAuth: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if state := m.Status(context.Background()).Agy.Flow.State; state != setup.FlowPending {
		t.Fatalf("reconnect with unchanged existing token file transitioned to %q, want pending", state)
	}
	if err := os.WriteFile(tokenPath, []byte("refreshed-oauth-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFlowState(t, func() setup.FlowState { return m.Status(context.Background()).Agy.Flow.State }, setup.FlowSucceeded)
	<-stopFakeAgy
}

func TestClaudeAPIKeyModeSwitchAndOAuthFlowAndRedaction(t *testing.T) {
	t.Parallel()
	m, _ := newTestManager(t)
	m.LookPath = func(string) (string, error) { return "/usr/bin/claude", nil }

	rawKey := "sk-ant-api03-live-secret-9999"
	if err := m.SaveClaudeAPIKey(rawKey); err != nil {
		t.Fatalf("SaveClaudeAPIKey: %v", err)
	}
	fileMap, err := envfile.ReadMap(m.EnvFile)
	if err != nil {
		t.Fatal(err)
	}
	if fileMap[ccrpc.AuthModeEnv] != "api_key" || fileMap["ANTHROPIC_API_KEY"] != rawKey {
		t.Fatalf("unexpected envfile values: %+v", fileMap)
	}
	st := m.Status(context.Background())
	if !st.Claude.Connected || st.Claude.Mode != "api_key" || !st.Claude.APIKeySet || st.Claude.APIKeyMask != "••••9999" {
		t.Fatalf("unexpected claude api_key status: %+v", st.Claude)
	}

	m.RunCmd = func(_ context.Context, name string, args []string, env []string) (string, string, error) {
		if name == "claude" && slices.Contains(args, "-p") {
			if envValue(env, "ANTHROPIC_API_KEY") != rawKey || envValue(env, "CLAUDE_CONFIG_DIR") == "" {
				t.Fatalf("expected isolated CLAUDE_CONFIG_DIR and ANTHROPIC_API_KEY, got %v", env)
			}
			return "ready", "", nil
		}
		return "", "", nil
	}
	res, err := m.TestProvider(context.Background(), "claude")
	if err != nil || !res.OK {
		t.Fatalf("claude api_key TestProvider = %+v err=%v", res, err)
	}

	if err := m.SetClaudeMode("oauth"); err != nil {
		t.Fatalf("SetClaudeMode(oauth): %v", err)
	}
	fileMap, _ = envfile.ReadMap(m.EnvFile)
	if fileMap[ccrpc.AuthModeEnv] != "oauth" || fileMap["ANTHROPIC_API_KEY"] != "" || fileMap["CLAUDE_CONFIG_DIR"] == "" {
		t.Fatalf("expected clean OAuth switch in envfile, got %+v", fileMap)
	}

	var gotLoginURL bool
	m.StartFlowCmd = func(_ context.Context, name string, args []string, env []string, _ string) (io.ReadCloser, io.ReadCloser, func() error, error) {
		if name != "claude" || !slices.Equal(args, []string{"auth", "login"}) || envValue(env, "CLAUDE_CONFIG_DIR") == "" {
			t.Fatalf("unexpected claude auth login call: %s %v env=%v", name, args, env)
		}
		outR, outW := io.Pipe()
		errR, errW := io.Pipe()
		go func() {
			_, _ = io.WriteString(outW, "Visit https://claude.ai/oauth/authorize?code=1 to continue\n")
			_ = outW.Close()
			_ = errW.Close()
		}()
		return outR, errR, func() error { return nil }, nil
	}
	if _, err := m.StartClaudeOAuth(); err != nil {
		t.Fatalf("StartClaudeOAuth: %v", err)
	}
	waitFlowState(t, func() setup.FlowState { return m.Status(context.Background()).Claude.Flow.State }, setup.FlowSucceeded)
	if snap := m.Status(context.Background()).Claude.Flow; snap != nil && snap.VerificationURL == "https://claude.ai/oauth/authorize?code=1" {
		gotLoginURL = true
	}
	if !gotLoginURL {
		t.Fatalf("expected Claude OAuth verification URL captured, got %+v", m.Status(context.Background()).Claude.Flow)
	}
}

func TestOmpProfileSwitchLoginPollingAndProviderTest(t *testing.T) {
	t.Parallel()
	m, _ := newTestManager(t)
	m.LookPath = func(bin string) (string, error) {
		if bin == "omp" || bin == "gh" {
			return "/usr/bin/" + bin, nil
		}
		return "", errors.New("not installed: " + bin)
	}
	m.CheckGitHubAuth = func(context.Context) (ghrepo.AuthStatus, error) {
		return ghrepo.AuthStatus{Authenticated: true, Login: "lan", Host: "github.com"}, nil
	}

	if err := m.SetOmpProfile("../escape"); !errors.Is(err, setup.ErrBadInput) {
		t.Fatalf("expected ErrBadInput on path traversal omp profile, got %v", err)
	}
	if err := m.SetOmpProfile("bad name"); !errors.Is(err, setup.ErrBadInput) {
		t.Fatalf("expected ErrBadInput on spaced omp profile, got %v", err)
	}

	if view, err := m.StartOmpLogin(); err != nil || view.State != setup.FlowPending || view.Command != "omp --profile t12-worker" {
		t.Fatalf("StartOmpLogin worker = %+v err=%v", view, err)
	}
	if cancelled := m.CancelFlow("omp"); cancelled.State != setup.FlowCancelled {
		t.Fatalf("CancelFlow(omp) = %+v", cancelled)
	}

	if err := m.SetOmpProfile("default"); err != nil {
		t.Fatalf("SetOmpProfile(default): %v", err)
	}
	fileMap, _ := envfile.ReadMap(m.EnvFile)
	if fileMap["T12_OMP_PROFILE"] != "default" {
		t.Fatalf("T12_OMP_PROFILE = %q, want default", fileMap["T12_OMP_PROFILE"])
	}

	view, err := m.StartOmpLogin()
	if err != nil || view.Command != "omp" {
		t.Fatalf("StartOmpLogin default = %+v err=%v", view, err)
	}
	time.Sleep(40 * time.Millisecond)
	if state := m.Status(context.Background()).Omp.Flow.State; state != setup.FlowPending {
		t.Fatalf("omp flow transitioned without credentials: %q", state)
	}

	defaultAuth := filepath.Join(m.RealHome, ".omp", "agent", "auth.json")
	if err := os.MkdirAll(filepath.Dir(defaultAuth), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defaultAuth, []byte(`{"anthropic":{"token":"ok"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFlowState(t, func() setup.FlowState { return m.Status(context.Background()).Omp.Flow.State }, setup.FlowSucceeded)

	st := m.Status(context.Background())
	if !st.Omp.Connected || st.Omp.Profile != "default" || !st.Omp.AuthPresent || st.NeedsSetup {
		t.Fatalf("expected NeedsSetup=false when GitHub and omp are connected: %+v", st)
	}

	var gotArgs []string
	m.RunCmd = func(_ context.Context, name string, args []string, _ []string) (string, string, error) {
		if name == "omp" {
			gotArgs = slices.Clone(args)
			return "ready", "", nil
		}
		return "", "", errors.New("unexpected command")
	}
	res, err := m.TestProvider(context.Background(), "omp")
	if err != nil || !res.OK || slices.Contains(gotArgs, "--profile") {
		t.Fatalf("TestProvider(omp default) = (%+v, %v) args=%v", res, err, gotArgs)
	}

	if err := m.SetOmpProfile("t12-worker"); err != nil {
		t.Fatalf("SetOmpProfile(t12-worker): %v", err)
	}
	fileMap, _ = envfile.ReadMap(m.EnvFile)
	if fileMap["T12_OMP_PROFILE"] != "" {
		t.Fatalf("expected T12_OMP_PROFILE cleared on t12-worker, got %q", fileMap["T12_OMP_PROFILE"])
	}
	workerAuth := filepath.Join(m.RealHome, ".omp", "profiles", "t12-worker", "auth.json")
	if err := os.MkdirAll(filepath.Dir(workerAuth), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(workerAuth, []byte(`{"anthropic":{"token":"ok"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err = m.TestProvider(context.Background(), "omp")
	if err != nil || !res.OK || !slices.Equal(gotArgs[:2], []string{"--profile", "t12-worker"}) {
		t.Fatalf("TestProvider(omp worker) = (%+v, %v) args=%v", res, err, gotArgs)
	}
}
