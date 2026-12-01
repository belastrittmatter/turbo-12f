package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
)

func TestASplitPartStartsFromTheOverSizeAttemptsFilesItsPlanLists(t *testing.T) {
	t.Parallel()
	wt := t.TempDir()
	git := func(args ...string) string {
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
	commit := func(files map[string]string, msg string) string {
		for p, text := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(wt, p)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(wt, p), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git("add", ".")
		git("commit", "-qm", msg)
		return git("rev-parse", "HEAD")
	}
	git("init", "-q", "-b", "main")
	oldBase := commit(map[string]string{"src/blocks.ts": "export {}\n", "src/routes.ts": "export {}\n", "src/other.ts": "export {}\n"}, "base")
	attempt := commit(map[string]string{
		"src/blocks.ts": "export const blocks = []\n", "src/routes.ts": "export const routes = []\n",
		"src/other.ts": "export const other = 1\n", "src/blocks.test.ts": "test('blocks', () => {})\n",
	}, "over-size attempt")
	git("checkout", "-q", oldBase)
	newBase := commit(map[string]string{"src/routes.ts": "export const fromStaging = 1\n"}, "staging moved")

	plan := &analyzer.Plan{Files: []analyzer.FileChange{{Path: "src/blocks.ts"}, {Path: "src/routes.ts"}},
		TestChanges: []analyzer.TestChange{{Path: "src/blocks.test.ts"}}}
	c := orchestrator.Ctx{Lane: "t4-1", Base: newBase, Worktree: wt}
	note, err := seedFromOversize(c, wt, orchestrator.Oversize{Commit: attempt, Base: oldBase}, plan)
	if err != nil {
		t.Fatal(err)
	}
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(wt, p))
		return string(b)
	}
	if read("src/blocks.ts") != "export const blocks = []\n" || read("src/blocks.test.ts") != "test('blocks', () => {})\n" {
		t.Fatalf("the planned files of the attempt were not placed: blocks.ts %q, blocks.test.ts %q", read("src/blocks.ts"), read("src/blocks.test.ts"))
	}
	if read("src/routes.ts") != "export const fromStaging = 1\n" {
		t.Fatalf("a file staging changed since the attempt was overwritten: %q", read("src/routes.ts"))
	}
	if read(filepath.Join(EvidenceDir, "earlier", "src/routes.ts")) != "export const routes = []\n" {
		t.Fatal("the attempt's version of a file staging changed is not kept for reference")
	}
	if read("src/other.ts") != "export {}\n" {
		t.Fatalf("a file outside the part's plan was placed: %q", read("src/other.ts"))
	}
	if !strings.Contains(note, "src/blocks.ts") || !strings.Contains(note, "earlier/") {
		t.Fatalf("the brief does not say what was placed and what is reference only:\n%s", note)
	}
	if again, err := seedFromOversize(c, wt, orchestrator.Oversize{Commit: attempt, Base: oldBase}, plan); err != nil || again != "" {
		t.Fatalf("a worktree that already holds work was seeded again: %q, %v", again, err)
	}
}
