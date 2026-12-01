package orchestrator_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func TestSizeCapWithCoOccurringFindingCostsNoRetryTokenAndResetsWorktree(t *testing.T) {
	t.Parallel()
	cfg, home := setup(t)
	cfg.Tokens = 0
	s := &script{}
	steps := s.steps()
	engineerRuns := 0
	var seenOversizedInAnalyze bool
	var resumeSeenByEngineerAfterAnalyze, kept string
	steps[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		s.calls = append(s.calls, c.Lane+"/"+orchestrator.Analyze)
		s.resumes[orchestrator.Analyze] = append(s.resumes[orchestrator.Analyze], c.Resume)
		if c.Resume != "" {
			if _, err := os.Stat(filepath.Join(c.Worktree, "oversized.ts")); err == nil {
				seenOversizedInAnalyze = true
			}
		}
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		engineerRuns++
		s.calls = append(s.calls, c.Lane+"/"+orchestrator.Engineer)
		s.resumes[orchestrator.Engineer] = append(s.resumes[orchestrator.Engineer], c.Resume)
		if engineerRuns == 1 {
			if err := os.WriteFile(filepath.Join(c.Worktree, "oversized.ts"), []byte("export const big = 1;\n"), 0o644); err != nil {
				return orchestrator.Outcome{}, err
			}
			tree := gitio.Tree{Dir: c.Worktree}
			cand, err := tree.CommitAll("oversized candidate")
			if err != nil {
				return orchestrator.Outcome{}, err
			}
			if err := tree.MoveBranchTo(cand); err != nil {
				return orchestrator.Outcome{}, err
			}
			kept = cand
			return orchestrator.Outcome{Verdict: record.Fail, Detail: map[string]any{"candidate": cand}, Findings: []record.Finding{
				{ID: "cap", Severity: record.Blocking, Rule: "diff-cap", Message: "the diff is 820 added source lines, over the cap of 800"},
				{ID: "comment", Severity: record.Blocking, Rule: "no-comments", Path: "oversized.ts", Message: "oversized.ts:1: comment"},
			}}, nil
		}
		resumeSeenByEngineerAfterAnalyze = c.Resume
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatalf("size-cap send-back with co-occurring finding must not spend a token: %v", err)
	}
	if seenOversizedInAnalyze {
		t.Fatal("oversized candidate file remained in worktree when Analyzer ran")
	}
	if resumeSeenByEngineerAfterAnalyze != "" {
		t.Fatalf("Engineer received stale Resume after non-split Analyze: %q", resumeSeenByEngineerAfterAnalyze)
	}
	backs := sendBacks(t, home)
	if len(backs) != 1 || backs[0].Detail["free"] != true || backs[0].Detail["size_cap"] != true {
		t.Fatalf("send-backs %+v", backs)
	}
	events, err := home.Events(cfg.Request)
	if err != nil {
		t.Fatal(err)
	}
	o, ok := orchestrator.OversizeOf(events, []string{"t1-child", backs[0].Lane})
	if !ok || o.Commit != kept || o.Base == "" {
		t.Fatalf("the over-size candidate %s was not recorded for the split to reuse: %+v %v", kept, o, ok)
	}
	if at, err := gitio.Run(cfg.Repo, "rev-parse", "refs/heads/"+o.Branch); err != nil || at != kept {
		t.Fatalf("branch %s is at %q (%v), want the over-size candidate %s", o.Branch, at, err, kept)
	}
}

func TestRepeatedDiffCapIgnoresReroutesAndStopsWithCapGuidance(t *testing.T) {
	t.Parallel()
	cfg, home := setup(t)
	cfg.Tokens = 3
	var err error
	cfg.Rules, err = cfg.Rules.WithProject([]string{"engineer/blocking=engineer"})
	if err != nil {
		t.Fatal(err)
	}
	strategistCalls := 0
	cfg.Strategist = func(call orchestrator.StrategistCall) (orchestrator.StrategistChoice, error) {
		strategistCalls++
		return orchestrator.StrategistChoice{Route: strategist.ToEngineer, Guidance: "squeeze it"}, nil
	}
	s := &script{}
	steps := s.steps()
	runs := 0
	extraRules := []string{"no-comments", "build", "passes-on-candidate"}
	capMsg := "the diff is 820 added source lines, over the cap of 800: the Analyzer has to split the task (raise or disable budgets.diff_cap_lines in Preferences or via `t12 config set`)"
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		runs++
		rule := extraRules[(runs-1)%len(extraRules)]
		return orchestrator.Outcome{Verdict: record.Fail, Findings: []record.Finding{
			{ID: "cap", Severity: record.Blocking, Rule: "diff-cap", Message: capMsg},
			{ID: rule, Severity: record.Blocking, Rule: rule, Message: rule + " failed"},
		}}, nil
	}
	err = orchestrator.Run(cfg, steps)
	if !errors.Is(err, orchestrator.ErrBlocked) || runs != 3 {
		t.Fatalf("err=%v runs=%d, want ErrBlocked after 3 Engineer runs", err, runs)
	}
	if strategistCalls != 0 {
		t.Fatalf("strategistCalls = %d, want 0 for diff-cap send-backs", strategistCalls)
	}
	analyzeResumes := s.resumes[orchestrator.Analyze]
	if len(analyzeResumes) != 3 {
		t.Fatalf("analyzeResumes=%v, want 3 runs", analyzeResumes)
	}
	if strings.Contains(analyzeResumes[1], "came back") {
		t.Fatalf("hit 1 resume should not claim repeat: %q", analyzeResumes[1])
	}
	if !strings.Contains(analyzeResumes[2], "Plan a different approach") {
		t.Fatalf("hit 2 resume should ask for a different approach: %q", analyzeResumes[2])
	}
	paused, perr := orchestrator.Paused(home, cfg.Request)
	if perr != nil {
		t.Fatal(perr)
	}
	reason := paused["t1"]
	for _, want := range []string{"800", "budgets.diff_cap_lines", "Preferences", "t12 config set"} {
		if !strings.Contains(reason, want) {
			t.Fatalf("paused reason %q lacks %q", reason, want)
		}
	}
}

func TestSizeCapReplayAcrossRestartClearsResumeAfterAnalyze(t *testing.T) {
	t.Parallel()
	cfg, _ := setup(t)
	s1 := &script{}
	steps1 := s1.steps()
	analyzeRuns := 0
	engineerRuns := 0
	steps1[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		analyzeRuns++
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	steps1[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		engineerRuns++
		if engineerRuns == 1 {
			return orchestrator.Outcome{Verdict: record.Fail, Findings: []record.Finding{
				{ID: "cap", Severity: record.Blocking, Rule: "diff-cap", Message: "the diff is 820 added source lines, over the cap of 800"},
			}}, nil
		}
		return orchestrator.Outcome{}, errors.New("simulated crash after post-sizecap Analyze")
	}
	err := orchestrator.Run(cfg, steps1)
	if err == nil || !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("expected ErrBlocked from simulated crash, got %v", err)
	}
	if analyzeRuns != 2 || engineerRuns != 2 {
		t.Fatalf("run 1 analyze=%d engineer=%d, want 2/2", analyzeRuns, engineerRuns)
	}

	s2 := &script{}
	steps2 := s2.steps()
	var analyzeCalled bool
	var resumeSeenByEngineer string
	steps2[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		analyzeCalled = true
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	steps2[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		resumeSeenByEngineer = c.Resume
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	if err := orchestrator.Run(cfg, steps2); err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if analyzeCalled {
		t.Fatal("Analyze should already be marked done after restart")
	}
	if resumeSeenByEngineer != "" {
		t.Fatalf("Engineer received stale diff-cap Resume after restart replay: %q", resumeSeenByEngineer)
	}
}
