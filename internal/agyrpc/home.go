package agyrpc

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/docs"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// SkillMount is one verified pinned skill directory mounted into the worker plugin.
type SkillMount struct {
	Name string
	Dir  string
}

// HomeSpec configures an isolated HOME directory for one agy worker session.
type HomeSpec struct {
	ScratchHome   string
	RealHome      string
	WorkerPrompt  string
	BunBin        string
	GuardHookPath string
	Skills        []SkillMount
	// DocsSocket, when set, is the session's context7 forwarder (internal/docs): the session's only MCP server,
	// with its two tools eager so the guard sees them by name and no schema file is read.
	DocsSocket string
	Warn       io.Writer
}

var safeHomeDirs = []string{
	"Library",
	".local",
	".bun",
	".nvm",
	".cargo",
	".rustup",
	"go",
	".cache",
	".npm",
	".pnpm-store",
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func samePath(a, b string) bool {
	resolve := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return real
		}
		return filepath.Clean(p)
	}
	return resolve(a) == resolve(b)
}

func PrepareSession(spec HomeSpec, environ []string, extra map[string]string) ([]string, error) {
	if spec.ScratchHome == "" {
		return nil, fmt.Errorf("scratch home is empty")
	}
	if spec.RealHome != "" && samePath(spec.ScratchHome, spec.RealHome) {
		return nil, fmt.Errorf("scratch home must not match real home")
	}
	settingsPath, settingsBytes, settingsExists, err := readOperatorSettings(spec.RealHome)
	if err != nil {
		return nil, err
	}
	warn := spec.Warn
	if warn == nil {
		warn = os.Stderr
	}
	authEnv, adcOn, err := authEnvFromSettings(environ, settingsBytes, settingsExists, settingsPath, warn)
	if err != nil {
		return nil, err
	}
	copyGcloudADC := adcOn && authEnv["GOOGLE_APPLICATION_CREDENTIALS"] == ""
	if err := buildHomeWithSettings(spec, settingsBytes, settingsExists, copyGcloudADC); err != nil {
		return nil, err
	}
	merged := make(map[string]string, len(authEnv)+len(extra)+2)
	for k, v := range authEnv {
		merged[k] = v
	}
	merged["XDG_CONFIG_HOME"] = filepath.Join(spec.ScratchHome, ".config")
	for k, v := range extra {
		merged[k] = v
	}
	merged["HOME"] = spec.ScratchHome
	return sandbox.WithEnv(environ, merged), nil
}

func buildHomeWithSettings(spec HomeSpec, settingsBytes []byte, settingsExists, copyGcloudADC bool) (retErr error) {
	_, statErr := os.Lstat(spec.ScratchHome)
	existed := statErr == nil
	if err := os.MkdirAll(spec.ScratchHome, 0o700); err != nil {
		return err
	}
	var created []string
	if existed {
		for _, sub := range []string{
			".gemini",
			filepath.Join(".gemini", "antigravity-cli"),
			filepath.Join(".gemini", "config"),
			".config",
			filepath.Join(".config", "antigravity"),
			filepath.Join(".config", "gcloud"),
		} {
			p := filepath.Join(spec.ScratchHome, sub)
			if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
				created = append(created, p)
			}
		}
	}
	defer func() {
		if retErr == nil {
			return
		}
		if !existed {
			_ = os.RemoveAll(spec.ScratchHome)
			return
		}
		for i := len(created) - 1; i >= 0; i-- {
			_ = os.RemoveAll(created[i])
		}
	}()
	if spec.RealHome != "" {
		for _, rel := range safeHomeDirs {
			src := filepath.Join(spec.RealHome, rel)
			if _, err := os.Lstat(src); err == nil {
				dst := filepath.Join(spec.ScratchHome, rel)
				if err := os.Symlink(src, dst); err == nil {
					created = append(created, dst)
				} else if !os.IsExist(err) {
					return err
				}
			}
		}
	}

	geminiDir := filepath.Join(spec.ScratchHome, ".gemini")
	if err := os.MkdirAll(geminiDir, 0o700); err != nil {
		return err
	}
	cliState := filepath.Join(geminiDir, "antigravity-cli")
	if err := os.MkdirAll(cliState, 0o700); err != nil {
		return err
	}
	if settingsExists {
		if err := writePrivateFile(filepath.Join(cliState, "settings.json"), settingsBytes); err != nil {
			return err
		}
	}
	if spec.RealHome != "" {
		if err := copyOptionalFile(
			filepath.Join(spec.RealHome, ".gemini", "antigravity-cli", "antigravity-oauth-token"),
			filepath.Join(cliState, "antigravity-oauth-token"),
		); err != nil {
			return err
		}
		if err := copyOptionalFile(
			filepath.Join(spec.RealHome, ".config", "antigravity", "credential-user-scope"),
			filepath.Join(spec.ScratchHome, ".config", "antigravity", "credential-user-scope"),
		); err != nil {
			return err
		}
		if copyGcloudADC {
			if err := copyOptionalFile(
				filepath.Join(spec.RealHome, ".config", "gcloud", "application_default_credentials.json"),
				filepath.Join(spec.ScratchHome, ".config", "gcloud", "application_default_credentials.json"),
			); err != nil {
				return err
			}
		}
	}

	pluginRoot := filepath.Join(geminiDir, "config", "plugins", "t12-worker")
	rulesDir := filepath.Join(pluginRoot, "rules")
	if err := os.MkdirAll(rulesDir, 0o700); err != nil {
		return err
	}
	manifest, err := store.Canonical(map[string]any{"name": "t12-worker"})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(pluginRoot, "plugin.json"), append(manifest, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "AGENTS.md"), []byte(spec.WorkerPrompt), 0o600); err != nil {
		return err
	}

	hookCmd := "cd " + shellSingleQuote(filepath.Dir(spec.GuardHookPath)) + " && " + shellSingleQuote(spec.BunBin) + " --no-env-file " + shellSingleQuote(spec.GuardHookPath)
	hooksDoc := map[string]any{
		"t12-guard": map[string]any{
			"PreToolUse": []any{
				map[string]any{
					"matcher": "*",
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": hookCmd,
							"timeout": int(approvals.HookTimeout / time.Second),
						},
					},
				},
			},
		},
	}
	hooksBytes, err := store.Canonical(hooksDoc)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(pluginRoot, "hooks.json"), append(hooksBytes, '\n'), 0o600); err != nil {
		return err
	}

	if len(spec.Skills) > 0 {
		skillsDir := filepath.Join(pluginRoot, "skills")
		if err := os.MkdirAll(skillsDir, 0o700); err != nil {
			return err
		}
		for _, skill := range spec.Skills {
			if err := os.Symlink(skill.Dir, filepath.Join(skillsDir, skill.Name)); err != nil {
				return err
			}
		}
	}
	if spec.DocsSocket != "" {
		tools := map[string]any{}
		for _, t := range docs.Tools {
			tools[t] = map[string]any{"eager": true}
		}
		cfg, err := store.Canonical(map[string]any{"mcpServers": map[string]any{docs.Server: map[string]any{
			"serverUrl": "unix://" + spec.DocsSocket, "timeoutSeconds": DocsTimeoutSeconds, "tools": tools}}})
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(geminiDir, "config", "mcp_config.json"), append(cfg, '\n'), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// BuildDockerContext creates a credential-free DOCKER_CONFIG directory pointing at the host's
// local Docker Desktop context (`desktop-linux`) when ~/.docker/contexts exists on the host.
// Registry credentials from ~/.docker/config.json are never copied or linked.
func BuildDockerContext(ctxDir, realHome string) (string, error) {
	if ctxDir == "" || realHome == "" {
		return "", nil
	}
	contextsSrc := filepath.Join(realHome, ".docker", "contexts")
	if _, err := os.Lstat(contextsSrc); err != nil {
		return "", nil
	}
	if err := os.MkdirAll(ctxDir, 0o700); err != nil {
		return "", err
	}
	cfg := []byte("{\"currentContext\":\"desktop-linux\"}\n")
	if err := os.WriteFile(filepath.Join(ctxDir, "config.json"), cfg, 0o600); err != nil {
		return "", err
	}
	if err := os.Symlink(contextsSrc, filepath.Join(ctxDir, "contexts")); err != nil && !os.IsExist(err) {
		return "", err
	}
	runSrc := filepath.Join(realHome, ".docker", "run")
	if _, err := os.Lstat(runSrc); err == nil {
		if err := os.Symlink(runSrc, filepath.Join(ctxDir, "run")); err != nil && !os.IsExist(err) {
			return "", err
		}
	}
	return ctxDir, nil
}

func readOperatorSettings(realHome string) (string, []byte, bool, error) {
	if realHome == "" {
		return "", nil, false, nil
	}
	path := filepath.Join(realHome, ".gemini", "antigravity-cli", "settings.json")
	data, exists, err := readOptionalFile(path)
	return path, data, exists, err
}

func readOptionalFile(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	return data, true, nil
}

func writePrivateFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func copyOptionalFile(src, dst string) error {
	data, ok, err := readOptionalFile(src)
	if err != nil || !ok {
		return err
	}
	return writePrivateFile(dst, data)
}

func authEnvFromSettings(environ []string, settingsBytes []byte, settingsExists bool, settingsPath string, warn io.Writer) (map[string]string, bool, error) {
	var geminiKey, geminiBaseURL, adcAuth, adcCreds, quotaProject, cloudLocation string
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch k {
		case "GEMINI_API_KEY":
			geminiKey = v
		case "GOOGLE_GEMINI_BASE_URL":
			geminiBaseURL = v
		case "AGY_ADC_AUTH":
			adcAuth = v
		case "GOOGLE_APPLICATION_CREDENTIALS":
			adcCreds = v
		case "GOOGLE_CLOUD_QUOTA_PROJECT":
			quotaProject = v
		case "GOOGLE_CLOUD_LOCATION":
			cloudLocation = v
		}
	}

	out := map[string]string{}
	if geminiKey != "" || geminiBaseURL != "" {
		enabled, err := geminiProviderInSettings(settingsBytes, settingsExists, settingsPath)
		if err != nil {
			return nil, false, err
		}
		if enabled {
			if geminiKey != "" {
				out["GEMINI_API_KEY"] = geminiKey
			}
			if geminiBaseURL != "" {
				out["GOOGLE_GEMINI_BASE_URL"] = geminiBaseURL
			}
		} else if geminiKey != "" && warn != nil {
			target := settingsPath
			if target == "" {
				target = "settings.json"
			}
			fmt.Fprintf(warn, "t12: dropping GEMINI_API_KEY (%s does not set \"modelProvider\": \"gemini\")\n", target)
		}
	}

	adc := strings.TrimSpace(adcAuth)
	adcOn := strings.EqualFold(adc, "true") || adc == "1"
	if adcOn {
		out["AGY_ADC_AUTH"] = adcAuth
		if adcCreds != "" {
			out["GOOGLE_APPLICATION_CREDENTIALS"] = adcCreds
		}
		if quotaProject != "" {
			out["GOOGLE_CLOUD_QUOTA_PROJECT"] = quotaProject
		}
		if cloudLocation != "" {
			out["GOOGLE_CLOUD_LOCATION"] = cloudLocation
		}
	}
	return out, adcOn, nil
}

func geminiProviderInSettings(data []byte, exists bool, path string) (bool, error) {
	if !exists {
		return false, nil
	}
	var cfg struct {
		ModelProvider string `json:"modelProvider"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return false, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg.ModelProvider == "gemini", nil
}

func ReadModelProvider(realHome string) (string, error) {
	if strings.TrimSpace(realHome) == "" {
		return "", nil
	}
	path, data, exists, err := readOperatorSettings(realHome)
	if err != nil || !exists {
		return "", err
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return "", fmt.Errorf("parse %s: %w", path, err)
	}
	p, _ := cfg["modelProvider"].(string)
	return strings.TrimSpace(p), nil
}

func SetModelProvider(realHome, provider string) error {
	if strings.TrimSpace(realHome) == "" {
		return errors.New("agy settings home is empty")
	}
	path, data, exists, err := readOperatorSettings(realHome)
	if err != nil {
		return err
	}
	cfg := map[string]any{}
	if exists {
		if err := json.Unmarshal(data, &cfg); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
	}
	provider = strings.TrimSpace(provider)
	if provider == "" {
		delete(cfg, "modelProvider")
	} else {
		cfg["modelProvider"] = provider
	}
	encoded, err := store.Canonical(cfg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return store.AtomicWrite(path, append(encoded, '\n'), 0o600)
}
