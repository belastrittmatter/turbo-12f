package mutate_test

import (
	"context"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func observe(t *testing.T, home record.Home, name string, obs runner.Observation, deps []string) evidence.Ref {
	t.Helper()
	ref, err := evidence.WriteObservation(home, "demo-1", name, obs, deps)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestVerifyCheckRefusesAStaticCheckWhoseStoredEvidenceWasChanged(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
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
	if _, err := home.WriteFile(model.RunScope("demo-1"), "static-unit-output.txt", []byte("edited")); err != nil {
		t.Fatal(err)
	}
	if err := evidence.VerifyCheck(home, run); err == nil || !strings.Contains(err.Error(), "evidence changed: static-unit-output.txt") {
		t.Errorf("a changed static artifact was accepted: %v", err)
	}
}

func TestReadRefusesEvidenceWhoseStoredBytesCannotBeRead(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	ref, err := evidence.Write(home, "demo-1", "red.txt", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.DB.Exec(context.Background(), `UPDATE blob_chunks SET data = $2::bytea WHERE sha256 = $1`, ref["sha256"], []byte("y")); err != nil {
		t.Fatal(err)
	}
	data, err := evidence.Read(home, "demo-1", ref)
	if err == nil || strings.Contains(err.Error(), "evidence missing") {
		t.Errorf("got %q, %v, want a read error that is not 'evidence missing'", data, err)
	}
}

func TestWriteRefusesAnEvidenceNameThatLeavesTheEvidenceFolder(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	for _, name := range []string{"", ".", "../red.txt", "a/../../red.txt", "/etc/passwd"} {
		if ref, err := evidence.Write(home, "demo-1", name, []byte("x")); err == nil || ref != nil {
			t.Errorf("Write(%q) got %v, %v", name, ref, err)
		}
		if ref, err := evidence.WriteObservation(home, "demo-1", name, runner.Observation{Argv: []string{"t"}}, nil); err == nil || ref != nil {
			t.Errorf("WriteObservation(%q) got %v, %v", name, ref, err)
		}
	}
}

func TestWriteFailsWhenTheArtifactCannotBeStored(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	if _, err := home.DB.Exec(context.Background(), `DROP TABLE files`); err != nil {
		t.Fatal(err)
	}
	if ref, err := evidence.Write(home, "demo-1", "red.txt", []byte("x")); err == nil || ref != nil {
		t.Errorf("got %v, %v", ref, err)
	}
	if ref, err := evidence.WriteObservation(home, "demo-1", "red.txt", runner.Observation{Argv: []string{"t"}}, nil); err == nil || ref != nil {
		t.Errorf("observation: got %v, %v", ref, err)
	}
}

func TestAnObservationRecordsASingleToolchainDirectory(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	ref := observe(t, home, "o.txt", runner.Observation{Argv: []string{"t"}, ToolchainDirs: []string{"/opt/go"}}, []string{"dep"})
	b, err := home.ReadFile(model.RunScope("demo-1"), "o.txt")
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
