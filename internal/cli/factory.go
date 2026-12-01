package cli

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func init() {
	commands["ask"] = command{"[--home DIR] ((--project-dir DIR | --repo OWNER/REPO|URL) [--issue OWNER/REPO#N|URL]... [--source OWNER/REPO#N] [--image PATH]... [--json] [TEXT] | --conversation ID [--answer TEXT] [--add-issue REF]... [--remove-issue REF]... [--set-issues REF]... [--image PATH]... [--json])", cmdAsk}
	commands["confirm"] = command{"[--home DIR] --conversation ID --acceptor NAME [--project-dir DIR] [--name SLUG] [--github OWNER/NAME]", cmdConfirm}
	commands["run"] = command{"[--home DIR] --conversation ID [--skip-review]", cmdRun}
}

type runSession struct {
	e          env
	h          record.Home
	b          binding
	p          project.Project
	prefs      project.Preferences
	au         project.Autonomy
	cmds       project.Commands
	change     spec.Change
	rules      strategist.Rules
	adapter    string
	image      string
	features   map[string]string
	screenIDs  []string
	checkSlots int
	skipReview bool

	outMu sync.Mutex
	mu    sync.Mutex
	lanes map[string]*sandbox.Lane
	// installed are the worktrees whose dependencies this run installed (runSession.ensureDeps).
	installed map[string]bool
	// checked are the QC and UI check outcomes each lane's candidate earned inside its Engineer session.
	checked map[string]sessionChecks
	// gateSlots bounds the in-session checks running at once (engineerGate).
	gateSlots chan struct{}
	plans     map[string]*analyzer.Plan
	deploys   *devops.Batch
	runAgain  bool
}

func (s *runSession) stopCages() {
	s.mu.Lock()
	lanes := maps.Clone(s.lanes)
	s.mu.Unlock()
	for _, l := range lanes {
		if err := l.Stop(); err != nil {
			fmt.Fprintf(s.e.stderr, "warning: lane cage %s was not removed: %v\n", l.Name, err)
		}
	}
}

func (s *runSession) say(c orchestrator.Ctx, format string, args ...any) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	fmt.Fprintf(s.e.stdout, "[%s] "+format, append([]any{c.Lane}, args...)...)
}

func (s *runSession) asked(c orchestrator.Ctx, asker, question string) {
	s.outMu.Lock()
	defer s.outMu.Unlock()
	fmt.Fprintf(s.e.stdout, "\nthe %s asks: %s\nanswer with `t12 run --home %s --request %s --answer \"...\"`\n", strings.ToUpper(asker[:1])+asker[1:], question, s.h.Dir, c.Request)
}

func (s *runSession) laneCage(c orchestrator.Ctx) (string, *sandbox.Lane, error) {
	wt, err := filepath.EvalSymlinks(c.Worktree)
	if err != nil {
		return "", nil, err
	}
	s.mu.Lock()
	l := s.lanes[wt]
	s.mu.Unlock()
	if l != nil {
		return wt, l, nil
	}
	cenv, err := sandbox.VerificationEnv(s.h.Dir, "lane-"+c.Request+"-"+c.Lane)
	if err != nil {
		return "", nil, err
	}
	if err := projectenv.Open(s.h).Inject(cenv, s.p.Name, projectenv.Development); err != nil {
		return "", nil, err
	}
	common, err := gitio.Run(wt, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", nil, err
	}
	laneImage := s.p.CageImage
	if laneImage == "" {
		laneImage = sandbox.DefaultDockerImage
	}
	l, err = sandbox.StartLane(sandbox.LaneSpec{Label: c.Request, Image: laneImage, Worktree: wt, VerifyHome: cenv["HOME"], TempDir: cenv["TMPDIR"],
		Env: runner.ContainerEnv(cenv), ReadOnly: []string{common}})
	if err != nil {
		return "", nil, err
	}
	s.mu.Lock()
	s.lanes[wt] = l
	s.mu.Unlock()
	s.say(c, "lane cage: %s\n", l)
	return wt, l, nil
}

func (s *runSession) setPlan(lane string, plan *analyzer.Plan) {
	s.mu.Lock()
	s.plans[lane] = plan
	s.mu.Unlock()
}

func (s *runSession) planOf(c orchestrator.Ctx) (*analyzer.Plan, error) {
	s.mu.Lock()
	p := s.plans[c.Lane]
	s.mu.Unlock()
	if p != nil {
		return p, nil
	}
	p, err := rollup.Plan(s.h, c.Request, c.Lane)
	s.mu.Lock()
	s.plans[c.Lane] = p
	s.mu.Unlock()
	return p, err
}

func (s *runSession) cfgAt(rev string) (project.Config, []byte, error) {
	pj, err := project.ConfigAt(s.b.repo, rev)
	if err != nil {
		return project.Config{}, nil, err
	}
	prefs, err := gitio.Exec.FileAt(s.b.repo, rev, project.PreferencesPath)
	if err != nil {
		return project.Config{}, nil, err
	}
	cfg, problems := project.Parse(pj, prefs)
	if len(problems) > 0 {
		return cfg, nil, fmt.Errorf("project config at %s: %s", rev, strings.Join(problems, "; "))
	}
	return cfg, prefs, nil
}

func (s *runSession) qcInput(c orchestrator.Ctx) qc.Input {
	return qc.Input{
		Home: s.h, Request: c.Request, Lane: c.Lane, Worktree: c.Worktree, Base: c.Base,
		Commands:  qc.Commands{Build: s.cmds.Build, Typecheck: s.cmds.Typecheck, Lint: s.cmds.Lint, Unit: s.cmds.Unit, Mutate: s.cmds.Mutate, E2E: s.cmds.E2E},
		TestGlobs: s.p.Globs.Test, SourceGlobs: s.p.Globs.Source, Adapter: s.adapter, Image: s.image, Features: s.features, Screens: e2e.Screens(s.change),
		UnitLimit: s.prefs.UnitTimeout(), DisableUnitLimit: s.prefs.QC.UnitTimeoutS == 0,
	}
}

func (s *runSession) roAgent(role string, cage *sandbox.Lane) readonlysession.Options {
	rm := s.prefs.Roles.For(role)
	return readonlysession.Options{
		Harness:  rm.Harness,
		Model:    rm.Model,
		Thinking: rm.Thinking,
		Cage:     cage,
	}
}

func (s *runSession) strategistDecide(call orchestrator.StrategistCall) (orchestrator.StrategistChoice, error) {
	wt, cage, err := s.laneCage(call.Ctx)
	if err != nil {
		return orchestrator.StrategistChoice{}, err
	}
	var earlier []string
	events, err := s.h.Events(call.Ctx.Request)
	if err != nil {
		return orchestrator.StrategistChoice{}, err
	}
	for _, ev := range events {
		if ev.Type == orchestrator.EvSendBack && ev.Lane == call.Ctx.Lane {
			if r, _ := ev.Detail["resume"].(string); r != "" {
				earlier = append(earlier, r)
			}
		}
	}
	d, err := strategist.Decide(strategist.AgentInput{Home: s.h, Request: call.Ctx.Request, Lane: call.Ctx.Lane, Worktree: wt,
		TaskTitle: call.Ctx.Task.Title, Step: call.Step, Findings: call.Findings, Repeat: call.Repeat, Earlier: earlier, Rules: s.rules,
		Agent: s.roAgent("strategist", cage)})
	if err != nil {
		return orchestrator.StrategistChoice{}, err
	}
	s.say(call.Ctx, "strategist: %s findings go to the %s (%s)\n", call.Step, d.Route, d.Reason)
	if d.Proposal != nil {
		s.say(call.Ctx, "strategist: proposed the rule %s; an Operator approves it with `t12 rules approve`\n", d.Proposal.Rule)
	}
	return orchestrator.StrategistChoice{Route: d.Route, Guidance: d.Guidance, Reason: d.Reason}, nil
}

func (s *runSession) liveCapacity() (orchestrator.Capacity, error) {
	live, _, err := s.cfgAt("refs/heads/" + s.p.Branches.Staging)
	if err != nil {
		return orchestrator.Capacity{}, err
	}
	c := orchestrator.Capacity{AgentSlots: live.Preferences.Capacity.AgentSlots, CheckSlots: live.Preferences.Capacity.CheckSlots}
	if c.CheckSlots == 0 {
		c.CheckSlots = s.checkSlots
	}
	return c, nil
}

func (s *runSession) releaseStale() (bool, error) {
	tree, err := gitio.Exec.RevParse(s.b.repo, s.p.Branches.Staging+"^{tree}")
	if err != nil {
		return false, err
	}
	_, stored, err := release.LedgerOf(s.h, s.p.Name).LoadChecks(tree)
	return !stored, err
}

func cmdRun(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	skipReview := set.Bool("skip-review", false, "Code review writes a stub report without a model session")
	answer := set.String("answer", "", "answer to the Engineer's open question")
	lane := set.String("lane", "", "lane id to direct --answer to (optional)")
	by := set.String("by", "", "who answers: observer when the Observer answers (t12 ui passes it); empty is a person")
	sprint := set.Int("sprint", 0, "run only tasks up to this sprint checkpoint (0 runs all sprints)")
	releaseOnly := set.Bool("release", false, "run only the release: its checks on the staging tip, the gate and the pull request body")
	if err := parse(set, args, "conversation"); err != nil {
		return err
	}
	h, unlock, err := e.openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	err = withRunLocks(h, *req, func() error {
		if *answer != "" {
			if err := orchestrator.AnswerLane(h, *req, *lane, *answer, *by); err != nil {
				return err
			}
		}
		b, err := boundProject(h, *req)
		if err != nil {
			return err
		}
		if _, err := devops.UseHostToolchain(); err != nil {
			return err
		}
		s := &runSession{
			e: e, h: h, b: b, skipReview: *skipReview,
			lanes: map[string]*sandbox.Lane{}, plans: map[string]*analyzer.Plan{},
		}
		snapshot := b.confirmed
		if snapshot == "" {
			snapshot = "main"
		}
		pc, prefsJSON, err := s.cfgAt(snapshot)
		if err != nil {
			return err
		}
		s.h.Preferences = store.SHA256(prefsJSON)
		s.p, s.prefs, s.cmds = pc.Project, pc.Preferences, pc.Project.Commands
		s.au = s.prefs.ResolveAutonomy(os.Getenv(project.AutonomyEnv))
		defer reportRunToBench(s.h, *req, s.prefs, e.stdout)()
		if s.adapter, s.image, err = sandbox.ResolveAdapter(sandbox.OSHost, "", s.p.CageImage); err != nil {
			return err
		}
		if s.change, err = spec.LoadAt(b.repo, s.p.Branches.Staging, b.change); err != nil {
			return err
		}
		var tasks []strategist.Task
		if existing, err := orchestrator.Tasks(s.h, *req); err != nil {
			return err
		} else if len(existing) > 0 {
			tasks = existing
		} else if !*releaseOnly {
			var planned bool
			var warn string
			tasks, planned, warn, err = strategist.Route(strategist.RouteInput{
				Home:         s.h,
				Request:      *req,
				Repo:         b.repo,
				Staging:      s.p.Branches.Staging,
				Change:       s.change,
				DiffCapLines: s.prefs.Budgets.DiffCapLines,
				AgentSlots:   s.prefs.Capacity.AgentSlots,
				Harness:      s.prefs.Roles.Default.Harness,
				Model:        s.prefs.Roles.Default.Model,
				Thinking:     s.prefs.Roles.Default.Thinking,
				SkipAgent:    *skipReview,
			})
			if warn != "" {
				fmt.Fprintf(e.stderr, "warning: %s\n", warn)
			}
			if err != nil {
				return err
			}
			if planned {
				fmt.Fprintf(e.stdout, "strategist: planned %d lane(s)\n", len(tasks))
			}
			if err := orchestrator.QueueTasks(s.h, *req, tasks); err != nil {
				return err
			}
		}
		base, err := strategist.BaseRules()
		if err != nil {
			return err
		}
		if s.rules, err = base.WithProject(s.prefs.Strategist.Rules); err != nil {
			return fmt.Errorf("%s strategist.rules: %w", project.PreferencesPath, err)
		}
		s.features = e2e.Features(s.change, nil)
		maps.Copy(s.features, e2e.Support(s.change))
		for _, t := range e2e.Screens(s.change) {
			s.screenIDs = append(s.screenIDs, t.Screen)
		}
		if err := sandbox.RemoveLanes(*req); err != nil {
			fmt.Fprintf(e.stderr, "warning: old lane cages of %s were not removed: %v\n", *req, err)
		}
		defer s.stopCages()
		s.deploys = &devops.Batch{DryRun: func(lane, commit string) (devops.DeployResult, error) {
			return devops.DeployDryRun(s.h, devops.DeploySpec{Request: *req, Lane: lane, RepoDir: b.repo, Commit: commit, Image: s.p.CageImage})
		}}
		s.checkSlots = s.prefs.Capacity.CheckSlots
		if s.checkSlots == 0 && s.adapter == "docker" {
			if n := sandbox.DockerCPUs(); n > 0 {
				s.checkSlots = max(1, n/2)
			}
		}
		flow, err := orchestrator.ChooseFlow(s.h, *req, s.prefs.Flow)
		if err != nil {
			return fmt.Errorf("%s flow: %w", project.PreferencesPath, err)
		}
		fmt.Fprintf(e.stdout, "flow: %s (%s)\n", flow.Name, strings.Join(flow.Steps, ", "))
		steps := s.steps()
		cfg := orchestrator.Config{
			Home: s.h, Request: *req, Repo: b.repo, Staging: s.p.Branches.Staging,
			FixAttempts: s.au.FixAttempts, Tokens: s.au.RetryTokens, Tasks: tasks, Rules: s.rules,
			StepRetries: s.au.StepRetries, AnswerQuestions: s.au.AnswerQuestions,
			Capacity: orchestrator.Capacity{AgentSlots: s.prefs.Capacity.AgentSlots, CheckSlots: s.checkSlots},
			Overlap:  s.prefs.Capacity.Overlap, QuietWindow: time.Duration(s.prefs.Capacity.QuietWindowS) * time.Second,
			MaxSprint: *sprint,
			Asked:     s.asked, ReleaseStale: s.releaseStale, LiveCapacity: s.liveCapacity,
			Paused: func(lane, step, reason string) {
				s.say(orchestrator.Ctx{Lane: lane}, "paused as a Problem at %s: %s; the other lanes carry on\n", step, reason)
			},
		}
		// The team routes a failed check by its rules alone: QA's findings go back to the Developer, a part too big
		// for one change goes back to the Tech Lead. Classic asks the Strategist when no rule decides.
		if !*skipReview && flow.Name != orchestrator.Team.Name {
			cfg.Strategist = s.strategistDecide
		}
		if *releaseOnly {
			out, err := steps[orchestrator.Release](orchestrator.Ctx{Request: *req, Lane: orchestrator.ReleaseLane, Staging: s.p.Branches.Staging})
			if err != nil {
				return err
			}
			if out.Verdict != record.Pass {
				var msgs []string
				for _, f := range out.Findings {
					msgs = append(msgs, f.Message)
				}
				fmt.Fprintf(e.stdout, "release: %s: %s\n", out.Verdict, strings.Join(msgs, "; "))
				return errFailed
			}
			if !s.runAgain {
				return nil
			}
			err = nil
		} else {
			err = orchestrator.Run(cfg, steps)
		}
		for pass := 0; err == nil && s.runAgain && pass < 3; pass++ {
			s.runAgain = false
			fmt.Fprintf(e.stdout, "\nthe release started fix lanes: running them\n")
			err = orchestrator.Run(cfg, steps)
		}
		if errors.Is(err, orchestrator.ErrBlocked) {
			fmt.Fprintf(e.stdout, "\nblocked: %v\nsee `t12 request report --home %s --request %s`\n", err, s.h.Dir, *req)
			return errFailed
		}
		if errors.Is(err, orchestrator.ErrWaiting) {
			parked, perr := parkedLanes(s.h, *req)
			if perr != nil {
				return perr
			}
			fmt.Fprintf(e.stdout, "\n%v\n", err)
			for lane, why := range parked {
				fmt.Fprintf(e.stdout, "- lane %s: %s\n", lane, why)
			}
			fmt.Fprintf(e.stdout, "after the OK, run `t12 run --home %s --conversation %s` again\n", s.h.Dir, *req)
			return errFailed
		}
		if err != nil {
			return err
		}
		paused, err := orchestrator.Paused(s.h, *req)
		if err != nil {
			return err
		}
		ids := slices.Sorted(maps.Keys(paused))
		for _, id := range ids {
			fmt.Fprintf(e.stdout, "paused: %s: %s\n", id, paused[id])
		}
		if *sprint > 0 {
			if allTasks, terr := orchestrator.Tasks(s.h, *req); terr == nil && slices.ContainsFunc(allTasks, func(t strategist.Task) bool { return t.Sprint > *sprint }) {
				fmt.Fprintf(e.stdout, "sprint %d checkpoint complete on %s\n", *sprint, s.p.Branches.Staging)
			}
		}
		fmt.Fprintf(e.stdout, "\ndone. report: t12 request report --home %s --request %s\n", s.h.Dir, *req)
		return nil
	})
	if err == nil || errors.Is(err, errFailed) {
		recordOutcomesBestEffort(e, h, *req)
	}
	return err
}

func recordOutcomesBestEffort(e env, h record.Home, reqs ...string) {
	if _, err := rollup.RecordOutcomesFor(h, reqs...); err != nil {
		fmt.Fprintf(e.stderr, "warning: could not record decision outcomes: %v\n", err)
	}
}
