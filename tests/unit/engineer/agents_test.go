package engineer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func realSessionInput(t *testing.T, w *world, probe string) engineer.Input {
	in := w.input()
	in.Session, in.Cage, in.Harness = nil, &sandbox.Lane{}, "omp"
	in.OmpCmd = []string{"sh", "-c", `if [ -e .agents ]; then echo present > "$0"; else echo absent > "$0"; fi`, probe}
	return in
}

func TestATrackedAgentsDirIsLeftAloneAndTheLaneStopsWithTheClearRefusal(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Worktree, ".agents/hooks.json", "{}\n")
	git(t, w.Worktree, "add", "-A")
	git(t, w.Worktree, "commit", "-qm", "the project tracks .agents")
	w.Base = git(t, w.Worktree, "rev-parse", "HEAD")
	probe := filepath.Join(t.TempDir(), "probe")
	_, err := engineer.Run(realSessionInput(t, w, probe))
	if err == nil || !strings.Contains(err.Error(), "remove .agents from the project or run with --harness omp") {
		t.Fatalf("want the clear refusal, got %v", err)
	}
	if body, err := os.ReadFile(filepath.Join(w.Worktree, ".agents", "hooks.json")); err != nil || string(body) != "{}\n" {
		t.Fatalf("the tracked .agents was deleted or changed: %q %v", body, err)
	}
	if status := git(t, w.Worktree, "status", "--porcelain"); status != "" {
		t.Fatalf("the worktree is dirty: %s", status)
	}
	if _, err := os.Stat(probe); err == nil {
		t.Fatal("a session started")
	}
}

func TestAnAgentsDirTheLaneCommittedIsRemovedBeforeTheNextSession(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Worktree, ".agents/skills/x/SKILL.md", "x\n")
	git(t, w.Worktree, "add", "-A")
	git(t, w.Worktree, "commit", "-qm", "an earlier session left .agents")
	in := realSessionInput(t, w, filepath.Join(t.TempDir(), "probe"))
	in.Resume = "fix the failing test"
	if _, err := engineer.Run(in); err != nil {
		t.Fatalf("a .agents only the lane committed must be removed, not refused: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.Worktree, ".agents")); err == nil {
		t.Fatal(".agents is still in the worktree")
	}
}

func TestAnUntrackedStrayAgentsDirIsRemovedBeforeTheSession(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Worktree, ".agents/hooks.json", "{}\n")
	probe := filepath.Join(t.TempDir(), "probe")
	res, err := engineer.Run(realSessionInput(t, w, probe))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || res.Sessions != 1 {
		t.Fatalf("verdict %s, sessions %d", res.Verdict, res.Sessions)
	}
	if seen, err := os.ReadFile(probe); err != nil || strings.TrimSpace(string(seen)) != "absent" {
		t.Fatalf("the session should have started without .agents: %q %v", seen, err)
	}
}
