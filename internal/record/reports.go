package record

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Verdict string

const (
	Pass    Verdict = "pass"
	Fail    Verdict = "fail"
	Blocked Verdict = "blocked"
)

type CheckCoverage string

const (
	CoverageRan      CheckCoverage = "ran"
	CoverageSkipped  CheckCoverage = "skipped"
	CoverageNoopTrue CheckCoverage = "noop-true"
)

type CheckResult struct {
	Name     string        `json:"name"`
	Status   string        `json:"status,omitempty"`
	Coverage CheckCoverage `json:"coverage"`
	Detail   string        `json:"detail,omitempty"`
}

type CheckCoverageSummary struct {
	Ran          int      `json:"ran"`
	Skipped      int      `json:"skipped"`
	NoopTrue     int      `json:"noopTrue"`
	NoopSteps    []string `json:"noopSteps,omitempty"`
	SkippedSteps []string `json:"skippedSteps,omitempty"`
	UnitNoop     bool     `json:"unitNoop,omitempty"`
}

func SummarizeCheckCoverage(checks []CheckResult) CheckCoverageSummary {
	var sum CheckCoverageSummary
	for _, c := range checks {
		switch c.Coverage {
		case CoverageNoopTrue:
			sum.NoopTrue++
			if !slices.Contains(sum.NoopSteps, c.Name) {
				sum.NoopSteps = append(sum.NoopSteps, c.Name)
			}
			if c.Name == "unit" {
				sum.UnitNoop = true
			}
		case CoverageSkipped:
			sum.Skipped++
			if !slices.Contains(sum.SkippedSteps, c.Name) {
				sum.SkippedSteps = append(sum.SkippedSteps, c.Name)
			}
		default:
			sum.Ran++
		}
	}
	slices.Sort(sum.NoopSteps)
	slices.Sort(sum.SkippedSteps)
	return sum
}

func (s CheckCoverageSummary) Format() string {
	total := s.Ran + s.Skipped + s.NoopTrue
	if s.NoopTrue == 0 && s.Skipped == 0 {
		return fmt.Sprintf("100%% (%d of %d checks ran)", s.Ran, total)
	}
	parts := []string{fmt.Sprintf("%d of %d ran", s.Ran, total)}
	if s.NoopTrue > 0 {
		parts = append(parts, fmt.Sprintf("%d noop-true (%s)", s.NoopTrue, strings.Join(s.NoopSteps, ", ")))
	}
	if s.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped (%s)", s.Skipped, strings.Join(s.SkippedSteps, ", ")))
	}
	return strings.Join(parts, ", ")
}

const (
	Blocking  = "blocking"
	ShouldFix = "should-fix"
	Note      = "note"
)

type Finding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Rule     string `json:"rule,omitempty"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Screen   string `json:"screen,omitempty"`
	Message  string `json:"message"`
}

type Cost struct {
	Harness  string  `json:"harness,omitempty"`
	Model    string  `json:"model,omitempty"`
	Thinking string  `json:"thinking,omitempty"`
	Tokens   int     `json:"tokens,omitempty"`
	USD      float64 `json:"usd,omitempty"`
	Seconds  float64 `json:"seconds"`
}

type RoleReport struct {
	Role        string        `json:"role"`
	Request     string        `json:"request"`
	Lane        string        `json:"lane,omitempty"`
	Step        string        `json:"step"`
	Stub        bool          `json:"stub,omitempty"`
	Verdict     Verdict       `json:"verdict"`
	Did         []string      `json:"did"`
	Done        []string      `json:"done"`
	NotDone     []string      `json:"not_done"`
	Next        string        `json:"next"`
	Checks      []CheckResult `json:"checks,omitempty"`
	Findings    []Finding     `json:"findings,omitempty"`
	Evidence    []Ref         `json:"evidence,omitempty"`
	Started     time.Time     `json:"started"`
	Ended       time.Time     `json:"ended"`
	Cost        Cost          `json:"cost"`
	Cage        string        `json:"cage,omitempty"`
	Context     []ContextItem `json:"context,omitempty"`
	Preferences string        `json:"preferences_sha256,omitempty"`
	Docs        []string      `json:"docs,omitempty"`
}

type ContextItem struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

func ContextOf(name string, data []byte) ContextItem {
	return ContextItem{Name: name, SHA256: store.SHA256(data), Bytes: len(data)}
}

type Decision struct {
	ID            string    `json:"id"`
	Request       string    `json:"request"`
	Lane          string    `json:"lane,omitempty"`
	Kind          string    `json:"kind"`
	Question      string    `json:"question"`
	Options       []string  `json:"options"`
	Choice        string    `json:"choice"`
	Reason        string    `json:"reason"`
	By            string    `json:"by"`
	DecidedForYou bool      `json:"decided_for_you,omitempty"`
	Changeable    bool      `json:"changeable,omitempty"`
	Time          time.Time `json:"time"`
}

func (r RoleReport) check() error {
	var missing []string
	if r.Role == "" {
		missing = append(missing, "role")
	}
	if r.Request == "" {
		missing = append(missing, "request")
	}
	if r.Step == "" {
		missing = append(missing, "step")
	}
	switch r.Verdict {
	case Pass, Fail, Blocked:
	default:
		missing = append(missing, "verdict")
	}
	if len(r.Did) == 0 {
		missing = append(missing, "did")
	}
	if r.Next == "" {
		missing = append(missing, "next")
	}
	if len(missing) > 0 {
		return fmt.Errorf("role report from %q is missing %s", r.Role, strings.Join(missing, ", "))
	}
	for _, f := range r.Findings {
		if f.ID == "" || f.Message == "" {
			return fmt.Errorf("role report from %q has a finding without id or message", r.Role)
		}
		switch f.Severity {
		case Blocking, ShouldFix, Note:
		default:
			return fmt.Errorf("finding %s has severity %q", f.ID, f.Severity)
		}
	}
	for _, c := range r.Checks {
		if c.Name == "" {
			return fmt.Errorf("role report from %q has a check without name", r.Role)
		}
		switch c.Coverage {
		case CoverageRan, CoverageSkipped, CoverageNoopTrue:
		default:
			return fmt.Errorf("check %q in role report from %q has coverage %q", c.Name, r.Role, c.Coverage)
		}
	}
	return nil
}

func (h Home) WriteReport(r RoleReport) (Ref, error) {
	if err := r.check(); err != nil {
		return Ref{}, err
	}
	if r.Preferences == "" {
		r.Preferences = h.Preferences
	}
	if r.Did == nil {
		r.Did = []string{}
	}
	if r.Done == nil {
		r.Done = []string{}
	}
	if r.NotDone == nil {
		r.NotDone = []string{}
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return Ref{}, err
	}
	var ref Ref
	err = h.locked(r.Request, func() error {
		name, err := h.freshName(r.Request, fmt.Sprintf("reports/%s-%s.json", r.Role, r.Step))
		if err != nil {
			return err
		}
		if ref, err = h.Blob(r.Request, name, data); err != nil {
			return err
		}
		detail := map[string]any{
			"verdict": string(r.Verdict), "stub": r.Stub, "findings": len(r.Findings), "ref": ref.detail(),
		}
		if len(r.Checks) > 0 {
			cov := make(map[string]string, len(r.Checks))
			for _, c := range r.Checks {
				cov[c.Name] = string(c.Coverage)
			}
			detail["check_coverage"] = cov
		}
		_, err = h.appendLocked(r.Request, Event{Lane: r.Lane, Role: r.Role, Step: r.Step, Type: EvRoleReport, Detail: detail})
		return err
	})
	return ref, err
}

func (h Home) WriteDecision(d Decision) (Ref, error) {
	if d.Request == "" || d.Kind == "" || d.Question == "" || d.Choice == "" || d.Reason == "" || d.By == "" {
		return Ref{}, fmt.Errorf("decision record needs request, kind, question, choice, reason and by")
	}
	if d.Time.IsZero() {
		d.Time = time.Now().UTC()
	}
	var ref Ref
	err := h.locked(d.Request, func() error {
		events, err := h.Events(d.Request)
		if err != nil {
			return err
		}
		if d.ID == "" {
			d.ID = fmt.Sprintf("d%04d", len(events)+1)
		}
		data, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return err
		}
		rel, err := h.freshName(d.Request, "decisions/"+d.ID+".json")
		if err != nil {
			return err
		}
		if ref, err = h.Blob(d.Request, rel, data); err != nil {
			return err
		}
		_, err = h.appendLocked(d.Request, Event{Lane: d.Lane, Type: EvDecision, Detail: map[string]any{
			"id": d.ID, "kind": d.Kind, "decided_for_you": d.DecidedForYou, "ref": ref.detail(),
		}})
		return err
	})
	return ref, err
}

func (h Home) Reports(req string) ([]RoleReport, error) {
	return readAll[RoleReport](h, req, EvRoleReport)
}

func (h Home) Decisions(req string) ([]Decision, error) {
	return readAll[Decision](h, req, EvDecision)
}

func readAll[T any](h Home, req, typ string) ([]T, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	var out []T
	for _, e := range events {
		if e.Type != typ {
			continue
		}
		ref, ok := refOf(e.Detail)
		if !ok {
			continue
		}
		data, err := h.ReadBlob(req, ref)
		if err != nil {
			return nil, err
		}
		var v T
		if err := json.Unmarshal(data, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (h Home) StepStarted(req, lane, step string) error {
	_, err := h.Append(req, Event{Lane: lane, Step: step, Type: EvStepStarted})
	return err
}

func (h Home) StepDone(req, lane, step string, detail map[string]any) error {
	_, err := h.Append(req, Event{Lane: lane, Step: step, Type: EvStepDone, Detail: detail})
	return err
}

type Status struct {
	Request   string
	Title     string
	State     string
	Lanes     map[string]string
	LastEvent Event
	SpentUSD  float64
}

type StatusTracker struct {
	Status     Status
	prOpen     bool
	trackLanes bool
}

func NewStatusTracker(req string, trackLanes bool) StatusTracker {
	var lanes map[string]string
	if trackLanes {
		lanes = map[string]string{}
	}
	return StatusTracker{
		Status:     Status{Request: req, State: "asking", Lanes: lanes},
		trackLanes: trackLanes,
	}
}

func (t *StatusTracker) Step(e Event) {
	t.Status.LastEvent = e
	switch e.Type {
	case EvRequestOpened:
		t.Status.Title, _ = e.Detail["title"].(string)
	case EvConfirmed:
		t.Status.State = "confirmed"
	case EvStepStarted:
		t.Status.State = "building"
		if t.trackLanes && e.Lane != "" {
			t.Status.Lanes[e.Lane] = e.Step
		}
	case EvStepDone:
		if t.trackLanes && e.Lane != "" {
			t.Status.Lanes[e.Lane] = e.Step + " done"
		}
		if e.Step == "release" {
			t.Status.State = "done: release ready for review"
			if t.prOpen {
				t.Status.State = "done: release PR open"
			}
		}
	case EvRequestBlocked, EvProblem:
		t.Status.State = "blocked"
	case EvReleasePR:
		t.prOpen = true
		t.Status.State = "release PR open"
	case EvLaneDone:
		t.Status.State = "done: on staging"
		if t.prOpen {
			t.Status.State = "done: release PR open"
		}
	case EvRoleReport:
	}
}

func (h Home) Status(req string) (Status, error) {
	events, err := h.Events(req)
	if err != nil {
		return Status{}, err
	}
	tr := NewStatusTracker(req, true)
	for _, e := range events {
		tr.Step(e)
	}
	s := tr.Status
	reports, err := h.Reports(req)
	if err != nil {
		return s, err
	}
	for _, r := range reports {
		s.SpentUSD += r.Cost.USD
	}
	return s, nil
}
