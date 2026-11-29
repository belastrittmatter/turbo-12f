package e2e

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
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

// t12 runs the built binary against h's database.
func t12(t *testing.T, h record.Home, want int, args ...string) string {
	t.Helper()
	cmd := exec.Command(t12Bin, args...)
	cmd.Env = append(os.Environ(), recordtest.Env(h)...)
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
	h := recordtest.New(t)
	repo, home := filepath.Join(root, "repo"), h.Dir
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "base"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	t12(t, h, 0, "init", "--repo", repo, "--home", home)

	// a stopped run: no worktree is pinned, so verify has only the record and the log to check
	run := model.Run{"version": model.Version, "task_id": "demo-1", "phase": "stopped"}
	if err := model.SaveRun(h, run); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"prepared", "tdd-red"} {
		if _, err := model.AppendEvent(h, run, typ, map[string]any{"commit": "abc"}); err != nil {
			t.Fatal(err)
		}
	}
	if out := t12(t, h, 0, "verify", "--home", home, "--task-id", "demo-1"); !strings.Contains(out, "PASS event-chain") {
		t.Fatalf("intact run: %s", out)
	}
	if out := t12(t, h, 0, "status", "--home", home, "--task-id", "demo-1"); !strings.Contains(out, `"phase": "stopped"`) {
		t.Fatalf("status: %s", out)
	}

	rows, err := h.DB.ReadEvents(context.Background(), model.RunStream("demo-1"), 0, 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("read the run's events: %v (%d rows)", err, len(rows))
	}
	var first map[string]any
	if err := json.Unmarshal(rows[0].Line, &first); err != nil {
		t.Fatal(err)
	}
	first["detail"] = map[string]any{"commit": "evil"}
	edited, _ := json.Marshal(first)
	dbtest.RewriteEvents(t, h.DB, model.RunStream("demo-1"), [][]byte{edited, rows[1].Line})

	out := t12(t, h, 1, "verify", "--home", home, "--task-id", "demo-1")
	if !strings.Contains(out, "FAIL event-chain: event 1: hash mismatch (edited?)") {
		t.Errorf("edited event not reported:\n%s", out)
	}
}
