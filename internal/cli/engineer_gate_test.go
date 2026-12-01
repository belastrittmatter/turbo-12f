package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestALanesQCIsReusedOnlyWhileItsWorktreeHoldsTheCheckedCandidate(t *testing.T) {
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
	commit := func(text string) string {
		if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-qm", text)
		return run("rev-parse", "HEAD")
	}
	checked := commit("checked\n")

	s := &runSession{}
	passed := orchestrator.Outcome{Verdict: record.Pass, Detail: map[string]any{"shots": "evidence/1-ui-shots.json"}}
	s.checked = map[string]sessionChecks{"t1": {commit: checked, steps: map[string]orchestrator.Outcome{orchestrator.QC: passed}}}
	c := orchestrator.Ctx{Lane: "t1", Worktree: wt}

	if out, ok := s.checkedInSession(c, orchestrator.QC); !ok || out.Detail["shots"] != "evidence/1-ui-shots.json" {
		t.Fatalf("QC of the checked candidate was not reused: %+v %v", out, ok)
	}
	if _, ok := s.checkedInSession(c, orchestrator.UICheck); ok {
		t.Fatal("a step the session never ran was reported as reused")
	}
	if _, ok := s.checkedInSession(orchestrator.Ctx{Lane: "t2", Worktree: wt}, orchestrator.QC); ok {
		t.Fatal("another lane reused t1's QC")
	}
	commit("changed after the check\n")
	if _, ok := s.checkedInSession(c, orchestrator.QC); ok {
		t.Fatal("QC was reused after the worktree moved past the checked candidate")
	}
}
