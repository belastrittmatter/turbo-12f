package jobrun

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/queue"
	"github.com/huyle-gradion/turbo-12f/tests/support/jobfix"
)

func runQueue(f *jobfix.Fix, queueDir string, max string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	env := common.OSEnv()
	env.Stdout, env.Stderr = &out, &errb
	env.Open = f.Open
	code = queue.Main([]string{"--home", f.Home, "--queue", queueDir, "--max", max}, env)
	return code, out.String(), errb.String()
}

func writeJSON(t *testing.T, path string, doc any) {
	t.Helper()
	data, _ := json.Marshal(doc)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func queueFix(t *testing.T, tasks ...map[string]any) (*jobfix.Fix, string) {
	f := jobfix.New(t, map[string]any{})
	dir := filepath.Join(f.Tmp, "queue")
	for _, task := range tasks {
		writeJSON(t, filepath.Join(dir, task["id"].(string)+".json"), task)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return f, dir
}

func TestAQueuePassRefusesToRunWhileAnotherPassHoldsTheAdmissionLease(t *testing.T) {
	t.Parallel()
	f, dir := queueFix(t, map[string]any{"id": "q-a", "touches": []string{"x"}})
	lease, err := f.H.DB.AcquireLease(context.Background(), "queue:admission", db.NewOwner("other pass"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runQueue(f, dir, "5")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "another t12-queue pass is running on this state home") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if err := lease.Release(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The next pass runs (capacity 0 keeps it from needing t12).
	code, stdout, stderr = runQueue(f, dir, "0")
	if code != 0 || stdout != "waiting q-a: at capacity (0 active)\n" {
		t.Errorf("after release: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestADependencyCountsAsMergedOnlyOnceGitSaysItsCandidateIsInTheBase(t *testing.T) {
	t.Parallel()
	f, dir := queueFix(t, map[string]any{"id": "q-b", "touches": []string{"lib"}, "depends_on": []string{"q-a"}})
	f.Git("checkout", "-q", "-b", "cand")
	f.WriteRepo("a.txt", "a")
	f.Git("add", "a.txt")
	f.Git("commit", "-qm", "candidate")
	candidate := f.Git("rev-parse", "cand")
	f.Git("checkout", "-q", "main")
	if err := model.SaveRun(f.H, model.Run{"task_id": "q-a", "phase": "local-verified",
		"base": "main", "touches": []string{"app.py"}, "candidate": map[string]any{"commit": candidate}}); err != nil {
		t.Fatal(err)
	}

	_, stdout, _ := runQueue(f, dir, "0")
	if stdout != "waiting q-b: depends on q-a, not merged yet\n" {
		t.Errorf("before the merge: %q", stdout)
	}
	f.Git("merge", "--ff-only", "-q", "cand")
	_, stdout, _ = runQueue(f, dir, "0")
	if stdout != "waiting q-b: at capacity (0 active)\n" {
		t.Errorf("after the merge the dependency should be met: %q", stdout)
	}
}

func TestACandidateThatDivergedFromTheBaseIsNotMerged(t *testing.T) {
	t.Parallel()
	f, dir := queueFix(t, map[string]any{"id": "q-b", "touches": []string{"lib"}, "depends_on": []string{"q-a"}})
	f.Git("checkout", "-q", "-b", "cand")
	f.WriteRepo("a.txt", "a")
	f.Git("add", "a.txt")
	f.Git("commit", "-qm", "candidate")
	candidate := f.Git("rev-parse", "cand")
	f.Git("checkout", "-q", "main")
	f.WriteRepo("other.txt", "o")
	f.Git("add", "other.txt")
	f.Git("commit", "-qm", "trunk moved on")
	if err := model.SaveRun(f.H, model.Run{"task_id": "q-a", "phase": "local-verified",
		"base": "main", "touches": []string{"app.py"}, "candidate": map[string]any{"commit": candidate}}); err != nil {
		t.Fatal(err)
	}
	_, stdout, _ := runQueue(f, dir, "0")
	if stdout != "waiting q-b: depends on q-a, not merged yet\n" {
		t.Errorf("stdout %q", stdout)
	}
}

func TestAQueuePassOverAFolderWithABadTaskFileExits1AndStartsNothing(t *testing.T) {
	t.Parallel()
	f, dir := queueFix(t, map[string]any{"id": "q-a", "touches": []string{"x"}})
	if err := os.WriteFile(filepath.Join(dir, "z.json"), []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runQueue(f, dir, "5")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "z.json") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
