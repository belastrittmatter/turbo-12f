package metrics

import (
	"strings"
	"time"
)

const (
	ScopeUI        = "ui"
	ScopeCode      = "code"
	ScopeQuestions = "questions"
)

var Scopes = []string{ScopeUI, ScopeCode, ScopeQuestions}

type Span struct {
	ID           string
	Conversation string
	Project      string
	Run          string
	Lane         string
	Role         string
	Mode         string
	Harness      string
	Model        string
	Started      time.Time
	Ended        time.Time
	TokensIn     int64
	TokensOut    int64
	CacheRead    int64
	CacheWrite   int64
	CostUSD      float64
	CostSource   string
	ToolCalls    int
	ToolFailures int
	Exit         string
	Error        string
	Attrs        map[string]any
}

type Wait struct {
	ID           string
	Conversation string
	Project      string
	Run          string
	Lane         string
	Kind         string
	WaitingOn    string
	Asked        time.Time
	Answered     time.Time
	Attrs        map[string]any
}

type Sample struct {
	Key          string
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

type Event struct {
	Seq    int
	TS     float64
	Lane   string
	Role   string
	Step   string
	Type   string
	Detail map[string]any
}

func (e Event) Time() time.Time { return fromUnix(e.TS) }

func fromUnix(ts float64) time.Time {
	if ts <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(int64(ts * 1e6)).UTC()
}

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

type Check struct {
	Name   string
	Status string
	Detail string
}

type Finding struct {
	ID       string
	Severity string
	Rule     string
	Message  string
}

type Snapshot struct {
	Conversation string
	Project      string
	Events       []Event
	Reports      []Report
}

var Phases = []string{"plan", "analyze", "implement", "verify", "review", "release", "other"}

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
