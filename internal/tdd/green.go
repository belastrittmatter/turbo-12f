package tdd

import (
	"fmt"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// runTier runs a tier's command on a commit through the host. A finished unit-tier run
// is the latest measure of the unit tier's time, which the analyzer's budget reads.
func (e Engine) runTier(l lane, commit, tier string, argv []string, label string) (Outcome, error) {
	out, err := e.Host.RunTier(commit, tier, argv, evidenceName(l.tdd, label))
	if err == nil && tier == unitTier && !out.BuildFailed {
		l.tdd["unit_suite_s"] = out.DurationS
	}
	return out, err
}

// failure is the first check of a run that did not pass.
type failure struct {
	check string
	tier  string
	out   Outcome
	// slowest are the slowest tests of an integrate run that went over its limit.
	slowest []map[string]any
}

// checkRefs are the evidence of the checks of one step.
type checkRefs struct {
	tests, lint, itemTier map[string]any
}

// checkOf names what a run that did not pass failed at; "" for a run that passed.
func checkOf(label string, o Outcome) string {
	switch {
	case o.BuildFailed:
		return "build"
	case o.Slow:
		return label + "-slow"
	case !o.Passed():
		return "tests"
	}
	return ""
}

// runChecks runs the unit tier, then the item's own tier when it is another one (a green must show
// the red test it answers passing), then lint, on a commit, and stops at the first that fails.
// The step counts one operation however it ends.
func (e Engine) runChecks(l lane, commit, label, itemTier string) (*failure, checkRefs, error) {
	tdd := l.tdd
	defer e.bumpOp(l)
	var refs checkRefs
	tiers := []string{unitTier}
	if itemTier != "" && itemTier != unitTier {
		tiers = append(tiers, itemTier)
	}
	for _, tier := range tiers {
		name := label + "-tests"
		if tier != unitTier {
			name += "-" + tier
		}
		argv := tierCommand(tdd, tier)
		if label == "integrate" {
			argv = withReport(model.Str(tdd["test_report"]), argv)
		}
		out, err := e.runTier(l, commit, tier, argv, name)
		if err != nil {
			return nil, refs, err
		}
		if tier == unitTier {
			refs.tests = out.Ref
		} else {
			refs.itemTier = out.Ref
		}
		if check := checkOf(label, out); check != "" {
			return &failure{check: check, tier: tier, out: out}, refs, nil
		}
	}
	if lint := model.StringList(tdd["lint_command"]); len(lint) > 0 {
		out, err := e.Host.RunLint(commit, lint, evidenceName(tdd, label+"-lint"))
		if err != nil {
			return nil, refs, err
		}
		refs.lint = out.Ref
		if !out.Passed() {
			return &failure{check: "lint", out: out}, refs, nil
		}
	}
	return nil, refs, nil
}

// failureTail is what a blind role may read of a failed check: no test path, no test name.
func failureTail(tdd map[string]any, label string, f *failure) ([]string, error) {
	switch f.check {
	case "lint", "build":
		return productionLines(f.out.Output, TestGlobs(tdd)), nil
	case label + "-slow":
		return []string{slowText(f.tier, f.out)}, nil
	}
	return failureLines(f.out.Output, tdd)
}

func slowText(tier string, o Outcome) string {
	return fmt.Sprintf("the %s tier ran past its limit of %ds (%s)", tier, limitS(tier), tookText(o))
}

func failureMessage(f *failure, label, what string) string {
	switch f.check {
	case label + "-slow":
		return fmt.Sprintf("the %s tier ran past its limit of %ds on %s (%s)", f.tier, limitS(f.tier), what, tookText(f.out))
	case "build":
		return fmt.Sprintf("test_build_command failed on %s", what)
	}
	return fmt.Sprintf("%s failed on %s", f.check, what)
}

// applied is a patch that was applied, checked and committed.
type applied struct {
	commit  string
	refs    checkRefs
	changed bool
}

// applyStep applies a blind role's patch to the worktree and checks it: no test, protected or
// out-of-touches path changed, then every check passes on the new commit. A refusal rolls the
// worktree back to the last good commit. msg is set, with a nil error, when the refusal paused the run.
func (e Engine) applyStep(l lane, step, patch string) (res applied, msg string, err error) {
	tdd, repo := l.tdd, l.repo
	event := "tdd-" + step + "-failed"
	if err := e.atLastGood(l, true); err != nil {
		return res, "", err
	}
	base := model.Str(tdd["last_good_commit"])
	item := tdd["current"]
	if item == nil {
		item = tdd["last_item"]
	}
	reject := func(check, message string, r refusal) (applied, string, error) {
		if err := repo.ResetHard(base); err != nil {
			return res, "", err
		}
		r.item = item
		msg, err := e.refuse(l, step, event, check, message, r)
		return res, msg, err
	}
	if err := repo.ApplyPatch(patch); err != nil {
		return reject("patch-apply", err.Error(), refusal{tail: []string{truncate(err.Error(), 300)}})
	}
	dirty, err := repo.DirtyPaths()
	if err != nil {
		return res, "", err
	}
	if len(dirty) == 0 {
		return applied{}, "", nil
	}
	testGlobs := TestGlobs(tdd)
	if touched := filterPaths(dirty, func(p string) bool { return globs.Match(p, testGlobs) }); len(touched) > 0 {
		return reject("tests-touched", fmt.Sprintf("%s must not touch tests; refused paths: %s", step, strings.Join(touched, ", ")), refusal{})
	}
	protectedPaths := model.StringList(e.Run["protected_paths"])
	if protected := filterPaths(dirty, func(p string) bool {
		return model.Under(p, protectedPaths) || reservedDir(p)
	}); len(protected) > 0 {
		return reject("protected", fmt.Sprintf("%s must not touch protected paths: %s", step, strings.Join(protected, ", ")), refusal{})
	}
	if l.scoped {
		if stray := filterPaths(dirty, func(p string) bool { return !model.Under(p, l.owns) }); len(stray) > 0 {
			where := "the integration green"
			if l.unit != "" {
				where = "unit " + l.unit
			}
			return reject(LaneScope, fmt.Sprintf("%s in %s may only change %s; refused paths: %s",
				step, where, strings.Join(l.owns, ", "), strings.Join(stray, ", ")), refusal{})
		}
	}
	if outside := model.OutsideTouches(e.Run, dirty); len(outside) > 0 {
		return reject("touches", "changes outside the task's touches: "+strings.Join(outside, ", "), refusal{})
	}
	commit, err := repo.CommitAll(fmt.Sprintf("tdd(%s): %s: %s", model.Str(e.Run["task_id"]), step, oneLine(e.itemText(tdd))))
	if err != nil {
		return res, "", err
	}
	itemTier := ""
	if step == "green" {
		itemTier = model.Str(model.Obj(tdd["red"])["tier"])
	}
	failed, refs, err := e.runChecks(l, commit, step, itemTier)
	if err != nil {
		return res, "", err
	}
	if failed != nil {
		lines, err := failureTail(tdd, step, failed)
		if err != nil {
			return res, "", err
		}
		if step == "refactor" {
			head := "red tests or lint failed after your refactor"
			if failed.check == step+"-slow" {
				head = "the unit tier ran past its limit after your refactor"
			}
			if failed.check == "lint" || failed.check == "build" {
				lines = append([]string{head}, lines...)
			} else {
				lines = []string{head}
			}
		}
		return reject(failed.check, failureMessage(failed, step, "the "+step+" commit"),
			refusal{exitCode: failed.out.ExitCode, tail: lines, evidence: failed.out.Ref})
	}
	if err := repo.MoveBranchTo(commit); err != nil {
		return res, "", err
	}
	return applied{commit, refs, true}, "", nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// itemText is the text of the item the loop works on, for commit messages.
func (e Engine) itemText(tdd map[string]any) string {
	id := tdd["current"]
	if id == nil {
		id = tdd["last_item"]
	}
	for _, i := range model.List(tdd["items"]) {
		if item := model.Obj(i); item["id"] == id {
			return model.Str(item["text"])
		}
	}
	return "repair"
}

// openEntry is the history entry of the cycle in progress; a repair opens one of its own.
func openEntry(tdd map[string]any) map[string]any {
	history := model.List(tdd["history"])
	if n := len(history); n > 0 {
		if last := model.Obj(history[n-1]); last["open"] == true {
			return last
		}
	}
	entry := map[string]any{"kind": "repair", "cycle": model.Int(tdd["cycle"]), "item_id": tdd["last_item"],
		"open": true, "red": nil, "green_tests": nil, "green_lint": nil, "refactor_tests": nil, "refactor_lint": nil,
		"commits": map[string]any{"red": nil, "green": nil, "refactor": nil}}
	tdd["history"] = append(history, entry)
	return entry
}

// Green takes the blind green role's patch: it must pass every check on a new commit.
func (e Engine) Green(patch string) (string, error) {
	if e.Lane == nil && model.Str(model.Obj(e.Run["tdd"])["step"]) == model.IntegrationGreen {
		return e.integrationGreen(patch)
	}
	l, err := e.enter("green")
	if err != nil {
		return "", err
	}
	tdd := l.tdd
	refuseEmpty := func(message string) (string, error) {
		return e.refuse(l, "green", "tdd-green-failed", "empty-patch", message, refusal{})
	}
	if strings.TrimSpace(patch) == "" {
		return refuseEmpty("green_ready came with no patch; make the change, then call it")
	}
	before := model.Str(tdd["last_good_commit"])
	res, msg, err := e.applyStep(l, "green", patch)
	if err != nil || msg != "" {
		return msg, err
	}
	if !res.changed {
		return refuseEmpty("the patch changes nothing")
	}
	entry := openEntry(tdd)
	entry["green_tests"], entry["green_lint"] = nilRef(res.refs.tests), nilRef(res.refs.lint)
	if res.refs.itemTier != nil {
		entry["green_tier"] = res.refs.itemTier
	}
	model.Obj(entry["commits"])["green"] = res.commit
	for _, i := range model.List(tdd["items"]) {
		if item := model.Obj(i); item["id"] == tdd["current"] && item["status"] == "red" {
			item["status"] = "done"
		}
	}
	tdd["green_commit"], tdd["last_good_commit"] = res.commit, res.commit
	testGlobs := TestGlobs(tdd)
	changed, err := l.repo.ChangedLines(before, res.commit, func(p string) bool { return !globs.Match(p, testGlobs) })
	if err != nil {
		return "", err
	}
	tdd["lines_since_refactor"] = model.Int(tdd["lines_since_refactor"]) + changed
	accepted(tdd, "green")
	if l.unit != "" {
		tdd["reopened"] = nil
	}
	message := fmt.Sprintf("green accepted: commit %.12s", res.commit)
	lines, limit := model.Int(tdd["lines_since_refactor"]), model.Int(tdd["refactor_skip_max_lines"])
	if len(model.List(tdd["directives"])) > 0 || lines > limit {
		tdd["step"] = "refactor"
		if err := e.Host.Save("tdd-green", map[string]any{"commit": res.commit, "item": tdd["current"]}); err != nil {
			return "", err
		}
		return message, nil
	}
	item := tdd["current"]
	entry["open"] = false
	closeCycle(tdd)
	if err := e.Host.Save("tdd-green", map[string]any{"commit": res.commit, "item": item}); err != nil {
		return "", err
	}
	if err := e.Host.Save("tdd-refactor-skipped", map[string]any{"item": item, "lines_since_refactor": lines, "limit": limit}); err != nil {
		return "", err
	}
	if paused, err := e.cycleLimitPause(l); err != nil || paused != "" {
		return paused, err
	}
	return fmt.Sprintf("%s; refactor skipped (%d lines since the last refactor, limit %d); next %s",
		message, lines, limit, model.Str(tdd["step"])), nil
}

// nilRef keeps a missing ref as a JSON null, not as an empty map.
func nilRef(ref map[string]any) any {
	if ref == nil {
		return nil
	}
	return ref
}

// closeCycle ends a red-green-refactor cycle: the next step is red, or the final run when no cheat is left.
func closeCycle(tdd map[string]any) {
	tdd["red"] = nil
	if tdd["current"] != nil {
		tdd["last_item"] = tdd["current"]
	}
	tdd["current"] = nil
	tdd["cycle"] = model.Int(tdd["cycle"]) + 1
	step := "red"
	if tdd["no_cheat"] == true && !hasTodo(tdd) {
		step = "final"
	}
	tdd["step"] = step
	laneDone(tdd)
	accepted(tdd, "refactor")
}

// cycleLimitPause pauses when the cycle limit is reached; the message is "" when it is not. A lane's
// limit is its own share of the run's cycles, and only that lane pauses.
func (e Engine) cycleLimitPause(l lane) (string, error) {
	tdd := l.tdd
	limit := model.Int(model.Obj(e.Run["budgets"])["cycle_limit"])
	if share, ok := model.Obj(tdd["budget"])["cycle_limit"]; ok {
		limit = model.Int(share)
	}
	if tdd["step"] != "red" || model.Int(tdd["cycle"]) < limit {
		return "", nil
	}
	if _, ok := model.Obj(tdd["budget"])["cycle_limit"]; ok {
		question := fmt.Sprintf("lane %s used its share of %d red-green-refactor cycles (%d done). It continues when a merging lane returns "+
			"cycles to the pool, or when a human raises the share.", l.unit, limit, model.Int(tdd["cycle"]))
		if err := e.pause(l, question, LaneBudget, map[string]any{"dimension": "cycles"}); err != nil {
			return "", err
		}
		return "paused: " + question, nil
	}
	question := fmt.Sprintf("%d red-green-refactor cycles done; the cycle limit is %d. Answer to continue.", model.Int(tdd["cycle"]), limit)
	if err := e.pause(l, question, "cycle-limit", nil); err != nil {
		return "", err
	}
	return "paused: " + question, nil
}

// Refactor takes the blind refactor role's patch (or its word that nothing needs changing).
func (e Engine) Refactor(args map[string]any, patch string) (string, error) {
	l, err := e.enter("refactor")
	if err != nil {
		return "", err
	}
	tdd := l.tdd
	if args["changed"] == true && strings.TrimSpace(patch) == "" {
		return e.refuse(l, "refactor", "tdd-refactor-failed", "empty-patch", "refactor_done says changed, but there is no patch", refusal{})
	}
	var res applied
	if strings.TrimSpace(patch) != "" {
		var msg string
		if res, msg, err = e.applyStep(l, "refactor", patch); err != nil || msg != "" {
			return msg, err
		}
	}
	entry := openEntry(tdd)
	entry["refactor_tests"], entry["refactor_lint"], entry["open"] = nilRef(res.refs.tests), nilRef(res.refs.lint), false
	var commit any
	if res.changed {
		commit = res.commit
		model.Obj(entry["commits"])["refactor"] = res.commit
		tdd["last_good_commit"] = res.commit
	}
	tdd["directives"] = []any{}
	tdd["lines_since_refactor"] = 0
	closeCycle(tdd)
	if err := e.Host.Save("tdd-refactor", map[string]any{"commit": commit, "changed": res.changed, "cycle": tdd["cycle"]}); err != nil {
		return "", err
	}
	if paused, err := e.cycleLimitPause(l); err != nil || paused != "" {
		return paused, err
	}
	what := "no changes"
	if res.changed {
		what = fmt.Sprintf("commit %.12s", res.commit)
	}
	return fmt.Sprintf("refactor accepted (%s); next %s", what, model.Str(tdd["step"])), nil
}
