package analyzer

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/credhome"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/skillmap"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/workersession"
)

const (
	Role = "analyzer"
	Step = "analyze"

	ToolPlan     = "analyzer_plan"
	ToolEscalate = "escalate"

	PromptFile = "prompts/analyzer-v2.md"

	DefaultHarness        = project.DefaultHarness
	DefaultModel          = project.DefaultModel
	DefaultMaxTurns       = 40
	DefaultSessionTimeout = 15 * time.Minute
	DefaultCommandTimeout = 5 * time.Minute
)

type Input struct {
	Home       record.Home
	Request    string
	Lane       string
	Worktree   string
	BaseCommit string

	Type     string
	Title    string
	Parent   string
	Brief    string
	Criteria []Criterion
	Finding  string
	Screens  []string

	DiffCapLines   int
	TestGlobs      []string
	SourceGlobs    []string
	ProtectedPaths []string
	UnitFiles      []string

	Harness, Model, Thinking string
	Docs                     bool
	MaxTurns                 int
	SessionTimeout           time.Duration
	CommandTimeout           time.Duration

	Cage    *sandbox.Lane
	Adapter string
	Image   string

	AgyCmd, OmpCmd []string
	OmpProfile     string
	Environ        []string
	RealHome       string

	Session func(omprpc.Spec) omprpc.Outcome
	Exec    func(runner.Spec) (runner.Observation, error)
}

type Result struct {
	Verdict             record.Verdict
	Plan                *Plan
	Question            string
	QuestionOptions     []string
	QuestionRecommended string
	Findings            []record.Finding
	Cost                record.Cost
	Report              record.Ref
	PlanRef             record.Ref
}

type run struct {
	in               Input
	scratch          string
	started          time.Time
	refs             []record.Ref
	did              []string
	plan             *Plan
	reproOK          bool
	escal            string
	escalOptions     []string
	escalRecommended string
	context          []record.ContextItem
	docs             []string
}

func (in *Input) normalize() error {
	switch {
	case in.Home.Dir == "" || in.Request == "" || in.Lane == "":
		return errors.New("analyzer: Home, Request and Lane are required")
	case !filepath.IsAbs(in.Worktree) || in.BaseCommit == "":
		return errors.New("analyzer: an absolute Worktree and a BaseCommit are required")
	case len(orderedCriteria(in.Criteria)) == 0:
		return errors.New("analyzer: the task has no requirement to plan")
	case in.DiffCapLines < 0:
		return errors.New("analyzer: DiffCapLines cannot be negative")
	}
	if in.Harness == "" {
		in.Harness = DefaultHarness
	}
	rm := project.NormalizeRoleModel(project.RoleModel{Harness: in.Harness, Model: in.Model, Thinking: in.Thinking})
	in.Model, in.Thinking = rm.Model, rm.Thinking
	if in.MaxTurns <= 0 {
		in.MaxTurns = DefaultMaxTurns
	}
	if in.SessionTimeout <= 0 {
		in.SessionTimeout = DefaultSessionTimeout
	}
	if in.CommandTimeout <= 0 {
		in.CommandTimeout = DefaultCommandTimeout
	}
	if len(in.AgyCmd) == 0 {
		in.AgyCmd = []string{"agy"}
	}
	if len(in.OmpCmd) == 0 {
		in.OmpCmd = []string{"omp"}
	}
	if in.Environ == nil {
		in.Environ = os.Environ()
	}
	if in.RealHome == "" {
		in.RealHome = credhome.Dir()
	}
	if in.Exec == nil {
		in.Exec = runner.Run
	}
	return nil
}

func (in Input) needsRepro() bool { return in.Type == "bug" }

func (in Input) needsRootCause() bool { return in.Type == "bug" || strings.TrimSpace(in.Finding) != "" }

func Run(in Input) (Result, error) {
	if err := in.normalize(); err != nil {
		return Result{}, err
	}
	scratch, err := os.MkdirTemp("", "t12-analyzer-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(scratch)
	r := &run{in: in, scratch: scratch, started: time.Now()}
	outcome, err := r.session()
	if err != nil {
		return Result{}, err
	}
	res := Result{Cost: record.Cost{Harness: in.Harness, Model: in.Model, Thinking: in.Thinking, Seconds: time.Since(r.started).Seconds()}}
	for _, u := range outcome.Usage {
		res.Cost.Tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
		res.Cost.USD += u.CostUSD
	}
	switch {
	case r.plan != nil:
		res.Verdict, res.Plan = record.Pass, r.plan
		data, err := json.MarshalIndent(r.plan, "", "  ")
		if err != nil {
			return Result{}, err
		}
		if res.PlanRef, err = in.Home.Evidence(in.Request, in.Lane, Role, "plan-"+in.Lane+".json", append(data, '\n')); err != nil {
			return Result{}, err
		}
		r.refs = append(r.refs, res.PlanRef)
		if _, err := in.Home.WriteDecision(record.Decision{Request: in.Request, Lane: in.Lane, Kind: "analyzer-approach",
			Question: "How is " + in.Title + " built?", Options: []string{r.plan.Approach}, Choice: r.plan.Approach,
			Reason: planReason(r.plan), By: "factory:" + Role}); err != nil {
			return Result{}, err
		}
		if r.plan.CauseClass != "" {
			if _, err := in.Home.WriteDecision(record.Decision{Request: in.Request, Lane: in.Lane, Kind: "cause-class",
				Question: "Why did the bug in " + in.Title + " get through?", Options: CauseClasses, Choice: r.plan.CauseClass,
				Reason: r.plan.RootCause, By: "factory:" + Role, Changeable: true}); err != nil {
				return Result{}, err
			}
		}
		if r.plan.SizeWaiver != "" {
			if _, err := in.Home.WriteDecision(record.Decision{Request: in.Request, Lane: in.Lane, Kind: "diff-cap-waiver",
				Question: "May " + in.Title + " exceed the diff cap?", Options: []string{"waive the diff cap for this single-criterion lane", "split or trim the plan"},
				Choice: "waive the diff cap for this single-criterion lane", Reason: r.plan.SizeWaiver, By: "factory:" + Role, Changeable: true}); err != nil {
				return Result{}, err
			}
		}
	case r.escal != "":
		res.Verdict, res.Question = record.Blocked, r.escal
		res.QuestionOptions, res.QuestionRecommended = r.escalOptions, r.escalRecommended
		res.Findings = []record.Finding{{ID: "analyzer-question", Severity: record.Blocking, Message: "question for a person: " + r.escal}}
	default:
		res.Verdict = record.Blocked
		res.Findings = []record.Finding{{ID: "analyzer-no-plan", Severity: record.Blocking,
			Message: fmt.Sprintf("the session ended (%s) without a valid plan: %s", outcome.Status, outcome.Detail)}}
	}
	ref, err := r.report(res)
	res.Report = ref
	return res, err
}

func planReason(p *Plan) string {
	reason := fmt.Sprintf("%d files, %d criteria mapped, about %d added source lines", len(p.Files), len(p.Criteria), p.EstimatedLines)
	if p.RootCause != "" {
		reason = "Root cause: " + p.RootCause + ". " + reason
	}
	if len(p.Split) > 0 {
		reason += fmt.Sprintf("; split into %d parts over the diff cap", len(p.Split))
	}
	if p.SizeWaiver != "" {
		reason += "; diff cap waived: " + p.SizeWaiver
	}
	return reason
}

func (r *run) report(res Result) (record.Ref, error) {
	in := r.in
	rep := record.RoleReport{Role: Role, Request: in.Request, Lane: in.Lane, Step: Step, Verdict: res.Verdict, Did: r.did,
		Findings: res.Findings, Evidence: r.refs, Started: r.started.UTC(), Ended: time.Now().UTC(), Cost: res.Cost, Context: r.context, Docs: r.docs}
	if in.Cage != nil {
		rep.Cage = in.Cage.String()
	}
	if p := res.Plan; p != nil {
		rep.Done = append(rep.Done, fmt.Sprintf("Planned %d files and mapped %d requirement and scenario ids to tests", len(p.Files), len(p.Criteria)))
		if len(p.RiskTags) > 0 {
			rep.Done = append(rep.Done, "Risk tags: "+strings.Join(p.RiskTags, ", "))
		}
		if r.reproOK {
			rep.Done = append(rep.Done, fmt.Sprintf("The repro %s fails on base", p.Repro.Test))
		}
		if len(p.Split) > 0 {
			rep.Done = append(rep.Done, fmt.Sprintf("Split the task into %d parts: it is over the diff cap", len(p.Split)))
		}
		if p.SizeWaiver != "" {
			rep.Done = append(rep.Done, "Waived diff cap for single-criterion task: "+p.SizeWaiver)
		}
		rep.Next = "Engineer"
		if len(p.Split) > 0 {
			rep.Next = "Strategist: route each part as its own task"
		}
	} else {
		rep.NotDone = []string{"No plan: the lane cannot start the Engineer"}
		rep.Next = "A person answers the question, or the lane is retried"
	}
	return in.Home.WriteReport(rep)
}

func (r *run) note(format string, a ...any) { r.did = append(r.did, fmt.Sprintf(format, a...)) }

func (r *run) evidence(name string, data []byte) error {
	ref, err := r.in.Home.Evidence(r.in.Request, r.in.Lane, Role, fmt.Sprintf("analyzer-%s-%s", r.in.Lane, name), data)
	if err == nil {
		r.refs = append(r.refs, ref)
	}
	return err
}

func (r *run) onCall(name string, args map[string]any) (bool, string, bool) {
	in := r.in
	switch name {
	case ToolEscalate:
		q, _ := args["question"].(string)
		if strings.TrimSpace(q) == "" {
			return false, "escalate needs a question naming one concrete decision", false
		}
		r.escal = strings.TrimSpace(q)
		if rawOpts, ok := args["options"].([]any); ok {
			for _, item := range rawOpts {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					r.escalOptions = append(r.escalOptions, strings.TrimSpace(s))
				}
			}
		}
		if rec, _ := args["recommended"].(string); strings.TrimSpace(rec) != "" {
			r.escalRecommended = strings.TrimSpace(rec)
		}
		return true, "accepted", true
	case ToolPlan:
	default:
		return false, fmt.Sprintf("unknown tool %q: finish with %s or %s", name, ToolPlan, ToolEscalate), false
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return false, err.Error(), false
	}
	var p Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, "analyzer_plan refused: " + err.Error(), false
	}
	p.SizeWaiver = strings.TrimSpace(p.SizeWaiver)
	for i := range p.Split {
		p.Split[i].Notes = strings.TrimSpace(p.Split[i].Notes)
	}
	_, hasEstimate := args["estimated_lines"]
	problems := validate(p, planContext{worktree: in.Worktree, criteria: in.Criteria, needsRepro: in.needsRepro(), needsRootCause: in.needsRootCause(),
		diffCap: in.DiffCapLines, hasEstimate: hasEstimate, hasParent: in.Parent != "", testGlobs: in.TestGlobs, protectedPaths: in.ProtectedPaths, screens: in.Screens})
	if len(problems) == 0 && p.Repro != nil && p.Repro.Test != "" {
		problem, err := r.reproFailsOnBase(*p.Repro)
		if err != nil {
			return false, "the repro could not be run: " + err.Error(), false
		}
		if problem != "" {
			problems = append(problems, problem)
		}
	}
	if len(problems) > 0 {
		r.note("Refused a plan: %d problems", len(problems))
		return false, "analyzer_plan refused:\n- " + strings.Join(problems, "\n- "), false
	}
	r.plan = &p
	return true, "accepted", true
}

func (r *run) reproFailsOnBase(repro Repro) (string, error) {
	in := r.in
	if len(in.UnitFiles) == 0 {
		return "", errors.New("the project has no unit_files command")
	}
	var argv []string
	for _, a := range in.UnitFiles {
		argv = append(argv, strings.ReplaceAll(a, "{files}", repro.Test))
	}
	env, err := sandbox.VerificationEnv(in.Home.Dir, in.Request+"-"+in.Lane+"-analyzer")
	if err != nil {
		return "", err
	}
	defer sandbox.RemoveTempDir(in.Home.Dir, in.Request+"-"+in.Lane+"-analyzer")
	obs, err := in.Exec(runner.Spec{Argv: argv, Dir: in.Worktree, Timeout: in.CommandTimeout, Env: env,
		Sandbox: &runner.Sandbox{Worktree: in.Worktree, VerifyHome: env["HOME"], TempDir: env["TMPDIR"], Adapter: in.Adapter, Image: in.Image}})
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("command: %s\nexit code: %d\ntimed out: %t\nsandbox: %s\n\n--- stdout ---\n%s\n--- stderr ---\n%s\n",
		strings.Join(argv, " "), obs.ExitCode, obs.TimedOut, obs.Sandbox, obs.Stdout, obs.Stderr)
	if err := r.evidence("repro-on-base.txt", []byte(text)); err != nil {
		return "", err
	}
	r.note("Ran the repro %s on base in the %s cage: exit %d", repro.Test, obs.Sandbox, obs.ExitCode)
	switch {
	case obs.TimedOut:
		return fmt.Sprintf("repro: %s timed out on base; make it fail fast", repro.Test), nil
	case obs.ExitCode == 0:
		return fmt.Sprintf("repro: %s passes on the current code, so it does not reproduce the bug; make it fail for the reason you found", repro.Test), nil
	}
	r.reproOK = true
	return "", nil
}

type promptData struct {
	Type, Title, Brief, Finding, UnitFiles string
	TestGlobs, SourceGlobs, ProtectedPaths []string
	RiskTags, Screens                      []string
	DiffCapLines, SplitAbove               int
	NeedsRepro, HasParent                  bool
}

func (r *run) prompt() (string, error) {
	in := r.in
	text, err := factory.Files.ReadFile(PromptFile)
	if err != nil {
		return "", err
	}
	t, err := template.New("analyzer").Funcs(template.FuncMap{"join": strings.Join}).Parse(string(text))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	err = t.Execute(&b, promptData{Type: in.Type, Title: in.Title, Brief: strings.TrimSpace(in.Brief), Finding: strings.TrimSpace(in.Finding),
		UnitFiles: strings.Join(in.UnitFiles, " "), TestGlobs: in.TestGlobs, SourceGlobs: in.SourceGlobs, ProtectedPaths: in.ProtectedPaths,
		RiskTags: RiskTags, Screens: in.Screens, DiffCapLines: in.DiffCapLines, SplitAbove: SplitAbove(in.DiffCapLines), NeedsRepro: in.needsRepro(), HasParent: in.Parent != ""})
	return b.String(), err
}

func (r *run) session() (omprpc.Outcome, error) {
	in := r.in
	text, err := r.prompt()
	if err != nil {
		return omprpc.Outcome{}, fmt.Errorf("analyzer: %w", err)
	}
	var skillItems []record.ContextItem
	if in.needsRootCause() {
		var skillText string
		skillText, skillItems, err = skillmap.For("analyzer")
		if err != nil {
			return omprpc.Outcome{}, fmt.Errorf("analyzer: %w", err)
		}
		text += skillText
	}
	r.context = append(append(r.context, record.ContextOf("analyzer prompt", []byte(text))), skillItems...)
	transcript := filepath.Join(r.scratch, "transcript.jsonl")
	spec := omprpc.Spec{Dir: in.Worktree, Prompt: text, OnCall: r.onCall, MaxTurns: in.MaxTurns, Timeout: in.SessionTimeout,
		Transcript: transcript, MaxRejections: omprpc.DefaultMaxRejections}
	ask, err := approvals.GuardFor(in.Home, in.Request, in.Lane, Role, time.Now().Add(in.SessionTimeout))
	if err != nil {
		return omprpc.Outcome{}, fmt.Errorf("analyzer: %w", err)
	}
	defer approvals.EndSession(in.Home, ask)
	session := in.Session
	if session == nil {
		runFn, finish, err := r.realSpec(&spec, ask)
		if err != nil {
			return omprpc.Outcome{}, err
		}
		defer finish()
		session = runFn
	}
	started := time.Now()
	outcome := session(spec)
	r.note("Ran a %s session (model %q): ended %s after %d turns", in.Harness, in.Model, outcome.Status, outcome.Turns)
	if data, err := os.ReadFile(transcript); err == nil && len(data) > 0 {
		if err := r.evidence("transcript.jsonl", data); err != nil {
			return outcome, err
		}
	}
	if err := in.Home.SessionDone(in.Request, in.Lane, Role, Step,
		omprpc.SessionOf(Role+"-"+in.Lane, in.Harness, in.Model, started, time.Now(), outcome)); err != nil {
		return outcome, err
	}
	return outcome, nil
}

func (r *run) realSpec(spec *omprpc.Spec, ask approvals.Guard) (func(omprpc.Spec) omprpc.Outcome, func(), error) {
	in := r.in
	if in.Cage == nil {
		return nil, nil, errors.New("analyzer: no lane cage; the agent's commands never run uncaged")
	}
	cageEnv, settings, err := agyrpc.CageSession(in.Cage.Exec(), in.Worktree, in.Home.Dir)
	if err != nil {
		return nil, nil, fmt.Errorf("analyzer: %w", err)
	}
	policyFields := map[string]any{"confine": true, "writable": in.TestGlobs, "read_only": in.ProtectedPaths,
		"approvals": ask}
	if names := omprpc.ToolNames(HostTools()); len(names) > 0 {
		policyFields["allowed_tools"] = names
	}
	policy, err := store.Canonical(policyFields)
	if err != nil {
		return nil, nil, err
	}
	policyPath := filepath.Join(r.scratch, "guard.json")
	if err := os.WriteFile(policyPath, policy, 0o600); err != nil {
		return nil, nil, err
	}
	env := map[string]string{"T12_TASK_ID": in.Request, "T12_ROLE": Role, "T12_SESSION": Role + "-" + in.Lane,
		"T12_WORKTREE": in.Worktree, "T12_GUARD_POLICY": policyPath, "T12_ROLE_KIND": "lane-analyzer"}
	maps.Copy(env, cageEnv)
	cmd := in.OmpCmd
	if in.Harness == "agy" {
		cmd = in.AgyCmd
	}
	prep, err := workersession.Prepare(spec, workersession.Config{
		Role:        Role,
		Harness:     in.Harness,
		Model:       in.Model,
		Thinking:    in.Thinking,
		ScratchDir:  r.scratch,
		AgySchema:   FinalSchema(),
		AgySettings: settings,
		Tools:       []string{"read", "grep", "glob", "write", "bash"},
		HostTools:   HostTools(),
		Env:         env,
		Environ:     in.Environ,
		Cmd:         cmd,
		OmpProfile:  in.OmpProfile,
		Timeout:     in.SessionTimeout,
		RealHome:    in.RealHome,
		Docs:        in.Docs,
		DocsLog:     filepath.Join(r.scratch, "context7.jsonl"),
	})
	if err != nil {
		return nil, nil, err
	}
	return prep.Run, func() { r.docs = append(r.docs, prep.Finish()...) }, nil
}

func planArgs() map[string]any {
	str := map[string]any{"type": "string"}
	strs := map[string]any{"type": "array", "items": str}
	obj := func(required []string, props map[string]any) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
	}
	return obj([]string{"evidence", "root_cause", "approach", "files", "criteria", "screens", "test_changes", "risk_tags", "estimated_lines", "split"},
		map[string]any{
			"evidence":    strs,
			"root_cause":  str,
			"cause_class": map[string]any{"type": "string", "enum": CauseClasses},
			"approach":    str,
			"files": map[string]any{"type": "array", "items": obj([]string{"path", "change", "why"},
				map[string]any{"path": str, "change": map[string]any{"type": "string", "enum": []string{"add", "edit", "delete"}}, "why": str})},
			"criteria": map[string]any{"type": "array", "items": obj([]string{"id", "tier", "test", "name"},
				map[string]any{"id": str, "tier": map[string]any{"type": "string", "enum": Tiers}, "test": str, "name": str})},
			"screens":         strs,
			"test_changes":    map[string]any{"type": "array", "items": obj([]string{"path", "why"}, map[string]any{"path": str, "why": str})},
			"risk_tags":       map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": RiskTags}},
			"estimated_lines": map[string]any{"type": "integer", "minimum": 0},
			"repro":           obj([]string{"test", "name"}, map[string]any{"test": str, "name": str}),
			"split": map[string]any{"type": "array", "items": obj([]string{"title", "criteria"},
				map[string]any{"id": str, "title": str, "criteria": strs, "depends_on": strs, "notes": str})},
			"size_waiver": str,
		})
}

func escalateArgs() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"question"},
		"properties": map[string]any{
			"question":    map[string]any{"type": "string", "minLength": 1},
			"options":     map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}},
			"recommended": map[string]any{"type": "string"},
		}}
}

func FinalSchema() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"tool", "args"},
		"properties": map[string]any{
			"tool": map[string]any{"type": "string", "enum": []string{ToolPlan, ToolEscalate}},
			"args": map[string]any{"anyOf": []any{planArgs(), escalateArgs()}},
		},
	}
}

func HostTools() []map[string]any {
	return []map[string]any{
		{"name": ToolPlan, "label": ToolPlan, "description": "Answer with the plan. Call it once, last.", "parameters": planArgs()},
		{"name": ToolEscalate, "label": ToolEscalate, "description": "Finish with `escalate` when the task cannot be planned without a human decision.", "parameters": escalateArgs()},
	}
}

func (p Plan) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Plan (Analyzer)\n\n%s\n", strings.TrimSpace(p.Approach))
	if p.RootCause != "" {
		fmt.Fprintf(&b, "\nRoot cause: %s\n", p.RootCause)
	}
	if p.Repro != nil {
		fmt.Fprintf(&b, "\nThe repro test %s (%s) is in the worktree and fails on the current code: make it pass, and keep it as one of your new tests.\n", p.Repro.Test, p.Repro.Name)
	}
	b.WriteString("\nFiles:\n")
	for _, f := range p.Files {
		fmt.Fprintf(&b, "- %s %s: %s\n", f.Change, f.Path, f.Why)
	}
	b.WriteString("\nTests to write (criterion, tier, file, case):\n")
	for _, m := range p.Criteria {
		fmt.Fprintf(&b, "- %s: %s test in %s, %q\n", m.ID, m.Tier, m.Test, m.Name)
	}
	if len(p.TestChanges) > 0 {
		b.WriteString("\nExisting tests that change:\n")
		for _, t := range p.TestChanges {
			fmt.Fprintf(&b, "- %s: %s\n", t.Path, t.Why)
		}
	}
	if len(p.RiskTags) > 0 {
		fmt.Fprintf(&b, "\nRisk tags: %s\n", strings.Join(p.RiskTags, ", "))
	}
	if len(p.Screens) > 0 {
		fmt.Fprintf(&b, "Screens expected to change: %s\n", strings.Join(p.Screens, ", "))
	}
	if p.SizeWaiver != "" {
		fmt.Fprintf(&b, "\nDiff cap waived: %s\n", p.SizeWaiver)
	}
	return b.String()
}
