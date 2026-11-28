package devops

import (
	"fmt"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type builder struct {
	r       record.RoleReport
	blocked bool
}

func newBuilder(s *session, step string) *builder {
	return &builder{r: record.RoleReport{Role: role, Request: s.request, Lane: s.lane, Step: step, Started: s.started}}
}

func (b *builder) did(format string, args ...any) {
	b.r.Did = append(b.r.Did, fmt.Sprintf(format, args...))
}
func (b *builder) done(format string, args ...any) {
	b.r.Done = append(b.r.Done, fmt.Sprintf(format, args...))
}
func (b *builder) notDone(format string, args ...any) {
	b.r.NotDone = append(b.r.NotDone, fmt.Sprintf(format, args...))
}

func (b *builder) finding(severity, id, format string, args ...any) {
	b.r.Findings = append(b.r.Findings, record.Finding{ID: id, Severity: severity, Rule: id, Message: fmt.Sprintf(format, args...)})
}

func (b *builder) block(id, format string, args ...any) {
	b.blocked = true
	b.finding(record.Blocking, id, format, args...)
}

func (b *builder) verdict() record.Verdict {
	switch {
	case b.blocked:
		return record.Blocked
	case len(b.r.Findings) > 0 && hasBlocking(b.r.Findings):
		return record.Fail
	}
	return record.Pass
}

func hasBlocking(fs []record.Finding) bool {
	for _, f := range fs {
		if f.Severity == record.Blocking {
			return true
		}
	}
	return false
}

func (b *builder) finish(s *session, passNext, failNext, blockedNext string) (record.Verdict, record.Ref, error) {
	if err := s.startStep(); err != nil {
		return b.verdict(), record.Ref{}, err
	}
	if len(b.r.Did) == 0 {
		b.did("Stopped before running anything")
	}
	b.r.Verdict = b.verdict()
	switch b.r.Verdict {
	case record.Pass:
		b.r.Next = passNext
	case record.Fail:
		b.r.Next = failNext
	default:
		b.r.Next = blockedNext
	}
	b.r.Ended = time.Now().UTC()
	b.r.Cost.Seconds = b.r.Ended.Sub(b.r.Started).Seconds()
	b.r.Evidence = s.evidence
	ref, err := s.home.WriteReport(b.r)
	if err != nil {
		return b.r.Verdict, ref, err
	}
	err = s.home.StepDone(s.request, s.lane, s.step, map[string]any{"verdict": string(b.r.Verdict), "report": ref.Path})
	return b.r.Verdict, ref, err
}
