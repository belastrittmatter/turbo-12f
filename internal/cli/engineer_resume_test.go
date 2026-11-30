package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestASendBackNamingScreenShotsPutsThemInTheEngineersWorktree(t *testing.T) {
	t.Parallel()
	wt := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = wt
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "base")
	base := run("rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte("a\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	home := recordtest.New(t)
	const req = "r-1"
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	shot, err := home.Evidence(req, "t6", "ui-check", "before-review.png", []byte("PNG"))
	if err != nil {
		t.Fatal(err)
	}
	resume := "- [blocking] review looks different from staging: before " + shot.Path + ", after evidence/missing.png."

	got, err := engineerResume(home, req, wt, base, resume)
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(wt, EvidenceDir, filepath.Base(shot.Path))
	if data, err := os.ReadFile(local); err != nil || string(data) != "PNG" {
		t.Fatalf("screen shot in worktree = %q, %v", data, err)
	}
	if strings.Contains(got, "before "+shot.Path) || !strings.Contains(got, EvidenceDir+"/"+filepath.Base(shot.Path)) {
		t.Errorf("the send-back still names the factory's path:\n%s", got)
	}
	if !strings.Contains(got, "a.txt") {
		t.Errorf("the send-back does not list the lane's changes:\n%s", got)
	}
	if status := run("status", "--porcelain"); strings.Contains(status, EvidenceDir) {
		t.Errorf("the screen shots show up in git status: %q", status)
	}
}
