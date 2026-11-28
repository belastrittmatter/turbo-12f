package eval

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

type CaptureInput struct {
	Home    record.Home
	Request string
	Lane    string
	Role    Role
	OutDir  string
	CaseID  string
	Expect  string
}

func Capture(in CaptureInput) (EvalCase, string, error) {
	if strings.TrimSpace(in.Home.Dir) == "" {
		return EvalCase{}, "", errors.New("capture: home directory is required")
	}
	if strings.TrimSpace(in.Request) == "" {
		return EvalCase{}, "", errors.New("capture: request id is required")
	}
	role, err := ParseRole(string(in.Role))
	if err != nil {
		return EvalCase{}, "", fmt.Errorf("capture: %w", err)
	}
	if strings.TrimSpace(in.Lane) == "" && role != RoleSpecJudge {
		return EvalCase{}, "", errors.New("capture: lane id is required")
	}
	if strings.TrimSpace(in.OutDir) == "" {
		return EvalCase{}, "", errors.New("capture: output directory is required")
	}
	if in.Expect != "" && in.Expect != "must-catch" && in.Expect != "must-not-catch" {
		return EvalCase{}, "", fmt.Errorf("capture: invalid expect %q (want must-catch or must-not-catch)", in.Expect)
	}

	reqDir := in.Home.RequestDir(in.Request)
	if info, err := os.Stat(reqDir); err != nil || !info.IsDir() {
		return EvalCase{}, "", fmt.Errorf("capture: request %s does not exist under %s", in.Request, in.Home.Dir)
	}
	if problems := in.Home.Verify(in.Request); len(problems) > 0 {
		return EvalCase{}, "", fmt.Errorf("capture: request %s failed integrity verification: %s", in.Request, strings.Join(problems, "; "))
	}

	events, err := in.Home.Events(in.Request)
	if err != nil {
		return EvalCase{}, "", fmt.Errorf("capture: read events for %s: %w", in.Request, err)
	}
	if len(events) == 0 {
		return EvalCase{}, "", fmt.Errorf("capture: request %s has no recorded events", in.Request)
	}
	reports, err := in.Home.Reports(in.Request)
	if err != nil {
		return EvalCase{}, "", fmt.Errorf("capture: read reports for %s: %w", in.Request, err)
	}
	rep, ok := latestMatchingReport(reports, role, in.Lane)
	if !ok {
		return EvalCase{}, "", fmt.Errorf("capture: no report found for role %s on request %s lane %q", role, in.Request, in.Lane)
	}
	if rep.Verdict == "" || rep.Verdict == record.Blocked {
		return EvalCase{}, "", fmt.Errorf("capture: target report for %s lane %q is incomplete (verdict=%q)", role, in.Lane, rep.Verdict)
	}
	if len(rep.Did) == 0 && len(rep.Done) == 0 && len(rep.Findings) == 0 && len(rep.Evidence) == 0 {
		return EvalCase{}, "", fmt.Errorf("capture: target report for %s lane %q has no artifacts", role, in.Lane)
	}

	laneSlug := sanitizeSlug(cmp.Or(in.Lane, rep.Lane, rep.Step, "request"))
	caseID := strings.TrimSpace(in.CaseID)
	if caseID == "" {
		caseID = sanitizeSlug(fmt.Sprintf("%s-%s-%s", in.Request, laneSlug, role))
	}

	c := EvalCase{
		ID:             caseID,
		Title:          fmt.Sprintf("Captured %s from %s/%s", role, in.Request, cmp.Or(in.Lane, rep.Step)),
		Role:           role,
		SourceIncident: fmt.Sprintf("captured request=%s lane=%s role=%s verdict=%s", in.Request, cmp.Or(in.Lane, rep.Step), role, rep.Verdict),
		TaskTitle:      taskTitleForLane(events, in.Lane),
	}

	populateCapturedContext(in.Home, in.Request, in.Lane, events, rep, &c)
	if role == RoleSpecJudge && c.Change == nil && strings.TrimSpace(c.Spec) == "" {
		return EvalCase{}, "", fmt.Errorf("capture: spec-judge request %s has no recoverable spec change", in.Request)
	}

	expectMode := in.Expect
	if expectMode == "" {
		if len(rep.Findings) > 0 || rep.Verdict == record.Fail || string(rep.Verdict) == string(codereview.ChangesRequested) {
			expectMode = "must-catch"
		} else {
			expectMode = "must-not-catch"
		}
	}
	c.Expectation = buildCapturedExpectation(role, rep, events, in.Lane, expectMode)

	sanitized := RedactCase(c)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(sanitized); err != nil {
		return EvalCase{}, "", fmt.Errorf("capture: encode fixture: %w", err)
	}
	raw := buf.Bytes()
	if err := os.MkdirAll(in.OutDir, 0o755); err != nil {
		return EvalCase{}, "", fmt.Errorf("capture: create output dir: %w", err)
	}
	outPath := filepath.Join(in.OutDir, caseID+".json")
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		return EvalCase{}, "", fmt.Errorf("capture: write fixture: %w", err)
	}
	return sanitized, outPath, nil
}

func latestMatchingReport(reports []record.RoleReport, role Role, lane string) (record.RoleReport, bool) {
	var best record.RoleReport
	found := false
	for _, r := range reports {
		if !reportMatchesRole(r, role) {
			continue
		}
		if !reportMatchesLane(r, role, lane) {
			continue
		}
		if !found || !r.Ended.Before(best.Ended) {
			best = r
			found = true
		}
	}
	return best, found
}

func reportMatchesRole(r record.RoleReport, role Role) bool {
	if r.Role == string(role) {
		return true
	}
	if role == RoleSpecJudge && (r.Step == "spec-judge" || strings.HasPrefix(r.Step, "spec-gate")) {
		return true
	}
	return false
}

func reportMatchesLane(r record.RoleReport, role Role, lane string) bool {
	if role == RoleSpecJudge && (lane == "" || lane == "spec-gate" || lane == "spec-judge") && r.Lane == "" {
		return true
	}
	return r.Lane == lane
}

func taskTitleForLane(events []record.Event, lane string) string {
	for _, e := range events {
		if e.Type == orchestrator.EvTaskAdded && e.Lane == lane {
			if title, _ := e.Detail["title"].(string); title != "" {
				return title
			}
		}
	}
	return ""
}

func populateCapturedContext(h record.Home, req, lane string, events []record.Event, rep record.RoleReport, c *EvalCase) {
	repo, changeID, commit, hasSpec := findSpecCoordinates(events)
	var ch *spec.Change
	if hasSpec && repo != "" && changeID != "" {
		if loaded, err := loadChangeAt(repo, commit, changeID); err == nil {
			ch = &loaded
			c.Change = ch
		}
	}

	var task strategist.Task
	foundTask := false
	for _, e := range events {
		if e.Type == orchestrator.EvTaskAdded && e.Lane == lane {
			task = taskFromDetail(lane, e.Detail)
			foundTask = true
		}
		if e.Type == record.EvStepDone && e.Lane == lane && e.Step == orchestrator.Analyze {
			path, _ := e.Detail["plan"].(string)
			sum, _ := e.Detail["plan_sha256"].(string)
			if path != "" {
				if raw, err := h.ReadBlob(req, record.Ref{Path: path, SHA256: sum}); err == nil {
					var plan analyzer.Plan
					if json.Unmarshal(raw, &plan) == nil {
						c.Plan = &plan
						c.RiskTags = append([]string(nil), plan.RiskTags...)
						for _, f := range plan.Files {
							c.PlanFiles = append(c.PlanFiles, codereview.PlanFile{Path: f.Path, Why: f.Why})
						}
						for _, m := range plan.Criteria {
							if m.Test != "" {
								c.PlanTests = append(c.PlanTests, m.Test)
							}
						}
					}
				}
			}
		}
	}

	if foundTask {
		reqText := map[string]string{}
		if ch != nil {
			for _, loc := range ch.Requirements() {
				reqText[loc.Requirement.ID] = loc.Requirement.Text
			}
		}
		for _, cid := range task.Criteria {
			if txt := reqText[cid]; txt != "" {
				c.Criteria = append(c.Criteria, cid+": "+txt)
			} else {
				c.Criteria = append(c.Criteria, cid)
			}
		}
	}

	if len(rep.Findings) > 0 && c.Role == RoleStrategist {
		c.Findings = append([]record.Finding(nil), rep.Findings...)
	}

	for _, e := range events {
		if e.Type == orchestrator.EvSendBack && e.Lane == lane && e.Detail["hash"] != nil {
			if c.Role == RoleStrategist {
				if resume, _ := e.Detail["resume"].(string); resume != "" {
					c.Earlier = append(c.Earlier, resume)
				}
			}
		}
	}

	baseRef, headRef := commitRangeForLane(events, lane, commit)
	if repo != "" && baseRef != "" && headRef != "" && gitio.Exec.IsRepo(repo) {
		if namesOut, err := gitio.Run(repo, "diff", "--name-only", baseRef+".."+headRef); err == nil {
			var changed []string
			for line := range strings.SplitSeq(strings.TrimSpace(namesOut), "\n") {
				if p := strings.TrimSpace(line); p != "" {
					changed = append(changed, p)
				}
			}
			if len(changed) > 0 {
				c.BaseFiles = map[string]string{}
				c.Files = map[string]string{}
				for _, p := range changed {
					if data, err := gitio.Exec.FileAt(repo, baseRef, p); err == nil && data != nil {
						c.BaseFiles[p] = string(data)
					}
					if data, err := gitio.Exec.FileAt(repo, headRef, p); err == nil && data != nil {
						c.Files[p] = string(data)
					}
				}
				if diff, err := gitio.Run(repo, "diff", baseRef+".."+headRef); err == nil {
					c.Diff = diff
				}
			}
		}
	}

	for _, ref := range rep.Evidence {
		if len(c.Files) == 0 && strings.HasSuffix(ref.Path, ".diff") {
			if raw, err := h.ReadBlob(req, ref); err == nil {
				c.Diff = string(raw)
			}
		}
	}
	if len(c.Prior) == 0 && c.Role == RoleCodeReview {
		c.Prior = append(c.Prior, previousBlockingFindings(h, req, lane, rep)...)
	}
}

func previousBlockingFindings(h record.Home, req, lane string, current record.RoleReport) []record.Finding {
	reports, err := h.Reports(req)
	if err != nil {
		return nil
	}
	for i := len(reports) - 1; i >= 0; i-- {
		r := reports[i]
		if r.Role == "code-review" && r.Lane == lane && r.Verdict == record.Fail && r.Ended.Before(current.Ended) {
			return r.Findings
		}
	}
	return nil
}

func commitRangeForLane(events []record.Event, lane, fallbackBase string) (base, head string) {
	base = fallbackBase
	for _, e := range events {
		if e.Lane != lane {
			continue
		}
		if e.Type == record.EvStepDone && e.Step == orchestrator.Engineer {
			if b, _ := e.Detail["base"].(string); b != "" {
				base = b
			}
			if cand, _ := e.Detail["candidate"].(string); cand != "" {
				head = cand
			}
		}
		if e.Type == record.EvMerged {
			if prev, _ := e.Detail["previous"].(string); prev != "" && base == "" {
				base = prev
			}
			if c, _ := e.Detail["commit"].(string); c != "" {
				head = c
			}
		}
	}
	return base, head
}

func buildCapturedExpectation(role Role, rep record.RoleReport, events []record.Event, lane, mode string) Expectation {
	exp := Expectation{
		ExpectedVerdict: expectedOutcomeVerdict(role, rep.Verdict, mode),
	}
	if role == RoleStrategist {
		exp.ExpectedVerdict = string(record.Pass)
		exp.ExpectedRoute = inferStrategistRoute(rep, events, lane)
	}
	switch mode {
	case "must-catch":
		for _, f := range rep.Findings {
			exp.MustCatch = append(exp.MustCatch, FindingMatcher{
				Rule:     Redact(f.Rule),
				Severity: Redact(f.Severity),
				Path:     Redact(f.Path),
				Message:  firstLineSnippet(Redact(f.Message), 80),
			})
		}
		if role == RoleStrategist && exp.ExpectedRoute != "" && len(exp.MustCatch) == 0 {
			exp.MustCatch = append(exp.MustCatch, FindingMatcher{Rule: exp.ExpectedRoute})
		}
	case "must-not-catch":
		for _, f := range rep.Findings {
			exp.MustNotCatch = append(exp.MustNotCatch, FindingMatcher{
				Rule:    Redact(f.Rule),
				Path:    Redact(f.Path),
				Message: firstLineSnippet(Redact(f.Message), 80),
			})
		}
	}
	return exp
}

func expectedOutcomeVerdict(role Role, v record.Verdict, mode string) string {
	if role == RoleDeslop || role == RoleStrategist {
		return string(record.Pass)
	}
	if mode == "must-not-catch" {
		if role == RoleCodeReview {
			return string(codereview.Approve)
		}
		return string(record.Pass)
	}
	if role == RoleCodeReview {
		if v == record.Fail || string(v) == string(codereview.ChangesRequested) {
			return string(codereview.ChangesRequested)
		}
		return string(codereview.Approve)
	}
	if v != "" {
		return string(v)
	}
	return string(record.Pass)
}

func inferStrategistRoute(rep record.RoleReport, events []record.Event, lane string) string {
	for _, line := range rep.Done {
		if strings.Contains(line, strategist.ToAnalyzer) {
			return strategist.ToAnalyzer
		}
		if strings.Contains(line, strategist.ToEngineer) {
			return strategist.ToEngineer
		}
	}
	if strings.Contains(rep.Next, "Analyzer") || strings.Contains(rep.Next, strategist.ToAnalyzer) {
		return strategist.ToAnalyzer
	}
	if strings.Contains(rep.Next, "Engineer") || strings.Contains(rep.Next, strategist.ToEngineer) {
		return strategist.ToEngineer
	}
	for _, e := range events {
		if e.Type == orchestrator.EvSendBack && e.Lane == lane {
			if to, _ := e.Detail["to"].(string); to == orchestrator.Analyze {
				return strategist.ToAnalyzer
			}
			if to, _ := e.Detail["to"].(string); to == orchestrator.Engineer {
				return strategist.ToEngineer
			}
		}
	}
	return strategist.ToAnalyzer
}

func firstLineSnippet(s string, maxLen int) string {
	line := strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	if len(line) > maxLen {
		return line[:maxLen]
	}
	return line
}

func sanitizeSlug(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "fixture"
	}
	return out
}
