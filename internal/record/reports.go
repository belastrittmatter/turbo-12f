package record

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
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
	Role     string        `json:"role"`
	Request  string        `json:"request"`
	Lane     string        `json:"lane,omitempty"`
	Step     string        `json:"step"`
	Stub     bool          `json:"stub,omitempty"`
	Verdict  Verdict       `json:"verdict"`
	Did      []string      `json:"did"`
	Done     []string      `json:"done"`
	NotDone  []string      `json:"not_done"`
	Next     string        `json:"next"`
	Checks   []CheckResult `json:"checks,omitempty"`
	Findings []Finding     `json:"findings,omitempty"`
	Evidence []Ref         `json:"evidence,omitempty"`
	Started  time.Time     `json:"started"`
	Ended    time.Time     `json:"ended"`
	Cost     Cost          `json:"cost"`
	// Priced marks a report whose Cost.USD was taken from the conversation's agent spans after it was read; it is
	// never stored.
	Priced      bool          `json:"-"`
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
	_, err = h.appendEvent(appendSpec{req: r.Request, build: func(seq int64) (Event, []blobWrite, error) {
		rel := freshName(seq, fmt.Sprintf("reports/%s-%s.json", r.Role, r.Step))
		ref = Ref{Path: rel, SHA256: db.BlobHash(data), Bytes: len(data)}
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
		return Event{Lane: r.Lane, Role: r.Role, Step: r.Step, Type: EvRoleReport, Detail: detail}, []blobWrite{{rel, data}}, nil
	}})
	if err != nil {
		return Ref{}, err
	}
	// The structured copy for SQL; the event and the blob above are the record.
	_, err = h.DB.Do(h.ctx(), ReportInsert(path.Base(ref.Path), r, data))
	return ref, err
}

// ReportInsert is the statement that stores report r, whose file is called name, in the role_reports table.
func ReportInsert(name string, r RoleReport, doc []byte) db.Stmt {
	return db.Idem(`
INSERT INTO role_reports (request_id, name, role, lane, step, verdict, doc, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, COALESCE($8::timestamptz, now()))
ON CONFLICT (request_id, name) DO NOTHING`, r.Request, name, r.Role, r.Lane, r.Step, string(r.Verdict), json.RawMessage(doc), nilTime(r.Ended))
}

func nilTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// DecisionInsert is the statement that stores d in the decisions table: scope is the request, or "" for a
// decision outside any request.
func DecisionInsert(scope string, d Decision, doc []byte) db.Stmt {
	return db.Idem(`
INSERT INTO decisions (scope, id, lane, kind, question, choice, reason, decided_by, observer, decided_at, doc)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::timestamptz, $11::jsonb)
ON CONFLICT (scope, id) DO NOTHING`, scope, d.ID, d.Lane, d.Kind, d.Question, d.Choice, d.Reason, d.By, d.DecidedForYou, d.Time, json.RawMessage(doc))
}

func (h Home) WriteDecision(d Decision) (Ref, error) {
	if d.Request == "" || d.Kind == "" || d.Question == "" || d.Choice == "" || d.Reason == "" || d.By == "" {
		return Ref{}, fmt.Errorf("decision record needs request, kind, question, choice, reason and by")
	}
	if d.Time.IsZero() {
		d.Time = time.Now().UTC()
	}
	var ref Ref
	var doc []byte
	_, err := h.appendEvent(appendSpec{req: d.Request, build: func(seq int64) (Event, []blobWrite, error) {
		cur := d
		if cur.ID == "" {
			cur.ID = fmt.Sprintf("d%04d", seq)
		}
		var err error
		if doc, err = json.MarshalIndent(cur, "", "  "); err != nil {
			return Event{}, nil, err
		}
		d = cur
		rel := freshName(seq, "decisions/"+cur.ID+".json")
		ref = Ref{Path: rel, SHA256: db.BlobHash(doc), Bytes: len(doc)}
		return Event{Lane: cur.Lane, Type: EvDecision, Detail: map[string]any{
			"id": cur.ID, "kind": cur.Kind, "decided_for_you": cur.DecidedForYou, "ref": ref.detail(),
		}}, []blobWrite{{rel, doc}}, nil
	}})
	if err != nil {
		return Ref{}, err
	}
	_, err = h.DB.Do(h.ctx(), DecisionInsert(d.Request, d, doc))
	return ref, err
}

func (h Home) Reports(req string) ([]RoleReport, error) {
	return readAll[RoleReport](h, req, EvRoleReport)
}

func (h Home) Decisions(req string) ([]Decision, error) {
	return readAll[Decision](h, req, EvDecision)
}

// readAll decodes the blob of every event of type typ, in log order, after checking each against its hash.
func readAll[T any](h Home, req, typ string) ([]T, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	var refs []Ref
	var paths []string
	for _, e := range events {
		if e.Type != typ {
			continue
		}
		ref, ok := refOf(e.Detail)
		if !ok {
			continue
		}
		p, err := blobPath(ref.Path)
		if err != nil {
			return nil, err
		}
		refs, paths = append(refs, ref), append(paths, p)
	}
	if len(refs) == 0 {
		return nil, nil
	}
	have := make([][]byte, len(refs))
	var missing []string
	for i, ref := range refs {
		if data, ok := h.cachedBlob(ref.SHA256); ok {
			have[i] = data
		} else {
			missing = append(missing, paths[i])
		}
	}
	// A process that holds none of the blobs starts from the stored snapshot of them, which holds the lot in one
	// request instead of one chunk row per blob.
	if len(missing) > 0 && h.cachesLogs() {
		if snap := h.snapshotBlobs(req, typ); len(snap) > 0 {
			missing = missing[:0]
			for i, ref := range refs {
				if have[i] != nil {
					continue
				}
				if data, ok := snap[ref.SHA256]; ok {
					have[i] = data
					h.keepBlob(ref.SHA256, data)
				} else {
					missing = append(missing, paths[i])
				}
			}
		}
	}
	var files map[string][]byte
	if len(missing) > 0 {
		var err error
		if files, err = h.ReadFiles(RequestScope(req), missing); err != nil {
			return nil, err
		}
	}
	var out []T
	for i, ref := range refs {
		data := have[i]
		if data == nil {
			var ok bool
			if data, ok = files[paths[i]]; !ok {
				return nil, fmt.Errorf("blob %q: not found", ref.Path)
			}
			if db.BlobHash(data) != ref.SHA256 {
				return nil, fmt.Errorf("blob %q was changed", ref.Path)
			}
			h.keepBlob(ref.SHA256, data)
		}
		have[i] = data
		var v T
		if err := json.Unmarshal(data, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if h.cachesLogs() && h.blobSnapshotDue(req, typ, len(refs)) {
		all := make(map[string][]byte, len(refs))
		for i, ref := range refs {
			all[ref.SHA256] = have[i]
		}
		h.saveBlobSnapshot(req, typ, all)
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
	// open holds the planned parts (task-added) not yet done or split: one part landing is not the conversation done.
	open map[string]bool
}

// The orchestrator's planning events (orchestrator.EvTaskAdded, EvLaneSplit); named here because record sits below it.
const (
	evTaskAdded = "task-added"
	evLaneSplit = "lane-split"
)

func NewStatusTracker(req string, trackLanes bool) StatusTracker {
	var lanes map[string]string
	if trackLanes {
		lanes = map[string]string{}
	}
	return StatusTracker{
		Status:     Status{Request: req, State: "asking", Lanes: lanes},
		trackLanes: trackLanes,
		open:       map[string]bool{},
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
	case evTaskAdded:
		if e.Lane != "" {
			t.open[e.Lane] = true
		}
	case evLaneSplit:
		delete(t.open, e.Lane)
	case EvLaneDone:
		delete(t.open, e.Lane)
		if len(t.open) > 0 {
			return
		}
		t.Status.State = "done: on staging"
		if t.prOpen {
			t.Status.State = "done: release PR open"
		}
	case EvRoleReport:
	}
}

// LogStatus is Status from the log alone: everything but SpentUSD, which needs every role report read. A page that
// shows the title or the state asks for this.
func (h Home) LogStatus(req string) (Status, error) {
	events, err := h.Events(req)
	if err != nil {
		return Status{}, err
	}
	tr := NewStatusTracker(req, true)
	for _, e := range events {
		tr.Step(e)
	}
	return tr.Status, nil
}

func (h Home) Status(req string) (Status, error) {
	s, err := h.LogStatus(req)
	if err != nil {
		return Status{}, err
	}
	reports, err := h.Reports(req)
	if err != nil {
		return s, err
	}
	for _, r := range reports {
		s.SpentUSD += r.Cost.USD
	}
	return s, nil
}

// WriteHomeDecision stores a decision that belongs to no request (a configuration change), in the decisions
// table with scope "". The id is the caller's.
func (h Home) WriteHomeDecision(d Decision) error {
	if d.ID == "" || d.Kind == "" || d.Choice == "" || d.By == "" {
		return fmt.Errorf("decision record needs id, kind, choice and by")
	}
	if d.Time.IsZero() {
		d.Time = time.Now().UTC()
	}
	doc, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	_, err = h.DB.Do(h.ctx(), DecisionInsert("", d, doc))
	return err
}
