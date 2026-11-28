package codereview

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/manifesto"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Verdict string

const (
	Approve          Verdict = "approve"
	ChangesRequested Verdict = "changes-requested"
)

const (
	DefaultHarness    = readonlysession.DefaultHarness
	DefaultModel      = readonlysession.DefaultModel
	DefaultMaxCostUSD = readonlysession.DefaultMaxCostUSD
	maxDiffChars      = 60000
	PromptFile        = "prompts/code-review.md"
)

type PlanFile struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

type Input struct {
	Home         record.Home
	Request      string
	Lane         string
	Worktree     string
	Base         string
	Commit       string
	Title        string
	Criteria     []string
	ScopeNotes   string
	PlanFiles    []PlanFile
	PlanTests    []string
	TestGlobs    []string
	Static       []string
	TestCommands [][]string
	Stack        string
	Docs         bool
}

type Options struct {
	Skip                     bool
	Harness                  string
	AgyCmd, OmpCmd           []string
	Model, Thinking, Profile string
	MaxTurns                 int
	MaxCostUSD               float64
	Timeout                  time.Duration
	Environ                  []string
	RealHome                 string
	BunBin                   string
	Cage                     *sandbox.Lane
	Session                  func(omprpc.Spec) omprpc.Outcome
	NoCommands               bool
}

type Finding struct {
	ID       string `json:"id"`
	Axis     string `json:"axis"`
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Lines    [2]int `json:"lines"`
	What     string `json:"what"`
	Problem  string `json:"problem"`
	Fix      string `json:"fix"`
	Skip     string `json:"skip"`
}

func (f Finding) Message() string {
	tags := manifesto.FormatTags(manifesto.ForCodeReviewRule(f.Rule))
	return fmt.Sprintf("%s Problem: %s Fix: %s If we skip it: %s (%s)", f.What, f.Problem, f.Fix, f.Skip, tags)
}

func (f Finding) record() record.Finding {
	return record.Finding{ID: f.ID, Severity: f.Severity, Rule: f.Rule, Path: f.Path, Line: f.Lines[0], Message: f.Message()}
}

type Result struct {
	Verdict     Verdict
	Findings    []Finding
	Hypotheses  []string
	Prior       []Prior
	Skipped     bool
	Status      string
	RateLimited bool
	Report      record.Ref
	Cost        record.Cost
}

func (r Result) Blocking() []record.Finding {
	var out []record.Finding
	for _, f := range r.Findings {
		if f.Severity == record.Blocking {
			out = append(out, f.record())
		}
	}
	return out
}

var notDone = []string{
	"The open-code-review wrapper: the review is one agy (or omp) session with the rule packs, which decision #72 allows.",
	"Code review does not rerun only on what a conflict resolution changed; a rerun reviews the whole candidate.",
}

func Run(in Input, opt Options) (Result, error) {
	started := time.Now()
	if in.Home.Dir == "" || in.Request == "" {
		return Result{}, fmt.Errorf("codereview: state home and request id are required")
	}
	if opt.Skip {
		ref, err := in.Home.WriteReport(record.RoleReport{Role: "code-review", Request: in.Request, Lane: in.Lane, Step: "code-review",
			Verdict: record.Pass, Started: started, Ended: time.Now(),
			Did:     []string{"Skipped on request (Options.Skip): no script check or review session ran."},
			NotDone: []string{"The whole review: nobody read the diff."},
			Next:    "Merge queue"})
		return Result{Verdict: Approve, Skipped: true, Report: ref}, err
	}
	if in.Worktree == "" || in.Base == "" {
		return Result{}, fmt.Errorf("codereview: worktree and base commit are required")
	}
	commit, err := commitOf(in)
	if err != nil {
		return Result{}, err
	}
	scripted, err := unrequested(in, commit)
	if err != nil {
		return Result{}, err
	}
	invented, err := inventedDependencies(in, commit)
	if err != nil {
		return Result{}, err
	}
	scripted = append(scripted, invented...)
	prior, err := priorFindings(in)
	if err != nil {
		return Result{}, err
	}
	all, err := Packs()
	if err != nil {
		return Result{}, err
	}
	changed, err := gitio.Run(in.Worktree, "diff", "--name-only", "--no-renames", "-z", in.Base, commit)
	if err != nil {
		return Result{}, err
	}
	packs := packsFor(all, strings.Split(strings.TrimRight(changed, "\x00"), "\x00"), in.Stack, in.Worktree)

	ro := opt.session().WithDefaults()
	outcome, a, session, err := runSession(in, ro, commit, packs, prior, scripted)
	if err != nil {
		return Result{}, err
	}
	res := Result{Status: outcome.Status, RateLimited: outcome.Status == omprpc.StatusRateLimited, Cost: readonlysession.Cost(ro, outcome, started)}
	rep := record.RoleReport{Role: "code-review", Request: in.Request, Lane: in.Lane, Step: "code-review", Started: started,
		Cage: cageName(opt.Cage), NotDone: notDone, Context: session.Context, Docs: session.Docs}
	rep.Did = []string{fmt.Sprintf("Checked %.12s against base %.12s with the scripts: flagged out-of-plan files for review and checked new packages against lockfiles (%d finding(s)).",
		commit, in.Base, len(scripted))}
	if a == nil {
		why := outcome.Status + ": " + outcome.Detail
		rep.Verdict, rep.Next = record.Blocked, "Run the review again."
		rep.Did = append(rep.Did, fmt.Sprintf("Started a %s review session; it ended without an accepted answer (%s).", ro.Harness, why))
		rep.Findings = []record.Finding{{ID: "cr-session-" + outcome.Status, Severity: record.Blocking, Rule: "review-session",
			Message: "the review session did not finish: " + why}}
		rep.Cost, rep.Ended = res.Cost, time.Now()
		ref, werr := in.Home.WriteReport(rep)
		res.Report = ref
		if werr != nil {
			return res, werr
		}
		return res, fmt.Errorf("codereview: session %s", why)
	}
	res.Hypotheses, res.Prior = a.Hypotheses, a.Prior
	res.Findings = dedupe(append(scripted, a.Findings...))
	res.Verdict = Approve
	if len(res.Blocking()) > 0 {
		res.Verdict = ChangesRequested
	}
	var packIDs []string
	for _, p := range packs {
		packIDs = append(packIDs, fmt.Sprintf("%s v%d", p.ID, p.Version))
	}
	data, err := json.MarshalIndent(map[string]any{"verdict": res.Verdict, "hypotheses": res.Hypotheses, "prior": res.Prior,
		"findings": res.Findings, "packs": packIDs, "session": session}, "", "  ")
	if err != nil {
		return res, err
	}
	ev, err := in.Home.Evidence(in.Request, in.Lane, "code-review", fmt.Sprintf("code-review-%.12s.json", commit), data)
	if err != nil {
		return res, err
	}
	rep.Evidence = []record.Ref{ev}
	for _, f := range res.Findings {
		rep.Findings = append(rep.Findings, f.record())
	}
	rep.Did = append(rep.Did,
		fmt.Sprintf("Ran one read-only %s review session with the rule packs %s after %d turn(s).", ro.Harness, strings.Join(packIDs, ", "), outcome.Turns),
		"Its hypotheses: "+strings.Join(res.Hypotheses, " | "))
	for _, p := range res.Prior {
		rep.Did = append(rep.Did, fmt.Sprintf("Earlier finding %s: %s (%s).", p.ID, p.Status, p.Evidence))
	}
	rep.Ended, rep.Cost = time.Now(), res.Cost
	if res.Verdict == Approve {
		rep.Verdict, rep.Next = record.Pass, "Merge queue"
		rep.Done = []string{"No blocking finding on the spec or the standards axis, every new package is in the lockfile"}
	} else {
		rep.Verdict, rep.Next = record.Fail, "The blocking findings go back to the lane, then Code review runs again and checks them first."
	}
	res.Report, err = in.Home.WriteReport(rep)
	return res, err
}

func priorFindings(in Input) ([]record.Finding, error) {
	reports, err := in.Home.Reports(in.Request)
	if err != nil {
		return nil, err
	}
	var last []record.Finding
	for _, r := range reports {
		if r.Role == "code-review" && r.Lane == in.Lane {
			last = nil
			if r.Verdict == record.Fail {
				for _, f := range r.Findings {
					if f.Severity == record.Blocking && f.Rule != "unrequested" && f.Rule != "invented-dependency" {
						last = append(last, f)
					}
				}
			}
		}
	}
	return last, nil
}

func commitOf(in Input) (string, error) {
	ref := in.Commit
	if ref == "" {
		ref = "HEAD"
	}
	return gitio.Run(in.Worktree, "rev-parse", "--verify", ref+"^{commit}")
}

func read(name string) ([]byte, error) { return fs.ReadFile(factory.Files, name) }

func prompt(in Input, commit string, packs []Pack, prior []record.Finding, scripted []Finding) (string, error) {
	role, err := read(PromptFile)
	if err != nil {
		return "", err
	}
	stat, err := gitio.Run(in.Worktree, "diff", "--stat", "--no-color", in.Base, commit)
	if err != nil {
		return "", err
	}
	diff, err := gitio.Run(in.Worktree, "diff", "--no-color", "--no-renames", in.Base, commit)
	if err != nil {
		return "", err
	}
	truncated := false
	if r := []rune(diff); len(r) > maxDiffChars {
		diff, truncated = string(r[:maxDiffChars]), true
	}
	priorOut := []map[string]any{}
	for _, f := range prior {
		priorOut = append(priorOut, map[string]any{"id": f.ID, "rule": f.Rule, "path": f.Path, "line": f.Line, "finding": f.Message})
	}
	scriptOut := []string{}
	for _, f := range scripted {
		scriptOut = append(scriptOut, f.Rule+" "+f.Path+": "+f.Problem)
	}
	ctx := map[string]any{
		"task": in.Request + "/" + in.Lane, "title": in.Title, "requirements": nonNil(in.Criteria),
		"plan_files": in.PlanFiles, "static": nonNil(in.Static), "script_findings": scriptOut,
		"candidate":  map[string]any{"base": in.Base, "commit": commit, "diff_stat": stat, "diff": diff, "diff_truncated": truncated},
		"rule_packs": packs, "prior_findings": priorOut,
		"notes": "The diff is also `git diff " + in.Base + " " + commit + "` in the worktree. Script findings are already recorded: do not repeat them.",
	}
	if s := strings.TrimSpace(in.ScopeNotes); s != "" {
		ctx["scope_notes"] = s
	}
	data, err := store.Canonical(ctx)
	if err != nil {
		return "", err
	}
	return string(role) + "\n--- context (JSON) ---\n" + string(data) + "\n", nil
}

func cageName(l *sandbox.Lane) string {
	if l == nil {
		return ""
	}
	return l.String()
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (o Options) session() readonlysession.Options {
	return readonlysession.Options{Harness: o.Harness, AgyCmd: o.AgyCmd, OmpCmd: o.OmpCmd, Model: o.Model, Thinking: o.Thinking,
		Profile: o.Profile, MaxTurns: o.MaxTurns, MaxCostUSD: o.MaxCostUSD, Timeout: o.Timeout, Environ: o.Environ,
		RealHome: o.RealHome, BunBin: o.BunBin, Cage: o.Cage, Session: o.Session, NoCommands: o.NoCommands}
}

func runSession(in Input, o readonlysession.Options, commit string, packs []Pack, prior []record.Finding, scripted []Finding) (omprpc.Outcome, *answer, readonlysession.Info, error) {
	text, err := prompt(in, commit, packs, prior, scripted)
	if err != nil {
		return omprpc.Outcome{}, nil, readonlysession.Info{}, err
	}
	rules := ruleIDs(packs)
	var final *answer
	outcome, accepted, info, err := readonlysession.Run(readonlysession.Spec{
		Home: in.Home, Request: in.Request, Lane: in.Lane, Worktree: in.Worktree, Role: "review", ReportRole: "code-review", Step: "code-review", ID: commit[:12], Prompt: text,
		Tool: ToolName, Args: argsSchema(rules), TestCommands: in.TestCommands, Skills: "code-review", Docs: in.Docs,
		Description: "Hand back the review: your hypotheses, the status of every earlier finding, the findings in four plain parts, and the verdict. Call it once.",
		Check: func(args map[string]any) string {
			a, problem := checkAnswer(ToolName, args, rules, prior)
			if a != nil {
				final = a
			}
			return problem
		},
	}, o)
	if err != nil || !accepted {
		return outcome, nil, info, err
	}
	return outcome, final, info, nil
}
