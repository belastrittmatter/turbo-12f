package qc

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const (
	StepE2E          = "e2e"
	StepScenarioText = "scenario-text"
)

const DefaultE2ETimeout = 15 * time.Minute

func (r *run) scenarioText() error {
	statuses, err := nameStatuses(r.in.Worktree, r.in.Base, r.commit)
	if err != nil {
		return err
	}
	var findings []record.Finding
	var lines []string
	for _, s := range statuses {
		feature := strings.HasPrefix(s.path, e2e.Dir+"/") && strings.HasSuffix(s.path, ".feature")
		if !feature && !strings.HasPrefix(s.path, e2e.FactoryDir+"/") {
			continue
		}
		want, generated := r.in.Features[s.path]
		got, _ := gitio.Exec.FileAt(r.in.Worktree, r.commit, s.path)
		verdict := "matches the spec"
		switch {
		case s.status == "D":
			verdict = "deleted"
			findings = append(findings, record.Finding{ID: stableID("qc-scenario-deleted", s.path), Severity: record.Blocking, Rule: "qc-scenario-text", Path: s.path,
				Message: fmt.Sprintf("%s is a scenario the person confirmed; it cannot be deleted", s.path)})
		case !generated:
			verdict = "not a scenario of the spec"
			findings = append(findings, record.Finding{ID: stableID("qc-scenario-foreign", s.path), Severity: record.Blocking, Rule: "qc-scenario-text", Path: s.path,
				Message: fmt.Sprintf("%s is not a scenario of the confirmed spec: only the factory writes feature files; bind steps in e2e/steps", s.path)})
		case string(got) != want:
			verdict = "differs from the spec"
			findings = append(findings, record.Finding{ID: stableID("qc-scenario-edited", s.path), Severity: record.Blocking, Rule: "qc-scenario-text", Path: s.path,
				Message: fmt.Sprintf("%s differs from the scenario the person confirmed; restore it exactly and change the step bindings instead", s.path)})
		}
		lines = append(lines, fmt.Sprintf("%s %s: %s", s.status, s.path, verdict))
	}
	ref, err := r.evidence(StepScenarioText, fmt.Sprintf("step: %s\ntree: %s\nfeature files the candidate adds, changes or deletes: %d\n%s\n",
		StepScenarioText, r.tree, len(lines), strings.Join(lines, "\n")))
	if err != nil {
		return err
	}
	res := StepResult{Name: StepScenarioText, Status: StatusPassed, Coverage: record.CoverageRan, Evidence: ref, Detail: fmt.Sprintf("%d feature files checked against the spec", len(lines))}
	if len(findings) > 0 {
		res.Status = StatusFailed
	}
	r.add(res, findings...)
	return nil
}

func (r *run) e2eRun() error {
	in := r.in
	argv := in.Commands.E2E
	if len(argv) == 0 {
		r.skip(StepE2E, "no e2e command configured")
		return nil
	}
	if _, err := os.Stat(filepath.Join(in.Worktree, e2e.Dir)); err != nil {
		r.skip(StepE2E, "the project has no "+e2e.Dir)
		return nil
	}
	if project.IsNoopCommand(argv) {
		return r.recordNoop(StepE2E, argv)
	}
	reportPath := filepath.Join(in.Worktree, filepath.FromSlash(project.E2EReport))
	_ = os.Remove(reportPath)
	_ = os.RemoveAll(filepath.Join(in.Worktree, filepath.FromSlash(e2e.ShotsDir)))
	exec := in.Exec
	if exec == nil {
		exec = runner.Run
	}
	limit := in.E2ETimeout
	if limit == 0 {
		limit = DefaultE2ETimeout
	}
	obs, err := exec(runner.Spec{Argv: argv, Dir: in.Worktree, Env: r.env, Sandbox: r.sandbox, Timeout: limit})
	if err != nil {
		r.add(StepResult{Name: StepE2E, Status: StatusBlocked, Coverage: record.CoverageRan, Command: argv, Detail: err.Error()},
			record.Finding{ID: stableID("qc-e2e", "launch"), Severity: record.Blocking, Rule: "qc-e2e", Message: "the e2e command could not be launched: " + err.Error()})
		return nil
	}
	data, readErr := os.ReadFile(reportPath)
	if err := r.uiCapture(); err != nil {
		return err
	}
	for _, d := range []string{"reports", ".features-gen", "test-results", "playwright-report"} {
		_ = os.RemoveAll(filepath.Join(in.Worktree, d))
	}
	ref, err := r.evidence(StepE2E, renderRun(StepE2E, argv, r.tree, obs, ""))
	if err != nil {
		return err
	}
	res := StepResult{Name: StepE2E, Command: argv, ExitCode: obs.ExitCode, DurationS: obs.DurationS, Sandbox: obs.Sandbox, Evidence: ref, Status: StatusPassed, Coverage: record.CoverageRan}
	results, parseErr := e2e.ParseReport(data)
	if readErr != nil || parseErr != nil {
		res.Status = StatusFailed
		r.add(res, record.Finding{ID: stableID("qc-e2e", "run"), Severity: record.Blocking, Rule: "qc-e2e",
			Message: fmt.Sprintf("the e2e run wrote no report (exit %d, timed out %t): %s", obs.ExitCode, obs.TimedOut, tail(obs.Stdout+obs.Stderr, 20, 2000))})
		return nil
	}
	slices.SortFunc(results, func(a, b e2e.Result) int { return cmp.Compare(a.Title, b.Title) })
	var findings []record.Finding
	passed := 0
	for _, s := range results {
		if s.OK {
			passed++
			continue
		}
		findings = append(findings, record.Finding{ID: stableID("qc-e2e-scenario", s.Title), Severity: record.Blocking, Rule: "qc-e2e",
			Message: fmt.Sprintf("scenario %q (%s) fails in the browser:\n%s", s.Title, s.File, tail(s.Message, 12, 1200))})
	}
	failed := len(findings)
	if obs.ExitCode != 0 && failed == 0 {
		findings = append(findings, record.Finding{ID: stableID("qc-e2e", "exit"), Severity: record.Blocking, Rule: "qc-e2e",
			Message: fmt.Sprintf("the e2e command failed (exit %d) without a failing scenario: %s", obs.ExitCode, tail(obs.Stdout+obs.Stderr, 20, 2000))})
	}
	res.Detail = fmt.Sprintf("%d scenarios passed, %d failed", passed, failed)
	if len(findings) > 0 {
		res.Status = StatusFailed
	}
	r.add(res, findings...)
	return nil
}
