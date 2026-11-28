package workersession_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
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
