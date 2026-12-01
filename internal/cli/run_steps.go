package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/mergequeue"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/roles/redteam"
	"github.com/huyle-gradion/turbo-12f/internal/roles/sre"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/roles/uicheck"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func (s *runSession) steps() map[string]orchestrator.StepFunc {
	return map[string]orchestrator.StepFunc{
		orchestrator.Analyze:      s.withDeps(s.stepAnalyze),
		orchestrator.Engineer:     s.withDeps(s.stepEngineer),
		orchestrator.QC:           s.withDeps(s.stepQC),
		orchestrator.UICheck:      s.withDeps(s.stepUICheck),
		orchestrator.Deslop:       s.withDeps(s.stepDeslop),
		orchestrator.RedTeam:      s.withDeps(s.stepRedTeam),
		orchestrator.CodeReview:   s.withDeps(s.stepCodeReview),
		orchestrator.QA:           s.withDeps(s.stepQA),
		orchestrator.Policy:       s.stepPolicy,
		orchestrator.Merge:        s.stepMerge,
		orchestrator.DeployDryRun: s.stepDeployDryRun,
		orchestrator.Release:      s.stepRelease,
		orchestrator.SRE:          s.stepSRE,
	}
}

// withDeps installs a lane's dependencies before its first step in this run. A lane that resumes past its
// Analyzer (an answer, a send-back) on another machine, such as a new cloud runner, has a worktree checked out again
// with no node_modules, so the install cannot belong to the Analyzer step alone.
func (s *runSession) withDeps(step orchestrator.StepFunc) orchestrator.StepFunc {
	return func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if blocked, err := s.ensureDeps(c); err != nil || blocked != nil {
			if blocked != nil {
				return *blocked, nil
			}
			return orchestrator.Outcome{}, err
		}
		return step(c)
	}
}

func (s *runSession) ensureDeps(c orchestrator.Ctx) (*orchestrator.Outcome, error) {
	s.mu.Lock()
	done := s.installed[c.Worktree]
	s.mu.Unlock()
	if done || c.Worktree == "" {
		return nil, nil
	}
	inst, err := devops.Install(s.h, devops.InstallSpec{Request: c.Request, Lane: c.Lane, Dir: c.Worktree, Image: s.p.CageImage})
	if err != nil {
		return nil, err
	}
	if inst.Verdict != record.Pass {
		what := fmt.Sprintf("exit %d", inst.Command.ExitCode)
		if inst.Command.TimedOut {
			what = fmt.Sprintf("timed out after %.0fs", inst.Command.DurationS)
		}
		return &orchestrator.Outcome{Verdict: record.Blocked, Findings: []record.Finding{{ID: "install-deps", Severity: record.Blocking,
			Rule: "devops.install", Message: fmt.Sprintf("The dependency install (%s) did not finish: %s. Check the network or the registry, then run again.",
				strings.Join(inst.Command.Argv, " "), what)}}}, nil
	}
	s.mu.Lock()
	if s.installed == nil {
		s.installed = map[string]bool{}
	}
	s.installed[c.Worktree] = true
	s.mu.Unlock()
	return nil, nil
}

func (s *runSession) stepAnalyze(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	wt, cage, err := s.laneCage(c)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	scope := taskChange(s.change, c.Task)
	criteria := analyzerCriteria(s.change, c.Task)
	earlier := ""
	if o, ok, err := s.oversizeFor(c); err != nil {
		return orchestrator.Outcome{}, err
	} else if ok {
		earlier = oversizeBrief(c, o)
	}
	r, err := analyzer.Run(analyzer.Input{
		Home: s.h, Request: c.Request, Lane: c.Lane, Worktree: wt, BaseCommit: c.Base,
		Type: c.Task.Type, Title: c.Task.Title, Parent: c.Task.Parent, Brief: joinBrief(spec.Brief(scope), strategist.ParallelContext(c.Tasks, c.Task), earlier), Criteria: criteria, Finding: c.Resume, Screens: s.screenIDs,
		DiffCapLines: s.prefs.Budgets.DiffCapLines, TestGlobs: s.p.Globs.Test, SourceGlobs: s.p.Globs.Source,
		ProtectedPaths: engineer.DefaultProtectedPaths, UnitFiles: s.cmds.UnitFiles, OmpProfile: omprpc.HostProfile(),
		Harness: s.prefs.Roles.Default.Harness, Model: s.prefs.Roles.Default.Model, Thinking: s.prefs.Roles.Default.Thinking, Cage: cage, Adapter: s.adapter, Image: s.image, Docs: s.prefs.DocsOn(),
	})
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	s.say(c, "analyzer: %s%s\n", r.Verdict, costTag(r.Cost))
	if r.Verdict != record.Pass {
		return orchestrator.Outcome{Verdict: r.Verdict, Findings: r.Findings, Question: r.Question, Options: r.QuestionOptions, Recommended: r.QuestionRecommended, Asker: "analyzer"}, nil
	}
	if parts := r.Plan.Split; len(parts) > 0 {
		splitParts := make([]strategist.SplitPart, len(parts))
		for i, part := range parts {
			splitParts[i] = strategist.SplitPart{ID: part.ID, Title: part.Title, Criteria: part.Criteria, DependsOn: part.DependsOn, Notes: part.Notes}
		}
		split, err := strategist.Split(c.Task, splitParts)
		if err != nil {
			return orchestrator.Outcome{}, err
		}
		s.say(c, "analyzer: split into %d tasks over the diff cap\n", len(split))
		return orchestrator.Outcome{Verdict: record.Pass, Split: split}, nil
	}
	s.setPlan(c.Lane, r.Plan)
	if len(s.cmds.E2E) > 0 {
		written := e2e.Features(taskChange(s.change, c.Task), e2eScenarioIDs(r.Plan))
		maps.Copy(written, e2e.Support(s.change))
		if err := writeFiles(wt, written); err != nil {
			return orchestrator.Outcome{}, err
		}
	}
	var files []string
	for _, f := range r.Plan.Files {
		files = append(files, f.Path)
	}
	return orchestrator.Outcome{Verdict: record.Pass, Detail: map[string]any{"plan": r.PlanRef.Path, "plan_sha256": r.PlanRef.SHA256, "files": files}}, nil
}

func (s *runSession) stepEngineer(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	s.mu.Lock()
	delete(s.checked, c.Lane)
	s.mu.Unlock()
	plan, err := s.planOf(c)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	diffCap, parked, err := resolveDiffCapGate(s.h, c.Request, c.Lane, s.prefs.Budgets.DiffCapLines, plan, s.au)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	if parked != nil {
		s.say(c, "engineer: diff-cap waiver waiting for a person's OK\n")
		return *parked, nil
	}
	wt, cage, err := s.laneCage(c)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	resume, err := engineerResume(s.h, c.Request, wt, c.Base, c.Resume)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	if len(s.cmds.E2E) > 0 {
		if err := writeFiles(wt, e2e.Support(s.change)); err != nil {
			return orchestrator.Outcome{}, err
		}
	}
	var plannedFiles []string
	for _, f := range plan.Files {
		plannedFiles = append(plannedFiles, f.Path)
	}
	reviewRules, err := codereview.BlockingBrief(plannedFiles, s.p.Stack, wt)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	seeded := ""
	if o, ok, err := s.oversizeFor(c); err != nil {
		return orchestrator.Outcome{}, err
	} else if ok {
		if seeded, err = seedFromOversize(c, wt, o, plan); err != nil {
			return orchestrator.Outcome{}, err
		}
	}
	r, err := engineer.Run(engineer.Input{
		Home: s.h, Request: c.Request, Lane: c.Lane, Worktree: wt, BaseCommit: c.Base, Staging: c.Staging,
		Brief: joinBrief(spec.Brief(taskChange(s.change, c.Task)), plan.Markdown(), strategist.ParallelContext(c.Tasks, c.Task), reviewRules, seeded), Harness: s.prefs.Roles.Default.Harness, Model: s.prefs.Roles.Default.Model, Thinking: s.prefs.Roles.Default.Thinking, Docs: s.prefs.DocsOn(), OmpProfile: omprpc.HostProfile(),
		FixAttempts: s.au.FixAttempts, DiffCapLines: diffCap,
		Commands:  engineer.Commands{Build: s.cmds.Build, Lint: s.cmds.Lint, Typecheck: s.cmds.Typecheck, Unit: s.cmds.Unit, UnitFiles: s.cmds.UnitFiles, E2E: s.cmds.E2E},
		TestGlobs: s.p.Globs.Test, SourceGlobs: s.p.Globs.Source, ExcludePaths: s.p.Deslop.ExcludePaths, Resume: resume, Image: s.p.CageImage, Cage: cage,
		Screens: plan.Screens, RiskTags: plan.RiskTags, PlannedFiles: plannedFiles,
		ReadOnly: []string{e2e.Dir + "/**"}, Keeps: spec.GuardScenarios(taskChange(s.change, c.Task)), GuardsOnly: spec.GuardsOnly(taskChange(s.change, c.Task)),
		Gate: s.engineerGate(c),
	})
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	s.say(c, "engineer: %s (%d session(s), %d diff lines, candidate %s)%s\n", r.Verdict, r.Sessions, r.DiffLines, short(r.Candidate), costTag(r.Cost))
	if r.Question != "" {
		return orchestrator.Outcome{Verdict: record.Blocked, Question: r.Question, Options: r.QuestionOptions, Recommended: r.QuestionRecommended, Asker: "engineer",
			Findings: []record.Finding{{ID: "engineer-question", Severity: record.Blocking, Message: "question for a person: " + r.Question}}}, nil
	}
	return orchestrator.Outcome{Verdict: r.Verdict, Findings: r.Findings, Detail: map[string]any{"candidate": r.Candidate}}, nil
}

func (s *runSession) stepQC(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	if out, ok := s.checkedInSession(c, orchestrator.QC); ok {
		s.say(c, "qc: pass (checked inside the engineer's session)\n")
		return out, nil
	}
	out, _, err := s.runQC(c)
	return out, err
}

func (s *runSession) runQC(c orchestrator.Ctx) (orchestrator.Outcome, []qc.Shot, error) {
	r, err := qc.Run(s.qcInput(c))
	if err != nil {
		return orchestrator.Outcome{}, nil, err
	}
	s.say(c, "qc: %s (%d finding(s), %d screen shot(s))\n", r.Verdict, len(r.Findings), len(r.Shots))
	out := orchestrator.Outcome{Verdict: r.Verdict, Findings: r.Blocking()}
	if len(r.Shots) > 0 {
		data, err := json.Marshal(r.Shots)
		if err != nil {
			return orchestrator.Outcome{}, nil, err
		}
		ref, err := s.h.Evidence(c.Request, c.Lane, "qc", "ui-shots-"+short(r.Commit)+".json", data)
		if err != nil {
			return orchestrator.Outcome{}, nil, err
		}
		out.Detail = map[string]any{"shots": ref.Path, "shots_sha256": ref.SHA256}
	}
	return out, r.Shots, nil
}

func (s *runSession) stepUICheck(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	if out, ok := s.checkedInSession(c, orchestrator.UICheck); ok {
		s.say(c, "ui check: pass (checked inside the engineer's session)\n")
		return out, nil
	}
	shots, err := loadShots(s.h, c.Request, c.Lane)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	return s.runUICheck(c, shots)
}

func (s *runSession) runUICheck(c orchestrator.Ctx, shots []qc.Shot) (orchestrator.Outcome, error) {
	wt, err := filepath.EvalSymlinks(c.Worktree)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	plan, err := s.planOf(c)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	r, err := uicheck.Run(uicheck.Input{Home: s.h, Request: c.Request, Lane: c.Lane, Worktree: wt, Base: c.Base,
		Shots: shots, Predicted: plan.Screens, Support: e2e.Support(s.change), E2E: s.cmds.E2E, Image: s.image, Adapter: s.adapter})
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	s.say(c, "ui check: %s (%d shot(s), %d finding(s))\n", r.Verdict, len(shots), len(r.Findings))
	return orchestrator.Outcome{Verdict: r.Verdict, Findings: blockingOnly(r.Findings)}, nil
}

// stepQA is the team's QA: the tests, the screens, then one reviewer, stopping at the first check that does not pass
// so the Developer gets one list to fix. The step keeps the tests' screen shots in its detail.
func (s *runSession) stepQA(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	tests, inSession := s.checkedInSession(c, orchestrator.QC)
	var shots []qc.Shot
	var err error
	if inSession {
		shots, err = shotsOf(s.h, c.Request, tests.Detail)
	} else {
		tests, shots, err = s.runQC(c)
	}
	if err != nil || tests.Verdict != record.Pass {
		return tests, err
	}
	screens, inSession := s.checkedInSession(c, orchestrator.UICheck)
	if !inSession {
		if screens, err = s.runUICheck(c, shots); err != nil {
			return screens, err
		}
	}
	if screens.Verdict != record.Pass {
		return screens, nil
	}
	review, err := s.codeReview(c, qaReviewMaxCostUSD)
	if err != nil || review.Verdict != record.Pass {
		return review, err
	}
	return orchestrator.Outcome{Verdict: record.Pass, Detail: tests.Detail}, nil
}

func (s *runSession) stepDeslop(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	in := deslop.Input{Home: s.h, Request: c.Request, Lane: c.Lane, Worktree: c.Worktree, Base: c.Base,
		Stack: s.p.Stack, SourceGlobs: s.p.Globs.Source, TestGlobs: s.p.Globs.Test,
		Exclude: s.p.Deslop.ExcludePaths, TestCommands: [][]string{s.cmds.Unit}}
	if !s.skipReview {
		wt, cage, err := s.laneCage(c)
		if err != nil {
			return orchestrator.Outcome{}, err
		}
		in.Worktree = wt
		ro := s.roAgent("deslop", cage)
		in.Agent = &ro
	}
	r, err := deslop.Run(in)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	if len(r.Fixed) > 0 {
		s.say(c, "deslop: fixed %d em dash(es) in the docs (%s)\n", len(r.Fixed), short(r.Commit))
	}
	return orchestrator.Outcome{Verdict: r.Verdict, Findings: blockingOnly(r.Findings)}, nil
}

func (s *runSession) stepRedTeam(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	wt, err := filepath.EvalSymlinks(c.Worktree)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	plan, err := s.planOf(c)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	in := redteam.Input{Home: s.h, Request: c.Request, Lane: c.Lane, Worktree: wt, Base: c.Base,
		OSVCache: redteam.DefaultOSVCache(), Serve: s.cmds.Serve, ServeURL: s.p.ServeURL, Image: s.p.CageImage,
		RiskTags: plan.RiskTags, TestCommands: [][]string{s.cmds.Unit}, SquashHistory: true}
	for _, l := range taskChange(s.change, c.Task).Requirements() {
		in.Criteria = append(in.Criteria, l.Requirement.ID+": "+l.Requirement.Text)
	}
	if !s.skipReview {
		_, cage, err := s.laneCage(c)
		if err != nil {
			return orchestrator.Outcome{}, err
		}
		ro := s.roAgent("red-team", cage)
		in.Agent = &ro
	}
	r, err := redteam.Run(in)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	s.say(c, "red team: %s (%d finding(s))\n", r.Verdict, len(r.Findings))
	out := orchestrator.Outcome{Verdict: r.Verdict, Findings: blockingOnly(r.Findings)}
	if r.Squashed != "" {
		s.say(c, "red team: a secret only in the lane's history; squashed %s into %s\n", short(r.SquashedFrom), short(r.Squashed))
		out.Detail = map[string]any{"squashed": r.Squashed, "squashed_from": r.SquashedFrom}
	}
	return out, nil
}

// runOriginCheck runs only the Red team's origin check: served fresh, each write route gets a request from
// another site and one from itself. It is cheap enough to run on every candidate inside the Engineer's session.
func (s *runSession) runOriginCheck(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	if len(s.cmds.Serve) == 0 {
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	wt, err := filepath.EvalSymlinks(c.Worktree)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	r, err := redteam.Run(redteam.Input{Home: s.h, Request: c.Request, Lane: c.Lane, Worktree: wt, Base: c.Base,
		Serve: s.cmds.Serve, ServeURL: s.p.ServeURL, Image: s.p.CageImage, SkipScanners: true})
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	s.say(c, "origin check: %s (%d finding(s))\n", r.Verdict, len(r.Findings))
	return orchestrator.Outcome{Verdict: r.Verdict, Findings: blockingOnly(r.Findings)}, nil
}

func (s *runSession) stepCodeReview(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	return s.codeReview(c, 0)
}

// qaReviewMaxCostUSD is the team QA's review budget: the one review stands in for Code review, Deslop and Red team, so
// it gets their three budgets. One review of a 668-line part used 150,000 tokens against a single reviewer's 125,000.
const qaReviewMaxCostUSD = 3 * codereview.DefaultMaxCostUSD

// codeReview runs the review session; maxCostUSD 0 is the reviewer's default budget.
func (s *runSession) codeReview(c orchestrator.Ctx, maxCostUSD float64) (orchestrator.Outcome, error) {
	var criteria []string
	for _, l := range taskChange(s.change, c.Task).Requirements() {
		criteria = append(criteria, l.Requirement.ID+": "+l.Requirement.Text)
	}
	crModel := s.prefs.Roles.For("code-review")
	opt := codereview.Options{Skip: s.skipReview, Harness: crModel.Harness, Model: crModel.Model, Thinking: crModel.Thinking, MaxCostUSD: maxCostUSD}
	wt := c.Worktree
	if !s.skipReview {
		var err error
		if wt, opt.Cage, err = s.laneCage(c); err != nil {
			return orchestrator.Outcome{}, err
		}
	}
	plan, err := s.planOf(c)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	in := codereview.Input{
		Home: s.h, Request: c.Request, Lane: c.Lane, Worktree: wt, Base: c.Base,
		Title: c.Task.Title, Criteria: criteria, ScopeNotes: strategist.ParallelContext(c.Tasks, c.Task),
		TestGlobs: s.p.Globs.Test, TestCommands: [][]string{s.cmds.Unit}, Stack: s.p.Stack, Docs: s.prefs.DocsOn(),
	}
	for _, f := range plan.Files {
		in.PlanFiles = append(in.PlanFiles, codereview.PlanFile{Path: f.Path, Why: f.Why})
	}
	for _, m := range plan.Criteria {
		in.PlanTests = append(in.PlanTests, m.Test)
	}
	reports, err := s.h.Reports(c.Request)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	for _, rep := range reports {
		if rep.Role == "qc" && rep.Lane == c.Lane {
			in.Static = nil
			for _, f := range rep.Findings {
				in.Static = append(in.Static, fmt.Sprintf("qc %s %s %s: %s", f.Severity, f.Rule, f.Path, f.Message))
			}
		}
	}
	r, err := codereview.Run(in, opt)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	s.say(c, "code review: %s (%d finding(s))%s\n", r.Verdict, len(r.Findings), costTag(r.Cost))
	if r.Verdict == codereview.Approve {
		return orchestrator.Outcome{Verdict: record.Pass}, nil
	}
	return orchestrator.Outcome{Verdict: record.Fail, Findings: r.Blocking()}, nil
}

func costTag(c record.Cost) string {
	if c.Tokens == 0 && c.USD == 0 {
		return ""
	}
	if c.USD > 0 {
		return fmt.Sprintf(" [%d tokens, $%.2f]", c.Tokens, c.USD)
	}
	est := omprpc.EstimateCostUSD(omprpc.ModelUsage{Model: c.Model, Input: c.Tokens})
	if est > 0 {
		return fmt.Sprintf(" [%d tokens, est. $%.2f]", c.Tokens, est)
	}
	return fmt.Sprintf(" [%d tokens]", c.Tokens)
}

func (s *runSession) stepPolicy(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	started := time.Now()
	plan, err := s.planOf(c)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	matches, err := mergepolicy.Evaluate(mergepolicy.Input{Worktree: c.Worktree, Base: c.Base, Commit: c.Branch,
		Rules: s.prefs.MergePolicy.Rules, RiskTags: plan.RiskTags, EveryPart: s.au.PartsWait})
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	patch, err := mergepolicy.PatchID(c.Worktree, c.Base, c.Branch)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	ok, err := approvals(s.h, c.Request, c.Lane, patch)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	rep := record.RoleReport{Role: "code-review", Request: c.Request, Lane: c.Lane, Step: orchestrator.Policy, Verdict: record.Pass,
		Started: started, Did: []string{fmt.Sprintf("Ran the merge_policy rules %s (mode %s, autonomy %s) on patch %.12s.",
			strings.Join(s.prefs.MergePolicy.Rules, ", "), s.prefs.MergePolicy.Mode, s.au.Level, patch)},
		NotDone: []string{"The daily reminder of a waiting Approval request: there is no notification channel yet."}}
	var waiting []record.Finding
	for _, m := range matches {
		if by, done := ok[m.Rule]; done {
			rep.Done = append(rep.Done, fmt.Sprintf("%s: approved by %s for this patch", m.Rule, by))
			continue
		}
		wouldWait := !s.au.Waits(m.Rule)
		if _, err := s.h.Append(c.Request, record.Event{Lane: c.Lane, Step: orchestrator.Policy, Type: mergepolicy.EvMatch, Detail: map[string]any{
			"rule": m.Rule, "why": m.Why, "approver": m.Approver, "patch_id": patch, "would_wait": wouldWait,
		}}); err != nil {
			return orchestrator.Outcome{}, err
		}
		if wouldWait {
			rep.Done = append(rep.Done, fmt.Sprintf("%s matched (%s); mode auto records it as would have waited", m.Rule, m.Why))
			continue
		}
		waiting = append(waiting, record.Finding{ID: "policy-" + m.Rule, Severity: record.Blocking, Rule: m.Rule, Path: strings.Join(m.Paths, ", "),
			Message: fmt.Sprintf("%s needs the OK of the %s: %s. Approve with `t12 approve --home %s --request %s --lane %s --rule %s --by NAME`, or send it back with `--send-back WHY`",
				m.Rule, m.Approver, m.Why, s.h.Dir, c.Request, c.Lane, m.Rule)})
	}
	rep.Ended = time.Now()
	if len(waiting) > 0 {
		rep.Verdict, rep.Findings, rep.Next = record.Blocked, waiting, "A person approves the Approval request; the lane holds no slot meanwhile"
	} else {
		rep.Next = "Merge queue"
	}
	if _, err := s.h.WriteReport(rep); err != nil {
		return orchestrator.Outcome{}, err
	}
	if len(waiting) > 0 {
		s.say(c, "merge policy: waiting for a person's OK (%d rule(s))\n", len(waiting))
		return orchestrator.Outcome{Parked: true, Findings: waiting}, nil
	}
	return orchestrator.Outcome{Verdict: record.Pass}, nil
}

func (s *runSession) stepMerge(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	r, err := mergequeue.Merge(mergequeue.Input{
		Home: s.h, Request: c.Request, Lane: c.Lane, Repo: s.b.repo, Branch: c.Branch, Staging: c.Staging, Base: c.Base,
		Recheck: func(wt, commit string) (mergequeue.Outcome, error) {
			if inst, err := devops.Install(s.h, devops.InstallSpec{Request: c.Request, Lane: c.Lane, Dir: wt, Image: s.p.CageImage}); err != nil || inst.Verdict != record.Pass {
				return mergequeue.Outcome{Summary: "dependency install failed on the merged tree"}, err
			}
			in := s.qcInput(c)
			in.Worktree, in.Commit, in.Commands.Mutate = wt, "", nil
			q, err := qc.Run(in)
			return mergequeue.Outcome{Pass: q.Passed(), Summary: string(q.Verdict), Findings: q.Blocking()}, err
		},
	})
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	s.say(c, "merge: %s %s\n", r.Status, short(r.Commit))
	switch r.Status {
	case mergequeue.Merged, mergequeue.AlreadyMerged:
		return orchestrator.Outcome{Verdict: record.Pass, Detail: map[string]any{"staging": r.Commit, "overlap": r.Overlap}}, nil
	case mergequeue.Conflict:
		return orchestrator.Outcome{Verdict: record.Fail, Conflict: true, Findings: conflictFindings(r.Conflicts)}, nil
	default:
		return orchestrator.Outcome{Verdict: record.Fail, Findings: r.Outcome.Findings}, nil
	}
}

func (s *runSession) stepDeployDryRun(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	events, err := s.h.Events(c.Request)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	var floor, previous, commit string
	for _, ev := range events {
		if ev.Type != record.EvMerged {
			continue
		}
		if floor == "" {
			floor, _ = ev.Detail["previous"].(string)
		}
		if ev.Lane == c.Lane {
			previous, _ = ev.Detail["previous"].(string)
			commit, _ = ev.Detail["commit"].(string)
		}
	}
	v, findings, r, err := s.deploys.Check(c.Lane, s.b.repo, c.Staging, floor, previous, commit)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	switch {
	case r.Culprit != "":
		s.say(c, "deploy dry-run of staging %s: %s (bisect: first failing commit %s after %d probes)\n", short(r.Tip), v, short(r.Culprit), len(r.Probes))
	case r.Shared:
		s.say(c, "deploy dry-run of staging %s: %s (shared with an earlier lane)\n", short(r.Tip), v)
	default:
		s.say(c, "deploy dry-run of staging %s: %s (upload %s)\n", short(r.Tip), v, r.Upload)
	}
	return orchestrator.Outcome{Verdict: v, Findings: findings, Detail: map[string]any{"tip": r.Tip, "shared": r.Shared, "culprit": r.Culprit, "probes": r.Probes}}, nil
}

func (s *runSession) stepSRE(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	if _, err := sre.NothingDeployed(s.h, c.Request, c.Lane); err != nil {
		return orchestrator.Outcome{}, err
	}
	summary, err := rollup.LaneSummary(s.h, c.Request, c.Lane)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	if _, err := s.h.Evidence(c.Request, c.Lane, "rollup", "lane-summary.md", []byte(summary)); err != nil {
		return orchestrator.Outcome{}, err
	}
	return orchestrator.Outcome{Verdict: record.Pass}, nil
}
