package orchestrator_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func blockingStep(finding record.Finding) func(orchestrator.Ctx) (orchestrator.Outcome, error) {
	return func(orchestrator.Ctx) (orchestrator.Outcome, error) {
		return orchestrator.Outcome{Verdict: record.Blocked, Findings: []record.Finding{finding}}, nil
	}
}

// Production r-20261202-074418-705f: QA blocked on the same unstable shot twelve times, every Try again rerunning QC on
// the same tree.
func TestTryingAgainOnTheSameTreeWithTheSameBlockingFindingNeverRerunsForever(t *testing.T) {
	cfg, home := setup(t)
	s := &script{}
	steps := s.steps()
	steps[orchestrator.QC] = blockingStep(record.Finding{ID: "qc-ui-capture-unstable-x", Severity: record.Blocking, Rule: "qc-ui-capture", Message: "shots are not byte-identical"})

	var ends []error
	for range 12 {
		ends = append(ends, orchestrator.Run(cfg, steps))
	}
	if !errors.Is(ends[0], orchestrator.ErrBlocked) {
		t.Fatalf("the first run ends %v, want blocked", ends[0])
	}
	blocks := 0
	events, _ := home.Events("r-1")
	var paused string
	for _, e := range events {
		switch e.Type {
		case record.EvRequestBlocked:
			blocks++
		case record.EvProblem:
			paused, _ = e.Detail["reason"].(string)
		}
	}
	if blocks != 1 {
		t.Fatalf("%d request-blocked events after 12 tries, want the one the first block wrote", blocks)
	}
	if got := count(s.calls, "t1/qc"); got > 1+cfg.FixAttempts+1 {
		t.Fatalf("QC ran %d times on one tree: %v", got, s.calls)
	}
	if got := count(s.calls, "t1/engineer"); got != 1+cfg.FixAttempts {
		t.Fatalf("the Engineer ran %d times, want its first pass and %d fix attempts with the findings", got, cfg.FixAttempts)
	}
	if r := s.resumes[orchestrator.Engineer][1]; !strings.Contains(r, "byte-identical") {
		t.Fatalf("the Engineer was not given the findings: %q", r)
	}
	if !strings.Contains(paused, "won't change this") || !strings.Contains(paused, "byte-identical") {
		t.Fatalf("the lane did not stop with what needs to change: %q", paused)
	}
	calls := len(s.calls)
	if err := orchestrator.Run(cfg, steps); err == nil || len(s.calls) != calls {
		t.Fatalf("a stopped lane ran again: %v %v", err, s.calls[calls:])
	}
}

func TestABlockOnANewTreeIsNotAnIdenticalRepeat(t *testing.T) {
	cfg, home := setup(t)
	s := &script{}
	steps := s.steps()
	finding := record.Finding{ID: "same-finding", Severity: record.Blocking, Message: "the page is not deterministic"}
	steps[orchestrator.QC] = blockingStep(finding)
	engineer := steps[orchestrator.Engineer]
	runs := 0
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		runs++
		if err := os.WriteFile(filepath.Join(c.Worktree, "change"+strconv.Itoa(runs)+".txt"), []byte("x"), 0o644); err != nil {
			return orchestrator.Outcome{}, err
		}
		tree := gitio.Tree{Dir: c.Worktree}
		cand, err := tree.CommitAll("change")
		if err != nil {
			return orchestrator.Outcome{}, err
		}
		if err := tree.MoveBranchTo(cand); err != nil {
			return orchestrator.Outcome{}, err
		}
		return engineer(c)
	}
	for range 2 {
		if err := orchestrator.Run(cfg, steps); !errors.Is(err, orchestrator.ErrBlocked) {
			t.Fatalf("run ends %v, want blocked", err)
		}
	}
	if got := len(eventsOf(t, home, record.EvRequestBlocked)); got != 2 {
		t.Fatalf("%d request-blocked events, want one per tree: %v", got, s.calls)
	}
	if got := count(s.calls, "t1/engineer"); got != 2 {
		t.Fatalf("the Engineer ran %d times, want its first pass and one fix attempt: %v", got, s.calls)
	}
}

func TestAnIdenticalRepeatOfAStepAnEngineerCannotFixPausesTheLaneWithTheReason(t *testing.T) {
	cfg, home := setup(t)
	s := &script{}
	steps := s.steps()
	steps[orchestrator.Merge] = blockingStep(record.Finding{ID: "merge-down", Severity: record.Blocking, Message: "staging is unreachable"})
	if err := orchestrator.Run(cfg, steps); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatal(err)
	}
	engineers := count(s.calls, "t1/engineer")
	_ = orchestrator.Run(cfg, steps)
	if count(s.calls, "t1/engineer") != engineers {
		t.Fatalf("the Engineer cannot fix a merge that could not run: %v", s.calls)
	}
	paused, _ := orchestrator.Paused(home, "r-1")
	if !strings.Contains(paused["t1"], "staging is unreachable") || !strings.Contains(paused["t1"], "won't change this") {
		t.Fatalf("paused: %v", paused)
	}
}
