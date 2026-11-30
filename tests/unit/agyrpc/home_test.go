package agyrpc_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
)

func TestPrepareSessionIsolatesConfigAndSkipsSecrets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realHome := filepath.Join(dir, "real-home")
	scratchHome := filepath.Join(dir, "scratch-home")
	skillDir := filepath.Join(dir, "skills-cache", "tdd@abc", "tdd")

	for _, p := range []string{
		filepath.Join(realHome, "Library", "Application Support"),
		filepath.Join(realHome, ".gemini", "antigravity-cli"),
		filepath.Join(realHome, ".gemini", "config", "plugins", "superpowers"),
		filepath.Join(realHome, ".config", "gh"),
		filepath.Join(realHome, ".config", "gcloud"),
		filepath.Join(realHome, ".config", "antigravity"),
		filepath.Join(realHome, ".bun", "bin"),
		filepath.Join(realHome, ".ssh"),
		filepath.Join(realHome, ".aws"),
		filepath.Join(realHome, ".docker"),
		skillDir,
	} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(realHome, ".config", "gh", "hosts.yml"), []byte("github.com:\n  oauth_token: secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realHome, ".config", "gcloud", "application_default_credentials.json"), []byte(`{"type":"authorized_user"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realHome, ".config", "antigravity", "credential-user-scope"), []byte("scope-tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# TDD\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := agyrpc.PrepareSession(agyrpc.HomeSpec{
		ScratchHome:   scratchHome,
		RealHome:      realHome,
		WorkerPrompt:  "# Worker Prompt\nFinish cleanly.\n",
		BunBin:        "/usr/local/bin/bun",
		GuardHookPath: "/tmp/scratch/agy/guard-hook.ts",
		Skills:        []agyrpc.SkillMount{{Name: "tdd", Dir: skillDir}},
	}, nil, nil)
	if err != nil {
		t.Fatalf("PrepareSession: %v", err)
	}

	for _, linked := range []string{
		filepath.Join(scratchHome, "Library"),
		filepath.Join(scratchHome, ".bun"),
	} {
		info, err := os.Lstat(linked)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("expected symlink at %s, got info=%v err=%v", linked, info, err)
		}
	}

	for _, forbidden := range []string{
		filepath.Join(scratchHome, ".ssh"),
		filepath.Join(scratchHome, ".aws"),
		filepath.Join(scratchHome, ".docker"),
		filepath.Join(scratchHome, ".nvm"),
		filepath.Join(scratchHome, ".config", "gh"),
		filepath.Join(scratchHome, ".config", "gcloud"),
		filepath.Join(scratchHome, ".gemini", "config", "plugins", "superpowers"),
	} {
		if _, err := os.Lstat(forbidden); !os.IsNotExist(err) {
			t.Errorf("expected %s to not exist, got err=%v", forbidden, err)
		}
	}

	scopePath := filepath.Join(scratchHome, ".config", "antigravity", "credential-user-scope")
	scopeInfo, err := os.Lstat(scopePath)
	if err != nil || !scopeInfo.Mode().IsRegular() || scopeInfo.Mode().Perm() != 0o600 {
		t.Fatalf("session credential-user-scope: info=%v err=%v, want regular file 0600", scopeInfo, err)
	}
	if got, _ := os.ReadFile(scopePath); string(got) != "scope-tok" {
		t.Fatalf("session credential-user-scope = %q, want scope-tok", got)
	}
	if err := os.WriteFile(scopePath, []byte("mutated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(realHome, ".config", "antigravity", "credential-user-scope")); string(got) != "scope-tok" {
		t.Errorf("operator credential-user-scope mutated to %q", got)
	}

	pluginRoot := filepath.Join(scratchHome, ".gemini", "config", "plugins", "t12-worker")
	rules, err := os.ReadFile(filepath.Join(pluginRoot, "rules", "AGENTS.md"))
	if err != nil || string(rules) != "# Worker Prompt\nFinish cleanly.\n" {
		t.Fatalf("rules/AGENTS.md = %q, err = %v", string(rules), err)
	}

	hooksBytes, err := os.ReadFile(filepath.Join(pluginRoot, "hooks.json"))
	if err != nil {
		t.Fatalf("read hooks.json: %v", err)
	}
	var hooks struct {
		Guard struct {
			PreToolUse []struct {
				Hooks []struct{ Timeout int }
			}
		} `json:"t12-guard"`
	}
	if err := json.Unmarshal(hooksBytes, &hooks); err != nil {
		t.Fatalf("hooks.json invalid JSON: %v", err)
	}
	rawHooks := string(hooksBytes)
	if !strings.Contains(rawHooks, "cd '/tmp/scratch/agy' && ") || !strings.Contains(rawHooks, "/usr/local/bin/bun") || !strings.Contains(rawHooks, " --no-env-file ") || !strings.Contains(rawHooks, "/tmp/scratch/agy/guard-hook.ts") {
		t.Errorf("hooks.json missing cd, bun, --no-env-file, or guard-hook path:\n%s", rawHooks)
	}
	if len(hooks.Guard.PreToolUse) != 1 || len(hooks.Guard.PreToolUse[0].Hooks) != 1 ||
		time.Duration(hooks.Guard.PreToolUse[0].Hooks[0].Timeout)*time.Second != approvals.HookTimeout {
		t.Errorf("hooks.json:\n%s\nwant one guard hook whose timeout is approvals.HookTimeout, so a command can wait for approval", rawHooks)
	}

	mountedSkill, err := os.ReadFile(filepath.Join(pluginRoot, "skills", "tdd", "SKILL.md"))
	if err != nil || string(mountedSkill) != "# TDD\n" {
		t.Errorf("mounted skill SKILL.md = %q, err = %v", string(mountedSkill), err)
	}
}

func TestEachSessionGetsItsOwnAgyStateAndACopyOfTheSettings(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realHome, scratchHome := filepath.Join(dir, "real-home"), filepath.Join(dir, "scratch-home")
	realCLI := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(filepath.Join(realCLI, "plugin_data", "p1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realCLI, "settings.json"), []byte(`{"model":"m"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := agyrpc.PrepareSession(agyrpc.HomeSpec{ScratchHome: scratchHome, RealHome: realHome}, nil, nil); err != nil {
		t.Fatalf("PrepareSession: %v", err)
	}
	cli := filepath.Join(scratchHome, ".gemini", "antigravity-cli")
	if info, err := os.Lstat(cli); err != nil || !info.IsDir() {
		t.Fatalf("session antigravity-cli: info=%v err=%v, want a directory of its own", info, err)
	}
	if _, err := os.Lstat(filepath.Join(cli, "plugin_data")); !os.IsNotExist(err) {
		t.Errorf("the session sees plugin_data: err=%v", err)
	}
	settings := filepath.Join(cli, "settings.json")
	if info, err := os.Lstat(settings); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("session settings.json: info=%v err=%v, want a regular file", info, err)
	}
	if err := os.WriteFile(settings, []byte(`{"model":"changed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(realCLI, "settings.json")); string(got) != `{"model":"m"}` {
		t.Errorf("the operator's settings.json = %s", got)
	}
}

func TestEachSessionGetsItsOwnAgyOAuthTokenCopy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realHome, scratchHome := filepath.Join(dir, "real-home"), filepath.Join(dir, "scratch-home")
	realCLI := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(filepath.Join(realCLI, "plugin_data", "p1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realCLI, "antigravity-oauth-token"), []byte("tok-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := agyrpc.PrepareSession(agyrpc.HomeSpec{ScratchHome: scratchHome, RealHome: realHome}, nil, nil); err != nil {
		t.Fatalf("PrepareSession: %v", err)
	}
	cli := filepath.Join(scratchHome, ".gemini", "antigravity-cli")
	if _, err := os.Lstat(filepath.Join(cli, "plugin_data")); !os.IsNotExist(err) {
		t.Errorf("the session sees plugin_data: err=%v", err)
	}
	tokenPath := filepath.Join(cli, "antigravity-oauth-token")
	info, err := os.Lstat(tokenPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("session antigravity-oauth-token: info=%v err=%v, want regular file 0600", info, err)
	}
	if got, _ := os.ReadFile(tokenPath); string(got) != "tok-data" {
		t.Fatalf("session antigravity-oauth-token = %q, want tok-data", got)
	}
	if err := os.WriteFile(tokenPath, []byte("mutated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(realCLI, "antigravity-oauth-token")); string(got) != "tok-data" {
		t.Errorf("the operator's antigravity-oauth-token mutated to %q", got)
	}
}

func TestASessionHomeIsBuiltWithoutAnyAgyStateOnTheHost(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	scratchHome := filepath.Join(dir, "scratch-home")
	if _, err := agyrpc.PrepareSession(agyrpc.HomeSpec{ScratchHome: scratchHome, RealHome: filepath.Join(dir, "real-home")}, nil, nil); err != nil {
		t.Fatalf("PrepareSession: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(scratchHome, ".gemini", "antigravity-cli")); err != nil || !info.IsDir() {
		t.Errorf("session antigravity-cli: info=%v err=%v", info, err)
	}
}

func TestBuildDockerContextSharesSocketWithoutRegistryCreds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realHome := filepath.Join(dir, "real-home")
	if err := os.MkdirAll(filepath.Join(realHome, ".docker", "contexts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(realHome, ".docker", "run"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realHome, ".docker", "config.json"), []byte(`{"auths":{"ghcr.io":{"auth":"secret-token"}},"currentContext":"desktop-linux"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	ctxDir := filepath.Join(dir, "docker-ctx")
	got, err := agyrpc.BuildDockerContext(ctxDir, realHome)
	if err != nil {
		t.Fatalf("BuildDockerContext: %v", err)
	}
	if got != ctxDir {
		t.Fatalf("got %q, want %q", got, ctxDir)
	}
	cfg, err := os.ReadFile(filepath.Join(ctxDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cfg), "secret-token") || !strings.Contains(string(cfg), "desktop-linux") {
		t.Fatalf("unexpected sanitized config.json: %s", cfg)
	}
	for _, sub := range []string{"contexts", "run"} {
		info, err := os.Lstat(filepath.Join(ctxDir, sub))
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("expected symlink at %s, got info=%v err=%v", sub, info, err)
		}
	}
}

func TestPrepareSessionForwardsGeminiAPIKeyAndADCOnlyWhenConfigured(t *testing.T) {
	t.Parallel()
	baseEnv := []string{
		"GEMINI_API_KEY=gem-key",
		"GOOGLE_GEMINI_BASE_URL=https://gem.test",
		"GOOGLE_APPLICATION_CREDENTIALS=/creds/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
		"GOOGLE_CLOUD_LOCATION=us-central1",
	}

	run := func(env []string, rh string) (map[string]string, string, error) {
		var warn bytes.Buffer
		gotEnv, err := agyrpc.PrepareSession(agyrpc.HomeSpec{
			ScratchHome: t.TempDir(), RealHome: rh, Warn: &warn,
		}, env, nil)
		if err != nil {
			return nil, warn.String(), err
		}
		out := map[string]string{}
		for _, kv := range gotEnv {
			k, v, _ := strings.Cut(kv, "=")
			switch k {
			case "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH",
				"GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_QUOTA_PROJECT", "GOOGLE_CLOUD_LOCATION":
				out[k] = v
			}
		}
		return out, warn.String(), nil
	}

	realHome := t.TempDir()
	got, warn, err := run(baseEnv, realHome)
	if err != nil || len(got) != 0 {
		t.Fatalf("without settings.json or AGY_ADC_AUTH, got (%v, %v), want empty nil", got, err)
	}
	if strings.Count(warn, "\n") != 1 || !strings.Contains(warn, "GEMINI_API_KEY") || !strings.Contains(warn, "modelProvider") || !strings.Contains(warn, "settings.json") {
		t.Fatalf("expected one-line GEMINI_API_KEY warning when settings.json missing, got %q", warn)
	}

	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(cliDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"modelProvider":"antigravity"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, warn, err := run(baseEnv, realHome); err != nil || len(got) != 0 {
		t.Fatalf("with antigravity provider, got (%v, %v), want empty nil", got, err)
	} else if strings.Count(warn, "\n") != 1 || !strings.Contains(warn, "GEMINI_API_KEY") || !strings.Contains(warn, "modelProvider") || !strings.Contains(warn, settingsPath) {
		t.Fatalf("with antigravity provider, warn = %q", warn)
	}

	if err := os.WriteFile(settingsPath, []byte(`{"modelProvider":"GEMINI"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, warn, err := run(baseEnv, realHome); err != nil || len(got) != 0 {
		t.Fatalf("with uppercase GEMINI provider, got (%v, %v), want empty nil", got, err)
	} else if strings.Count(warn, "\n") != 1 || !strings.Contains(warn, "GEMINI_API_KEY") || !strings.Contains(warn, "modelProvider") {
		t.Fatalf("with uppercase GEMINI provider, warn = %q", warn)
	}

	if err := os.WriteFile(settingsPath, []byte(`{"modelProvider":"gemini"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wantGemini := map[string]string{
		"GEMINI_API_KEY":         "gem-key",
		"GOOGLE_GEMINI_BASE_URL": "https://gem.test",
	}
	if got, warn, err := run(baseEnv, realHome); err != nil || !maps.Equal(got, wantGemini) || warn != "" {
		t.Fatalf("with gemini provider, got (%v, %q, %v), want (%v, \"\", nil)", got, warn, err, wantGemini)
	}

	clearedEnv := append(append([]string{}, baseEnv...), "GEMINI_API_KEY=", "GOOGLE_GEMINI_BASE_URL=")
	if got, warn, err := run(clearedEnv, realHome); err != nil || len(got) != 0 || warn != "" {
		t.Fatalf("trailing empty gemini overrides, got (%v, %q, %v), want empty", got, warn, err)
	}
	emptyKeyMissingSettings := append(append([]string{}, baseEnv...), "GEMINI_API_KEY=", "GOOGLE_GEMINI_BASE_URL=")
	if got, warn, err := run(emptyKeyMissingSettings, t.TempDir()); err != nil || len(got) != 0 || warn != "" {
		t.Fatalf("empty GEMINI_API_KEY should not warn, got (%v, %q, %v)", got, warn, err)
	}

	for _, val := range []string{"true", "TRUE", "1"} {
		adcEnv := append(append([]string{}, baseEnv...), "AGY_ADC_AUTH="+val)
		wantBoth := map[string]string{
			"GEMINI_API_KEY":                 "gem-key",
			"GOOGLE_GEMINI_BASE_URL":         "https://gem.test",
			"AGY_ADC_AUTH":                   val,
			"GOOGLE_APPLICATION_CREDENTIALS": "/creds/adc.json",
			"GOOGLE_CLOUD_QUOTA_PROJECT":     "qp-1",
			"GOOGLE_CLOUD_LOCATION":          "us-central1",
		}
		if got, warn, err := run(adcEnv, realHome); err != nil || !maps.Equal(got, wantBoth) || warn != "" {
			t.Fatalf("AGY_ADC_AUTH=%s: got (%v, %q, %v), want (%v, \"\", nil)", val, got, warn, err, wantBoth)
		}
	}

	for _, val := range []string{"false", "0", "t", "yes"} {
		noADCEnv := []string{"AGY_ADC_AUTH=" + val, "GOOGLE_APPLICATION_CREDENTIALS=/creds/one.json", "GOOGLE_CLOUD_QUOTA_PROJECT=qp-1"}
		if got, warn, err := run(noADCEnv, t.TempDir()); err != nil || len(got) != 0 || warn != "" {
			t.Fatalf("AGY_ADC_AUTH=%s: got (%v, %q, %v), want empty", val, got, warn, err)
		}
	}

	if err := os.WriteFile(settingsPath, []byte(`{invalid`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, warn, err := run(baseEnv, realHome); err == nil || warn != "" {
		t.Fatalf("malformed settings.json with GEMINI_API_KEY: warn=%q err=%v", warn, err)
	}
	if _, warn, err := run([]string{"GOOGLE_GEMINI_BASE_URL=https://gem.test"}, realHome); err == nil || warn != "" {
		t.Fatalf("malformed settings.json with GOOGLE_GEMINI_BASE_URL: warn=%q err=%v", warn, err)
	}
	gotNoKey, warnNoKey, err := run([]string{"AGY_ADC_AUTH=true", "GOOGLE_APPLICATION_CREDENTIALS=/creds/adc.json"}, realHome)
	wantNoKey := map[string]string{"AGY_ADC_AUTH": "true", "GOOGLE_APPLICATION_CREDENTIALS": "/creds/adc.json"}
	if err != nil || !maps.Equal(gotNoKey, wantNoKey) || warnNoKey != "" {
		t.Fatalf("ADC without GEMINI_API_KEY should skip parsing settings.json: got (%v, %q, %v), want (%v, \"\", nil)", gotNoKey, warnNoKey, err, wantNoKey)
	}
}

func TestPrepareSessionAtomicityAndGcloudADCIsolation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realHome := filepath.Join(dir, "real-home")
	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	gcloudDir := filepath.Join(realHome, ".config", "gcloud")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gcloudDir, 0o755); err != nil {
		t.Fatal(err)
	}
	adcFile := filepath.Join(gcloudDir, "application_default_credentials.json")
	if err := os.WriteFile(adcFile, []byte(`{"type":"authorized_user"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(cliDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{invalid`), 0o600); err != nil {
		t.Fatal(err)
	}

	badScratch := filepath.Join(dir, "bad-scratch")
	_, err := agyrpc.PrepareSession(
		agyrpc.HomeSpec{ScratchHome: badScratch, RealHome: realHome},
		[]string{"GEMINI_API_KEY=gem-key"},
		map[string]string{"T12_ROLE_KIND": "engineer"},
	)
	if err == nil {
		t.Fatal("expected error for malformed settings.json with GEMINI_API_KEY")
	}
	if _, statErr := os.Lstat(badScratch); !os.IsNotExist(statErr) {
		t.Fatalf("failed PrepareSession left %s behind (err=%v)", badScratch, statErr)
	}

	if err := os.WriteFile(settingsPath, []byte(`{"modelProvider":"gemini"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	scratchADC := filepath.Join(dir, "scratch-adc")
	envList, err := agyrpc.PrepareSession(
		agyrpc.HomeSpec{ScratchHome: scratchADC, RealHome: realHome},
		[]string{
			"PATH=/usr/bin",
			"XDG_CONFIG_HOME=/real/xdg-config",
			"GITHUB_TOKEN=gh-secret",
			"SSH_CONNECTION=1.2.3.4 22 5.6.7.8 22",
			"GEMINI_API_KEY=gem-key",
			"GOOGLE_GEMINI_BASE_URL=https://gem.test",
			"AGY_ADC_AUTH=true",
			"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
			"GOOGLE_CLOUD_LOCATION=us-central1",
		},
		map[string]string{"T12_ROLE_KIND": "engineer"},
	)
	if err != nil {
		t.Fatalf("PrepareSession: %v", err)
	}
	got := map[string]string{}
	for _, kv := range envList {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	for _, stripped := range []string{"GITHUB_TOKEN", "SSH_CONNECTION"} {
		if _, ok := got[stripped]; ok {
			t.Errorf("%s leaked into session env", stripped)
		}
	}
	for k, want := range map[string]string{
		"HOME":                       scratchADC,
		"XDG_CONFIG_HOME":            filepath.Join(scratchADC, ".config"),
		"PATH":                       "/usr/bin",
		"T12_ROLE_KIND":              "engineer",
		"GEMINI_API_KEY":             "gem-key",
		"GOOGLE_GEMINI_BASE_URL":     "https://gem.test",
		"AGY_ADC_AUTH":               "true",
		"GOOGLE_CLOUD_QUOTA_PROJECT": "qp-1",
		"GOOGLE_CLOUD_LOCATION":      "us-central1",
	} {
		if got[k] != want {
			t.Errorf("env[%s] = %q, want %q", k, got[k], want)
		}
	}
	copiedADC := filepath.Join(scratchADC, ".config", "gcloud", "application_default_credentials.json")
	info, err := os.Lstat(copiedADC)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("copied ADC: info=%v err=%v, want regular file 0600", info, err)
	}
	if err := os.WriteFile(copiedADC, []byte("mutated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(adcFile); string(raw) != `{"type":"authorized_user"}` {
		t.Errorf("operator gcloud ADC mutated to %q", raw)
	}

	scratchNoGcloud := filepath.Join(dir, "scratch-no-gcloud")
	_, err = agyrpc.PrepareSession(
		agyrpc.HomeSpec{ScratchHome: scratchNoGcloud, RealHome: realHome},
		[]string{"AGY_ADC_AUTH=true", "GOOGLE_APPLICATION_CREDENTIALS=/explicit/adc.json"},
		nil,
	)
	if err != nil {
		t.Fatalf("PrepareSession explicit ADC: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(scratchNoGcloud, ".config", "gcloud")); !os.IsNotExist(err) {
		t.Errorf("expected no gcloud ADC copy when GOOGLE_APPLICATION_CREDENTIALS is set, err=%v", err)
	}

	scratchNoADC := filepath.Join(dir, "scratch-no-adc")
	_, err = agyrpc.PrepareSession(
		agyrpc.HomeSpec{ScratchHome: scratchNoADC, RealHome: realHome},
		[]string{"PATH=/usr/bin"},
		nil,
	)
	if err != nil {
		t.Fatalf("PrepareSession without ADC: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(scratchNoADC, ".config", "gcloud")); !os.IsNotExist(err) {
		t.Errorf("expected no gcloud ADC copy when AGY_ADC_AUTH is unset, err=%v", err)
	}
}

func TestPrepareSessionDeletesCopiedTokensOnMidBuildError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realHome := filepath.Join(dir, "real-home")
	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	antigravityCfg := filepath.Join(realHome, ".config", "antigravity")
	gcloudDir := filepath.Join(realHome, ".config", "gcloud")
	bunDir := filepath.Join(realHome, ".bun")
	skillDir := filepath.Join(dir, "skills", "tdd")
	for _, p := range []string{cliDir, antigravityCfg, gcloudDir, bunDir, skillDir} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cliDir, "antigravity-oauth-token"), []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(antigravityCfg, "credential-user-scope"), []byte("scope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gcloudDir, "application_default_credentials.json"), []byte(`{"type":"authorized_user"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	homeLink := filepath.Join(dir, "real-home-link")
	if err := os.Symlink(realHome, homeLink); err != nil {
		t.Fatal(err)
	}
	if _, err := agyrpc.PrepareSession(agyrpc.HomeSpec{ScratchHome: homeLink, RealHome: realHome}, nil, nil); err == nil {
		t.Fatal("expected error when ScratchHome symlinks to RealHome")
	}

	dupSkills := []agyrpc.SkillMount{{Name: "dup", Dir: skillDir}, {Name: "dup", Dir: skillDir}}

	freshScratch := filepath.Join(dir, "fresh-scratch")
	if _, err := agyrpc.PrepareSession(agyrpc.HomeSpec{
		ScratchHome: freshScratch, RealHome: realHome, Skills: dupSkills,
	}, []string{"AGY_ADC_AUTH=true"}, nil); err == nil {
		t.Fatal("expected error for duplicate skill mount")
	}
	if _, err := os.Lstat(freshScratch); !os.IsNotExist(err) {
		t.Fatalf("failed PrepareSession left %s behind (err=%v)", freshScratch, err)
	}

	preExisting, err := os.MkdirTemp(dir, "pre-existing-")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agyrpc.PrepareSession(agyrpc.HomeSpec{
		ScratchHome: preExisting, RealHome: realHome, Skills: dupSkills,
	}, []string{"AGY_ADC_AUTH=true"}, nil); err == nil {
		t.Fatal("expected error for duplicate skill mount in existing temp dir")
	}
	for _, leaked := range []string{
		filepath.Join(preExisting, ".gemini"),
		filepath.Join(preExisting, ".config"),
		filepath.Join(preExisting, ".bun"),
	} {
		if _, err := os.Lstat(leaked); !os.IsNotExist(err) {
			t.Fatalf("failed PrepareSession left copied state %s behind (err=%v)", leaked, err)
		}
	}
}

func TestSetModelProviderPreservesSettingsAndIntegratesWithPrepareSession(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realHome := filepath.Join(dir, "real-home")
	scratchHome := filepath.Join(dir, "scratch-home")
	settingsPath := filepath.Join(realHome, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, []byte(`{"theme":"dark","customCount":3}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := agyrpc.SetModelProvider(realHome, "gemini"); err != nil {
		t.Fatalf("SetModelProvider(gemini): %v", err)
	}
	gotProvider, err := agyrpc.ReadModelProvider(realHome)
	if err != nil || gotProvider != "gemini" {
		t.Fatalf("ReadModelProvider = %q, %v; want gemini", gotProvider, err)
	}
	info, err := os.Stat(settingsPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("settings.json mode = %v (%v), want 0600", info, err)
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["theme"] != "dark" || parsed["modelProvider"] != "gemini" {
		t.Fatalf("unexpected settings JSON after SetModelProvider: %v", parsed)
	}

	envOut, err := agyrpc.PrepareSession(agyrpc.HomeSpec{
		ScratchHome: scratchHome, RealHome: realHome, BunBin: "/usr/bin/bun", GuardHookPath: "/g.ts",
	}, []string{"PATH=/usr/bin", "GEMINI_API_KEY=AIzaTestKey123"}, nil)
	if err != nil {
		t.Fatalf("PrepareSession with gemini provider: %v", err)
	}
	foundKey := false
	for _, kv := range envOut {
		if kv == "GEMINI_API_KEY=AIzaTestKey123" {
			foundKey = true
		}
	}
	if !foundKey {
		t.Fatalf("expected GEMINI_API_KEY forwarded when modelProvider=gemini, got %v", envOut)
	}

	if err := agyrpc.SetModelProvider(realHome, ""); err != nil {
		t.Fatalf("SetModelProvider clear: %v", err)
	}
	gotProvider, err = agyrpc.ReadModelProvider(realHome)
	if err != nil || gotProvider != "" {
		t.Fatalf("ReadModelProvider after clear = %q, %v; want empty", gotProvider, err)
	}
}

func TestAuthLabelNamesTheGoogleCloudProjectOfASignIn(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cli := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cli, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := agyrpc.AuthLabel(nil, home); got != "agy" {
		t.Fatalf("no credentials: %q", got)
	}
	if err := os.WriteFile(filepath.Join(cli, "antigravity-oauth-token"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := agyrpc.AuthLabel(nil, home); got != "agy (Google sign-in)" {
		t.Fatalf("personal sign-in: %q", got)
	}
	if err := os.WriteFile(filepath.Join(cli, "settings.json"), []byte(`{"gcp":{"project":"ada-enterprise-1","location":"global"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := agyrpc.AuthLabel(nil, home); got != "agy (Google Cloud project ada-enterprise-1)" {
		t.Fatalf("project sign-in: %q", got)
	}
	if got := agyrpc.AuthLabel([]string{"GEMINI_API_KEY=k"}, home); got != "agy (Gemini API key)" {
		t.Fatalf("api key: %q", got)
	}
}
