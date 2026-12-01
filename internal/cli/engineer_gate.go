package cli

import (
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// sessionChecks are the QC and screen-check outcomes a candidate earned inside the Engineer's session. The lane's
// QC and UI check steps reuse them while the worktree still holds that candidate instead of running them again.
type sessionChecks struct {
	commit string
	steps  map[string]orchestrator.Outcome
}

// engineerGate runs QC, the screen check and the Red team's origin check on each candidate the Engineer hands over
// in its session. What blocks comes back as the refusal of engineer_done, with the screen shots it names copied
// into the worktree, so the Engineer fixes it while it still holds the code in context. A check that could not
// run at all (Blocked) is not the Engineer's to fix: the candidate is let through and the lane's own step reports it.
func (s *runSession) engineerGate(c orchestrator.Ctx) func(string) ([]record.Finding, error) {
	return func(candidate string) ([]record.Finding, error) {
		release := s.takeGateSlot()
		defer release()
		qcOut, shots, err := s.runQC(c)
		if err != nil {
			return nil, err
		}
		switch qcOut.Verdict {
		case record.Pass:
		case record.Blocked:
			return nil, nil
		default:
			return s.inWorktree(c, qcOut.Findings)
		}
		uiOut, err := s.runUICheck(c, shots)
		if err != nil {
			return nil, err
		}
		switch uiOut.Verdict {
		case record.Pass:
		case record.Blocked:
			return nil, nil
		default:
			return s.inWorktree(c, uiOut.Findings)
		}
		originOut, err := s.runOriginCheck(c)
		if err != nil {
			return nil, err
		}
		if originOut.Verdict == record.Fail {
			return s.inWorktree(c, originOut.Findings)
		}
		s.mu.Lock()
		if s.checked == nil {
			s.checked = map[string]sessionChecks{}
		}
		s.checked[c.Lane] = sessionChecks{commit: candidate, steps: map[string]orchestrator.Outcome{orchestrator.QC: qcOut, orchestrator.UICheck: uiOut}}
		s.mu.Unlock()
		return nil, nil
	}
}

// takeGateSlot bounds the checks Engineer sessions run at once by the run's check slots, as the lane QC steps
// are: several lanes building and running browsers together would starve the machine.
func (s *runSession) takeGateSlot() func() {
	s.mu.Lock()
	if s.gateSlots == nil {
		s.gateSlots = make(chan struct{}, max(1, s.checkSlots))
	}
	slots := s.gateSlots
	s.mu.Unlock()
	slots <- struct{}{}
	return func() { <-slots }
}

func (s *runSession) inWorktree(c orchestrator.Ctx, findings []record.Finding) ([]record.Finding, error) {
	out := make([]record.Finding, len(findings))
	for i, f := range findings {
		msg, err := localEvidence(s.h, c.Request, c.Worktree, f.Message)
		if err != nil {
			return nil, err
		}
		f.Message = msg
		out[i] = f
	}
	return out, nil
}

// checkedInSession is step's outcome from the Engineer's session when the lane's worktree still holds the
// candidate it was earned on.
func (s *runSession) checkedInSession(c orchestrator.Ctx, step string) (orchestrator.Outcome, bool) {
	s.mu.Lock()
	got, ok := s.checked[c.Lane]
	s.mu.Unlock()
	if !ok {
		return orchestrator.Outcome{}, false
	}
	head, err := gitio.Run(c.Worktree, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(head) != got.commit {
		return orchestrator.Outcome{}, false
	}
	out, ok := got.steps[step]
	return out, ok
}
