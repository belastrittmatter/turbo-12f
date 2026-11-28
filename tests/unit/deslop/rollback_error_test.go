package deslop_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
)

func TestFixEmDashesReturnsErrorWhenRollbackCheckoutFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "lane")
	writeFile := func(rel, text string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("README.md", "# Blog\n")
	writeFile("src/app.ts", "export const v = 1\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	base := git(t, dir, "rev-parse", "HEAD")

	writeFile("README.md", "# Blog\nPosts load fast — even on phones.\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "candidate")

	writeFile("src/app.ts", "export const v = 2\n")
	if err := os.WriteFile(filepath.Join(dir, ".git", "index.lock"), []byte("lock"), 0o644); err != nil {
		t.Fatal(err)
	}

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-rollback", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}

	_, err = deslop.Run(deslop.Input{Home: home, Request: "r-rollback", Lane: "t1", Worktree: dir, Base: base})
	if err == nil {
		t.Fatal("expected rollback checkout error when .git/index.lock blocks checkout, got nil")
	}
	if !strings.Contains(err.Error(), "rollback README.md") {
		t.Fatalf("error %q should name rollback README.md", err.Error())
	}
}
