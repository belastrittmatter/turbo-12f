// Package metrics records what the factory spent and where it waited (agent spans, human waits) and how sloppy
// its output was (sloppiness samples for the UI it built, its code and the questions it asked), and reads those
// rows back for the timeline, project and sloppiness pages.
//
// Recording never blocks or fails the work it observes: a Recorder queues rows in a bounded buffer, writes them
// from its own goroutines, retries a transient failure, and drops a row it cannot write with a counted warning.
// Every row has a caller-chosen stable key (span_id, wait_id, sample_key), so a replayed event upserts instead
// of duplicating, and the tables can be rebuilt from the conversation's event log.
//
// The package depends on the database client only. It has its own small Event type so that the record package
// can call into it without an import cycle.
package metrics

import (
	"strings"
	"time"
)

// Sloppiness scopes.
const (
	ScopeUI        = "ui"
	ScopeCode      = "code"
	ScopeQuestions = "questions"
)

// Scopes lists the scopes in display order.
var Scopes = []string{ScopeUI, ScopeCode, ScopeQuestions}

// Span is one agent invocation: one session of one role on one harness and model.
type Span struct {
	ID           string // stable key; see SessionSpanID
	Conversation string
	Project      string // "" resolves from the conversation row
	Run          string
	Lane         string
	Role         string
	Mode         string
	Harness      string
	Model        string
	Started      time.Time
	Ended        time.Time // zero while the session runs
	TokensIn     int64
	TokensOut    int64
	CacheRead    int64
	CacheWrite   int64
	CostUSD      float64
	// CostSource says where CostUSD came from: "reported" by the harness, "estimated:<price table date>" from
	// tokens, or "unpriced" when the model has no price.
	CostSource   string
	ToolCalls    int
	ToolFailures int
	Exit         string
	Error        string
	Attrs        map[string]any
}

// Wait is time the factory spent waiting on a person.
type Wait struct {
	ID           string
	Conversation string
	Project      string
	Run          string
	Lane         string
	Kind         string // question, blocked, plan-confirm, approval
	WaitingOn    string // person, acceptor, operator
	Asked        time.Time
	Answered     time.Time // zero while open
	Attrs        map[string]any
}

// Sample is one measurement of UI, code or question quality.
type Sample struct {
	Key          string // stable sample_key
	Scope        string
	Metric       string
	Value        float64
	Unit         string
	Project      string
	Conversation string
	Run          string
	At           time.Time
	Source       string
	Dims         map[string]any
}

// Event is the part of a conversation event the derivations read. Seq and TS are the event's own; TS is Unix
// seconds with microseconds, as the event log writes it.
type Event struct {
	Seq    int
	TS     float64
	Lane   string
	Role   string
	Step   string
	Type   string
	Detail map[string]any
}

// Time is the event time.
func (e Event) Time() time.Time { return fromUnix(e.TS) }

func fromUnix(ts float64) time.Time {
	if ts <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(int64(ts * 1e6)).UTC()
}

// Event types the derivations know. They are the values of record's Ev* constants; the record package has a
// test that keeps the two in step.
const (
	EvInput          = "input"
	EvQuestion       = "question"
	EvAnswer         = "answer"
	EvSpecWritten    = "spec-written"
	EvConfirmed      = "confirmed"
	EvRoleReport     = "role-report"
	EvBugReported    = "bug-reported"
	EvRequestBlocked = "request-blocked"
	EvSendBack       = "send-back"
	EvSession        = "session"
	EvStepDone       = "step-done"
	EvStepStarted    = "step-started"
)

// Report is the part of a role report the derivations read.
type Report struct {
	Role     string
	Lane     string
	Step     string
	Verdict  string
	Checks   []Check
	Findings []Finding
	Started  time.Time
	Ended    time.Time
}

// Check is one named check of a report.
type Check struct {
	Name   string
	Status string
	Detail string
}

// Finding is one finding of a report.
type Finding struct {
	ID       string
	Severity string
	Rule     string
	Message  string
}

// Snapshot is a conversation as the derivations see it.
type Snapshot struct {
	Conversation string
	Project      string
	Events       []Event
	Reports      []Report
}

// Phases are the stages a conversation moves through, in order, for the time-per-phase view.
var Phases = []string{"plan", "analyze", "implement", "verify", "review", "release", "other"}

// PhaseOf is the phase a role's time belongs to.
func PhaseOf(role string) string {
	r := strings.ToLower(role)
	switch {
	case strings.Contains(r, "context"), strings.Contains(r, "strateg"), strings.Contains(r, "intake"):
		return "plan"
	case strings.Contains(r, "analy"):
		return "analyze"
	case strings.Contains(r, "engineer"), r == "red", r == "green", r == "refactor", strings.Contains(r, "deslop"):
		return "implement"
	case strings.Contains(r, "review"):
		return "review"
	case strings.HasPrefix(r, "qc"), strings.Contains(r, "ui-check"), strings.Contains(r, "red-team"), strings.Contains(r, "explorer"):
		return "verify"
	case strings.Contains(r, "release"), strings.Contains(r, "devops"), strings.Contains(r, "sre"), strings.Contains(r, "deploy"):
		return "release"
	}
	return "other"
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
