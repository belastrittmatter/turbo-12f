package jobrun

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/queue"
	"github.com/huyle-gradion/turbo-12f/tests/support/jobfix"
)

func runQueue(f *jobfix.Fix, queueDir string, max string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	env := common.OSEnv()
	env.Stdout, env.Stderr = &out, &errb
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
	if err := os.MkdirAll(filepath.Join(f.Home, "runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.Tmp, "queue")
	for _, task := range tasks {
		writeJSON(t, filepath.Join(dir, task["id"].(string)+".json"), task)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return f, dir
}

func TestAQueuePassRefusesToRunWhileAnotherPassHoldsTheStateHomesLock(t *testing.T) {
	t.Parallel()
	f, dir := queueFix(t, map[string]any{"id": "q-a", "touches": []string{"x"}})
	lock, err := os.OpenFile(filepath.Join(f.Home, "queue.lock"), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runQueue(f, dir, "5")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "another t12-queue pass is running on this state home") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	// Unlock rather than close: a process forked by a parallel test may still hold a copy of the
	// descriptor, and a flock lives as long as any copy does.
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	lock.Close()
	// The next pass runs (capacity 0 keeps it from needing t12).
	code, stdout, stderr = runQueue(f, dir, "0")
	if code != 0 || stdout != "waiting q-a: at capacity (0 active)\n" {
		t.Errorf("after release: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestAQueuePassIsRefusedEvenByAHolderOfASharedLock(t *testing.T) {
	t.Parallel()
	f, dir := queueFix(t)
	lock, err := os.OpenFile(filepath.Join(f.Home, "queue.lock"), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runQueue(f, dir, "5"); code != 1 || !strings.Contains(stderr, "another t12-queue pass is running") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestAQueuePassDoesNotFollowASymlinkPlantedAsTheLockFile(t *testing.T) {
	t.Parallel()
	f, dir := queueFix(t)
	victim := filepath.Join(f.Tmp, "victim")
	if err := os.WriteFile(victim, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(f.Home, "queue.lock")); err != nil {
		t.Fatal(err)
	}
	code, _, _ := runQueue(f, dir, "5")
	if data, _ := os.ReadFile(victim); code != 1 || string(data) != "precious" {
		t.Errorf("exit %d, victim now %q", code, data)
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
	writeJSON(t, filepath.Join(f.Home, "runs", "q-a.json"), map[string]any{"task_id": "q-a", "phase": "local-verified",
		"base": "main", "touches": []string{"app.py"}, "candidate": map[string]any{"commit": candidate}})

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
	writeJSON(t, filepath.Join(f.Home, "runs", "q-a.json"), map[string]any{"task_id": "q-a", "phase": "local-verified",
		"base": "main", "touches": []string{"app.py"}, "candidate": map[string]any{"commit": candidate}})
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
