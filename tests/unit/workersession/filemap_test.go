package workersession_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/workersession"
)

func gitInit(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, body := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "src/a.ts", ".gitignore"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

// A session is told every file it can open, new ones included and ignored ones left out, so it neither guesses names
// nor lists folders.
func TestTheFileMapNamesTrackedAndNewFilesButNotIgnoredOnes(t *testing.T) {
	t.Parallel()
	dir := gitInit(t, map[string]string{"src/a.ts": "a", ".gitignore": "node_modules/\n", "test/new.test.ts": "n", "node_modules/x/index.js": "x"})
	got := workersession.FileMap(dir)
	for _, want := range []string{"these 3 files", "src/a.ts", "test/new.test.ts", ".gitignore"} {
		if !strings.Contains(got, want) {
			t.Errorf("the map lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "node_modules") {
		t.Errorf("the map lists an ignored file:\n%s", got)
	}
	if workersession.FileMap(t.TempDir()) != "" || workersession.FileMap("") != "" {
		t.Error("a folder that is not a git worktree gets a map")
	}
}

func TestALargeWorktreeMapCountsTheRestByFolder(t *testing.T) {
	t.Parallel()
	files := map[string]string{"src/a.ts": "a", ".gitignore": ""}
	for i := range 450 {
		files[fmt.Sprintf("z/f%03d.ts", i)] = "x"
	}
	got := workersession.FileMap(gitInit(t, files))
	if !strings.Contains(got, "these 452 files") || !strings.Contains(got, "52 more files, by folder: z/ 52.") {
		t.Fatalf("the map of a large worktree:\n%s", got[len(got)-200:])
	}
}
