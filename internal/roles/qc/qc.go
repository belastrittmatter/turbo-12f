package qc

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const (
	StepBuild      = "build"
	StepTypecheck  = "typecheck"
	StepLint       = "lint"
	StepCommentBan = "comment-ban"
	StepTestGuard  = "test-guard"
	StepUnit       = "unit"
)

const (
	StatusPassed  = "passed"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
	StatusBlocked = "blocked"
)

const DefaultStepTimeout = 10 * time.Minute

type Commands struct {
	Build, Typecheck, Lint, Unit, Mutate, E2E []string
}

type Input struct {
	Home                        record.Home
	Request                     string
	Lane                        string
	Worktree                    string
	Base                        string
	Commit                      string
	Commands                    Commands
	TestGlobs, SourceGlobs      []string
	ReadOnly                    []string
	Adapter                     string
	Image                       string
	StepTimeout                 time.Duration
	UnitLimit                   time.Duration
	DisableUnitLimit            bool
	MutationTimeout, E2ETimeout time.Duration
	Features                    map[string]string
	Screens                     []spec.Term
	Exec                        func(runner.Spec) (runner.Observation, error)
	Lock                        runner.TimedLock
}

type StepResult struct {
	Name      string
	Status    string
	Coverage  record.CheckCoverage
	Cached    bool
	Command   []string
	ExitCode  int
	DurationS float64
	Sandbox   string
	Detail    string
	Evidence  record.Ref
}

type Result struct {
	Verdict  record.Verdict
	Commit   string
	Tree     string
	Steps    []StepResult
	Findings []record.Finding
	Shots    []Shot
	Report   record.Ref
}

type Shot struct {
	e2e.Shot
	Ref record.Ref `json:"ref"`
}

func (r Result) Passed() bool { return r.Verdict == record.Pass }

func (r Result) CheckResults() []record.CheckResult {
	out := make([]record.CheckResult, 0, len(r.Steps))
	for _, s := range r.Steps {
		out = append(out, record.CheckResult{
			Name:     s.Name,
			Status:   s.Status,
			Coverage: s.Coverage,
			Detail:   s.Detail,
		})
	}
	return out
}

func (r Result) Blocking() []record.Finding {
	var out []record.Finding
	for _, f := range r.Findings {
		if f.Severity == record.Blocking {
			out = append(out, f)
		}
	}
	return out
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

type run struct {
	in       Input
	commit   string
	tree     string
	env      map[string]string
	sandbox  *runner.Sandbox
	res      Result
	refs     []record.Ref
	sandboxN string
}

func Run(in Input) (Result, error) {
	started := time.Now()
	r := &run{in: in}
	if err := r.prepare(); err != nil {
		return Result{}, err
	}
	added, err := AddedLines(in.Worktree, in.Base, r.commit)
	if err != nil {
		return Result{}, err
	}
	steps := []struct {
		name string
		argv []string
	}{{StepBuild, in.Commands.Build}, {StepTypecheck, in.Commands.Typecheck}, {StepLint, in.Commands.Lint}}
	for _, s := range steps {
		if err := r.command(s.name, s.argv, false); err != nil {
			return Result{}, err
		}
	}
	if err := r.commentBan(added); err != nil {
		return Result{}, err
	}
	if err := r.testGuard(added); err != nil {
		return Result{}, err
	}
	if err := r.scenarioText(); err != nil {
		return Result{}, err
	}
	if err := r.command(StepUnit, in.Commands.Unit, true); err != nil {
		return Result{}, err
	}
	if len(r.res.Blocking()) > 0 {
		r.skip(StepE2E, "an earlier step failed")
	} else if err := r.e2eRun(); err != nil {
		return Result{}, err
	}
	if len(r.res.Blocking()) > 0 {
		r.skip(StepMutation, "an earlier step failed; mutants of a failing candidate prove nothing")
	} else if err := r.mutation(added); err != nil {
		return Result{}, err
	}
	if err := r.report(started); err != nil {
		return Result{}, err
	}
	return r.res, nil
}

func (r *run) prepare() error {
	in := r.in
	switch {
	case in.Home.Dir == "":
		return fmt.Errorf("qc: no state home")
	case in.Request == "":
		return fmt.Errorf("qc: no request id")
	case in.Worktree == "":
		return fmt.Errorf("qc: no worktree")
	case in.Base == "":
		return fmt.Errorf("qc: no base commit")
	}
	head, err := gitio.Run(in.Worktree, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	r.commit = head
	if in.Commit != "" {
		if r.commit, err = gitio.Run(in.Worktree, "rev-parse", in.Commit+"^{commit}"); err != nil {
			return err
		}
	}
	if r.commit != head {
		return fmt.Errorf("qc: worktree is at %.12s, not the candidate %.12s", head, r.commit)
	}
	if dirty, err := r.dirty(); err != nil {
		return err
	} else if dirty != "" {
		return fmt.Errorf("qc: worktree has uncommitted changes to tracked files; commit the candidate first:\n%s", dirty)
	}
	if in.Base, err = gitio.Run(in.Worktree, "rev-parse", in.Base+"^{commit}"); err != nil {
		return err
	}
	r.in.Base = in.Base
	if r.tree, err = gitio.Run(in.Worktree, "rev-parse", r.commit+"^{tree}"); err != nil {
		return err
	}
	if r.env, err = sandbox.VerificationEnv(in.Home.Dir, unsafeName.ReplaceAllString(in.Request+"-"+in.Lane, "-")); err != nil {
		return err
	}
	r.env["CI"] = "true"
	r.sandbox = &runner.Sandbox{Worktree: in.Worktree, VerifyHome: r.env["HOME"], TempDir: r.env["TMPDIR"],
		Adapter: in.Adapter, Image: in.Image, ReadOnly: in.ReadOnly}
	r.res.Commit, r.res.Tree = r.commit, r.tree
	return nil
}

func (r *run) dirty() (string, error) {
	return gitio.Run(r.in.Worktree, "status", "--porcelain", "--untracked-files=no")
}

func (r *run) evidence(step, text string) (record.Ref, error) {
	lane := r.in.Lane
	name := fmt.Sprintf("qc-%s-%s.txt", r.tree[:12], step)
	if lane != "" {
		name = fmt.Sprintf("qc-%s-%s-%s.txt", unsafeName.ReplaceAllString(lane, "_"), r.tree[:12], step)
	}
	ref, err := r.in.Home.Evidence(r.in.Request, lane, "qc", name, []byte(text))
	if err == nil {
		r.refs = append(r.refs, ref)
	}
	return ref, err
}

func (r *run) add(s StepResult, findings ...record.Finding) {
	r.res.Steps = append(r.res.Steps, s)
	r.res.Findings = append(r.res.Findings, findings...)
}

func (r *run) skip(step, why string) {
	r.add(StepResult{Name: step, Status: StatusSkipped, Coverage: record.CoverageSkipped, Detail: why})
}

func (r *run) recordNoop(step string, argv []string) error {
	cmd := strings.Join(argv, " ")
	detail := fmt.Sprintf("command is a no-op (%s)", cmd)
	text := fmt.Sprintf("step: %s\ncommand: %s\ntree: %s\ncoverage: %s\nnote: %s\n", step, cmd, r.tree, record.CoverageNoopTrue, detail)
	ref, err := r.evidence(step, text)
	if err != nil {
		return err
	}
	res := StepResult{
		Name:     step,
		Status:   StatusPassed,
		Coverage: record.CoverageNoopTrue,
		Command:  argv,
		Detail:   detail,
		Evidence: ref,
	}
	var findings []record.Finding
	if step == StepUnit {
		findings = append(findings, record.Finding{
			ID:       stableID("qc-noop-unit", argv...),
			Severity: record.Note,
			Rule:     "qc-noop-unit",
			Message:  fmt.Sprintf("unit check is a no-op (%s): no unit tests ran", cmd),
		})
	}
	r.add(res, findings...)
	return nil
}

func renderRun(step string, argv []string, tree string, obs runner.Observation, note string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "step: %s\ncommand: %s\ntree: %s\n", step, strings.Join(argv, " "), tree)
	fmt.Fprintf(&b, "exit code: %d\ntimed out: %t\nduration: %.3fs\nsandbox: %s\n", obs.ExitCode, obs.TimedOut, obs.DurationS, obs.Sandbox)
	if note != "" {
		fmt.Fprintf(&b, "%s\n", note)
	}
	fmt.Fprintf(&b, "\n--- stdout ---\n%s\n--- stderr ---\n%s\n", obs.Stdout, obs.Stderr)
	return b.String()
}

func (r *run) command(step string, argv []string, timed bool) error {
	if len(argv) == 0 {
		r.skip(step, "no "+step+" command configured")
		return nil
	}
	if project.IsNoopCommand(argv) {
		return r.recordNoop(step, argv)
	}
	key := CacheKey(r.tree, step, argv)
	if entry, ok := readCache(r.in.Home, key); ok {
		ref, err := r.evidence(step, "cached: yes (same tree, same command; the text below is from the run that passed)\n"+entry.Output)
		if err != nil {
			return err
		}
		r.add(StepResult{Name: step, Status: StatusPassed, Coverage: record.CoverageRan, Cached: true, Command: argv, DurationS: entry.DurationS,
			Sandbox: entry.Sandbox, Detail: "same tree and command passed before", Evidence: ref})
		return nil
	}
	limit := r.in.StepTimeout
	if limit == 0 {
		limit = DefaultStepTimeout
	}
	enforcedTimed := timed && !r.in.DisableUnitLimit
	if enforcedTimed {
		limit = r.in.UnitLimit
		if limit == 0 {
			limit, _ = runner.Limit("unit")
		}
	}
	exec := r.in.Exec
	if exec == nil {
		exec = runner.Run
	}
	spec := runner.Spec{Argv: argv, Dir: r.in.Worktree, Env: r.env, Sandbox: r.sandbox, Timeout: limit, TimeInCage: enforcedTimed}
	var obs runner.Observation
	var err error
	if enforcedTimed {
		lock := r.in.Lock
		if lock.Path == "" {
			lock = runner.DefaultLock()
		}
		if lockErr := lock.Hold(func() error { obs, err = exec(spec); return nil }); lockErr != nil {
			return lockErr
		}
	} else {
		obs, err = exec(spec)
	}
	if err != nil {
		ref, evErr := r.evidence(step, fmt.Sprintf("step: %s\ncommand: %s\ntree: %s\ncould not be launched: %v\n", step, strings.Join(argv, " "), r.tree, err))
		if evErr != nil {
			return evErr
		}
		r.add(StepResult{Name: step, Status: StatusBlocked, Coverage: record.CoverageRan, Command: argv, Detail: err.Error(), Evidence: ref},
			record.Finding{ID: stableID("qc-"+step, append([]string{"launch"}, argv...)...), Severity: record.Blocking, Rule: "qc-" + step,
				Message: fmt.Sprintf("%s command could not be launched: %v", step, err)})
		return nil
	}
	if r.sandboxN == "" {
		r.sandboxN = obs.Sandbox
	}
	kind := ""
	switch {
	case obs.TimedOut:
		kind = "timeout"
	case obs.ExitCode != 0:
		kind = "exit"
	case enforcedTimed && obs.DurationS > limit.Seconds():
		kind = "slow"
	}
	text := renderRun(step, argv, r.tree, obs, "")
	ref, err := r.evidence(step, text)
	if err != nil {
		return err
	}
	dirty, err := r.dirty()
	if err != nil {
		return err
	}
	res := StepResult{Name: step, Coverage: record.CoverageRan, Command: argv, ExitCode: obs.ExitCode, DurationS: obs.DurationS, Sandbox: obs.Sandbox, Evidence: ref}
	var findings []record.Finding
	if kind == "" {
		res.Status = StatusPassed
	} else {
		res.Status = StatusFailed
		findings = append(findings, record.Finding{ID: stableID("qc-"+step, append([]string{kind}, argv...)...), Severity: record.Blocking,
			Rule: "qc-" + step, Message: failureMessage(step, kind, argv, limit, obs)})
	}
	if dirty != "" {
		res.Status = StatusFailed
		findings = append(findings, record.Finding{ID: stableID("qc-tree-modified", step, dirty), Severity: record.Blocking, Rule: "qc-tree-clean",
			Message: fmt.Sprintf("the %s command modified tracked files, so the result is not about the committed tree:\n%s", step, dirty)})
	}
	if res.Status == StatusPassed {
		if err := writeCache(r.in.Home, key, CacheEntry{Tree: r.tree, Step: step, Argv: argv, DurationS: obs.DurationS,
			Sandbox: obs.Sandbox, Output: text}); err != nil {
			return err
		}
	}
	r.add(res, findings...)
	return nil
}

func failureMessage(step, kind string, argv []string, limit time.Duration, obs runner.Observation) string {
	cmd := strings.Join(argv, " ")
	var head string
	switch kind {
	case "timeout":
		head = fmt.Sprintf("%s timed out after %s: %s", step, limit, cmd)
	case "slow":
		head = fmt.Sprintf("%s took %.1fs, over the %s limit of the tier: %s", step, obs.DurationS, limit, cmd)
	default:
		head = fmt.Sprintf("%s failed (exit %d): %s", step, obs.ExitCode, cmd)
	}
	return head + "\n" + tail(obs.Stdout+obs.Stderr, 25, 2500)
}

func tail(text string, lines, chars int) string {
	rows := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(rows) > lines {
		rows = rows[len(rows)-lines:]
	}
	out := strings.Join(rows, "\n")
	if r := []rune(out); len(r) > chars {
		out = string(r[len(r)-chars:])
	}
	return out
}

const maxCommentFindings = 100

func (r *run) inCommentScope(file string) bool {
	if len(r.in.SourceGlobs) == 0 && len(r.in.TestGlobs) == 0 {
		return true
	}
	return globs.Match(file, r.in.SourceGlobs) || globs.Match(file, r.in.TestGlobs)
}

func (r *run) commentBan(added []AddedLine) error {
	byFile := map[string]map[int]bool{}
	for _, l := range added {
		if !r.inCommentScope(l.Path) {
			continue
		}
		if byFile[l.Path] == nil {
			byFile[l.Path] = map[int]bool{}
		}
		byFile[l.Path][l.Line] = true
	}
	files := make([]string, 0, len(byFile))
	for f := range byFile {
		files = append(files, f)
	}
	slices.Sort(files)
	var log strings.Builder
	var findings []record.Finding
	unscanned, hits := []string{}, 0
	for _, file := range files {
		if engineer.LangOf(file) == engineer.LangNone {
			unscanned = append(unscanned, file)
			continue
		}
		text, err := gitio.Exec.FileAt(r.in.Worktree, r.commit, file)
		if err != nil {
			return err
		}
		lines := make([]int, 0, len(byFile[file]))
		for line := range byFile[file] {
			lines = append(lines, line)
		}
		slices.Sort(lines)
		var ranges []gitio.LineRange
		for _, line := range lines {
			ranges = append(ranges, gitio.LineRange{From: line, To: line})
		}
		for _, c := range engineer.AddedComments(file, string(text), ranges, nil) {
			hits++
			fmt.Fprintf(&log, "%s:%d: %s\n", file, c.Line, c.Text)
			if len(findings) < maxCommentFindings {
				findings = append(findings, record.Finding{ID: stableID("qc-comment", file, c.Text), Severity: record.Blocking,
					Rule: "comment-ban", Path: file, Line: c.Line,
					Message: fmt.Sprintf("%s:%d adds a code comment: %s", file, c.Line, c.Text)})
			}
		}
	}
	text := fmt.Sprintf("step: %s\nfiles with added lines in scope: %d\nadded comment lines: %d\nnot scanned (no comment syntax known): %s\n\n%s",
		StepCommentBan, len(files), hits, strings.Join(unscanned, ", "), log.String())
	ref, err := r.evidence(StepCommentBan, text)
	if err != nil {
		return err
	}
	status := StatusPassed
	if hits > 0 {
		status = StatusFailed
	}
	detail := fmt.Sprintf("%d added comment line(s) in %d file(s) read", hits, len(files)-len(unscanned))
	if len(unscanned) > 0 {
		detail += fmt.Sprintf("; %d file(s) with unknown comment syntax not read", len(unscanned))
	}
	r.add(StepResult{Name: StepCommentBan, Status: status, Coverage: record.CoverageRan, Detail: detail, Evidence: ref}, findings...)
	return nil
}

func (r *run) testGuard(added []AddedLine) error {
	if len(r.in.TestGlobs) == 0 {
		r.skip(StepTestGuard, "no test globs configured")
		return nil
	}
	findings, log, err := GuardTests(r.in.Worktree, r.in.Base, r.commit, r.in.TestGlobs, added)
	if err != nil {
		return err
	}
	ref, err := r.evidence(StepTestGuard, "step: "+StepTestGuard+"\n"+log)
	if err != nil {
		return err
	}
	status := StatusPassed
	if len(findings) > 0 {
		status = StatusFailed
	}
	r.add(StepResult{Name: StepTestGuard, Status: status, Coverage: record.CoverageRan, Detail: fmt.Sprintf("%d finding(s)", len(findings)), Evidence: ref}, findings...)
	return nil
}

var fixedNotDone = []string{
	"Affected-test selection (vitest related) and per-test CPU: the whole unit tier runs every time.",
	"The existing-test guard does not see a test that keeps its name but asserts less.",
}

func (r *run) report(started time.Time) error {
	res := &r.res
	res.Verdict = record.Pass
	for _, f := range res.Findings {
		if f.Severity == record.Blocking {
			res.Verdict = record.Fail
		}
	}
	for _, s := range res.Steps {
		if s.Status == StatusBlocked {
			res.Verdict = record.Blocked
		}
	}
	rep := record.RoleReport{Role: "qc", Request: r.in.Request, Lane: r.in.Lane, Step: "static", Verdict: res.Verdict,
		Next: "Deslop and the other checks", Findings: res.Findings, Evidence: r.refs, Started: started, Ended: time.Now()}
	rep.Did = append(rep.Did, fmt.Sprintf("Checked commit %.12s (tree %.12s) against base %.12s.", r.commit, r.tree, r.in.Base))
	if r.sandboxN != "" {
		rep.Did = append(rep.Did, "Ran project commands in the "+r.sandboxN+" cage.")
	}
	for _, s := range res.Steps {
		line := fmt.Sprintf("%s: %s", s.Name, s.Status)
		switch {
		case s.Coverage == record.CoverageNoopTrue:
			line += fmt.Sprintf(" (no-op command %s)", strings.Join(s.Command, " "))
		case s.Cached:
			line += " (reused: same tree and command passed before)"
		case s.DurationS > 0:
			line += fmt.Sprintf(" in %.1fs", s.DurationS)
		}
		if s.Name == StepUnit && !s.Cached && s.Coverage == record.CoverageRan {
			switch {
			case r.in.DisableUnitLimit:
				line += " (no unit time limit)"
			case r.in.UnitLimit > 0:
				line += fmt.Sprintf(" (limit %s, project preference)", r.in.UnitLimit)
			default:
				limit, _ := runner.Limit("unit")
				line += fmt.Sprintf(" (limit %s, %s)", limit, runner.LimitSource("unit"))
			}
		}
		if s.Detail != "" && s.Status != StatusPassed {
			line += " - " + s.Detail
		}
		rep.Did = append(rep.Did, line)
		switch s.Status {
		case StatusPassed:
			if s.Coverage == record.CoverageNoopTrue {
				if s.Name == StepUnit {
					rep.NotDone = append(rep.NotDone, fmt.Sprintf("QC unit check is a no-op (%s): no unit tests ran.", strings.Join(s.Command, " ")))
				} else {
					rep.NotDone = append(rep.NotDone, fmt.Sprintf("QC %s check is a no-op (%s): step did not verify real behavior.", s.Name, strings.Join(s.Command, " ")))
				}
			} else {
				rep.Done = append(rep.Done, s.Name+" passed")
			}
		case StatusSkipped:
			rep.NotDone = append(rep.NotDone, fmt.Sprintf("%s skipped: %s.", s.Name, s.Detail))
		}
	}
	rep.Checks = res.CheckResults()
	rep.NotDone = append(rep.NotDone, fixedNotDone...)
	switch res.Verdict {
	case record.Fail:
		rep.Next = fmt.Sprintf("Engineer fixes the %d blocking finding(s), then QC runs again.", len(res.Blocking()))
	case record.Blocked:
		rep.Next = "Fix the environment or the command that could not be launched, then QC runs again."
	}
	rep.Cost.Seconds = rep.Ended.Sub(started).Seconds()
	ref, err := r.in.Home.WriteReport(rep)
	if err != nil {
		return err
	}
	res.Report = ref
	return nil
}
