package gitio_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func commit(t *testing.T, dir, file, msg string) string {
	t.Helper()
	if err := os.WriteFile(dir+"/"+file, []byte(msg), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", msg)
	return git(t, dir, "rev-parse", "HEAD")
}

type lane struct {
	dir, forkedAt, laneOwn, stagingTip string
}

func laneOffStaging(t *testing.T) lane {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "staging")
	l := lane{dir: dir}
	l.forkedAt = commit(t, dir, "base.txt", "base")
	git(t, dir, "checkout", "-q", "-b", "lane")
	l.laneOwn = commit(t, dir, "lane.txt", "lane work")
	git(t, dir, "checkout", "-q", "staging")
	l.stagingTip = commit(t, dir, "other.txt", "another lane merged")
	git(t, dir, "checkout", "-q", "lane")
	return l
}

func TestABaseMovesForwardOnlyToTheStagingCommitTheLaneHasMergedOrRebasedOnto(t *testing.T) {
	t.Parallel()
	t.Run("a lane that has not taken staging keeps its base", func(t *testing.T) {
		l := laneOffStaging(t)
		if got := gitio.AdvanceBase(l.dir, "lane", "staging", l.forkedAt); got != l.forkedAt {
			t.Fatalf("base %s, want it to stand at %s", got, l.forkedAt)
		}
	})
	t.Run("a lane that merged staging is measured from that staging commit", func(t *testing.T) {
		l := laneOffStaging(t)
		git(t, l.dir, "merge", "-q", "--no-edit", "staging")
		if got := gitio.AdvanceBase(l.dir, "lane", "staging", l.forkedAt); got != l.stagingTip {
			t.Fatalf("base %s, want staging's %s", got, l.stagingTip)
		}
	})
	t.Run("a lane rebased onto staging is measured from that staging commit", func(t *testing.T) {
		l := laneOffStaging(t)
		git(t, l.dir, "rebase", "-q", "staging")
		if got := gitio.AdvanceBase(l.dir, "lane", "staging", l.forkedAt); got != l.stagingTip {
			t.Fatalf("base %s, want staging's %s", got, l.stagingTip)
		}
	})
	t.Run("a base already ahead of the merge point never moves back", func(t *testing.T) {
		l := laneOffStaging(t)
		if got := gitio.AdvanceBase(l.dir, "lane", "staging", l.laneOwn); got != l.laneOwn {
			t.Fatalf("base %s, want it to stand at %s", got, l.laneOwn)
		}
	})
	t.Run("an unknown branch leaves the base", func(t *testing.T) {
		l := laneOffStaging(t)
		if got := gitio.AdvanceBase(l.dir, "no-such-branch", "staging", l.forkedAt); got != l.forkedAt {
			t.Fatalf("base %s, want it to stand at %s", got, l.forkedAt)
		}
	})
}

func TestADiffHeaderNamesNoPathForADeletedFile(t *testing.T) {
	t.Parallel()
	for header, want := range map[string]string{
		"b/src/app.ts":       "src/app.ts",
		"/dev/null":          "",
		"b/my notes.md\t":    "my notes.md",
		`"b/caf\303\251.md"`: "café.md",
		`"b/say \"hi\".md"`:  `say "hi".md`,
	} {
		if got := gitio.DiffPath(header); got != want {
			t.Errorf("DiffPath(%q) = %q, want %q", header, got, want)
		}
	}
}
