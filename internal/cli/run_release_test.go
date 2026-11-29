package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/served"
)

func runGitTest(t *testing.T, dir string, args ...string) string {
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

func setupReleaseFixture(t *testing.T, withWorktree bool) (session *runSession, reqID, commit1, commit2 string) {
	t.Helper()
	repo := t.TempDir()

	commitFile := func(name, content string) string {
		p := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, repo, "add", "-A")
		runGitTest(t, repo, "commit", "-qm", name)
		return runGitTest(t, repo, "rev-parse", "HEAD")
	}

	runGitTest(t, repo, "init", "-q", "-b", "main")
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	prod := cat.NewProject("bakery-blog")
	prefs := project.DefaultPreferences()
	if err := project.Write(repo, prod, prefs); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, repo, "add", "-A")
	runGitTest(t, repo, "commit", "-qm", "bootstrap")
	runGitTest(t, repo, "branch", "staging")
	runGitTest(t, repo, "checkout", "-q", "staging")

	commit1 = commitFile("first.txt", "one\n")
	commit2 = commitFile("conflict.txt", "two\n")
	runGitTest(t, repo, "checkout", "-q", "main")

	h := recordtest.New(t)
	reqID = "r-20261127-000001-cafe"
	if _, err := h.Create(reqID, map[string]any{"title": "Release test"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "title": "First", "type": "feature", "severity": "Sev-2",
			"capabilities": []any{"posts"}, "criteria": []any{"R1"}, "parent": "",
		}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator", "staging": commit1}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t2", "title": "Second", "type": "feature", "severity": "Sev-2",
			"capabilities": []any{"posts"}, "criteria": []any{"R2"}, "parent": "",
		}},
		{Lane: "t2", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator", "staging": commit2}},
	} {
		if _, err := h.Append(reqID, ev); err != nil {
			t.Fatal(err)
		}
	}

	if withWorktree {
		wt := filepath.Join(h.Dir, "worktrees", reqID+"@"+orchestrator.ReleaseLane)
		runGitTest(t, repo, "worktree", "add", "-q", "--detach", wt, commit2)
	}

	var out, errOut bytes.Buffer
	deps := Real()
	deps.DB = h.DB
	session = &runSession{
		e:  env{stdout: &out, stderr: &errOut, Deps: deps},
		h:  h,
		b:  binding{repo: repo},
		p:  prod,
		au: prefs.ResolveAutonomy(""),
	}
	return session, reqID, commit1, commit2
}

func recordFailingExplorerProof(t *testing.T, h record.Home, reqID, commit string) {
	t.Helper()
	proofRef, err := served.KeepProofs(h, reqID, orchestrator.ReleaseLane, "qc-explorer", commit, []served.Proof{{
		ID:     "explorer-1",
		Title:  "broken page",
		Recipe: "echo check",
		Expect: "BROKEN",
	}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := h.WriteReport(record.RoleReport{
		Role:     "qc-explorer",
		Request:  reqID,
		Lane:     orchestrator.ReleaseLane,
		Step:     orchestrator.Release,
		Verdict:  record.Fail,
		Did:      []string{"probed"},
		Done:     []string{},
		NotDone:  []string{"broken page"},
		Next:     "fix",
		Findings: []record.Finding{{ID: "explorer-1", Severity: record.Blocking, Message: "broken page"}},
		Evidence: []record.Ref{proofRef},
		Started:  now.Add(-time.Second),
		Ended:    now,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFixReleaseWithoutWorktreeOrFailingReportsReturnsFalseNil(t *testing.T) {
	t.Parallel()
	s, reqID, _, commit2 := setupReleaseFixture(t, false)
	checks := release.Checks{
		Commit: commit2,
		Checks: []release.Check{{Name: "full E2E and the build", Verdict: string(record.Fail), Findings: 1}},
	}
	again, err := s.fixRelease(orchestrator.Ctx{Request: reqID, Lane: orchestrator.ReleaseLane}, checks)
	if err != nil || again {
		t.Fatalf("fixRelease() = (%v, %v), want (false, nil)", again, err)
	}
}

func TestStepReleaseCachedFailingCheckWithoutWorktree(t *testing.T) {
	t.Parallel()
	s, reqID, _, commit2 := setupReleaseFixture(t, false)
	tree := runGitTest(t, s.b.repo, "rev-parse", "staging^{tree}")
	if err := release.LedgerOf(s.h, s.p.Name).SaveChecks(release.Checks{
		Tree:   tree,
		Commit: commit2,
		Checks: []release.Check{{Name: "full E2E and the build", Verdict: string(record.Fail), Findings: 1}},
	}); err != nil {
		t.Fatal(err)
	}

	out, err := s.stepRelease(orchestrator.Ctx{Request: reqID, Lane: orchestrator.ReleaseLane})
	if err != nil {
		t.Fatalf("stepRelease() unexpected error: %v", err)
	}
	if out.Verdict != record.Pass {
		t.Fatalf("stepRelease() verdict = %q, want %q", out.Verdict, record.Pass)
	}
	if s.runAgain {
		t.Fatalf("s.runAgain = true, want false")
	}
}

func TestFixReleaseRestoresCommitAndPropagatesRestoreError(t *testing.T) {
	t.Parallel()

	t.Run("restores checks.Commit after bisect checkout", func(t *testing.T) {
		t.Parallel()
		s, reqID, commit1, commit2 := setupReleaseFixture(t, true)
		recordFailingExplorerProof(t, s.h, reqID, commit2)
		wt := filepath.Join(s.h.Dir, "worktrees", reqID+"@"+orchestrator.ReleaseLane)

		var checkedCommits []string
		s.e.Run = func(spec runner.Spec) (runner.Observation, error) {
			head, err := gitio.Exec.RevParse(wt, "HEAD")
			if err != nil {
				return runner.Observation{}, err
			}
			checkedCommits = append(checkedCommits, head)
			body := "ok"
			if head == commit2 {
				body = "BROKEN"
			}
			return runner.Observation{Stdout: "=== t12-recipe-0\n" + body + "\n=== t12-recipe-end-0\n"}, nil
		}

		again, err := s.fixRelease(orchestrator.Ctx{Request: reqID, Lane: orchestrator.ReleaseLane}, release.Checks{
			Commit: commit2,
			Checks: []release.Check{{Name: "explorer", Verdict: string(record.Fail), Findings: 1}},
		})
		if err != nil || !again {
			t.Fatalf("fixRelease() = (%v, %v), want (true, nil)", again, err)
		}
		if len(checkedCommits) != 2 || checkedCommits[0] != commit2 || checkedCommits[1] != commit1 {
			t.Fatalf("bisect checked commits = %v, want [%s %s]", checkedCommits, commit2, commit1)
		}
		gotHead, err := gitio.Exec.RevParse(wt, "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		if gotHead != commit2 {
			t.Fatalf("worktree HEAD after fixRelease = %s, want restored %s", gotHead, commit2)
		}
	})

	t.Run("propagates restore error when checkout back fails", func(t *testing.T) {
		t.Parallel()
		s, reqID, commit1, commit2 := setupReleaseFixture(t, true)
		recordFailingExplorerProof(t, s.h, reqID, commit2)
		wt := filepath.Join(s.h.Dir, "worktrees", reqID+"@"+orchestrator.ReleaseLane)

		s.e.Run = func(spec runner.Spec) (runner.Observation, error) {
			head, err := gitio.Exec.RevParse(wt, "HEAD")
			if err != nil {
				return runner.Observation{}, err
			}
			body := "ok"
			if head == commit2 {
				body = "BROKEN"
			}
			if head == commit1 {
				if err := os.WriteFile(filepath.Join(wt, "conflict.txt"), []byte("untracked collision\n"), 0o644); err != nil {
					return runner.Observation{}, err
				}
			}
			return runner.Observation{Stdout: "=== t12-recipe-0\n" + body + "\n=== t12-recipe-end-0\n"}, nil
		}

		_, err := s.fixRelease(orchestrator.Ctx{Request: reqID, Lane: orchestrator.ReleaseLane}, release.Checks{
			Commit: commit2,
			Checks: []release.Check{{Name: "explorer", Verdict: string(record.Fail), Findings: 1}},
		})
		if err == nil || !strings.Contains(err.Error(), "restore release worktree to") {
			t.Fatalf("fixRelease() err = %v, want restore error", err)
		}
	})
}
