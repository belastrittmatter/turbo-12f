package orchestrator_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestTheReleaseRunsAgainOnlyWhenALaneMergedAfterTheLastRelease(t *testing.T) {
	cfg, home := setup(t)
	first := &script{}
	if err := orchestrator.Run(cfg, first.steps()); err != nil || count(first.calls, "release/release") != 1 {
		t.Fatalf("first run: %v, calls %v", err, first.calls)
	}
	again := &script{}
	if err := orchestrator.Run(cfg, again.steps()); err != nil || slices.Contains(again.calls, "release/release") {
		t.Fatalf("a run with nothing new: %v, calls %v: the release ran again", err, again.calls)
	}
	if _, err := home.Append("r-1", record.Event{Lane: "fix1", Type: orchestrator.EvTaskAdded,
		Detail: map[string]any{"id": "fix1", "type": "bug", "severity": "sev-2", "title": "bug: emoji lost", "criteria": []any{"R2"}, "parent": "t1"}}); err != nil {
		t.Fatal(err)
	}
	withFix := &script{}
	if err := orchestrator.Run(cfg, withFix.steps()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(withFix.calls, "fix1/merge") || withFix.calls[len(withFix.calls)-1] != "release/release" {
		t.Fatalf("calls %v: a fix lane merged after the release, so the release runs again", withFix.calls)
	}
}

func TestALaneThatKeepsOverrunningTheSizeCapIsStoppedByTheRepeatRule(t *testing.T) {
	cfg, _ := setup(t)
	cfg.Tokens = 0
	s := &script{}
	steps := s.steps()
	engineer, runs := steps[orchestrator.Engineer], 0
	steps[orchestrator.Engineer] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		runs++
		if runs > 8 {
			return engineer(c)
		}
		return orchestrator.Outcome{Verdict: record.Fail, Findings: []record.Finding{{ID: "cap", Severity: record.Blocking, Rule: "diff-cap",
			Message: "the diff is 417 changed lines, over the cap of 400"}}}, nil
	}
	err := orchestrator.Run(cfg, steps)
	if !errors.Is(err, orchestrator.ErrBlocked) || runs > 3 {
		t.Fatalf("err %v after %d Engineer runs: a split that comes back unchanged must stop the lane", err, runs)
	}
}

func TestAParkedLaneWaitsForAPersonAndIsNeverRetried(t *testing.T) {
	cfg, home := setup(t)
	cfg.StepRetries = 3
	s := &script{}
	steps := s.steps()
	runs := 0
	steps[orchestrator.Policy] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		runs++
		return orchestrator.Outcome{Verdict: record.Blocked, Parked: true,
			Findings: []record.Finding{{ID: "policy-auth", Severity: record.Blocking, Message: "auth needs an OK"}}}, nil
	}
	if err := orchestrator.Run(cfg, steps); !errors.Is(err, orchestrator.ErrWaiting) {
		t.Fatalf("want waiting, got %v", err)
	}
	if runs != 1 {
		t.Errorf("the parked step ran %d times, want 1: a parked lane is a decision for a person", runs)
	}
	events, err := home.Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == orchestrator.EvRetried }) {
		t.Error("a parked lane was retried")
	}
}
