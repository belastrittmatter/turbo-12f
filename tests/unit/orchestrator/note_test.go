package orchestrator_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func blockedOnceAtQC(t *testing.T) (orchestrator.Config, record.Home, *script, map[string]orchestrator.StepFunc) {
	t.Helper()
	cfg, home := setup(t)
	s := &script{fail: map[string][]record.Verdict{"t1/qc": {record.Blocked}}}
	steps := s.steps()
	if err := orchestrator.Run(cfg, steps); !errors.Is(err, orchestrator.ErrBlocked) {
		t.Fatalf("the first run ends %v, want blocked", err)
	}
	return cfg, home, s, steps
}

func TestANoteOnABlockedLaneReachesTheEngineerAsTheFixToMake(t *testing.T) {
	cfg, home, s, steps := blockedOnceAtQC(t)
	if err := orchestrator.AnswerLane(home, "r-1", "t1", "Pause the Three.js loop when the screenshot is taken.", ""); err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	if got := count(s.calls, "t1/engineer"); got != 2 {
		t.Fatalf("the Engineer ran %d times, want its first pass and one with the note: %v", got, s.calls)
	}
	if r := s.resumes[orchestrator.Engineer][1]; !strings.Contains(r, "Pause the Three.js loop") {
		t.Fatalf("the Engineer was not given the note: %q", r)
	}
}

func TestTryAgainWithoutANoteRerunsTheStoppedStepOnly(t *testing.T) {
	cfg, home, s, steps := blockedOnceAtQC(t)
	if err := orchestrator.AnswerLane(home, "r-1", "t1", orchestrator.TryAgainText, ""); err != nil {
		t.Fatal(err)
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	if got := count(s.calls, "t1/engineer"); got != 1 {
		t.Fatalf("the Engineer ran %d times for a plain Try again, want once: %v", got, s.calls)
	}
	if got := count(s.calls, "t1/qc"); got != 2 {
		t.Fatalf("QC ran %d times, want the blocked run and the retry: %v", got, s.calls)
	}
}
