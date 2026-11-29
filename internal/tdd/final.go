package tdd

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type structural struct{ check, message string }

// securityRoots are the paths whose change the reviewer is told about; `.t12/` is always one.
func securityRoots(run model.Run) []string {
	return append(append([]string{}, model.StringList(run["security_review_paths"])...), ".t12")
}

// structuralProblem checks the tip before the final run: a review that asked for changes needs a
// new commit; the locked tests are untouched; nothing is outside touches or in a protected path.
// The second result is the security paths the candidate touches.
func (e Engine) structuralProblem(l lane, tip string) (*structural, []string, error) {
	tdd, repo, run := l.tdd, l.repo, e.Run
	if review := model.ChangesRequested(run); review != nil && tip == model.Str(review["commit"]) {
		return &structural{NoNewCommit, fmt.Sprintf("the review asked for changes on %.12s and no new commit was made", tip)}, nil, nil
	}
	if !model.IsDeep(run) {
		if problem, err := lockedTestsProblem(tdd, repo, tip); problem != nil || err != nil {
			return problem, nil, err
		}
	}
	base := model.Str(run["base_commit"])
	if base == "" {
		return nil, nil, nil
	}
	changed, err := repo.ChangedPaths(base, tip)
	if err != nil {
		return nil, nil, err
	}
	if outside := model.OutsideTouches(run, changed); len(outside) > 0 {
		return &structural{"touches", "changes outside the task's touches: " + strings.Join(outside, ", ")}, nil, nil
	}
	fork, err := repo.MergeBase(model.Str(run["trunk_commit"]), tip)
	if err != nil {
		return nil, nil, err
	}
	sinceFork, err := repo.ChangedPaths(fork, tip)
	if err != nil {
		return nil, nil, err
	}
	all := map[string]bool{}
	for _, p := range append(changed, sinceFork...) {
		all[p] = true
	}
	paths := make([]string, 0, len(all))
	for p := range all {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	protectedPaths := model.StringList(run["protected_paths"])
	if protected := filterPaths(paths, func(p string) bool { return model.Under(p, protectedPaths) }); len(protected) > 0 {
		return &structural{"protected", "changes to protected paths: " + strings.Join(protected, ", ")}, nil, nil
	}
	roots := securityRoots(run)
	return nil, filterPaths(paths, func(p string) bool { return model.Under(p, roots) }), nil
}

// lockedTestsProblem checks the tests at tip are the ones the red commits locked. A deep run has no
// red commits: its engineer writes tests freely.
func lockedTestsProblem(tdd map[string]any, repo Repo, tip string) (*structural, error) {
	testGlobs := TestGlobs(tdd)
	current, err := repo.BlobMap(tip, func(p string) bool { return globs.Match(p, testGlobs) })
	if err != nil {
		return nil, err
	}
	locked := model.Obj(tdd["locked"])
	seen := map[string]bool{}
	var changedTests []string
	for p, blob := range current {
		seen[p] = true
		if locked[p] != blob {
			changedTests = append(changedTests, p)
		}
	}
	for p := range locked {
		if !seen[p] {
			changedTests = append(changedTests, p)
		}
	}
	if len(changedTests) == 0 {
		return nil, nil
	}
	sort.Strings(changedTests)
	return &structural{"tests-touched", "tests differ from the red commit: " + strings.Join(changedTests, ", ")}, nil
}

// unansweredReview is the pause question when the final step finds the review's changes unanswered.
func unansweredReview(h record.Home, run model.Run, tip string) (string, error) {
	review := model.ChangesRequested(run)
	report := model.Obj(review["report"])
	text, err := evidence.Read(h, model.TaskID(run), report)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("refusing final: the %s review (%s) asked for changes on %.12s and no new commit was made; "+
		"answer its findings with new red-green items or refactor directives.\n\nReview report:\n\n%s",
		model.Str(review["role"]), model.Str(report["name"]), tip, text), nil
}

// Final is the deterministic end of the loop: the unit tier and lint on the tip commit, the mutation
// check on the Go lines the run changed, then the tip is pinned as the candidate and the run moves
// to QC. A mutant no test kills sends the run back to red in mutant mode.
func (e Engine) Final() (string, error) {
	l, err := e.enter("final")
	if err != nil {
		return "", err
	}
	if err := e.atLastGood(l, true); err != nil {
		return "", err
	}
	tdd := l.tdd
	tip := model.Str(tdd["last_good_commit"])
	problem, sensitive, err := e.structuralProblem(l, tip)
	if err != nil {
		return "", err
	}
	if problem != nil {
		msg, err := e.refuse(l, fixStep(e.Run), "tdd-final-failed", problem.check, problem.message,
			refusal{tail: []string{problem.message}, nextStep: fixStep(e.Run)})
		if err != nil && problem.check == NoNewCommit {
			question, qerr := unansweredReview(e.Home, e.Run, tip)
			if qerr != nil {
				return "", qerr
			}
			if perr := e.pause(l, question, NoNewCommit, nil); perr != nil {
				return "", perr
			}
		}
		return msg, err
	}
	failed, refs, err := e.runChecks(l, tip, "final", "")
	if err != nil {
		return "", err
	}
	if failed != nil {
		lines, err := finalFailureTail(e.Run, tdd, failed)
		if err != nil {
			return "", err
		}
		return e.refuse(l, fixStep(e.Run), "tdd-final-failed", failed.check, failureMessage(failed, "final", "the tip "+tip[:12]),
			refusal{exitCode: failed.out.ExitCode, tail: lines, evidence: failed.out.Ref, nextStep: fixStep(e.Run)})
	}
	mutation := map[string]any{"outcome": MutationNotSupported, "summary": "not supported: this host does not run mutants"}
	if host, ok := e.Host.(MutationHost); ok {
		res, err := host.Mutate(l.repo, tip, model.StringList(tdd["mutation_survivors"]), ClaimedFingerprints(tdd))
		if err != nil {
			return "", err
		}
		if res.Survivor != nil {
			return e.mutantSurvived(l, tip, res)
		}
		mutation = res.Record
	}
	tdd["final"] = map[string]any{"commit": tip, "tests": nilRef(refs.tests), "lint": nilRef(refs.lint), "cycles": tdd["cycle"], "mutation": mutation}
	model.VoidReviews(e.Run, fmt.Sprintf("superseded by %.12s", tip))
	e.Run["candidate"] = map[string]any{"commit": tip, "staged_at": model.NowS()}
	e.Run["qc"] = model.NewQC(e.Run, tip)
	e.Run["security_paths_touched"] = model.Anys(sensitive)
	tdd["step"] = "done"
	accepted(tdd, "green")
	if err := model.Transition(e.Run, "qc"); err != nil {
		return "", err
	}
	if err := e.Host.Save("tdd-final", map[string]any{"commit": tip, "cycles": tdd["cycle"], "security_paths": model.Anys(sensitive),
		"mutation": mutation["summary"]}); err != nil {
		return "", err
	}
	return fmt.Sprintf("final: candidate %.12s pinned after %d cycles; mutation check: %v", tip, model.Int(tdd["cycle"]), mutation["summary"]), nil
}

// mutantSurvived sends the run back to red in mutant mode with the survivor as red's task: one
// repair, counted against the cap like any other.
func (e Engine) mutantSurvived(l lane, tip string, res MutationResult) (string, error) {
	tdd := l.tdd
	tdd["mutant"] = res.Survivor
	fingerprint := model.Str(res.Survivor["fingerprint"])
	if !slices.Contains(model.StringList(tdd["mutation_survivors"]), fingerprint) {
		tdd["mutation_survivors"] = append(model.List(tdd["mutation_survivors"]), fingerprint)
	}
	phase, err := model.RepairOrPause(e.Run, model.RepairFromMutation, res.Ref)
	if err != nil {
		return "", err
	}
	b := model.Obj(e.Run["budgets"])
	description := model.Str(res.Survivor["description"])
	event := "tdd-repair"
	detail := map[string]any{"source": model.RepairFromMutation, "report": res.Ref["name"], "mutant": description, "fingerprint": fingerprint,
		"repairs_used": model.Int(b["repairs_used"]), "repair_cap": model.Int(b["repair_cap"]), "step": tdd["step"], "mode": tdd["mode"],
		"summary": res.Record["summary"]}
	if phase == "paused" {
		event = "repair-cap"
	}
	if err := e.Host.Save("mutation-survived", map[string]any{"mutant": description, "fingerprint": fingerprint, "evidence": res.Ref["name"],
		"commit": tip[:12], "summary": res.Record["summary"], "output": res.Record["summary"]}); err != nil {
		return "", err
	}
	if err := e.Host.Save(event, detail); err != nil {
		return "", err
	}
	if phase == "paused" {
		return "", fmt.Errorf("final: a mutant survived (%s) and the repair cap (%d) is exceeded; run paused for a human — the evidence is %v",
			description, model.Int(b["repair_cap"]), res.Ref["name"])
	}
	return "", fmt.Errorf("final: a mutant survived (%s); back to tdd at %s, repairs used %d/%d",
		description, model.Str(tdd["step"]), model.Int(b["repairs_used"]), model.Int(b["repair_cap"]))
}
