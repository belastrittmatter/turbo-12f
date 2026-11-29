package eval

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/roles/redteam"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

var ErrEmptySuite = errors.New("eval: no cases matched filter")

type RunConfig struct {
	// DB is the database a trial's request is recorded in. A trial uses a request of its own and removes it
	// when the trial ends; nil fails every trial with db.ErrNoDatabaseURL.
	DB       *db.Client
	Harness  string
	Model    string
	Thinking string
	Timeout  time.Duration
	MaxTurns int
	Session  func(omprpc.Spec) omprpc.Outcome
	Grader   Grader
	CageExec func(string) (string, error)
	Exec     func(runner.Spec) (runner.Observation, error)
}

func FilterCases(cases []EvalCase, roles []Role, ids []string) ([]EvalCase, error) {
	roleSet := make(map[Role]bool, len(roles))
	for _, r := range roles {
		parsed, err := ParseRole(string(r))
		if err != nil {
			return nil, err
		}
		roleSet[parsed] = true
	}
	idSet := make(map[string]bool, len(ids))
	for _, id := range ids {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			idSet[trimmed] = true
		}
	}
	var out []EvalCase
	for _, c := range cases {
		if len(roleSet) > 0 && !roleSet[c.Role] {
			continue
		}
		if len(idSet) > 0 && !idSet[c.ID] {
			continue
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w (roles=%v ids=%v)", ErrEmptySuite, roles, ids)
	}
	return out, nil
}

func RunSuite(cases []EvalCase, cfg RunConfig) (SuiteSummary, error) {
	if len(cases) == 0 {
		return SuiteSummary{}, ErrEmptySuite
	}
	results := make([]TrialResult, 0, len(cases))
	var sumRecall, sumPrecision float64
	var passed, firstAttempt int
	for _, c := range cases {
		tr := RunCase(c, cfg)
		results = append(results, tr)
		if tr.Passed {
			passed++
		}
		if tr.Trajectory.FirstAttemptValid {
			firstAttempt++
		}
		sumRecall += tr.Recall
		sumPrecision += tr.Precision
	}
	n := float64(len(results))
	return SuiteSummary{
		Total:            len(results),
		Passed:           passed,
		Failed:           len(results) - passed,
		MeanRecall:       sumRecall / n,
		MeanPrecision:    sumPrecision / n,
		FirstAttemptRate: float64(firstAttempt) / n,
		Results:          results,
	}, nil
}

type sessionTracker struct {
	mu              sync.Mutex
	attempts        int
	rejections      int
	rejectedDetails []string
	toolCalls       []string
	tokens          int
	accepted        bool
	capturedExpects []string
}

func (t *sessionTracker) wrapSession(inner func(omprpc.Spec) omprpc.Outcome, role Role) func(omprpc.Spec) omprpc.Outcome {
	if inner == nil {
		return nil
	}
	return func(sp omprpc.Spec) omprpc.Outcome {
		origOnCall := sp.OnCall
		if origOnCall != nil {
			sp.OnCall = func(name string, args map[string]any) (bool, string, bool) {
				t.mu.Lock()
				t.attempts++
				t.toolCalls = append(t.toolCalls, name)
				t.mu.Unlock()
				ok, msg, final := origOnCall(name, args)
				t.mu.Lock()
				if !ok {
					t.rejections++
					t.rejectedDetails = append(t.rejectedDetails, fmt.Sprintf("attempt %d (%s): %s", t.attempts, name, msg))
				} else {
					t.accepted = true
					if role == RoleRedTeam && name == redteam.AttackerTool {
						t.capturedExpects = extractRedTeamExpects(args)
					}
				}
				t.mu.Unlock()
				return ok, msg, final
			}
		}
		out := inner(sp)
		t.mu.Lock()
		defer t.mu.Unlock()
		if len(out.ToolCalls) > 0 {
			names := make([]string, 0, len(out.ToolCalls))
			for _, tc := range out.ToolCalls {
				names = append(names, tc.Name)
			}
			t.toolCalls = names
		}
		for _, u := range out.Usage {
			t.tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
		}
		if out.Status != omprpc.StatusAccepted {
			t.accepted = false
		}
		return out
	}
}

func extractRedTeamExpects(args map[string]any) []string {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil
	}
	var payload struct {
		Findings []struct {
			Expect string `json:"expect"`
		} `json:"findings"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	expects := make([]string, len(payload.Findings))
	for i, f := range payload.Findings {
		expects[i] = f.Expect
	}
	return expects
}

func RunCase(c EvalCase, cfg RunConfig) TrialResult {
	started := time.Now()
	grader := cfg.Grader
	if grader == nil {
		grader = ContractGrader{}
	}
	if _, err := ParseRole(string(c.Role)); err != nil {
		return grader.Grade(c, RoleOutcome{Error: err.Error()}, TrajectoryMetrics{DurationS: time.Since(started).Seconds()})
	}

	homeRoot, err := os.MkdirTemp("", "t12-eval-home-")
	if err != nil {
		return grader.Grade(c, RoleOutcome{Error: err.Error()}, TrajectoryMetrics{DurationS: time.Since(started).Seconds()})
	}
	defer os.RemoveAll(homeRoot)
	home, err := record.Open(cfg.DB, homeRoot)
	if err != nil {
		return grader.Grade(c, RoleOutcome{Error: err.Error()}, TrajectoryMetrics{DurationS: time.Since(started).Seconds()})
	}
	reqID := trialRequestID()
	defer purgeTrial(home, reqID)
	if _, err := home.Create(reqID, map[string]any{"title": cmp.Or(c.Title, c.ID)}); err != nil {
		return grader.Grade(c, RoleOutcome{Error: err.Error()}, TrajectoryMetrics{DurationS: time.Since(started).Seconds()})
	}

	worktree, err := os.MkdirTemp("", "t12-eval-repo-")
	if err != nil {
		return grader.Grade(c, RoleOutcome{Error: err.Error()}, TrajectoryMetrics{DurationS: time.Since(started).Seconds()})
	}
	defer os.RemoveAll(worktree)
	worktree, err = filepath.EvalSymlinks(worktree)
	if err != nil {
		return grader.Grade(c, RoleOutcome{Error: err.Error()}, TrajectoryMetrics{DurationS: time.Since(started).Seconds()})
	}
	baseCommit, err := setupEvalRepo(worktree, c)
	if err != nil {
		return grader.Grade(c, RoleOutcome{Error: err.Error()}, TrajectoryMetrics{DurationS: time.Since(started).Seconds()})
	}

	harness, model, thinking := resolveRunModel(cfg)
	tracker := &sessionTracker{}
	wrappedSession := tracker.wrapSession(cfg.Session, c.Role)

	ro := readonlysession.Options{
		Harness:    harness,
		Model:      model,
		Thinking:   thinking,
		MaxTurns:   cfg.MaxTurns,
		Timeout:    cfg.Timeout,
		Session:    wrappedSession,
		NoCommands: true,
		BunBin:     "/usr/bin/bun",
		RealHome:   homeRoot,
	}
	if cfg.Session == nil {
		ro.RealHome = ""
		ro.BunBin = ""
	}

	out := executeRoleCase(home, reqID, worktree, baseCommit, c, cfg, ro, tracker)
	traj := collectTrajectory(home, reqID, c.Role, tracker, cfg.Session != nil, time.Since(started), out.Error == "")
	return grader.Grade(c, out, traj)
}

// trialRequestID is a request id no other trial or conversation has.
func trialRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return "r-eval-" + hex.EncodeToString(b[:])
}

// purgeTrial removes everything a trial recorded under its request: the conversation, its event log, files, role
// reports, decisions and role-context state. Best effort: a trial's result does not depend on it.
func purgeTrial(h record.Home, req string) {
	ctx := context.Background()
	_ = h.DB.PurgeEvents(ctx, record.RequestStream(req))
	_, _ = h.DB.Batch(ctx,
		db.Idem(`DELETE FROM files WHERE scope = $1`, record.RequestScope(req)),
		db.Idem(`DELETE FROM role_reports WHERE request_id = $1`, req),
		db.Idem(`DELETE FROM decisions WHERE scope = $1`, req),
		db.Idem(`DELETE FROM documents WHERE kind = 'context-state' AND key = $1`, req),
		db.Idem(`DELETE FROM conversations WHERE request_id = $1`, req))
}

func resolveRunModel(cfg RunConfig) (harness, model, thinking string) {
	if cfg.Session != nil {
		harness = cmp.Or(strings.TrimSpace(cfg.Harness), rolecontext.HarnessOmp)
		return harness, cfg.Model, cfg.Thinking
	}
	if strings.TrimSpace(cfg.Harness) != "" {
		rm := project.NormalizeRoleModel(project.RoleModel{
			Harness:  strings.TrimSpace(cfg.Harness),
			Model:    strings.TrimSpace(cfg.Model),
			Thinking: strings.TrimSpace(cfg.Thinking),
		})
		return rm.Harness, rm.Model, rm.Thinking
	}
	rm := project.HostRoleModel()
	if strings.TrimSpace(cfg.Model) != "" {
		rm.Model = strings.TrimSpace(cfg.Model)
	}
	if strings.TrimSpace(cfg.Thinking) != "" {
		rm.Thinking = strings.TrimSpace(cfg.Thinking)
	}
	rm = project.NormalizeRoleModel(rm)
	return rm.Harness, rm.Model, rm.Thinking
}

func executeRoleCase(
	home record.Home,
	reqID, worktree, baseCommit string,
	c EvalCase,
	cfg RunConfig,
	ro readonlysession.Options,
	tracker *sessionTracker,
) RoleOutcome {
	const laneID = "t1"
	switch c.Role {
	case RoleCodeReview:
		if len(c.Prior) > 0 {
			seed := record.RoleReport{
				Role:     "code-review",
				Request:  reqID,
				Lane:     laneID,
				Step:     "code-review",
				Verdict:  record.Fail,
				Did:      []string{"Prior review found blocking issues"},
				Next:     "Engineer fixes prior findings",
				Findings: c.Prior,
				Started:  time.Now(),
				Ended:    time.Now(),
			}
			if _, err := home.WriteReport(seed); err != nil {
				return RoleOutcome{Error: err.Error()}
			}
		}
		planFiles := slices.Clone(c.PlanFiles)
		planTests := slices.Clone(c.PlanTests)
		if len(planFiles) == 0 && c.Plan != nil {
			for _, f := range c.Plan.Files {
				planFiles = append(planFiles, codereview.PlanFile{Path: f.Path, Why: f.Why})
			}
		}
		if len(planTests) == 0 && c.Plan != nil {
			for _, m := range c.Plan.Criteria {
				planTests = append(planTests, m.Test)
			}
		}
		res, err := codereview.Run(codereview.Input{
			Home:       home,
			Request:    reqID,
			Lane:       laneID,
			Worktree:   worktree,
			Base:       baseCommit,
			Title:      cmp.Or(c.TaskTitle, c.Title),
			Criteria:   c.Criteria,
			ScopeNotes: c.ScopeNotes,
			PlanFiles:  planFiles,
			PlanTests:  planTests,
			Static:     c.Static,
		}, codereview.Options{
			Harness:    ro.Harness,
			Model:      ro.Model,
			Thinking:   ro.Thinking,
			MaxTurns:   ro.MaxTurns,
			Timeout:    ro.Timeout,
			RealHome:   ro.RealHome,
			BunBin:     ro.BunBin,
			Session:    ro.Session,
			NoCommands: ro.NoCommands,
		})
		if err != nil {
			return RoleOutcome{Verdict: recordVerdict(res.Status), Status: res.Status, Error: err.Error()}
		}
		findings := make([]ObservedFinding, 0, len(res.Findings))
		for _, f := range res.Findings {
			findings = append(findings, ObservedFinding{
				ID:       f.ID,
				Rule:     f.Rule,
				Severity: f.Severity,
				Path:     f.Path,
				Message:  f.Message(),
			})
		}
		return RoleOutcome{Verdict: string(res.Verdict), Status: res.Status, Findings: findings}

	case RoleSpecJudge:
		change, err := evalChange(c)
		if err != nil {
			return RoleOutcome{Error: err.Error()}
		}
		res, err := rolecontext.JudgeChange(home, reqID, change, c.Living, rolecontext.Options{
			Harness:    ro.Harness,
			Model:      ro.Model,
			Thinking:   ro.Thinking,
			Timeout:    ro.Timeout,
			ModelTurns: ro.MaxTurns,
			RealHome:   ro.RealHome,
			BunBin:     ro.BunBin,
			Session:    ro.Session,
		})
		if err != nil {
			return RoleOutcome{Verdict: string(record.Blocked), Status: res.Outcome.Status, Error: err.Error()}
		}
		verdict := string(record.Pass)
		if !res.Passed {
			verdict = string(record.Fail)
		}
		findings := make([]ObservedFinding, 0, len(res.Findings))
		for i, msg := range res.Findings {
			findings = append(findings, ObservedFinding{
				ID:       fmt.Sprintf("spec-judge-%d", i+1),
				Rule:     specJudgeRule(msg),
				Severity: record.Blocking,
				Message:  msg,
			})
		}
		return RoleOutcome{Verdict: verdict, Status: res.Outcome.Status, Findings: findings}

	case RoleDeslop:
		res, err := deslop.Run(deslop.Input{
			Home:     home,
			Request:  reqID,
			Lane:     laneID,
			Worktree: worktree,
			Base:     baseCommit,
			Stack:    cmp.Or(c.Stack, "typescript"),
			Agent:    &ro,
		})
		if err != nil {
			return RoleOutcome{Error: err.Error()}
		}
		if res.AgentRan && res.AgentStatus != omprpc.StatusAccepted {
			return RoleOutcome{
				Verdict:  string(res.Verdict),
				Status:   res.AgentStatus,
				Error:    fmt.Sprintf("deslop agent ended %s: %s", res.AgentStatus, res.AgentDetail),
				Findings: recordFindingsToObserved(res.Findings),
			}
		}
		return RoleOutcome{
			Verdict:  string(res.Verdict),
			Status:   res.AgentStatus,
			Findings: recordFindingsToObserved(res.Findings),
		}

	case RoleStrategist:
		rules, err := strategist.BaseRules()
		if err != nil {
			return RoleOutcome{Error: err.Error()}
		}
		if len(c.Rules) > 0 {
			if rules, err = rules.WithProject(c.Rules); err != nil {
				return RoleOutcome{Error: err.Error()}
			}
		}
		d, err := strategist.Decide(strategist.AgentInput{
			Home:      home,
			Request:   reqID,
			Lane:      laneID,
			Worktree:  worktree,
			TaskTitle: cmp.Or(c.TaskTitle, c.Title),
			Step:      cmp.Or(c.Step, "code-review"),
			Findings:  c.Findings,
			Repeat:    c.Repeat,
			Earlier:   c.Earlier,
			Rules:     rules,
			Agent:     ro,
		})
		if err != nil {
			return RoleOutcome{Verdict: string(record.Blocked), Error: err.Error()}
		}
		return RoleOutcome{
			Verdict: string(record.Pass),
			Route:   d.Route,
			Summary: d.Guidance,
			Findings: []ObservedFinding{{
				Rule:    d.Route,
				Message: strings.TrimSpace(d.Guidance + "\n" + d.Reason),
			}},
		}

	case RoleRedTeam:
		serve := slices.Clone(c.Serve)
		if len(serve) == 0 {
			serve = []string{"sh", "-c", "true"}
		}
		serveURL := cmp.Or(c.ServeURL, "http://127.0.0.1:8787")
		riskTags := slices.Clone(c.RiskTags)
		if len(riskTags) == 0 {
			riskTags = []string{"auth", "input", "data"}
		}
		cageExec := cfg.CageExec
		if cageExec == nil {
			cageExec = func(string) (string, error) { return "", nil }
		}
		execFn := cfg.Exec
		if execFn == nil {
			execFn = offlineRedTeamExec(tracker)
		}
		res, err := redteam.Run(redteam.Input{
			Home:         home,
			Request:      reqID,
			Lane:         laneID,
			Worktree:     worktree,
			Base:         baseCommit,
			Serve:        serve,
			ServeURL:     serveURL,
			RiskTags:     riskTags,
			Criteria:     c.Criteria,
			Agent:        &ro,
			CageExec:     cageExec,
			Exec:         execFn,
			SkipScanners: true,
		})
		if err != nil {
			return RoleOutcome{Error: err.Error()}
		}
		var errMsg string
		if res.Verdict == record.Blocked {
			errMsg = "redteam session blocked"
		}
		return RoleOutcome{
			Verdict:  string(res.Verdict),
			Error:    errMsg,
			Findings: recordFindingsToObserved(res.Findings),
		}

	default:
		return RoleOutcome{Error: fmt.Sprintf("unsupported role %q", c.Role)}
	}
}

func offlineRedTeamExec(tracker *sessionTracker) func(runner.Spec) (runner.Observation, error) {
	return func(s runner.Spec) (runner.Observation, error) {
		script := ""
		if len(s.Argv) >= 3 {
			script = s.Argv[2]
		}
		if !strings.Contains(script, "t12-recipe-0") {
			return runner.Observation{}, nil
		}
		tracker.mu.Lock()
		expects := slices.Clone(tracker.capturedExpects)
		tracker.mu.Unlock()
		var out strings.Builder
		for i, exp := range expects {
			fmt.Fprintf(&out, "=== t12-recipe-%d\n%s\n=== t12-recipe-end-%d\n", i, exp, i)
		}
		return runner.Observation{Stdout: out.String()}, nil
	}
}

func recordVerdict(status string) string {
	if status == "" {
		return ""
	}
	return string(record.Blocked)
}

func specJudgeRule(msg string) string {
	if _, after, ok := strings.Cut(msg, " is not "); ok {
		if ch, _, ok := strings.Cut(after, ":"); ok {
			return "spec-gate:" + strings.TrimSpace(ch)
		}
	}
	return "spec-gate"
}

func recordFindingsToObserved(fs []record.Finding) []ObservedFinding {
	out := make([]ObservedFinding, 0, len(fs))
	for _, f := range fs {
		out = append(out, ObservedFinding{
			ID:       f.ID,
			Rule:     f.Rule,
			Severity: f.Severity,
			Path:     f.Path,
			Message:  f.Message,
		})
	}
	return out
}

func collectTrajectory(home record.Home, reqID string, role Role, tracker *sessionTracker, hasInjectedSession bool, elapsed time.Duration, ok bool) TrajectoryMetrics {
	tracker.mu.Lock()
	attempts := tracker.attempts
	rejections := tracker.rejections
	rejectedDetails := slices.Clone(tracker.rejectedDetails)
	toolCalls := slices.Clone(tracker.toolCalls)
	tokens := tracker.tokens
	accepted := tracker.accepted
	tracker.mu.Unlock()

	if !hasInjectedSession {
		if sessions, err := home.Sessions(reqID); err == nil && len(sessions) > 0 {
			last := sessions[len(sessions)-1]
			if rawTools, exists := last.Detail["tools"].([]any); exists {
				finishTool := finishToolForRole(role)
				toolCalls = nil
				attempts, rejections = 0, 0
				for _, rt := range rawTools {
					m, _ := rt.(map[string]any)
					name, _ := m["name"].(string)
					failed, _ := m["failed"].(bool)
					toolCalls = append(toolCalls, name)
					if name == finishTool || name == "finish" {
						attempts++
						if failed {
							rejections++
							rejectedDetails = append(rejectedDetails, fmt.Sprintf("attempt %d (%s): tool call rejected", attempts, name))
						}
					}
				}
			}
			if status, _ := last.Detail["status"].(string); status == omprpc.StatusAccepted {
				accepted = true
			}
		}
		if tokens == 0 {
			if reports, err := home.Reports(reqID); err == nil && len(reports) > 0 {
				tokens = reports[len(reports)-1].Cost.Tokens
			}
		}
	}

	return TrajectoryMetrics{
		Attempts:          attempts,
		Rejections:        rejections,
		FirstAttemptValid: ok && accepted && rejections == 0 && attempts > 0,
		ToolCalls:         toolCalls,
		RejectedDetails:   rejectedDetails,
		Tokens:            tokens,
		DurationS:         elapsed.Seconds(),
	}
}

func finishToolForRole(role Role) string {
	switch role {
	case RoleCodeReview:
		return codereview.ToolName
	case RoleSpecJudge:
		return rolecontext.JudgeToolName
	case RoleDeslop:
		return deslop.AgentTool
	case RoleStrategist:
		return strategist.AgentTool
	case RoleRedTeam:
		return redteam.AttackerTool
	default:
		return ""
	}
}

func evalChange(c EvalCase) (spec.Change, error) {
	if c.Change != nil {
		return *c.Change, nil
	}
	raw := strings.TrimSpace(c.Spec)
	if raw == "" {
		return spec.Change{}, errors.New("spec-judge eval case needs change or spec")
	}
	if strings.HasPrefix(raw, "{") {
		var ch spec.Change
		if err := json.Unmarshal([]byte(raw), &ch); err != nil {
			return spec.Change{}, fmt.Errorf("decode eval spec JSON: %w", err)
		}
		return ch, nil
	}
	return spec.Change{
		ID:    cmp.Or(c.ID, "eval-change"),
		Title: cmp.Or(c.Title, c.ID),
		Why:   "Evaluation specification",
		Capabilities: []spec.Capability{{
			Name:  "eval",
			Story: "As a user, I want the change verified, so that requirements are clear.",
			Requirements: []spec.Requirement{{
				ID:       "EVAL-REQ-001",
				Title:    c.Title,
				Text:     raw,
				Priority: spec.Must,
				Source:   spec.Said,
			}},
		}},
		Glossary: []spec.Term{{Term: "item", Meaning: "evaluated item"}},
	}, nil
}

func setupEvalRepo(dir string, c EvalCase) (string, error) {
	if err := runGit(dir, "init", "-q", "-b", "main"); err != nil {
		return "", err
	}
	if len(c.BaseFiles) > 0 {
		if err := writeRepoFiles(dir, c.BaseFiles); err != nil {
			return "", err
		}
		if err := runGit(dir, "add", "-A"); err != nil {
			return "", err
		}
		if err := runGit(dir, "commit", "-q", "-m", "base"); err != nil {
			return "", err
		}
	} else {
		if err := runGit(dir, "commit", "-q", "--allow-empty", "-m", "base"); err != nil {
			return "", err
		}
	}
	base, err := gitRevParse(dir, "HEAD")
	if err != nil {
		return "", err
	}
	hasSrc := anySrcPath(c.BaseFiles) || anySrcPath(c.Files)
	if len(c.Files) > 0 {
		if err := writeRepoFiles(dir, c.Files); err != nil {
			return "", err
		}
	} else if strings.TrimSpace(c.Diff) != "" {
		patchFile := filepath.Join(dir, ".eval.patch")
		if err := os.WriteFile(patchFile, []byte(c.Diff), 0o600); err != nil {
			return "", err
		}
		err := runGit(dir, "apply", "--whitespace=nowarn", patchFile)
		_ = os.Remove(patchFile)
		if err != nil {
			return "", fmt.Errorf("apply case diff: %w", err)
		}
	}
	if c.Role == RoleRedTeam && len(c.Routes) > 0 && !hasSrc {
		if err := writeRepoFiles(dir, map[string]string{"src/eval-routes.ts": synthRoutesFile(c.Routes)}); err != nil {
			return "", err
		}
	}
	statusOut, err := gitStatusPorcelain(dir)
	if err != nil {
		return "", err
	}
	if statusOut != "" {
		if err := runGit(dir, "add", "-A"); err != nil {
			return "", err
		}
		if err := runGit(dir, "commit", "-q", "-m", "candidate"); err != nil {
			return "", err
		}
	}
	return base, nil
}

func anySrcPath(files map[string]string) bool {
	for p := range files {
		if strings.HasPrefix(filepath.ToSlash(p), "src/") {
			return true
		}
	}
	return false
}

func synthRoutesFile(routes []string) string {
	var b strings.Builder
	b.WriteString("const app = { get: (_p: string, _h: unknown) => {}, post: (_p: string, _h: unknown) => {}, put: (_p: string, _h: unknown) => {}, patch: (_p: string, _h: unknown) => {}, delete: (_p: string, _h: unknown) => {} };\n")
	for _, r := range routes {
		parts := strings.Fields(r)
		if len(parts) >= 2 {
			method := strings.ToLower(parts[0])
			switch method {
			case "get", "post", "put", "patch", "delete":
				fmt.Fprintf(&b, "app.%s('%s', () => {});\n", method, parts[1])
			}
		}
	}
	return b.String()
}

func writeRepoFiles(dir string, files map[string]string) error {
	for rel, content := range files {
		clean := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("eval case file %q leaves repo", rel)
		}
		full := filepath.Join(dir, clean)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=eval",
		"GIT_AUTHOR_EMAIL=eval@localhost",
		"GIT_COMMITTER_NAME=eval",
		"GIT_COMMITTER_EMAIL=eval@localhost",
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=commit.gpgsign",
		"GIT_CONFIG_VALUE_0=false",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func gitRevParse(dir, rev string) (string, error) {
	cmd := exec.Command("git", "rev-parse", rev)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git rev-parse %s: %w: %s", rev, err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func gitStatusPorcelain(dir string) (string, error) {
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git status: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

var (
	reqIDInPromptRe = regexp.MustCompile(`(?m)^([A-Z0-9-]+):`)
	dsB6HitIDRe     = regexp.MustCompile(`"id":"(ds-ds-b6-test-literal-[0-9a-f]+)"`)
)

func OfflineSession(cases []EvalCase) func(omprpc.Spec) omprpc.Outcome {
	byID := make(map[string]EvalCase, len(cases))
	for _, c := range cases {
		byID[c.ID] = c
	}
	return func(sp omprpc.Spec) omprpc.Outcome {
		for _, c := range cases {
			if offlineMatchesPrompt(c, sp.Prompt) {
				return runOfflineCase(c, sp)
			}
		}
		if len(cases) == 1 {
			return runOfflineCase(cases[0], sp)
		}
		return omprpc.Outcome{Status: omprpc.StatusNoCall, Detail: "no offline fixture matched prompt"}
	}
}

func offlineMatchesPrompt(c EvalCase, prompt string) bool {
	if c.Role == RoleSpecJudge && strings.Contains(prompt, rolecontext.JudgeToolName) {
		ch, err := evalChange(c)
		if err != nil {
			return false
		}
		reqs := ch.Requirements()
		if len(reqs) == 0 {
			return false
		}
		for _, l := range reqs {
			if !strings.Contains(prompt, l.Requirement.ID) || !strings.Contains(prompt, l.Requirement.Text) {
				return false
			}
		}
		return true
	}
	switch c.Role {
	case RoleCodeReview:
		if !strings.Contains(prompt, "code_review") && !strings.Contains(prompt, `"rule_packs"`) {
			return false
		}
		for p := range c.Files {
			if strings.Contains(prompt, p) {
				return true
			}
		}
	case RoleDeslop:
		if !strings.Contains(prompt, "script_hits") {
			return false
		}
		for p := range c.Files {
			if strings.Contains(prompt, p) {
				return true
			}
		}
	case RoleRedTeam:
		if !strings.Contains(prompt, "risk_tags") {
			return false
		}
		for _, cr := range c.Criteria {
			if strings.Contains(prompt, cr) {
				return true
			}
		}
		if len(c.Criteria) == 0 {
			return true
		}
	case RoleStrategist:
		if !strings.Contains(prompt, `"rules"`) {
			return false
		}
		title := cmp.Or(c.TaskTitle, c.Title)
		if title != "" && strings.Contains(prompt, title) {
			return true
		}
	}
	return false
}

func runOfflineCase(c EvalCase, sp omprpc.Spec) omprpc.Outcome {
	tool := finishToolForRole(c.Role)
	var args map[string]any
	switch c.Role {
	case RoleCodeReview:
		verdict := cmp.Or(c.Expectation.ExpectedVerdict, string(codereview.Approve))
		findings := []any{}
		for i, m := range c.Expectation.MustCatch {
			path := cmp.Or(m.Path, firstFileKey(c.Files), "src/index.ts")
			sev := cmp.Or(m.Severity, record.Blocking)
			rule := cmp.Or(m.Rule, "spec")
			axis := "standards"
			if rule == "spec" {
				axis = "spec"
				sev = record.Blocking
			}
			findings = append(findings, map[string]any{
				"id":       fmt.Sprintf("eval-cr-%d", i+1),
				"axis":     axis,
				"rule":     rule,
				"severity": sev,
				"path":     path,
				"lines":    []any{1, 2},
				"what":     "Changed code in " + path,
				"problem":  cmp.Or(m.Message, "Breaks requirement"),
				"fix":      "Align implementation with the specification",
				"skip":     "Requirement fails for visitors",
			})
		}
		priorOut := []any{}
		for _, p := range c.Prior {
			priorOut = append(priorOut, map[string]any{
				"id":       p.ID,
				"status":   "fixed",
				"evidence": cmp.Or(p.Path, "src/index.ts") + ":1",
			})
		}
		args = map[string]any{
			"hypotheses": []any{"The diff matches the plan", "Error paths follow the spec"},
			"prior":      priorOut,
			"findings":   findings,
			"verdict":    verdict,
		}
	case RoleSpecJudge:
		reqIDs := promptRequirementIDs(sp.Prompt)
		items := make([]any, 0, len(reqIDs))
		wantFail := strings.EqualFold(c.Expectation.ExpectedVerdict, string(record.Fail))
		for i, id := range reqIDs {
			item := map[string]any{"id": id, "verdict": "pass"}
			if wantFail && i == 0 {
				char := "unambiguous"
				reason := "Specify the exact behavior and count."
				if len(c.Expectation.MustCatch) > 0 {
					m := c.Expectation.MustCatch[0]
					if raw := strings.TrimPrefix(m.Rule, "spec-gate:"); slices.Contains(rolecontext.Characteristics, raw) {
						char = raw
					}
					if m.Message != "" {
						reason = m.Message
					}
				}
				item = map[string]any{"id": id, "verdict": "fail", "characteristic": char, "reason": reason}
			}
			items = append(items, item)
		}
		args = map[string]any{"requirements": items, "set": map[string]any{"verdict": "pass"}}
	case RoleDeslop:
		findings := []any{}
		for _, m := range c.Expectation.MustCatch {
			pat := strings.TrimPrefix(m.Rule, "DS-agent-")
			if pat == m.Rule || pat == "" {
				pat = "fake-success"
			}
			path := cmp.Or(m.Path, firstFileKey(c.Files), "src/index.ts")
			findings = append(findings, map[string]any{
				"pattern": pat,
				"path":    path,
				"lines":   []any{1, 2},
				"what":    "Pattern in " + path,
				"why":     cmp.Or(m.Message, "Violates "+pat),
				"fix":     "Remove workaround and fix root cause",
			})
		}
		literals := []any{}
		for _, match := range dsB6HitIDRe.FindAllStringSubmatch(sp.Prompt, -1) {
			literals = append(literals, map[string]any{"id": match[1], "verdict": "dismiss", "reason": "domain literal"})
		}
		args = map[string]any{"findings": findings, "literals": literals}
	case RoleStrategist:
		route := cmp.Or(c.Expectation.ExpectedRoute, strategist.ToAnalyzer)
		guidance := "Re-plan the approach to address the root finding."
		if len(c.Expectation.MustCatch) > 0 && c.Expectation.MustCatch[0].Message != "" {
			guidance = c.Expectation.MustCatch[0].Message
		}
		args = map[string]any{
			"route":    route,
			"guidance": guidance,
			"reason":   "Repeated or plan-level finding requires " + route,
		}
	case RoleRedTeam:
		findings := []any{}
		rule := "baseline: signed-in pages and actions refuse visitors"
		if len(c.Criteria) > 0 {
			rule = c.Criteria[0]
		}
		for _, m := range c.Expectation.MustCatch {
			risk := strings.TrimPrefix(m.Rule, "visitor-")
			if !slices.Contains(redteam.AttackTags, risk) {
				risk = "auth"
				if len(c.RiskTags) > 0 && slices.Contains(redteam.AttackTags, c.RiskTags[0]) {
					risk = c.RiskTags[0]
				}
			}
			findings = append(findings, map[string]any{
				"title":  cmp.Or(m.Message, "visitor check finding"),
				"risk":   risk,
				"rule":   rule,
				"recipe": `curl -s "$APP/"`,
				"expect": "OFFLINE_CONFIRMED",
				"impact": cmp.Or(m.Message, "Requirement rule violated"),
			})
		}
		args = map[string]any{"findings": findings, "checked": []any{"baseline checks evaluated"}}
	}
	ok, msg, _ := sp.OnCall(tool, args)
	if !ok {
		return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
	}
	return omprpc.Outcome{
		Status: omprpc.StatusAccepted,
		Turns:  1,
		Usage:  []omprpc.ModelUsage{{Model: "offline-eval", Input: 10, Output: 5}},
	}
}

func promptRequirementIDs(prompt string) []string {
	_, rest, ok := strings.Cut(prompt, "<requirements>\n")
	if !ok {
		return nil
	}
	block, _, ok := strings.Cut(rest, "\n</requirements>")
	if !ok {
		return nil
	}
	var ids []string
	for line := range strings.SplitSeq(block, "\n") {
		if m := reqIDInPromptRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			ids = append(ids, m[1])
		}
	}
	return ids
}

func firstFileKey(files map[string]string) string {
	var keys []string
	for k := range files {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}
