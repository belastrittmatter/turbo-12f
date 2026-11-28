package mutate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func stateHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	return home
}

func observe(t *testing.T, home, name string, obs runner.Observation, deps []string) evidence.Ref {
	t.Helper()
	ref, err := evidence.WriteObservation(home, "demo-1", name, obs, deps)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestVerifyCheckRefusesAStaticCheckWhoseEvidenceFileWasChanged(t *testing.T) {
	t.Parallel()
	home := stateHome(t)
	commit := strings.Repeat("c", 40)
	pass := runner.Observation{Argv: []string{"t"}, ExitCode: 0, DurationS: 0.1, Sandbox: "none"}
	final := observe(t, home, "final.txt", pass, nil)
	red := observe(t, home, "red.txt", runner.Observation{Argv: []string{"t"}, ExitCode: 1, DurationS: 0.1, Sandbox: "none"}, nil)
	green := observe(t, home, "green.txt", pass, nil)
	static := observe(t, home, "static-unit-output.txt", pass, nil)
	run := model.Run{"task_id": "demo-1", "phase": "qc", "candidate": map[string]any{"commit": commit},
		"qc": map[string]any{"step": "passed", "commit": commit,
			"static":       []any{map[string]any{"name": "unit", "status": "passed", "commit": commit, "observation": static}},
			"verification": map[string]any{"status": "skipped", "reason": "the profile has no e2e tier"},
			"verifier":     map[string]any{"status": "passed", "commit": commit, "call": observe(t, home, "worker-output-9.json", pass, nil)}},
		"tdd": map[string]any{"final": map[string]any{"commit": commit, "tests": final, "lint": nil},
			"history": []any{map[string]any{"kind": "cycle", "cycle": 1, "red": red, "green_tests": green}}}}
	if err := evidence.VerifyCheck(home, run); err != nil {
		t.Fatalf("the untouched chain must verify: %v", err)
	}
	f, err := os.OpenFile(static["path"].(string), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("edited"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := evidence.VerifyCheck(home, run); err == nil || !strings.Contains(err.Error(), "evidence changed: static-unit-output.txt") {
		t.Errorf("a changed static artifact was accepted: %v", err)
	}
}

func TestVerifyRefRefusesAPathThatCannotBeRead(t *testing.T) {
	t.Parallel()
	home := stateHome(t)
	ref, err := evidence.Write(home, "demo-1", "red.txt", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(evidence.Dir(home, "demo-1"), "a-directory")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ref["path"] = dir // inside home, exists, but is not a file
	err = evidence.VerifyRef(home, ref)
	if err == nil || strings.Contains(err.Error(), "evidence missing") {
		t.Errorf("got %v, want a read error that is not 'evidence missing'", err)
	}
}

func TestWriteFailsWhenTheEvidenceDirectoryCannotBeMade(t *testing.T) {
	t.Parallel()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, []byte("a file, not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ref, err := evidence.Write(home, "demo-1", "red.txt", []byte("x")); err == nil || ref != nil {
		t.Errorf("got %v, %v", ref, err)
	}
	if ref, err := evidence.WriteObservation(home, "demo-1", "red.txt", runner.Observation{Argv: []string{"t"}}, nil); err == nil || ref != nil {
		t.Errorf("observation: got %v, %v", ref, err)
	}
}

func TestWriteFailsWhenTheArtifactCannotBeStored(t *testing.T) {
	t.Parallel()
	home := stateHome(t)
	if err := os.MkdirAll(filepath.Join(evidence.Dir(home, "demo-1"), "red.txt"), 0o700); err != nil {
		t.Fatal(err) // a directory sits where the artifact must go
	}
	if ref, err := evidence.Write(home, "demo-1", "red.txt", []byte("x")); err == nil || ref != nil {
		t.Errorf("got %v, %v", ref, err)
	}
}

func TestAnObservationRecordsASingleToolchainDirectory(t *testing.T) {
	t.Parallel()
	home := stateHome(t)
	ref := observe(t, home, "o.txt", runner.Observation{Argv: []string{"t"}, ToolchainDirs: []string{"/opt/go"}}, []string{"dep"})
	b, err := os.ReadFile(ref["path"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "deps=dep toolchain=/opt/go\n") {
		t.Errorf("artifact lacks the toolchain: %q", b)
	}
	summary := ref["observation"].(map[string]any)
	if dirs, _ := summary["toolchain_dirs"].([]string); len(dirs) != 1 || dirs[0] != "/opt/go" {
		t.Errorf("summary toolchain_dirs %v", summary["toolchain_dirs"])
	}
	none := observe(t, home, "n.txt", runner.Observation{Argv: []string{"t"}}, nil)
	if _, has := none["observation"].(map[string]any)["toolchain_dirs"]; has {
		t.Error("an observation without a toolchain lists toolchain_dirs")
	}
}
