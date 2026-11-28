package skills

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/skills"
	"github.com/huyle-gradion/turbo-12f/internal/workspace"
	"github.com/huyle-gradion/turbo-12f/tests/support/skillfix"
)

func TestVerifySaysWhichLinkItRefuses(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	result := w.mustSync(true)
	skill := w.skillDir()
	for _, link := range []string{"dirlink", "filelink", "dangling"} {
		target := map[string]string{"dirlink": w.dir, "filelink": w.profile, "dangling": "/nonexistent/target"}[link]
		if err := os.Symlink(target, filepath.Join(skill, "references", link)); err != nil {
			t.Fatal(err)
		}
		_, err := skills.Verify(w.cache, "vitest", skillfix.Rev, result.SHA256)
		wantRefusal(t, err, "links are not allowed in a skill")
		if err := os.Remove(filepath.Join(skill, "references", link)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLayoutNeverWritesThroughAPlantedLink(t *testing.T) {
	t.Parallel()
	dest := t.TempDir()
	outside := filepath.Join(t.TempDir(), "victim.txt")
	if err := os.WriteFile(outside, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dest, "vitest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dest, "vitest", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	err := skills.Layout(dest, "vitest", map[string][]byte{"SKILL.md": []byte(skillfix.SkillMD)})
	wantRefusal(t, err, "cannot lay out")
	if got := read(t, outside); got != "keep\n" {
		t.Errorf("Layout wrote through a planted link: %q", got)
	}
}

func TestLayoutWritesPlainFilesInNewFolders(t *testing.T) {
	t.Parallel()
	dest := t.TempDir()
	files := map[string][]byte{"SKILL.md": []byte(skillfix.SkillMD), "references/deep/mock.md": []byte("mock\n")}
	if err := skills.Layout(dest, "vitest", files); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dest, "vitest", "references", "deep", "mock.md")); got != "mock\n" {
		t.Errorf("mock.md = %q", got)
	}
	tree, err := skills.TreeFiles(filepath.Join(dest, "vitest"))
	if err != nil || len(tree) != 2 {
		t.Errorf("TreeFiles = %v, %v", tree, err)
	}
}

// Not parallel: the test sets git's own environment variables, which would point every git
// call of a parallel test at the decoy.
func TestGitEnvironmentVariablesDoNotRedirectTheWorktree(t *testing.T) {
	r := newRepo(t)
	decoy := filepath.Join(t.TempDir(), "decoy")
	if err := os.MkdirAll(decoy, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, decoy, "init", "-q", "-b", "main")
	git(t, decoy, "config", "user.email", "t@example.com")
	git(t, decoy, "config", "user.name", "t")
	git(t, decoy, "commit", "-q", "--allow-empty", "-m", "decoy")
	t.Setenv("GIT_DIR", filepath.Join(decoy, ".git"))
	t.Setenv("GIT_WORK_TREE", decoy)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(decoy, ".git", "index"))
	base, err := workspace.BlindWorktree(r.repo, r.dest, hidden)
	if err != nil {
		t.Fatalf("BlindWorktree: %v", err)
	}
	defer workspace.Remove(r.dest)
	if base != r.head {
		t.Errorf("base = %s, want the repo's HEAD %s", base, r.head)
	}
}
