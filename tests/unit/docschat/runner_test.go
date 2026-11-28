package docschat_test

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
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/docschat"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func writeFakeBun(t *testing.T) string {
	t.Helper()
	fakeBun := filepath.Join(t.TempDir(), "bun")
	if err := exefile.Write(fakeBun, []byte("#!/bin/sh\necho '{\"decision\":\"allow\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return fakeBun
}

func TestGeminiRunnerHTTPContract(t *testing.T) {
	t.Parallel()

	var gotPath, gotKey string
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-goog-api-key")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotPayload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"candidates": [{
				"content": {
					"parts": [
						{"text": "internal thought", "thought": true},
						{"text": "{\"status\":\"answered\",\"answer\":\"Use t12 ui.\",\"citations\":[{\"url\":\"/docs\",\"heading\":\"Home\",\"quote\":\"t12 ui\"}]}"}
					]
				}
			}]
		}`))
	}))
	defer srv.Close()

	runner := &docschat.GeminiRunner{
		APIKey:  "secret-gem-key",
		BaseURL: srv.URL,
	}
	out, err := runner.Run(context.Background(), docschat.DefaultModel, docschat.DefaultThinking, "hello prompt")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1beta/models/gemini-4-hydrogen:generateContent" || gotKey != "secret-gem-key" {
		t.Fatalf("path=%q key=%q", gotPath, gotKey)
	}
	if _, hasTools := gotPayload["tools"]; hasTools {
		t.Fatalf("tools must not be sent to Gemini generateContent: %v", gotPayload)
	}
	genCfg, _ := gotPayload["generationConfig"].(map[string]any)
	if genCfg["responseMimeType"] != "application/json" || genCfg["responseSchema"] == nil {
		t.Fatalf("unexpected generationConfig: %v", genCfg)
	}
	tc, _ := genCfg["thinkingConfig"].(map[string]any)
	if tc["thinkingLevel"] != "MEDIUM" {
		t.Fatalf("thinkingLevel = %v, want MEDIUM", tc["thinkingLevel"])
	}
	if strings.Contains(out, "internal thought") || !strings.Contains(out, `"status":"answered"`) {
		t.Fatalf("unexpected GeminiRunner output: %q", out)
	}

	rateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"quota exceeded"}}`))
	}))
	defer rateSrv.Close()
	if _, err := (&docschat.GeminiRunner{APIKey: "k", BaseURL: rateSrv.URL}).Run(context.Background(), docschat.DefaultModel, "medium", "p"); !errors.Is(err, docschat.ErrRateLimited) {
		t.Fatalf("429 err = %v, want ErrRateLimited", err)
	}

	plainRateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("upstream resource_exhausted: too many requests"))
	}))
	defer plainRateSrv.Close()
	if _, err := (&docschat.GeminiRunner{APIKey: "k", BaseURL: plainRateSrv.URL}).Run(context.Background(), docschat.DefaultModel, "medium", "p"); !errors.Is(err, docschat.ErrRateLimited) {
		t.Fatalf("plain 503 rate-limit err = %v, want ErrRateLimited", err)
	}
}

func TestAgyRunnerIsolationArgsGuardAndProcessGroupKill(t *testing.T) {
	t.Parallel()

	realHome := t.TempDir()
	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(`{"modelProvider":"antigravity"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "antigravity-oauth-token"), []byte("tok-abc"), 0o600); err != nil {
		t.Fatal(err)
	}

	fakeBun := writeFakeBun(t)
	captureDir := t.TempDir()
	fakeAgy := filepath.Join(t.TempDir(), "agy")
	largeAnswer := strings.Repeat("x", 90*1024)
	largePrompt := "How does t12 work? " + strings.Repeat("p", 85*1024)
	script := fmt.Sprintf(`#!/bin/sh
set -eu
printf '%%s\n' "$PWD" > '%s/pwd'
printf '%%s\n' "$HOME" > '%s/home'
printf '%%s|%%s|%%s\n' "${SSH_CONNECTION:-}" "${SSH_CLIENT:-}" "${SSH_TTY:-}" > '%s/ssh'
printf '%%s|%%s|%%s|%%s\n' "${GITHUB_TOKEN:-}" "${T12_SMTP_PASSWORD:-}" "${AWS_SECRET_ACCESS_KEY:-}" "${GEMINI_API_KEY:-}" > '%s/secrets'
printf '%%s\n' "${T12_ROLE_KIND:-}" > '%s/role_kind'
test -f "$HOME/.gemini/antigravity-cli/antigravity-oauth-token"
test -f "$HOME/.gemini/antigravity-cli/settings.json"
test -f "$HOME/.gemini/config/plugins/t12-worker/hooks.json"
cp "$HOME/.gemini/config/plugins/t12-worker/hooks.json" '%s/hooks.json'
test -z "$(ls -A "$PWD")"
: > '%s/args'
for a in "$@"; do printf '%%s\n' "$a" >> '%s/args'; done
cat > '%s/stdin'
cat <<EOF
{"event":"init","init":{"model":"gemini-4-hydrogen"}}
{"event":"result","result":{"status":"SUCCESS","structured_output":{"status":"answered","answer":"%s","citations":[{"url":"/docs","heading":"Overview","quote":"factory"}]}}}
EOF
`, captureDir, captureDir, captureDir, captureDir, captureDir, captureDir, captureDir, captureDir, captureDir, largeAnswer)
	if err := exefile.Write(fakeAgy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := &docschat.AgyRunner{
		AgyCmd:   []string{fakeAgy},
		BunBin:   fakeBun,
		RealHome: realHome,
		Warn:     io.Discard,
		Environ: []string{
			"PATH=" + os.Getenv("PATH"),
			"SSH_CONNECTION=1.2.3.4 22",
			"SSH_CLIENT=1.2.3.4",
			"SSH_TTY=/dev/pts/0",
			"GITHUB_TOKEN=ghp_secret",
			"T12_SMTP_PASSWORD=smtp_secret",
			"AWS_SECRET_ACCESS_KEY=aws_secret",
			"GEMINI_API_KEY=gem_secret",
		},
	}
	out, err := runner.Run(context.Background(), docschat.DefaultModel, docschat.DefaultThinking, largePrompt)
	if err != nil {
		t.Fatalf("AgyRunner.Run: %v", err)
	}
	if !strings.Contains(out, largeAnswer) {
		t.Fatalf("expected >64KB structured_output preserved, len=%d", len(out))
	}

	pwdBytes, _ := os.ReadFile(filepath.Join(captureDir, "pwd"))
	homeBytes, _ := os.ReadFile(filepath.Join(captureDir, "home"))
	sshBytes, _ := os.ReadFile(filepath.Join(captureDir, "ssh"))
	secretsBytes, _ := os.ReadFile(filepath.Join(captureDir, "secrets"))
	roleKindBytes, _ := os.ReadFile(filepath.Join(captureDir, "role_kind"))
	hooksBytes, _ := os.ReadFile(filepath.Join(captureDir, "hooks.json"))
	argsBytes, _ := os.ReadFile(filepath.Join(captureDir, "args"))
	stdinBytes, _ := os.ReadFile(filepath.Join(captureDir, "stdin"))

	if strings.TrimSpace(string(homeBytes)) == realHome {
		t.Fatalf("AgyRunner ran with realHome instead of scratchHome")
	}
	if strings.TrimSpace(string(pwdBytes)) == "" || strings.TrimSpace(string(pwdBytes)) == realHome {
		t.Fatalf("unexpected pwd: %q", pwdBytes)
	}
	if strings.TrimSpace(string(sshBytes)) != "||" {
		t.Fatalf("SSH env vars were not stripped: %q", sshBytes)
	}
	if strings.TrimSpace(string(secretsBytes)) != "|||" {
		t.Fatalf("secret env vars leaked to agy: %q", secretsBytes)
	}
	if strings.TrimSpace(string(roleKindBytes)) != "analyzer" {
		t.Fatalf("T12_ROLE_KIND = %q, want analyzer", roleKindBytes)
	}
	if !strings.Contains(string(hooksBytes), "PreToolUse") || !strings.Contains(string(hooksBytes), "guard-hook.ts") {
		t.Fatalf("expected PreToolUse guard-hook.ts in hooks.json: %s", hooksBytes)
	}

	argv := strings.Split(strings.TrimSuffix(string(argsBytes), "\n"), "\n")
	if slices.Contains(argv, "--mode") || slices.Contains(argv, "accept-edits") {
		t.Fatalf("--mode accept-edits must not be passed: %v", argv)
	}
	for _, required := range []string{
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--json-schema",
		"--disable-slash-commands",
		"--settings", `{"permissions":{"allow":[],"ask":[],"deny":[]},"toolPermission":"request-review"}`,
		"--model", "gemini-4-hydrogen",
		"--effort", "medium",
		"-p=",
	} {
		if !slices.Contains(argv, required) {
			t.Fatalf("argv missing %q: %v", required, argv)
		}
	}

	var stdinMsg map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdinBytes), &stdinMsg); err != nil {
		t.Fatalf("invalid stdin NDJSON: %v (%q)", err, stdinBytes)
	}
	if stdinMsg["event"] != "user" {
		t.Fatalf("stdin event = %v, want user", stdinMsg)
	}
	msgObj, _ := stdinMsg["message"].(map[string]any)
	if msgObj["content"] != largePrompt {
		t.Fatalf("stdin content len = %d, want %d", len(fmt.Sprint(msgObj["content"])), len(largePrompt))
	}

	respAgy := filepath.Join(t.TempDir(), "agy-resp")
	respScript := "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"event\":\"result\",\"result\":{\"status\":\"SUCCESS\",\"response\":\"{\\\"status\\\":\\\"out_of_scope\\\",\\\"answer\\\":\\\"no\\\",\\\"citations\\\":[]}\"}}'\n"
	if err := exefile.Write(respAgy, []byte(respScript), 0o755); err != nil {
		t.Fatal(err)
	}
	respOut, err := (&docschat.AgyRunner{AgyCmd: []string{respAgy}, BunBin: fakeBun, Environ: []string{"PATH=" + os.Getenv("PATH")}}).Run(context.Background(), docschat.DefaultModel, "medium", "p")
	if err != nil || !strings.Contains(respOut, `"out_of_scope"`) {
		t.Fatalf("response fallback = (%q, %v)", respOut, err)
	}

	errAgy := filepath.Join(t.TempDir(), "agy-err")
	errScript := "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"event\":\"result\",\"result\":{\"status\":\"ERROR\",\"error\":\"429 resource_exhausted\"}}'\n"
	if err := exefile.Write(errAgy, []byte(errScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (&docschat.AgyRunner{AgyCmd: []string{errAgy}, BunBin: fakeBun, Environ: []string{"PATH=" + os.Getenv("PATH")}}).Run(context.Background(), docschat.DefaultModel, "medium", "p"); !errors.Is(err, docschat.ErrRateLimited) {
		t.Fatalf("agy rate limit err = %v, want ErrRateLimited", err)
	}

	if _, err := (&docschat.AgyRunner{AgyCmd: []string{fakeAgy}, Environ: []string{"PATH=" + t.TempDir()}}).Run(context.Background(), docschat.DefaultModel, "medium", "p"); err == nil {
		t.Fatal("expected AgyRunner to fail closed when bun is unavailable")
	}

	pgDir := t.TempDir()
	pidFile := filepath.Join(pgDir, "child.pid")
	pgAgy := filepath.Join(pgDir, "agy-pg")
	pgScript := fmt.Sprintf("#!/bin/sh\nsleep 30 &\necho $! > '%s'\nwait\n", pidFile)
	if err := exefile.Write(pgAgy, []byte(pgScript), 0o755); err != nil {
		t.Fatal(err)
	}
	pgCtx, pgCancel := context.WithCancel(context.Background())
	pgDone := make(chan error, 1)
	go func() {
		_, runErr := (&docschat.AgyRunner{AgyCmd: []string{pgAgy}, BunBin: fakeBun, Environ: []string{"PATH=" + os.Getenv("PATH")}}).Run(pgCtx, docschat.DefaultModel, "medium", "p")
		pgDone <- runErr
	}()
	var childPID int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(pidFile); err == nil {
			if n, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && n > 0 {
				childPID = n
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if childPID == 0 {
		pgCancel()
		t.Fatal("background child did not record pid")
	}
	pgCancel()
	if err := <-pgDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Run err = %v, want context.Canceled", err)
	}
	if err := syscall.Kill(childPID, 0); !errors.Is(err, syscall.ESRCH) {
		_ = syscall.Kill(childPID, syscall.SIGKILL)
		t.Fatalf("child pid %d survived process-group cancel (kill err = %v)", childPID, err)
	}
}

func TestNewDefaultRunnerSelection(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "gem-key")
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "https://gem.local")
	t.Setenv("T12_DOCS_CHAT_PROVIDER", "")
	r := docschat.NewDefaultRunner()
	if r == nil || r.Provider() != "gemini" {
		t.Fatalf("expected gemini runner, got %+v", r)
	}

	binDir := t.TempDir()
	fakeAgy := filepath.Join(binDir, "agy")
	fakeBun := filepath.Join(binDir, "bun")
	for _, p := range []string{fakeAgy, fakeBun} {
		if err := exefile.Write(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", binDir)
	t.Setenv("AGY_ADC_AUTH", "")
	t.Setenv("T12_DOCS_CHAT_PROVIDER", "off")
	if rOff := docschat.NewDefaultRunner(); rOff != nil {
		t.Fatalf("expected T12_DOCS_CHAT_PROVIDER=off -> nil, got %+v", rOff)
	}

	t.Setenv("T12_DOCS_CHAT_PROVIDER", "agy")
	rForcedAgy := docschat.NewDefaultRunner()
	if rForcedAgy == nil || rForcedAgy.Provider() != "agy" {
		t.Fatalf("expected T12_DOCS_CHAT_PROVIDER=agy override, got %+v", rForcedAgy)
	}

	t.Setenv("T12_DOCS_CHAT_PROVIDER", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "")
	if rNoAuth := docschat.NewDefaultRunner(); rNoAuth != nil {
		t.Fatalf("expected nil runner without agy credentials, got %+v", rNoAuth)
	}

	tokDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(tokDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tokDir, "antigravity-oauth-token"), []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	rAgy := docschat.NewDefaultRunner()
	if rAgy == nil || rAgy.Provider() != "agy" {
		t.Fatalf("expected agy runner when oauth token exists, got %+v", rAgy)
	}

	t.Setenv("PATH", t.TempDir())
	if rNone := docschat.NewDefaultRunner(); rNone != nil {
		t.Fatalf("expected nil runner without key or agy, got %+v", rNone)
	}
}
