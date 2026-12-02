package cli

import (
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type sessionChecks struct {
	commit string
	steps  map[string]orchestrator.Outcome
}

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
