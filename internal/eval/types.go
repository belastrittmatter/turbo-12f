package eval

import (
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

type Role string

const (
	RoleCodeReview Role = "code-review"
	RoleSpecJudge  Role = "spec-judge"
	RoleDeslop     Role = "deslop"
	RoleStrategist Role = "strategist"
	RoleRedTeam    Role = "red-team"
)

var AllRoles = []Role{
	RoleCodeReview,
	RoleSpecJudge,
	RoleDeslop,
	RoleStrategist,
	RoleRedTeam,
}

func ParseRole(raw string) (Role, error) {
	r := Role(strings.TrimSpace(strings.ToLower(raw)))
	if slices.Contains(AllRoles, r) {
		return r, nil
	}
	return "", fmt.Errorf("unknown eval role %q (valid: code-review, spec-judge, deslop, strategist, red-team)", raw)
}

type FindingMatcher struct {
	Rule     string `json:"rule,omitempty"`
	Severity string `json:"severity,omitempty"`
	Path     string `json:"path,omitempty"`
	Message  string `json:"message,omitempty"`
}

func (m FindingMatcher) IsEmpty() bool {
	return strings.TrimSpace(m.Rule) == "" &&
		strings.TrimSpace(m.Severity) == "" &&
		strings.TrimSpace(m.Path) == "" &&
		strings.TrimSpace(m.Message) == ""
}

func (m FindingMatcher) Matches(f ObservedFinding) bool {
	if m.IsEmpty() {
		return false
	}
	if m.Rule != "" && !containsFold(f.Rule, m.Rule) {
		return false
	}
	if m.Severity != "" && !containsFold(f.Severity, m.Severity) {
		return false
	}
	if m.Path != "" && !containsFold(f.Path, m.Path) {
		return false
	}
	if m.Message != "" && !containsFold(f.Message, m.Message) {
		return false
	}
	return true
}

func (m FindingMatcher) String() string {
	var parts []string
	if m.Rule != "" {
		parts = append(parts, "rule~="+m.Rule)
	}
	if m.Severity != "" {
		parts = append(parts, "severity~="+m.Severity)
	}
	if m.Path != "" {
		parts = append(parts, "path~="+m.Path)
	}
	if m.Message != "" {
		parts = append(parts, "message~="+m.Message)
	}
	if len(parts) == 0 {
		return "<empty matcher>"
	}
	return strings.Join(parts, ", ")
}

func containsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(strings.TrimSpace(needle)))
}

type Expectation struct {
	ExpectedVerdict string           `json:"expected_verdict,omitempty"`
	ExpectedRoute   string           `json:"expected_route,omitempty"`
	MustCatch       []FindingMatcher `json:"must_catch,omitempty"`
	MustNotCatch    []FindingMatcher `json:"must_not_catch,omitempty"`
}

type EvalCase struct {
	ID             string                `json:"id"`
	Title          string                `json:"title"`
	Role           Role                  `json:"role"`
	SourceIncident string                `json:"source_incident,omitempty"`
	Change         *spec.Change          `json:"change,omitempty"`
	Spec           string                `json:"spec,omitempty"`
	Plan           *analyzer.Plan        `json:"plan,omitempty"`
	PlanFiles      []codereview.PlanFile `json:"plan_files,omitempty"`
	PlanTests      []string              `json:"plan_tests,omitempty"`
	Diff           string                `json:"diff,omitempty"`
	BaseFiles      map[string]string     `json:"base_files,omitempty"`
	Files          map[string]string     `json:"files,omitempty"`
	Stack          string                `json:"stack,omitempty"`
	Prior          []record.Finding      `json:"prior,omitempty"`
	Findings       []record.Finding      `json:"findings,omitempty"`
	RiskTags       []string              `json:"risk_tags,omitempty"`
	Criteria       []string              `json:"criteria,omitempty"`
	Step           string                `json:"step,omitempty"`
	Rules          []string              `json:"rules,omitempty"`
	Routes         []string              `json:"routes,omitempty"`
	Static         []string              `json:"static,omitempty"`
	ScopeNotes     string                `json:"scope_notes,omitempty"`
	Repeat         bool                  `json:"repeat,omitempty"`
	Earlier        []string              `json:"earlier,omitempty"`
	TaskTitle      string                `json:"task_title,omitempty"`
	Living         string                `json:"living,omitempty"`
	Serve          []string              `json:"serve,omitempty"`
	ServeURL       string                `json:"serve_url,omitempty"`
	Expectation    Expectation           `json:"expectation"`
}

type TrajectoryMetrics struct {
	Attempts          int      `json:"attempts"`
	Rejections        int      `json:"rejections"`
	FirstAttemptValid bool     `json:"first_attempt_valid"`
	ToolCalls         []string `json:"tool_calls,omitempty"`
	RejectedDetails   []string `json:"rejected_details,omitempty"`
	Tokens            int      `json:"tokens"`
	DurationS         float64  `json:"duration_s"`
}

type ObservedFinding struct {
	ID       string `json:"id,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Severity string `json:"severity,omitempty"`
	Path     string `json:"path,omitempty"`
	Message  string `json:"message"`
}

type RoleOutcome struct {
	Verdict  string            `json:"verdict"`
	Route    string            `json:"route,omitempty"`
	Findings []ObservedFinding `json:"findings,omitempty"`
	Summary  string            `json:"summary,omitempty"`
	Status   string            `json:"status,omitempty"`
	Error    string            `json:"error,omitempty"`
}

type TrialResult struct {
	CaseID     string            `json:"case_id"`
	Title      string            `json:"title,omitempty"`
	Role       Role              `json:"role"`
	Passed     bool              `json:"passed"`
	Recall     float64           `json:"recall"`
	Precision  float64           `json:"precision"`
	Failures   []string          `json:"failures,omitempty"`
	Outcome    RoleOutcome       `json:"outcome"`
	Trajectory TrajectoryMetrics `json:"trajectory"`
}

type SuiteSummary struct {
	Total            int           `json:"total"`
	Passed           int           `json:"passed"`
	Failed           int           `json:"failed"`
	MeanRecall       float64       `json:"mean_recall"`
	MeanPrecision    float64       `json:"mean_precision"`
	FirstAttemptRate float64       `json:"first_attempt_rate"`
	Results          []TrialResult `json:"results"`
}

type Grader interface {
	Grade(c EvalCase, out RoleOutcome, traj TrajectoryMetrics) TrialResult
}

type ContractGrader struct {
	AllowRetry bool
}

func (g ContractGrader) Grade(c EvalCase, out RoleOutcome, traj TrajectoryMetrics) TrialResult {
	res := TrialResult{
		CaseID:     c.ID,
		Title:      c.Title,
		Role:       c.Role,
		Outcome:    out,
		Trajectory: traj,
	}
	var failures []string

	if out.Error != "" {
		failures = append(failures, "role execution failed: "+out.Error)
	}
	if !g.AllowRetry {
		if traj.Rejections > 0 {
			failures = append(failures, fmt.Sprintf("attempt-1 finish-tool compliance failed (%d rejection(s)): %s",
				traj.Rejections, strings.Join(traj.RejectedDetails, "; ")))
		} else if !traj.FirstAttemptValid {
			failures = append(failures, "attempt-1 finish-tool compliance failed: finish tool was not accepted on attempt 1")
		}
	}
	if want := strings.TrimSpace(c.Expectation.ExpectedVerdict); want != "" && !strings.EqualFold(strings.TrimSpace(out.Verdict), want) {
		failures = append(failures, fmt.Sprintf("verdict mismatch: got %q, want %q", out.Verdict, want))
	}
	if want := strings.TrimSpace(c.Expectation.ExpectedRoute); want != "" && !strings.EqualFold(strings.TrimSpace(out.Route), want) {
		failures = append(failures, fmt.Sprintf("route mismatch: got %q, want %q", out.Route, want))
	}

	if len(c.Expectation.MustCatch) == 0 {
		res.Recall = 1.0
	} else {
		caught := 0
		for _, m := range c.Expectation.MustCatch {
			if slices.ContainsFunc(out.Findings, m.Matches) {
				caught++
			} else {
				failures = append(failures, fmt.Sprintf("missing must_catch (%s); got %s", m.String(), summarizeFindings(out.Findings)))
			}
		}
		res.Recall = float64(caught) / float64(len(c.Expectation.MustCatch))
	}

	falsePositives := 0
	for _, f := range out.Findings {
		matched := false
		for _, m := range c.Expectation.MustNotCatch {
			if m.Matches(f) {
				matched = true
				failures = append(failures, fmt.Sprintf("false positive matched must_not_catch (%s): %s", m.String(), formatFinding(f)))
			}
		}
		if matched {
			falsePositives++
		}
	}
	if len(out.Findings) == 0 {
		res.Precision = 1.0
	} else {
		res.Precision = float64(len(out.Findings)-falsePositives) / float64(len(out.Findings))
	}

	res.Failures = failures
	res.Passed = len(failures) == 0
	return res
}

func formatFinding(f ObservedFinding) string {
	var parts []string
	if f.Rule != "" {
		parts = append(parts, "rule="+f.Rule)
	}
	if f.Severity != "" {
		parts = append(parts, "severity="+f.Severity)
	}
	if f.Path != "" {
		parts = append(parts, "path="+f.Path)
	}
	if f.Message != "" {
		msg := strings.Join(strings.Fields(f.Message), " ")
		if len(msg) > 120 {
			msg = msg[:120] + "..."
		}
		parts = append(parts, "message="+msg)
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func summarizeFindings(fs []ObservedFinding) string {
	if len(fs) == 0 {
		return "0 findings"
	}
	items := make([]string, 0, min(len(fs), 4))
	for i := 0; i < len(fs) && i < 4; i++ {
		items = append(items, formatFinding(fs[i]))
	}
	if len(fs) > 4 {
		items = append(items, fmt.Sprintf("(+%d more)", len(fs)-4))
	}
	return strings.Join(items, "; ")
}
