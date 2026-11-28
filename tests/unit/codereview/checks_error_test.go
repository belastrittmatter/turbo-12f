package codereview_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
)

func TestInventedDependenciesSurfacesLockfileAndFileAtErrors(t *testing.T) {
	t.Parallel()

	noSession := func(t *testing.T) codereview.Options {
		t.Helper()
		return options(func(omprpc.Spec) omprpc.Outcome {
			t.Error("model session should not run when scripted check returns an error")
			return omprpc.Outcome{}
		})
	}

	t.Run("corrupt package-lock.json returns error", func(t *testing.T) {
		t.Parallel()
		in := newInput(t, map[string]string{
			"package.json":      `{"dependencies": {"hono": "4"}}`,
			"package-lock.json": `{not valid json`,
		})
		in.PlanFiles = append(in.PlanFiles, codereview.PlanFile{Path: "package.json"})
		_, err := codereview.Run(in, noSession(t))
		if err == nil {
			t.Fatal("expected error for corrupt package-lock.json, got nil")
		}
		if !strings.Contains(err.Error(), "package-lock.json") {
			t.Fatalf("error %q should mention package-lock.json", err.Error())
		}
	})

	t.Run("non-blob package.json returns FileAt error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		git(t, dir, "init", "-q", "-b", "main")
		write(t, dir, "src/a.ts", "export const a = 1\n")
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "base")
		base := git(t, dir, "rev-parse", "HEAD")

		write(t, dir, "src/a.ts", "export const a = 2\n")
		write(t, dir, "package.json/nested.txt", "directory where package.json file belongs\n")
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "candidate")

		home, err := record.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
			t.Fatal(err)
		}
		in := codereview.Input{
			Home: home, Request: req, Lane: "lane-1", Worktree: dir, Base: base, Title: "t",
			PlanFiles: []codereview.PlanFile{{Path: "src/a.ts"}, {Path: "package.json/nested.txt"}},
		}
		_, err = codereview.Run(in, noSession(t))
		if err == nil {
			t.Fatal("expected FileAt error when package.json is a tree, got nil")
		}
		if !strings.Contains(err.Error(), "package.json") || !strings.Contains(err.Error(), "tree") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("non-blob package-lock.json returns FileAt error", func(t *testing.T) {
		t.Parallel()
		in := newInput(t, nil)
		if err := os.Remove(filepath.Join(in.Worktree, "package-lock.json")); err != nil {
			t.Fatal(err)
		}
		write(t, in.Worktree, "package-lock.json/nested.txt", "directory where lockfile belongs\n")
		git(t, in.Worktree, "add", "-A")
		git(t, in.Worktree, "commit", "-q", "-m", "lockdir")
		in.PlanFiles = append(in.PlanFiles, codereview.PlanFile{Path: "package-lock.json/nested.txt"})

		_, err := codereview.Run(in, noSession(t))
		if err == nil {
			t.Fatal("expected FileAt error when package-lock.json is a tree, got nil")
		}
		if !strings.Contains(err.Error(), "package-lock.json") || !strings.Contains(err.Error(), "tree") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
