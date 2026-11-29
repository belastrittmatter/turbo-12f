package tdd

import (
	"fmt"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The deep Engineer is one worker session in the run's own worktree. It writes the code and its
// tests, runs the project's tests itself, and ends with `engineer_done`. The core then does what it
// does for every Engineer: it checks the change, commits it, and the final step (the whole unit
// tier, lint, the mutation check) pins the candidate. There is no analyzer, red, green or refactor
// step, so none of the TDD loop's checks (a red test, a blind green) apply.

// EngineerStep is the tdd step of a deep run while the engineer works.
const EngineerStep = "engineer"

// fixStep is the step a failed final or a repair goes back to: green for a tdd run, the engineer
// for a deep one.
func fixStep(run model.Run) string {
	if model.IsDeep(run) {
		return EngineerStep
	}
	return "green"
}

// EngineerDone takes the engineer's word that the change is ready. The change is the worktree's
// uncommitted files: at least one, none outside the task's touches (tests are exempt) or in a
// protected path. The core commits it and the final step comes next.
func (e Engine) EngineerDone(args map[string]any) (string, error) {
	if !model.IsDeep(e.Run) || e.Lane != nil {
		return "", fmt.Errorf("engineer_done belongs to a run prepared with engineer \"deep\"")
	}
	l, err := e.enter(EngineerStep)
	if err != nil {
		return "", err
	}
	if err := e.atLastGood(l, false); err != nil {
		return "", fmt.Errorf("%v; do not commit: leave the change uncommitted in the worktree, the core commits it", err)
	}
	tdd, repo := l.tdd, l.repo
	refuse := func(check, message string) (string, error) {
		return e.refuse(l, EngineerStep, "tdd-engineer-failed", check, message, refusal{tail: []string{message}})
	}
	dirty, err := repo.DirtyPaths()
	if err != nil {
		return "", err
	}
	if len(dirty) == 0 {
		return refuse("nothing-changed", "no file changed in the worktree; make the change and its tests, then call engineer_done")
	}
	protectedPaths := model.StringList(e.Run["protected_paths"])
	if protected := filterPaths(dirty, func(p string) bool {
		return model.Under(p, protectedPaths) || reservedDir(p)
	}); len(protected) > 0 {
		return refuse("protected", "changes to protected paths: "+strings.Join(protected, ", "))
	}
	if outside := model.OutsideTouches(e.Run, dirty); len(outside) > 0 {
		return refuse("touches", "changes outside the task's touches: "+strings.Join(outside, ", "))
	}
	summary := oneLine(model.Str(args["summary"]))
	commit, err := repo.CommitAll(fmt.Sprintf("tdd(%s): engineer: %s", model.Str(e.Run["task_id"]), summary))
	if err != nil {
		return "", err
	}
	if err := repo.MoveBranchTo(commit); err != nil {
		return "", err
	}
	tests := model.StringList(args["tests"])
	cycle := model.Int(tdd["cycle"]) + 1
	tdd["history"] = append(model.List(tdd["history"]), map[string]any{
		"kind": "engineer", "cycle": cycle, "open": false, "summary": summary, "tests": model.Anys(tests),
		"commits": map[string]any{"engineer": commit}})
	tdd["cycle"], tdd["last_good_commit"], tdd["step"], tdd["mode"] = cycle, commit, "final", "initial"
	tdd["mutant"], tdd["findings"] = nil, nil
	accepted(tdd, EngineerStep)
	if e.Run["phase"] == "ready" {
		if err := model.Transition(e.Run, "tdd"); err != nil {
			return "", err
		}
	}
	if err := e.Host.Save("tdd-engineer", map[string]any{"commit": commit, "summary": summary, "tests": model.Anys(tests),
		"files": model.Anys(dirty)}); err != nil {
		return "", err
	}
	return fmt.Sprintf("engineer accepted: commit %.12s; the final run is next", commit), nil
}

// finalFailureTail is what the role sent back by a failed final reads of the failure: the blind
// green's sanitized lines in a tdd run, the plain tail of the output for the deep engineer, who
// sees every test.
func finalFailureTail(run model.Run, tdd map[string]any, f *failure) ([]string, error) {
	if !model.IsDeep(run) {
		return failureTail(tdd, "final", f)
	}
	if f.check == "final-slow" {
		return []string{slowText(f.tier, f.out)}, nil
	}
	return tail(f.out.Output), nil
}

// EngineerContext is what the deep engineer sees: the criteria and the tiers' commands (it may run
// them), the files changed so far (committed since the base, and uncommitted), the loop's mode with
// the surviving mutant when there is one, and the raw last error. The review's or a failed QC step's
// findings are added by the caller, which can read the evidence.
func EngineerContext(run model.Run, repo Repo) (map[string]any, error) {
	tdd := model.Obj(run["tdd"])
	changed := map[string]bool{}
	if base := model.Str(run["base_commit"]); base != "" {
		committed, err := repo.ChangedPaths(base, model.Str(tdd["last_good_commit"]))
		if err != nil {
			return nil, err
		}
		for _, p := range committed {
			changed[p] = true
		}
	}
	dirty, err := repo.DirtyPaths()
	if err != nil {
		return nil, err
	}
	for _, p := range dirty {
		changed[p] = true
	}
	changedFiles := make([]string, 0, len(changed))
	for p := range changed {
		changedFiles = append(changedFiles, p)
	}
	files, err := repo.TrackedFiles()
	if err != nil {
		return nil, err
	}
	if len(files) > FileListLimit {
		files = files[:FileListLimit]
	}
	return map[string]any{
		"criteria":      run["acceptance_criteria"],
		"tiers":         Tiers(tdd),
		"tdd_limit_s":   TDDLimitS,
		"tdd_suite_s":   SuiteSeconds(run),
		"qc_timeout_s":  tdd["qc_timeout_s"],
		"changed_files": model.Anys(sortedStrings(changedFiles)),
		"files":         model.Anys(files),
		"mode":          tdd["mode"],
		"mutant":        mutantContext(model.Obj(tdd["mutant"])),
		"last_error":    tdd["last_error"],
	}, nil
}
