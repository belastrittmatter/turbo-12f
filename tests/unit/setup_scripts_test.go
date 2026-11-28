package unit

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestSetupScriptClaudeHarnessAndEnv(t *testing.T) {
	t.Parallel()
	scriptsDir := factoryScriptsDir(t)
	repoDir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(repoDir, "factory", "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"setup.sh", "container-engine.sh"} {
		data, err := os.ReadFile(filepath.Join(scriptsDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := exefile.Write(filepath.Join(repoDir, "factory", "scripts", name), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, script := range []string{"build-ui.sh", "bootstrap-cages.sh"} {
		if err := exefile.Write(filepath.Join(repoDir, "factory", "scripts", script), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "mise.toml"), []byte("[tools]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "factory", "go.mod"), []byte("module example.com/test\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	binDir := t.TempDir()
	stubs := map[string]string{
		"uname": "#!/usr/bin/env bash\necho Linux\n",
		"git": `#!/usr/bin/env bash
case "${3:-}" in
  branch) echo main ;;
  ls-remote) exit 1 ;;
esac
exit 0
`,
		"go": `#!/usr/bin/env bash
case "${1:-}" in
  env) echo go1.27 ;;
  build) mkdir -p bin && touch bin/t12 ;;
esac
exit 0
`,
		"gh":     "#!/usr/bin/env bash\necho 'gh version 2.0.0'\nexit 0\n",
		"mise":   "#!/usr/bin/env bash\nexit 0\n",
		"node":   "#!/usr/bin/env bash\necho v26.0.0\n",
		"npm":    "#!/usr/bin/env bash\nexit 0\n",
		"bun":    "#!/usr/bin/env bash\necho 1.3.0\n",
		"agy":    "#!/usr/bin/env bash\necho 1.5.0\n",
		"omp":    "#!/usr/bin/env bash\nexit 0\n",
		"claude": "#!/usr/bin/env bash\nexit 0\n",
		"curl":   "#!/usr/bin/env bash\nexit 0\n",
		"docker": "#!/usr/bin/env bash\nexit 0\n",
	}
	for name, body := range stubs {
		if err := exefile.Write(filepath.Join(binDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	runSetup := func(t *testing.T, home, envFile string, extra ...string) (int, string) {
		t.Helper()
		env := append([]string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"HOME=" + home,
			"SHELL=/bin/bash",
			"T12_ENV_FILE=" + envFile,
			"BRANCH=main",
		}, extra...)
		cmd := exec.Command("bash", filepath.Join(repoDir, "factory", "scripts", "setup.sh"), repoDir)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err == nil {
			return 0, string(out)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), string(out)
		}
		t.Fatalf("setup.sh failed unexpectedly: %v (%s)", err, out)
		return -1, ""
	}

	t.Run("missing CLAUDE_CONFIG_DIR writes concrete path template and fails", func(t *testing.T) {
		home := t.TempDir()
		envFile := filepath.Join(t.TempDir(), "env")
		code, out := runSetup(t, home, envFile, "T12_HARNESS=claude")
		if code != 1 || !strings.Contains(out, "CLAUDE_CONFIG_DIR") {
			t.Fatalf("code=%d, out=%q", code, out)
		}
		data, err := os.ReadFile(envFile)
		wantExample := "#CLAUDE_CONFIG_DIR=" + filepath.Join(home, ".config", "t12", "claude")
		if err != nil || !strings.Contains(string(data), "#T12_HARNESS=claude") ||
			!strings.Contains(string(data), wantExample) || strings.Contains(string(data), "#CLAUDE_CONFIG_DIR=$HOME") {
			t.Fatalf("generated env file missing concrete claude example (%q): %q (%v)", wantExample, data, err)
		}
	})

	t.Run("unexpanded HOME and tilde CLAUDE_CONFIG_DIR are rejected", func(t *testing.T) {
		for _, raw := range []string{"$HOME/.config/t12/claude", "~/.config/t12/claude"} {
			home := t.TempDir()
			claudeDir := filepath.Join(home, ".config", "t12", "claude")
			if err := os.MkdirAll(claudeDir, 0o700); err != nil {
				t.Fatal(err)
			}
			envFile := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(envFile, []byte("T12_HARNESS=claude\nCLAUDE_CONFIG_DIR="+raw+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			code, out := runSetup(t, home, envFile)
			if code != 1 || !strings.Contains(out, "expanded absolute path") {
				t.Fatalf("raw=%q: code=%d, out=%q", raw, code, out)
			}
		}
	})

	t.Run("non-existent CLAUDE_CONFIG_DIR prompts login", func(t *testing.T) {
		home := t.TempDir()
		envFile := filepath.Join(t.TempDir(), "env")
		claudeDir := filepath.Join(home, ".config", "t12", "claude")
		code, out := runSetup(t, home, envFile, "T12_HARNESS=claude", "CLAUDE_CONFIG_DIR="+claudeDir)
		if code != 1 || !strings.Contains(out, "CLAUDE_CONFIG_DIR="+claudeDir+" claude") {
			t.Fatalf("code=%d, out=%q", code, out)
		}
	})

	t.Run("env file T12_HARNESS=claude with concrete absolute dir succeeds", func(t *testing.T) {
		home := t.TempDir()
		claudeDir := filepath.Join(home, ".config", "t12", "claude")
		if err := os.MkdirAll(claudeDir, 0o700); err != nil {
			t.Fatal(err)
		}
		envFile := filepath.Join(t.TempDir(), "env")
		if err := os.WriteFile(envFile, []byte("T12_HARNESS=claude\nCLAUDE_CONFIG_DIR="+claudeDir+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out := runSetup(t, home, envFile)
		if code != 0 || !strings.Contains(out, "using Claude Code config in "+claudeDir) || !strings.Contains(out, "Done.") {
			t.Fatalf("code=%d, out=%q", code, out)
		}
	})

	t.Run("unknown T12_HARNESS is rejected", func(t *testing.T) {
		home := t.TempDir()
		envFile := filepath.Join(t.TempDir(), "env")
		code, out := runSetup(t, home, envFile, "T12_HARNESS=bogus")
		if code != 1 || !strings.Contains(out, "unknown T12_HARNESS") {
			t.Fatalf("code=%d, out=%q", code, out)
		}
	})
}
