package ccrpc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	Harness     = "claude"
	AuthModeEnv = "T12_CLAUDE_AUTH"
)

var Cmd = []string{"claude"}

func AuthEnv(hostEnviron []string) map[string]string {
	if !strings.EqualFold(strings.TrimSpace(lookup(hostEnviron, AuthModeEnv)), "api_key") {
		return nil
	}
	out := map[string]string{AuthModeEnv: "api_key"}
	if key := strings.TrimSpace(lookup(hostEnviron, "ANTHROPIC_API_KEY")); key != "" {
		out["ANTHROPIC_API_KEY"] = key
	}
	return out
}

// Setup keeps T12_WORKTREE as given: the hook resolves it for the guard, and the lane cage mounts that path.
func Setup(spec *omprpc.Spec, scratch, model, thinking, system string, tools []string) error {
	mode := strings.ToLower(strings.TrimSpace(lookup(spec.Env, AuthModeEnv)))
	var env []string
	if mode == "api_key" {
		apiKey := strings.TrimSpace(lookup(spec.Env, "ANTHROPIC_API_KEY"))
		if apiKey == "" {
			return errors.New("claude API key mode is selected, but ANTHROPIC_API_KEY is empty")
		}
		cfgDir := filepath.Join(scratch, "claude-config")
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			return fmt.Errorf("claude: config dir: %w", err)
		}
		env = append([]string{
			"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
			"CLAUDE_CONFIG_DIR=" + cfgDir,
			"ANTHROPIC_API_KEY=" + apiKey,
		}, stripClaudeEnv(spec.Env, true)...)
	} else {
		if dir := lookup(spec.Env, "CLAUDE_CONFIG_DIR"); dir == "" {
			return errors.New("the claude harness needs CLAUDE_CONFIG_DIR: a config dir of its own, logged in once with `claude`")
		}
		env = append([]string{"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1"}, Environ(spec.Env)...)
	}
	dir, err := filepath.EvalSymlinks(spec.Dir)
	if err != nil {
		return fmt.Errorf("claude: working dir: %w", err)
	}
	spec.Dir = dir
	spec.Env = env
	settings := ""
	if len(tools) > 0 {
		if settings, err = writeHook(scratch); err != nil {
			return fmt.Errorf("claude: %w", err)
		}
	}
	budget := ""
	if spec.MaxCost != nil {
		budget = strconv.FormatFloat(*spec.MaxCost, 'f', -1, 64)
	}
	spec.Argv = Argv(Cmd, Options{Model: model, Effort: Effort(thinking), SystemPrompt: system, MaxBudgetUSD: budget,
		Settings: settings, Tools: tools})
	return nil
}

func Environ(environ []string) []string {
	return stripClaudeEnv(environ, false)
}

func stripClaudeEnv(environ []string, dropConfigDir bool) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		if !dropConfigDir && name == "CLAUDE_CONFIG_DIR" {
			return false
		}
		return strings.HasPrefix(name, "CLAUDE") || strings.HasPrefix(name, "OTEL_") ||
			strings.HasPrefix(name, "ANTHROPIC_") || name == AuthModeEnv
	})
}

func lookup(environ []string, name string) string {
	value := ""
	for _, kv := range environ {
		if k, v, _ := strings.Cut(kv, "="); k == name {
			value = v
		}
	}
	return value
}

// Claude Code runs hooks in the session's cwd, the worktree the role writes to: bun starts in the hook's own
// folder instead, with no .env, so a planted bunfig.toml preload or .env never runs before the guard.
func writeHook(scratch string) (string, error) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		return "", fmt.Errorf("the guard hook needs `bun` on PATH: %w", err)
	}
	hook := filepath.Join(scratch, "claude", "guard-hook.ts")
	for dst, name := range map[string]string{hook: "adapters/claude/guard-hook.ts", filepath.Join(scratch, "omp", "guard.ts"): "adapters/omp/guard.ts"} {
		text, err := factory.Files.ReadFile(name)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(dst), 0o700)
		}
		if err == nil {
			err = os.WriteFile(dst, text, 0o600)
		}
		if err != nil {
			return "", err
		}
	}
	command := map[string]any{"type": "command", "command": "cd " + quote(filepath.Dir(hook)) + " && " + quote(bun) +
		" --no-env-file ./guard-hook.ts || { echo 'guard hook failed' >&2; exit 2; }",
		// Claude Code lets a call through when its hook times out: the hook ends a command approval
		// (approvals.WaitTimeout) before this limit and refuses the command itself.
		"timeout": int(approvals.HookTimeout / time.Second)}
	settings, err := store.Canonical(map[string]any{"hooks": map[string]any{
		"PreToolUse": []any{map[string]any{"matcher": "*", "hooks": []any{command}}}}})
	if err != nil {
		return "", err
	}
	path := filepath.Join(scratch, "claude", "settings.json")
	return path, os.WriteFile(path, settings, 0o600)
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
