package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/explorer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/roles/redteam"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/roles/uicheck"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/served"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func (s *runSession) stepRelease(c orchestrator.Ctx) (orchestrator.Outcome, error) {
	checks, err := s.releaseChecks(c)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	for _, k := range checks.Checks {
		s.say(c, "release check %s: %s (%d blocking finding(s))\n", k.Name, k.Verdict, k.Findings)
	}
	if slices.ContainsFunc(checks.Checks, func(k release.Check) bool { return k.Verdict != string(record.Pass) }) {
		again, err := s.fixRelease(c, checks)
		if err != nil {
			return orchestrator.Outcome{}, err
		}
		s.runAgain = s.runAgain || again
	}
	gate, carried, _, err := release.GateFor(s.h, c.Request)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	plain, err := rollup.Plain(s.h, c.Request)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	for _, p := range rollup.Lint(plain) {
		fmt.Fprintf(s.e.stderr, "warning: plain report: %s (%s)\n", p.Message, p.Where)
	}
	detailed, err := rollup.DetailedWithoutBrief(s.h, c.Request)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	reqs := []string{c.Request}
	for _, k := range carried {
		if !slices.Contains(reqs, k.Request) {
			reqs = append(reqs, k.Request)
		}
	}
	closes, err := release.ClosingIssues(s.h, reqs...)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	body, err := release.RenderPRBody(s.h, c.Request, gate, &checks, plain, detailed, closes)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	hits, err := deslop.CheckProse("release-pr-body.md", body)
	if err != nil {
		return orchestrator.Outcome{}, err
	}
	for _, ph := range hits {
		fmt.Fprintf(s.e.stderr, "warning: release PR body (%s): %s\n", ph.Rule, ph.Detail)
	}
	r, err := release.Open(release.Input{Home: s.h, Request: c.Request, Lane: c.Lane, Repo: s.b.repo, Slug: s.b.github,
		Staging: s.p.Branches.Staging, Main: s.p.Branches.Main, Body: body, Adopted: isAdoptedExistingRepo(s.b.repo, s.p)})
	if err != nil {
		return orchestrator.Outcome{Verdict: record.Blocked, Findings: []record.Finding{{ID: "release", Severity: record.Blocking, Message: err.Error()}}}, nil
	}
	state := "red: " + strings.Join(gate.Reasons, "; ")
	if gate.Green {
		state = "green"
	}
	fmt.Fprintf(s.e.stdout, "release pull request: %s\nrelease gate: %s\n", r.URL, state)
	return orchestrator.Outcome{Verdict: record.Pass, Detail: map[string]any{"url": r.URL, "gate_green": gate.Green, "tree": gate.Tree}}, nil
}

func (s *runSession) releaseChecks(c orchestrator.Ctx) (release.Checks, error) {
	commit, err := gitio.Exec.RevParse(s.b.repo, s.p.Branches.Staging)
	if err != nil {
		return release.Checks{}, err
	}
	tree, err := gitio.Exec.RevParse(s.b.repo, commit+"^{tree}")
	if err != nil {
		return release.Checks{}, err
	}
	ledger := release.LedgerOf(s.h, s.p.Name)
	if cached, ok, err := ledger.LoadChecks(tree); err != nil || (ok && (cached.Pass() || cached.Factory == factoryBuild())) {
		return cached, err
	}
	base, err := gitio.Exec.RevParse(s.b.repo, s.p.Branches.Main)
	if err != nil {
		return release.Checks{}, err
	}
	wt := filepath.Join(s.h.Dir, "worktrees", c.Request+"@"+orchestrator.ReleaseLane)
	if _, err := os.Stat(wt); os.IsNotExist(err) {
		if _, err := gitio.Run(s.b.repo, "worktree", "add", "-q", "--detach", wt, commit); err != nil {
			return release.Checks{}, err
		}
	} else if _, err := gitio.Run(wt, "checkout", "-q", "--detach", commit); err != nil {
		return release.Checks{}, err
	}
	if wt, err = filepath.EvalSymlinks(wt); err != nil {
		return release.Checks{}, err
	}
	rc := c
	rc.Lane, rc.Worktree, rc.Base = orchestrator.ReleaseLane, wt, base
	checks := release.Checks{Tree: tree, Commit: commit, At: float64(time.Now().UnixMilli()) / 1000, Factory: factoryBuild()}
	inst, err := devops.Install(s.h, devops.InstallSpec{Request: c.Request, Lane: rc.Lane, Dir: wt, Image: s.p.CageImage})
	if err != nil {
		return checks, err
	}
	if inst.Verdict != record.Pass {
		checks.Checks = []release.Check{{Name: "dependency install", Verdict: string(inst.Verdict), Findings: 1}}
		return checks, nil
	}
	in := s.qcInput(rc)
	in.Commands.Mutate = nil
	if in.Base, err = release.LaneWorkStart(s.h, s.b.repo, base, commit); err != nil {
		return checks, err
	}
	if in.Features, in.Screens, err = releaseSpec(wt, commit); err != nil {
		return checks, err
	}
	if judged, ok, err := release.LaneJudged(s.h, s.b.repo, base, commit, e2e.CapturePath); err != nil {
		return checks, err
	} else if ok {
		in.Features[e2e.CapturePath] = judged
	}
	q, err := qc.Run(in)
	if err != nil {
		return checks, err
	}
	checks.Checks = append(checks.Checks, release.Check{Name: "full E2E and the build", Verdict: string(q.Verdict),
		Findings: len(q.Blocking()), Failed: release.ScenarioIDs(q.Findings), Checks: q.CheckResults()})
	cs, _, err := release.CarriedBy(s.h, s.b.repo)
	if err != nil {
		return checks, err
	}
	var predicted []string
	for _, cr := range cs {
		predicted = append(predicted, cr.Screens...)
	}
	u, err := uicheck.Run(uicheck.Input{Home: s.h, Request: c.Request, Lane: rc.Lane, Worktree: wt, Base: base,
		Shots: q.Shots, Predicted: predicted, Support: e2e.Support(s.change), E2E: s.cmds.E2E, Image: s.image, Adapter: s.adapter})
	if err != nil {
		return checks, err
	}
	checks.Checks = append(checks.Checks, release.Check{Name: "every screen", Verdict: string(u.Verdict), Findings: len(blockingOnly(u.Findings))})
	rin := redteam.Input{Home: s.h, Request: c.Request, Lane: rc.Lane, Worktree: wt, Base: base, OSVCache: redteam.DefaultOSVCache(),
		Serve: s.cmds.Serve, ServeURL: s.p.ServeURL, Image: s.p.CageImage, TestCommands: [][]string{s.cmds.Unit}}
	if !s.skipReview {
		_, cage, err := s.laneCage(rc)
		if err != nil {
			return checks, err
		}
		ro := s.roAgent("red-team", cage)
		// The release attack covers the whole app, not one part: on a single part's budget its first session ran out
		// and the check started again on a doubled one (production, Dec 2026).
		ro.MaxCostUSD = 2 * readonlysession.DefaultMaxCostUSD
		rin.Agent = &ro
		rin.RiskTags = []string{"auth", "input", "data"}
	}
	rt, err := redteam.Run(rin)
	if err != nil {
		return checks, err
	}
	checks.Checks = append(checks.Checks, release.Check{Name: "red team", Verdict: string(rt.Verdict), Findings: len(blockingOnly(rt.Findings))})
	if art, err := devops.LoadArtifact(s.h, s.p.Name, tree); err != nil || art.Dir == "" {
		d, err := devops.DeployDryRun(s.h, devops.DeploySpec{Request: c.Request, Lane: rc.Lane, RepoDir: s.b.repo, Commit: commit, Image: s.p.CageImage})
		if err != nil {
			return checks, err
		}
		n := 0
		if d.Verdict != record.Pass {
			n = 1
		}
		var deployChecks []record.CheckResult
		if d.Command.Coverage != "" {
			status := qc.StatusPassed
			switch d.Verdict {
			case record.Fail:
				status = qc.StatusFailed
			case record.Blocked:
				status = qc.StatusBlocked
			}
			detail := ""
			if d.Command.Coverage == record.CoverageNoopTrue {
				detail = fmt.Sprintf("command is a no-op (%s)", strings.Join(d.Command.Argv, " "))
			}
			deployChecks = []record.CheckResult{{
				Name:     "deploy-dry-run",
				Status:   status,
				Coverage: d.Command.Coverage,
				Detail:   detail,
			}}
		}
		checks.Checks = append(checks.Checks, release.Check{Name: "deploy dry-run", Verdict: string(d.Verdict), Findings: n, Checks: deployChecks})
	}
	live, _, err := s.cfgAt(commit)
	if err != nil {
		return checks, err
	}
	if live.Preferences.QC.Explorer {
		if s.skipReview {
			s.say(c, "release check explorer: on, but --skip-review runs no agent\n")
			return checks, ledger.SaveChecks(checks)
		}
		var scenarios []spec.Scenario
		for _, cr := range cs {
			rb, err := release.BoundOf(s.h, cr.Request)
			if err != nil {
				return checks, err
			}
			ch, err := spec.Load(wt, rb.Change)
			if err != nil {
				return checks, err
			}
			merged, err := release.MergedCriteria(s.h, cr.Request)
			if err != nil {
				return checks, err
			}
			for _, capab := range ch.Capabilities {
				for _, r := range capab.Requirements {
					for _, sc := range r.Scenarios {
						if merged[sc.ID] {
							scenarios = append(scenarios, sc)
						}
					}
				}
			}
		}
		_, cage, err := s.laneCage(rc)
		if err != nil {
			return checks, err
		}
		ro := s.roAgent("qc-explorer", cage)
		ex, err := explorer.Run(explorer.Input{Home: s.h, Request: c.Request, Lane: rc.Lane, Worktree: wt, Serve: s.cmds.Serve, ServeURL: s.p.ServeURL,
			Image: s.p.CageImage, Scenarios: scenarios, TestCommands: [][]string{s.cmds.Unit},
			Agent: &ro})
		if err != nil {
			return checks, err
		}
		checks.Checks = append(checks.Checks, release.Check{Name: "explorer", Verdict: string(ex.Verdict), Findings: len(blockingOnly(ex.Findings)),
			Failed: release.ScenarioIDs(ex.Findings)})
	}
	return checks, ledger.SaveChecks(checks)
}

// factoryBuild is the VCS revision this binary was built from ("" when it was built without one, as in tests).
func factoryBuild() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}

func (s *runSession) fixRelease(c orchestrator.Ctx, checks release.Checks) (again bool, err error) {
	reports, err := s.h.Reports(c.Request)
	if err != nil {
		return false, err
	}
	latest := map[string]record.RoleReport{}
	for _, r := range reports {
		if r.Lane == orchestrator.ReleaseLane && (r.Role == "qc-explorer" || r.Role == "red-team") && r.Ended.After(latest[r.Role].Ended) {
			latest[r.Role] = r
		}
	}
	base, err := gitio.Exec.RevParse(s.b.repo, s.p.Branches.Main)
	if err != nil {
		return false, err
	}
	merges, err := release.MergesSince(s.h, s.b.repo, base, checks.Commit)
	if err != nil {
		return false, err
	}
	wt := filepath.Join(s.h.Dir, "worktrees", c.Request+"@"+orchestrator.ReleaseLane)
	app := served.App{Home: s.h, Worktree: wt, Serve: s.cmds.Serve, URL: s.p.ServeURL, Image: s.p.CageImage, Exec: s.e.Run}
	checkedOut := false
	defer func() {
		if !checkedOut {
			return
		}
		if _, cerr := gitio.Run(wt, "checkout", "-q", "--detach", checks.Commit); cerr != nil {
			restoreErr := fmt.Errorf("restore release worktree to %s: %w", short(checks.Commit), cerr)
			if err == nil {
				err = restoreErr
			} else {
				err = errors.Join(err, restoreErr)
			}
		}
	}()
	for _, role := range []string{"qc-explorer", "red-team"} {
		rep, ok := latest[role]
		if !ok || rep.Verdict != record.Fail {
			continue
		}
		proofs, err := served.ProofsOf(s.h, rep)
		if err != nil {
			return false, err
		}
		for _, pr := range proofs {
			culprit, decided, err := release.Bisect(merges, func(commit string) (bool, error) {
				if _, err := gitio.Run(wt, "checkout", "-q", "--detach", commit); err != nil {
					return false, err
				}
				checkedOut = true
				shown, _, err := app.Replay("bisect-"+c.Request, []served.Proof{pr})
				return err == nil && shown[0], err
			})
			if err != nil {
				return false, err
			}
			if culprit.Lane == "" {
				s.say(c, "release fix: no lane merged since main, so nothing to bisect for %q\n", pr.Title)
				continue
			}
			if !decided {
				var lanes []string
				for _, m := range merges {
					lanes = append(lanes, m.Request+"/"+m.Lane)
				}
				if _, err := s.h.WriteDecision(record.Decision{Request: c.Request, Lane: orchestrator.ReleaseLane, Kind: "bisect",
					Question: "Which part introduced " + pr.Title + "?", Options: lanes, Choice: culprit.Request + "/" + culprit.Lane,
					Reason: "Replaying the finding did not show it on the last merge, so the bisect could not decide; the last merged part takes the fix.",
					By:     "factory:release"}); err != nil {
					return false, err
				}
			}
			finding := pr.Title
			if i := slices.IndexFunc(rep.Findings, func(f record.Finding) bool { return f.ID == pr.ID }); i >= 0 {
				finding = rep.Findings[i].Message
			}
			lane, err := release.AddFixLane(s.h, culprit, pr, finding, s.au.RetryTokens)
			switch {
			case errors.Is(err, release.ErrNoToken):
				s.say(c, "release fix: %s/%s introduced %q, and the request has no retry token left: part %s is paused as a Problem for the person\n", culprit.Request, culprit.Lane, pr.Title, lane)
			case err != nil:
				return false, err
			case lane == "":
				s.say(c, "release fix: a fix lane for %q is already open\n", pr.Title)
			default:
				s.say(c, "release fix: %s/%s introduced %q (bisect decided: %t); fix lane %s started\n", culprit.Request, culprit.Lane, pr.Title, decided, lane)
				again = again || culprit.Request == c.Request
			}
		}
	}
	return again, nil
}

func releaseSpec(wt, commit string) (map[string]string, []spec.Term, error) {
	entries, err := os.ReadDir(filepath.Join(wt, "openspec", "changes"))
	if err != nil {
		return nil, nil, err
	}
	tip, err := gitio.Exec.FileAt(wt, commit, e2e.CapturePath)
	if err != nil {
		return nil, nil, err
	}
	features := map[string]string{}
	var screens []spec.Term
	capture := ""
	for _, en := range entries {
		if !en.IsDir() || !spec.ValidID(en.Name()) {
			continue
		}
		ch, err := spec.Load(wt, en.Name())
		if err != nil {
			return nil, nil, err
		}
		maps.Copy(features, e2e.Features(ch, nil))
		for _, sc := range e2e.Screens(ch) {
			if !slices.ContainsFunc(screens, func(t spec.Term) bool { return t.Screen == sc.Screen }) {
				screens = append(screens, sc)
			}
		}
		if rendered := e2e.Support(ch)[e2e.CapturePath]; capture == "" || rendered == string(tip) {
			capture = rendered
		}
	}
	features[e2e.CapturePath] = capture
	return features, screens, nil
}
