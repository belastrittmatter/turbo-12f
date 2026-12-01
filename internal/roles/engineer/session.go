package engineer

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/docs"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/workersession"
)

var ompTools = []string{"read", "grep", "glob", "edit", "write", "bash"}

type sessionResult struct {
	outcome     omprpc.Outcome
	final       *Final
	escalation  string
	options     []string
	recommended string
	// checked: the factory checked the session's last engineer_done; candidate and failures are what it found.
	checked   bool
	candidate string
	failures  []Failure
}

type promptData struct {
	Brief, Build, UnitFiles, Typecheck, Lint, Unit, E2E string
	TestGlobs, SourceGlobs, ProtectedPaths              []string
	RequirementIDs, ScenarioIDs                         []string
	DiffCapLines                                        int
	Resume, Failures, PreviousSummary                   string
}

func argvText(argv []string) string { return strings.Join(argv, " ") }

func (r *run) renderPrompt(failures, previous string) (string, error) {
	in := r.in
	data := promptData{
		Brief: strings.TrimSpace(in.Brief), Build: argvText(in.Commands.Build), UnitFiles: argvText(in.Commands.UnitFiles),
		Typecheck: argvText(in.Commands.Typecheck), Lint: argvText(in.Commands.Lint), Unit: argvText(in.Commands.Unit), E2E: argvText(in.Commands.E2E),
		TestGlobs: in.TestGlobs, SourceGlobs: in.SourceGlobs, ProtectedPaths: in.ProtectedPaths,
		RequirementIDs: in.RequirementIDs, ScenarioIDs: in.ScenarioIDs, DiffCapLines: in.DiffCapLines,
		Resume: strings.TrimSpace(in.Resume), Failures: failures, PreviousSummary: previous,
	}
	if failures != "" {
		data.Resume = ""
	}
	var b strings.Builder
	if err := r.promptTmpl.Execute(&b, data); err != nil {
		return "", fmt.Errorf("engineer prompt %s: %w", PromptFile, err)
	}
	return b.String(), nil
}

func (r *run) onCall(sess *sessionResult) omprpc.OnCall {
	ctx := FinalContext{Brief: r.in.Brief, Worktree: r.in.Worktree, TestGlobs: r.in.TestGlobs,
		RequirementIDs: r.in.RequirementIDs, ScenarioIDs: r.in.ScenarioIDs}
	return func(name string, args map[string]any) (bool, string, bool) {
		switch name {
		case ToolDone:
			f, err := CheckFinal(args, ctx)
			if err != nil {
				return false, err.Error(), false
			}
			sess.final = &f
			candidate, failures, err := r.check(f.Summary)
			if err != nil {
				r.gateErr = err
				return true, "accepted", true
			}
			sess.checked, sess.candidate, sess.failures = true, candidate, failures
			overCap := slices.ContainsFunc(failures, func(f Failure) bool { return f.Check == CheckDiffCap })
			if len(failures) == 0 || r.rounds > r.in.FixAttempts || overCap && r.trimOffered {
				return true, "accepted", true
			}
			if overCap {
				r.trimOffered = true
				return false, fmt.Sprintf("Your change is %d added production source lines, over the cap of %d. If part of it is not needed for the brief, "+
					"remove that part and call engineer_done again. If all of it is needed, call engineer_done again without changing anything: the "+
					"factory keeps your code and splits the task, and each part continues from what you wrote.%s", r.res.DiffLines, r.in.DiffCapLines, otherFailures(failures)), false
			}
			return false, "The factory committed and checked your candidate, and refused it. Fix exactly these failures in this session, " +
				"change nothing unrelated, then call engineer_done again:\n\n" + failureText(failures) + r.sizeNote(), false
		case ToolEscalate:
			q, _ := args["question"].(string)
			if strings.TrimSpace(q) == "" {
				return false, "escalate needs a question naming one concrete decision", false
			}
			sess.escalation = strings.TrimSpace(q)
			sess.options = stringSliceArg(args["options"])
			if rec, _ := args["recommended"].(string); strings.TrimSpace(rec) != "" {
				sess.recommended = strings.TrimSpace(rec)
			}
			return true, "accepted", true
		}
		return false, fmt.Sprintf("unknown tool %q: finish with %s or %s", name, ToolDone, ToolEscalate), false
	}
}

// sizeNote tells a refused session how much of the diff cap its change already uses, so fixing the failures does
// not carry it over the cap unnoticed.
func (r *run) sizeNote() string {
	if r.in.DiffCapLines <= 0 {
		return ""
	}
	note := fmt.Sprintf("\n\nSize so far: %d of the %d added production source lines the cap allows.", r.res.DiffLines, r.in.DiffCapLines)
	if r.res.DiffLines*5 >= r.in.DiffCapLines*4 {
		note += " You are close to it: fix these without adding more than they need."
	}
	return note
}

func otherFailures(failures []Failure) string {
	rest := slices.DeleteFunc(slices.Clone(failures), func(f Failure) bool { return f.Check == CheckDiffCap })
	if len(rest) == 0 {
		return ""
	}
	return "\n\nThe checks also refused, and these need fixing either way:\n\n" + failureText(rest)
}

func stringSliceArg(v any) []string {
	raw, _ := v.([]any)
	var out []string
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func (r *run) runSession(attempt int, failures, previous string) (*sessionResult, error) {
	in := r.in
	prompt, err := r.renderPrompt(failures, previous)
	if err != nil {
		return nil, err
	}
	prompt += r.skillText
	sess := &sessionResult{}
	r.res.Sessions++
	n := r.res.Sessions
	r.context = append(r.context, record.ContextOf(fmt.Sprintf("engineer prompt, session %d", n), []byte(prompt)))
	if n == 1 {
		r.context = append(r.context, r.skillItems...)
	}
	transcript := filepath.Join(r.scratch, fmt.Sprintf("session-%d.transcript.jsonl", n))
	limit := in.SessionTimeout + time.Duration(in.FixAttempts+1)*CheckAllowance
	spec := omprpc.Spec{Dir: in.Worktree, Prompt: prompt, OnCall: r.onCall(sess), MaxTurns: in.MaxTurns,
		Timeout: limit, Transcript: transcript, MaxRejections: omprpc.DefaultMaxRejections + in.FixAttempts, MaxCost: in.MaxCostUSD}
	ask, err := approvals.GuardFor(in.Home, in.Request, in.Lane, Role, time.Now().Add(limit))
	if err != nil {
		return nil, err
	}
	defer approvals.EndSession(in.Home, ask)
	session := in.Session
	if session == nil {
		runFn, cleanup, err := r.realSpec(&spec, n, transcript, ask)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		session = runFn
	}
	started := time.Now()
	sess.outcome = session(spec)
	for _, u := range sess.outcome.Usage {
		r.res.Cost.Tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
		r.res.Cost.USD += u.CostUSD
	}
	what := "fix attempt"
	if attempt == 0 {
		what = "first session"
	}
	r.note("Ran %s %s (model %q): ended %s after %d turns, %d tool calls", in.Harness, what, in.Model,
		sess.outcome.Status, sess.outcome.Turns, len(sess.outcome.Calls))
	if err := r.saveTranscript(n, transcript); err != nil {
		return nil, err
	}
	if err := in.Home.SessionDone(in.Request, in.Lane, Role, Step,
		omprpc.SessionOf(fmt.Sprintf("%s-%s-%d", Role, in.Lane, n), in.Harness, in.Model, started, time.Now(), sess.outcome)); err != nil {
		return nil, err
	}
	return sess, nil
}

func (r *run) saveTranscript(n int, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	data = omprpc.TrimTranscript(data, omprpc.MaxTranscriptBytes)
	return r.evidence(fmt.Sprintf("session-%d.transcript.jsonl", n), data)
}

func (r *run) evidence(name string, data []byte) error {
	ref, err := r.in.Home.Evidence(r.in.Request, r.in.Lane, Role, fmt.Sprintf("engineer-%s-%s", r.in.Lane, name), data)
	if err != nil {
		return err
	}
	r.refs = append(r.refs, ref)
	return nil
}

func (r *run) realSpec(spec *omprpc.Spec, n int, transcript string, ask approvals.Guard) (func(omprpc.Spec) omprpc.Outcome, func(), error) {
	in := r.in
	harnessName := cmp.Or(in.Harness, DefaultHarness)
	meta, err := store.Canonical(map[string]any{"dir": "meta", "harness": harnessName, "model": in.Model, "thinking": in.Thinking, "role": Role})
	if err == nil {
		err = os.WriteFile(transcript, append(meta, '\n'), 0o600)
	}
	if err != nil {
		return nil, nil, err
	}
	policyFields := map[string]any{"read_only": append(slices.Clone(in.ProtectedPaths), in.ReadOnly...), "confine": true,
		"approvals": ask}
	if names := omprpc.ToolNames(HostTools()); len(names) > 0 {
		policyFields["allowed_tools"] = names
	}
	policy, err := store.Canonical(policyFields)
	if err != nil {
		return nil, nil, err
	}
	policyPath := filepath.Join(r.scratch, fmt.Sprintf("guard-%d.json", n))
	if err := os.WriteFile(policyPath, policy, 0o600); err != nil {
		return nil, nil, err
	}
	session := fmt.Sprintf("%s-%s-%d", Role, in.Lane, n)
	env := map[string]string{"T12_TASK_ID": in.Request, "T12_ROLE": Role, "T12_SESSION": session,
		"T12_WORKTREE": in.Worktree, "T12_GUARD_POLICY": policyPath, "T12_ROLE_KIND": Role}
	if in.Cage == nil {
		return nil, nil, fmt.Errorf("engineer: no lane cage; the agent's commands never run uncaged")
	}
	if !r.tree.ExistsAt(r.base, ".agents") {
		if err := os.RemoveAll(filepath.Join(in.Worktree, ".agents")); err != nil {
			return nil, nil, fmt.Errorf("engineer: %w", err)
		}
	}
	cageEnv, settings, err := agyrpc.CageSession(in.Cage.Exec(), in.Worktree, in.Home.Dir)
	if err != nil {
		return nil, nil, fmt.Errorf("engineer: %w", err)
	}
	maps.Copy(env, cageEnv)
	cmd := in.OmpCmd
	if harnessName == "agy" {
		cmd = in.AgyCmd
	}
	prep, err := workersession.Prepare(spec, workersession.Config{
		Role:        Role,
		Harness:     harnessName,
		Model:       in.Model,
		Thinking:    in.Thinking,
		ScratchDir:  filepath.Join(r.scratch, fmt.Sprintf("session-%d", n)),
		AgySchema:   FinalSchema(),
		AgySettings: settings,
		Tools:       ompTools,
		HostTools:   HostTools(),
		Env:         env,
		Environ:     in.Environ,
		Cmd:         cmd,
		OmpProfile:  in.OmpProfile,
		Timeout:     in.SessionTimeout,
		RealHome:    in.RealHome,
		Docs:        in.Docs,
		DocsLog:     docs.Log(r.scratch, session),
	})
	if err != nil {
		return nil, nil, err
	}
	return prep.Run, func() { r.docs = append(r.docs, prep.Finish()...) }, nil
}

func contextTags(in Input) []string {
	if hasUIContext(in) {
		return []string{"ui"}
	}
	return nil
}

func hasUIContext(in Input) bool {
	if len(in.Screens) > 0 || slices.Contains(in.RiskTags, "ui") {
		return true
	}
	for _, candidates := range [][]string{in.PlannedFiles, in.SourceGlobs} {
		for _, p := range candidates {
			switch strings.ToLower(filepath.Ext(p)) {
			case ".tsx", ".jsx", ".html", ".css", ".svelte", ".vue":
				return true
			}
		}
	}
	return false
}
