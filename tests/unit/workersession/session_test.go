package workersession_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/workersession"
)

func TestPrepareConfiguresOmpClaudeAndRejectsUnknownHarness(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	hostTool := map[string]any{"name": "answer", "label": "answer"}

	var ompSpec omprpc.Spec
	prepOmp, err := workersession.Prepare(&ompSpec, workersession.Config{
		Role:         "review",
		Harness:      "omp",
		Model:        "m",
		ScratchDir:   filepath.Join(dir, "omp"),
		WorkerPrompt: "omp system",
		Tools:        []string{"read", "grep"},
		HostTools:    []map[string]any{hostTool},
		Env:          map[string]string{"T12_ROLE_KIND": "review"},
		Environ:      []string{"PATH=/bin"},
		Timeout:      2 * time.Minute,
	})
	if err != nil {
		t.Fatalf("Prepare(omp): %v", err)
	}
	if prepOmp.Run == nil {
		t.Fatal("Prepare(omp) returned nil Run")
	}
	if !slices.Contains(ompSpec.Argv, "-e") {
		t.Errorf("omp argv missing -e when Tools non-empty: %v", ompSpec.Argv)
	}
	if lines := prepOmp.Finish(); len(lines) != 0 {
		t.Errorf("omp Finish() = %q, want empty", lines)
	}
	if lines := prepOmp.Finish(); len(lines) != 0 {
		t.Errorf("second omp Finish() = %q, want empty", lines)
	}

	var ompNoGuard omprpc.Spec
	prepNoGuard, err := workersession.Prepare(&ompNoGuard, workersession.Config{
		Role:         "context-creator",
		Harness:      "omp",
		Model:        "m",
		ScratchDir:   filepath.Join(dir, "omp-no-tools"),
		WorkerPrompt: "omp system",
		HostTools:    []map[string]any{hostTool},
		Environ:      []string{"PATH=/bin"},
	})
	if err != nil {
		t.Fatalf("Prepare(omp no tools): %v", err)
	}
	_ = prepNoGuard.Finish()
	if slices.Contains(ompNoGuard.Argv, "-e") {
		t.Errorf("omp argv unexpectedly passed -e with no Tools: %v", ompNoGuard.Argv)
	}

	var claudeSpec omprpc.Spec
	prepClaude, err := workersession.Prepare(&claudeSpec, workersession.Config{
		Role:         "review",
		Harness:      ccrpc.Harness,
		Model:        "claude-sonnet",
		ScratchDir:   filepath.Join(dir, "claude"),
		WorkerPrompt: "claude system",
		Tools:        []string{"read"},
		HostTools:    []map[string]any{hostTool},
		Env:          map[string]string{"T12_ROLE_KIND": "review"},
		Environ:      []string{"PATH=/bin", "CLAUDE_CONFIG_DIR=" + t.TempDir()},
	})
	if err != nil {
		t.Fatalf("Prepare(claude): %v", err)
	}
	if !slices.Contains(claudeSpec.Argv, "--settings") {
		t.Errorf("claude argv missing --settings: %v", claudeSpec.Argv)
	}
	_ = prepClaude.Finish()

	var badSpec omprpc.Spec
	if _, err := workersession.Prepare(&badSpec, workersession.Config{Role: "review", Harness: "unknown"}); err == nil || !strings.Contains(err.Error(), `review: harness "unknown"`) {
		t.Fatalf("Prepare(unknown) error = %v", err)
	}
}

func TestPrepareAgyCleansScratchHomeOnFinish(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	t.Parallel()
	dir := t.TempDir()
	var spec omprpc.Spec
	prep, err := workersession.Prepare(&spec, workersession.Config{
		Role:           "review",
		Harness:        "agy",
		Model:          "gemini",
		ScratchDir:     dir,
		ReadOnlyPrompt: true,
		AgySchema:      map[string]any{"type": "object"},
		Env:            map[string]string{"T12_ROLE_KIND": "review", "T12_WORKTREE": dir},
		Environ:        []string{"PATH=" + os.Getenv("PATH")},
		RealHome:       t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Prepare(agy): %v", err)
	}
	var agyHome string
	for _, kv := range spec.Env {
		if strings.HasPrefix(kv, "HOME=") {
			agyHome = strings.TrimPrefix(kv, "HOME=")
			break
		}
	}
	if agyHome == "" {
		t.Fatal("Prepare(agy) did not set HOME")
	}
	if _, err := os.Stat(agyHome); err != nil {
		t.Fatalf("expected agyHome to exist before Finish: %v", err)
	}
	_ = prep.Finish()
	if _, err := os.Stat(agyHome); !os.IsNotExist(err) {
		t.Fatalf("expected Finish() to remove agyHome, stat err = %v", err)
	}
}

// A person's agy connection holds a Gemini API key. The run must start agy non-interactively on that key: the
// settings file names the gemini provider, the key is in agy's environment, stdin is a pipe, agy's own log is
// where the driver can read it, and the run's first progress line says which sign-in it uses. A stand-in agy
// records what it saw and fails the way agy fails on a bad key.
func TestAPersonsGeminiKeyStartsAgyNonInteractivelyAndAFailureIsReadable(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	t.Parallel()
	dir := t.TempDir()
	const key = "AIzaSy-not-a-real-key"
	creds := connections.Credentials{Email: "p@example.com", Fields: map[string]map[string]string{
		connections.Agy: {connections.FieldGeminiKey: key},
	}}
	re, err := creds.Prepare(filepath.Join(dir, "credentials"), false, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	seen := filepath.Join(dir, "seen.txt")
	agy := filepath.Join(dir, "agy")
	script := `#!/bin/sh
{
  if [ -t 0 ]; then echo "stdin=terminal"; else echo "stdin=pipe"; fi
  if [ -n "$GEMINI_API_KEY" ]; then echo "key=set"; else echo "key=missing"; fi
  echo "home=$HOME"
  cat "$HOME/.gemini/antigravity-cli/settings.json"; echo
  echo "args=$*"
} > "` + seen + `"
read line
printf '%s\n' '{"event":"init","init":{"model":"m"}}'
printf '%s\n' '{"event":"result","result":{"status":"ERROR","error":"API key not valid. Please pass a valid API key."}}'
`
	if err := os.WriteFile(agy, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	var progress []string
	var mu sync.Mutex
	spec := omprpc.Spec{
		Dir: dir, Prompt: "hi", Timeout: time.Minute, Transcript: filepath.Join(dir, "t.jsonl"),
		OnCall:   func(string, map[string]any) (bool, string, bool) { return true, "ok", true },
		Progress: func(l string) { mu.Lock(); progress = append(progress, l); mu.Unlock() },
	}
	scratch := filepath.Join(dir, "scratch")
	prep, err := workersession.Prepare(&spec, workersession.Config{
		Role: "context-creator", Harness: "agy", Model: "gemini-4-neon", Thinking: "medium", ScratchDir: scratch,
		WorkerPrompt: "system", Cmd: []string{agy}, AgySchema: map[string]any{"type": "object"},
		Env:      map[string]string{"T12_ROLE_KIND": "context-creator", "T12_WORKTREE": dir},
		Environ:  re.Apply([]string{"PATH=" + os.Getenv("PATH"), "GEMINI_API_KEY=the-factorys-own-key"}),
		RealHome: re.Dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer prep.Finish()
	if spec.Label != "agy (Gemini API key)" {
		t.Errorf("label = %q, want the API key sign-in named", spec.Label)
	}
	if spec.StartupTimeout != omprpc.DefaultStartupTimeout {
		t.Errorf("startup timeout = %s, want %s", spec.StartupTimeout, omprpc.DefaultStartupTimeout)
	}
	out := prep.Run(spec)
	if out.Status != omprpc.StatusError || out.Detail != "API key not valid. Please pass a valid API key." {
		t.Fatalf("outcome = %s: %q, want the agy error as it is", out.Status, out.Detail)
	}
	raw, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, want := range []string{"stdin=pipe", "key=set", `"modelProvider":"gemini"`, "--log-file " + filepath.Join(scratch, "agy.log"), "--input-format stream-json", "-p="} {
		if !strings.Contains(got, want) {
			t.Errorf("agy saw no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "home="+re.Dir) {
		t.Errorf("agy ran in the credential home, not a scratch home:\n%s", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(progress) == 0 || progress[0] != "Starting agy (Gemini API key)..." {
		t.Errorf("progress = %q, want the first line to name the API key sign-in", progress)
	}
}

// A process that never says anything does not hold the session until its whole timeout: the harness config gives
// the session a startup limit.
func TestAgyAndOmpSessionsGetAStartupLimit(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	t.Parallel()
	dir := t.TempDir()
	for _, harness := range []string{"agy", "omp"} {
		var spec omprpc.Spec
		prep, err := workersession.Prepare(&spec, workersession.Config{
			Role: "review", Harness: harness, Model: "m", ScratchDir: filepath.Join(dir, harness), WorkerPrompt: "p",
			AgySchema: map[string]any{"type": "object"}, Environ: []string{"PATH=" + os.Getenv("PATH")}, RealHome: t.TempDir(),
			Env: map[string]string{"T12_ROLE_KIND": "review", "T12_WORKTREE": dir},
		})
		if err != nil {
			t.Fatalf("Prepare(%s): %v", harness, err)
		}
		_ = prep.Finish()
		if spec.StartupTimeout != omprpc.DefaultStartupTimeout {
			t.Errorf("%s startup timeout = %s", harness, spec.StartupTimeout)
		}
	}
}
