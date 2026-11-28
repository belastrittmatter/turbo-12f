package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

var t12Bin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-e2e-")
	if err != nil {
		panic(err)
	}
	t12Bin = filepath.Join(dir, "t12")
	if out, err := exec.Command("go", "build", "-o", t12Bin, "../../cmd/t12").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := privatetmp.Run(m)
	os.RemoveAll(dir)
	os.Exit(code)
}

func t12(t *testing.T, want int, args ...string) string {
	t.Helper()
	cmd := exec.Command(t12Bin, args...)
	out, err := cmd.CombinedOutput()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if code != want {
		t.Fatalf("t12 %v exited %d, want %d:\n%s", args, code, want, out)
	}
	return string(out)
}

// The path a user takes: init a state home, a run is recorded, someone edits
// its event log by hand, and verify catches it.
func TestVerifyCatchesAHandEditedEvent(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	repo, home := filepath.Join(root, "repo"), filepath.Join(root, "home")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "base"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	t12(t, 0, "init", "--repo", repo, "--home", home)

	// a stopped run: no worktree is pinned, so verify has only the record and the log to check
	run := model.Run{"version": model.Version, "task_id": "demo-1", "phase": "stopped"}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"prepared", "tdd-red"} {
		if _, err := model.AppendEvent(home, run, typ, map[string]any{"commit": "abc"}); err != nil {
			t.Fatal(err)
		}
	}
	if out := t12(t, 0, "verify", "--home", home, "--task-id", "demo-1"); !strings.Contains(out, "PASS event-chain") {
		t.Fatalf("intact run: %s", out)
	}
	if out := t12(t, 0, "status", "--home", home, "--task-id", "demo-1"); !strings.Contains(out, `"phase": "stopped"`) {
		t.Fatalf("status: %s", out)
	}

	path := model.EventsPath(home, "demo-1")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(data), "\n", 2)
	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	first["detail"] = map[string]any{"commit": "evil"}
	edited, _ := json.Marshal(first)
	if err := os.WriteFile(path, append(append(edited, '\n'), lines[1]...), 0o600); err != nil {
		t.Fatal(err)
	}

	out := t12(t, 1, "verify", "--home", home, "--task-id", "demo-1")
	if !strings.Contains(out, "FAIL event-chain: event 1: hash mismatch (edited?)") {
		t.Errorf("edited event not reported:\n%s", out)
	}
}
