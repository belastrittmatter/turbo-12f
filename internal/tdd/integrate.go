package tdd

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// A lane that reaches its final waits for integrate. Integrate runs under the integration lock:
// first the lane's own checks on its tip (LaneFinal, on the lane's engine), then the merge into the
// integration branch with every red test and lint run on the merge commit (Integrate, on the run's
// engine). A failure is routed by blame: the merging lane's own tests reopen that lane at green; a
// test of a lane already merged sends the run to one integration green; a merge that leaves the
// unit tier over its limit sends the run to the analyzer in tier-fix mode.

// integrable checks the run and the lane are where an integrate may start.
func (e Engine) integrable(lh LaneHost, rec map[string]any) error {
	unit := model.Str(rec["unit"])
	if phase := model.Str(e.Run["phase"]); phase != "tdd" {
		return fmt.Errorf("integrate needs the run in phase 'tdd', it is %s", repr(phase))
	}
	tdd := model.Obj(e.Run["tdd"])
	if step := model.Str(tdd["step"]); step != "lanes" {
		hint := ""
		switch {
		case step == model.IntegrationGreen:
			hint = " (the integration green repairs a merge first)"
		case model.Str(tdd["mode"]) == TierFixMode:
			hint = " (the unit tier repair comes first)"
		}
		return fmt.Errorf("the run is at tdd step %s; lanes integrate only while it is at 'lanes'%s", repr(step), hint)
	}
	if rec["status"] != "done" || rec["step"] != "final" {
		return fmt.Errorf("lane %s is %s at step %s; it integrates once it reaches its final", unit, repr(rec["status"]), repr(rec["step"]))
	}
	lanes, err := lh.Lanes()
	if err != nil {
		return err
	}
	if head := model.IntegrateHead(lanes); head != unit {
		return fmt.Errorf("lane %s finished first; integrate it before %s", head, unit)
	}
	return nil
}

// lockedProblem is the refusal when a test file differs from the red commit's.
func lockedProblem(repo Repo, tdd map[string]any, tip string) (*structural, error) {
	testGlobs := TestGlobs(tdd)
	current, err := repo.BlobMap(tip, func(p string) bool { return globs.Match(p, testGlobs) })
	if err != nil {
		return nil, err
	}
	locked := model.Obj(tdd["locked"])
	seen := map[string]bool{}
	var changed []string
	for p, blob := range current {
		seen[p] = true
		if locked[p] != blob {
			changed = append(changed, p)
		}
	}
	for p := range locked {
		if !seen[p] {
			changed = append(changed, p)
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	sort.Strings(changed)
	return &structural{"tests-touched", "tests differ from the red commit: " + strings.Join(changed, ", ")}, nil
}

// laneProblem is what the lane's tip breaks that the lane's own steps could not see: tests that
// differ from the red commit, paths outside its owns and tests, outside touches, protected paths.
func (e Engine) laneProblem(l lane) (*structural, error) {
	tdd := l.tdd
	tip := model.Str(tdd["last_good_commit"])
	if problem, err := lockedProblem(l.repo, tdd, tip); problem != nil || err != nil {
		return problem, err
	}
	from := model.Str(tdd["scope_base"])
	if from == "" {
		from = model.Str(tdd["fork_commit"])
	}
	changed, err := l.repo.ChangedPaths(from, tip)
	if err != nil {
		return nil, err
	}
	scope := append(slices.Clone(l.owns), l.tests...)
	if stray := filterPaths(changed, func(p string) bool { return !model.Under(p, scope) }); len(stray) > 0 {
		return &structural{LaneScope, fmt.Sprintf("unit %s changed paths outside its owns and tests: %s", l.unit, strings.Join(stray, ", "))}, nil
	}
	if outside := model.OutsideTouches(e.Run, changed); len(outside) > 0 {
		return &structural{"touches", "changes outside the task's touches: " + strings.Join(outside, ", ")}, nil
	}
	protectedPaths := model.StringList(e.Run["protected_paths"])
	if protected := filterPaths(changed, func(p string) bool { return model.Under(p, protectedPaths) }); len(protected) > 0 {
		return &structural{"protected", "changes to protected paths: " + strings.Join(protected, ", ")}, nil
	}
	return nil, nil
}

// LaneFinal is integrate's first step, on the lane's own lock: the lane's red tests and lint on its
// tip, as the final step does, within its scope. A failure reopens the lane at green. It returns
// "" when the lane may merge, or the pause message when the refusal was the lane's last attempt.
func (e Engine) LaneFinal() (string, error) {
	lh, err := e.laneHost()
	if err != nil {
		return "", err
	}
	rec := e.Lane
	if err := e.integrable(lh, rec); err != nil {
		return "", err
	}
	l := e.lane()
	if err := e.atLastGood(l, true); err != nil {
		return "", err
	}
	tip := model.Str(rec["last_good_commit"])
	problem, err := e.laneProblem(l)
	if err != nil {
		return "", err
	}
	if problem != nil {
		return e.laneFinalRefusal(l, problem.check, problem.message, refusal{tail: []string{problem.message}, nextStep: "green"})
	}
	failed, refs, err := e.runChecks(l, tip, "final", "")
	if err != nil {
		return "", err
	}
	if failed != nil {
		lines, err := failureTail(rec, "final", failed)
		if err != nil {
			return "", err
		}
		return e.laneFinalRefusal(l, failed.check, failureMessage(failed, "final", "the tip "+tip[:12]),
			refusal{exitCode: failed.out.ExitCode, tail: lines, evidence: failed.out.Ref, nextStep: "green"})
	}
	rec["final"] = map[string]any{"commit": tip, "tests": nilRef(refs.tests), "lint": nilRef(refs.lint), "cycles": rec["cycle"]}
	if err := e.Host.Save("tdd-lane-final", map[string]any{"commit": tip, "cycles": rec["cycle"]}); err != nil {
		return "", err
	}
	return "", nil
}

// laneFinalRefusal reopens the lane at green. A message comes back, not an error, when it paused the lane.
func (e Engine) laneFinalRefusal(l lane, check, message string, r refusal) (string, error) {
	msg, err := e.refuse(l, "green", "tdd-final-failed", check, message, r)
	if err != nil {
		return "", err
	}
	return msg, nil
}

// mergedLanes is every lane record of the run by unit, with rec in place of its saved copy.
func mergedLanes(lh LaneHost, rec map[string]any) (map[string]map[string]any, error) {
	all, err := lh.Lanes()
	if err != nil {
		return nil, err
	}
	lanes := map[string]map[string]any{}
	for _, lane := range all {
		lanes[model.Str(lane["unit"])] = lane
	}
	lanes[model.Str(rec["unit"])] = rec
	return lanes, nil
}

func sortedLanes(lanes map[string]map[string]any) []map[string]any {
	units := make([]string, 0, len(lanes))
	for u := range lanes {
		units = append(units, u)
	}
	sort.Strings(units)
	out := make([]map[string]any, len(units))
	for i, u := range units {
		out[i] = lanes[u]
	}
	return out
}

func mergedOnes(lanes map[string]map[string]any) []map[string]any {
	var merged []map[string]any
	for _, lane := range sortedLanes(lanes) {
		if lane["status"] == "merged" {
			merged = append(merged, lane)
		}
	}
	return merged
}

// mentionsPath says output names the path with no path character before it.
func mentionsPath(output, p string) bool {
	p = strings.Trim(p, "/")
	for from := 0; p != "" && from < len(output); {
		at := strings.Index(output[from:], p)
		if at < 0 {
			return false
		}
		start := from + at
		before := []rune(output[:start])
		if len(before) == 0 || !(unicode.IsLetter(before[len(before)-1]) || unicode.IsDigit(before[len(before)-1]) ||
			strings.ContainsRune("_.-", before[len(before)-1])) {
			return true
		}
		from = start + 1
	}
	return false
}

// blamedUnits are the lanes whose tests (or, for lint, files) the failing output names.
func blamedUnits(output, check string, lanes []map[string]any) []string {
	var blamed []string
	for _, lane := range lanes {
		hit := false
		for _, name := range testNames(lane) {
			hit = hit || namesTest(name, output)
		}
		for _, i := range model.List(lane["items"]) {
			if file := model.Str(model.Obj(i)["test_file"]); file != "" {
				hit = hit || strings.Contains(output, path.Base(file))
			}
		}
		if check == "lint" {
			for _, p := range append(model.StringList(lane["owns"]), model.StringList(lane["tests"])...) {
				hit = hit || mentionsPath(output, p)
			}
		}
		if hit {
			blamed = append(blamed, model.Str(lane["unit"]))
		}
	}
	return blamed
}

// mergeInto merges the lane's branch into the integration branch; on a conflict the merge is
// aborted and the branch put back at pre.
func (e Engine) mergeInto(rec map[string]any, pre string) (string, []string, error) {
	commit, conflicts, err := e.Repo.Merge(model.Str(rec["branch"]), fmt.Sprintf("tdd(%s): merge %s", model.Str(e.Run["task_id"]), model.Str(rec["unit"])))
	if err != nil {
		return "", nil, err
	}
	if len(conflicts) > 0 {
		return "", conflicts, e.Repo.ResetHard(pre)
	}
	return commit, nil, nil
}

func (e Engine) conflict(rec map[string]any, pre string, files []string) (string, error) {
	unit, tdd := model.Str(rec["unit"]), model.Obj(e.Run["tdd"])
	tdd["integration_failures"] = append(model.List(tdd["integration_failures"]), map[string]any{
		"unit": unit, "route": "conflict", "failed": []any{}, "check": "merge", "pre_merge": pre})
	if err := e.Host.Save("tdd-integration-conflict", map[string]any{"unit": unit, "files": model.Anys(files), "pre_merge": pre}); err != nil {
		return "", err
	}
	question := fmt.Sprintf("merging lane %s conflicted in %s; units own disjoint files, so the overlap check has a bug. A human must look.",
		unit, strings.Join(files, ", "))
	if err := e.pause(e.lane(), question, "integration-conflict", nil); err != nil {
		return "", err
	}
	return "paused: " + question, nil
}

// countRepair spends one repair on a failed merge; past the repair cap the run pauses.
func (e Engine) countRepair(lh LaneHost, event string, detail map[string]any, rec map[string]any) (string, error) {
	budgets := model.Obj(e.Run["budgets"])
	budgets["repairs_used"] = model.Int(budgets["repairs_used"]) + 1
	detail["repairs_used"], detail["repair_cap"] = budgets["repairs_used"], budgets["repair_cap"]
	if err := lh.SaveLanes(event, detail, rec); err != nil {
		return "", err
	}
	if model.Int(budgets["repairs_used"]) <= model.Int(budgets["repair_cap"]) {
		return "", nil
	}
	question := fmt.Sprintf("repair cap exceeded: %d repairs used, %d allowed; the merge of lane %s failed its tests. Answer with guidance to continue.",
		model.Int(budgets["repairs_used"]), model.Int(budgets["repair_cap"]), model.Str(detail["unit"]))
	if err := e.pause(e.lane(), question, "repair-cap", nil); err != nil {
		return "", err
	}
	return "paused: " + question, nil
}

// reopenLane puts the lane back at green on the merge commit, so its worktree holds the merged files.
func (e Engine) reopenLane(lh LaneHost, rec map[string]any, merged []map[string]any, mergeCommit, pre string, blamed []string, failure map[string]any) error {
	repo := lh.LaneRepo(rec)
	if err := repo.ResetHard(mergeCommit); err != nil {
		return err
	}
	created := map[string]bool{}
	for _, lane := range merged {
		for _, p := range model.StringList(lane["created_tests"]) {
			created[p] = true
		}
	}
	for _, p := range model.StringList(rec["created_tests"]) {
		created[p] = true
	}
	createdList := make([]string, 0, len(created))
	for p := range created {
		createdList = append(createdList, p)
	}
	sort.Strings(createdList)
	testGlobs := TestGlobs(rec)
	blobs, err := repo.BlobMap(mergeCommit, func(p string) bool { return globs.Match(p, testGlobs) })
	if err != nil {
		return err
	}
	locked := map[string]any{}
	for p, b := range blobs {
		locked[p] = b
	}
	for k, v := range map[string]any{
		"last_good_commit": mergeCommit, "scope_base": mergeCommit, "step": "green", "status": "active",
		"finished_at": nil, "last_error": failure, "created_tests": model.Anys(createdList), "locked": locked,
		"reopened": map[string]any{"merge_commit": mergeCommit, "pre_merge": pre, "failed": model.Anys(blamed), "tail": failure["tail"]},
	} {
		rec[k] = v
	}
	model.Obj(rec["attempts"])["green"] = 0
	return nil
}

// startIntegrationGreen puts the run at the integration green: the merge commit stays on the
// integration branch and the green role repairs it, within the merged units' files.
func (e Engine) startIntegrationGreen(rec map[string]any, merged []map[string]any, mergeCommit, pre string, blamed []string, failure map[string]any) {
	tdd := model.Obj(e.Run["tdd"])
	locked := map[string]any{}
	for k, v := range model.Obj(tdd["locked"]) {
		locked[k] = v
	}
	for k, v := range model.Obj(rec["locked"]) {
		locked[k] = v
	}
	tdd["locked"] = locked
	if tdd["red_commit"] == nil {
		tdd["red_commit"] = mergeCommit
	}
	owns := map[string]bool{}
	var units []string
	for _, lane := range merged {
		units = append(units, model.Str(lane["unit"]))
		for _, p := range model.StringList(lane["owns"]) {
			owns[p] = true
		}
	}
	ownList := make([]string, 0, len(owns))
	for p := range owns {
		ownList = append(ownList, p)
	}
	sort.Strings(ownList)
	sort.Strings(units)
	tdd["step"], tdd["last_good_commit"], tdd["current"], tdd["red"], tdd["last_error"] = model.IntegrationGreen, mergeCommit, nil, nil, failure
	tdd["pending_merge"] = map[string]any{"unit": rec["unit"], "pre_merge": pre, "merge_commit": mergeCommit,
		"units": model.Anys(units), "owns": model.Anys(ownList), "failed": model.Anys(blamed)}
	model.Obj(tdd["attempts"])["green"] = 0
}

// integrateChecks runs the unit tier and lint on the merge commit. A go-json profile gets the
// tier's events, which carry each test's time; a go-json or vitest-json failure is reported
// as the failing tests' own text.
func (e Engine) integrateChecks(l lane, commit string) (*failure, checkRefs, error) {
	failed, refs, err := e.runChecks(l, commit, "integrate", "")
	if failed == nil {
		return failed, refs, err
	}
	failed.slowest = SlowestTests(failed.out.Output, slowTestsListed)
	if failed.check != "lint" {
		failed.out.Output = FailureText(model.Str(l.tdd["test_report"]), failed.out.Output)
	}
	return failed, refs, err
}

// FailureText is what a failed run of a tier printed, as text for a worker to read: for a
// go-json or vitest-json profile the failing tests' own text instead of the report, otherwise
// the output as it is.
func FailureText(report, output string) string {
	switch report {
	case "go-json":
		return ParseGoJSON(output).FailText
	case "vitest-json":
		if parsed := ParseVitestJSON(output); parsed.Found {
			return parsed.Text
		}
	}
	return output
}

// Integrate is the merge of one finished lane. It returns the message the command prints.
func (e Engine) Integrate(rec map[string]any) (string, error) {
	lh, err := e.laneHost()
	if err != nil {
		return "", err
	}
	if err := e.integrable(lh, rec); err != nil {
		return "", err
	}
	tdd, unit := model.Obj(e.Run["tdd"]), model.Str(rec["unit"])
	pre := model.Str(tdd["last_good_commit"])
	if head, err := e.Repo.Head(); err != nil {
		return "", err
	} else if head != pre {
		if err := e.Repo.ResetHard(pre); err != nil {
			return "", err
		}
	}
	tdd["integrations"] = model.Int(tdd["integrations"]) + 1
	commit, files, err := e.mergeInto(rec, pre)
	if err != nil {
		return "", err
	}
	if len(files) > 0 {
		return e.conflict(rec, pre, files)
	}
	lanes, err := mergedLanes(lh, rec)
	if err != nil {
		return "", err
	}
	merged := append(mergedOnes(lanes), rec)
	l := e.lane()
	failed, refs, err := e.integrateChecks(l, commit)
	if err != nil {
		return "", err
	}
	if failed == nil {
		return e.completeMerge(lh, rec, lanes, commit, refs, "merge", true)
	}
	if failed.check == "integrate-slow" {
		if failed.out.TimedOut || failed.out.ExitCode == 0 {
			if failed.out.TimedOut {
				refs.tests = nil // a killed run proved nothing; the final run proves the merged tests
			}
			message, err := e.completeMerge(lh, rec, lanes, commit, refs, "merge", false)
			if err != nil {
				return "", err
			}
			return e.tierOverflow(lh, rec, commit, failed, message)
		}
		failed.check = "tests"
	}
	check, output := failed.check, failed.out.Output
	blamed := blamedUnits(output, check, merged)
	var items []any
	for _, lane := range merged {
		items = append(items, model.List(lane["items"])...)
	}
	combined := map[string]any{"items": items, "red": nil, "tiers": tdd["tiers"], "assertion_pattern": tdd["assertion_pattern"]}
	var lines []string
	if check == "lint" || check == "build" {
		lines = productionLines(output, TestGlobs(tdd))
	} else if lines, err = failureLines(output, combined); err != nil {
		return "", err
	}
	what := check + " failed"
	if check == "build" {
		what = "test_build_command failed"
	}
	failure := map[string]any{"check": check, "message": fmt.Sprintf("%s on the merged commit %.12s", what, commit),
		"exit_code": failed.out.ExitCode, "tail": model.Anys(lines)}
	route := "own-tests"
	if len(blamed) != 1 || blamed[0] != unit {
		route = "integration-green"
	}
	tdd["integration_failures"] = append(model.List(tdd["integration_failures"]), map[string]any{
		"unit": unit, "route": route, "failed": model.Anys(blamed), "check": check, "merge_commit": commit, "pre_merge": pre})
	var outcome string
	var rolledBack any
	if route == "own-tests" {
		if err := e.Repo.ResetHard(pre); err != nil {
			return "", err
		}
		if err := e.reopenLane(lh, rec, merged, commit, pre, blamed, failure); err != nil {
			return "", err
		}
		outcome, rolledBack = fmt.Sprintf("lane %s reopened at green", unit), pre
	} else {
		e.startIntegrationGreen(rec, merged, commit, pre, blamed, failure)
		outcome = "integration green next"
	}
	detail := map[string]any{"unit": unit, "route": route, "check": check, "failed_lanes": model.Anys(blamed),
		"evidence": failed.out.Ref, "merge_commit": commit, "rolled_back_to": rolledBack, "next": outcome}
	paused, err := e.countRepair(lh, "tdd-integration-failed", detail, rec)
	if err != nil {
		return "", err
	}
	if paused != "" {
		return paused, nil
	}
	return fmt.Sprintf("integration of %s failed (%s): %s failed on the merge; %s", unit, route, check, outcome), nil
}

// ScopeRefusedAfterIntegration is true when a reopened lane's green was just refused for writing
// outside its owns: the fix belongs in another unit.
func ScopeRefusedAfterIntegration(rec map[string]any) bool {
	failure := model.Obj(rec["last_error"])
	return rec["reopened"] != nil && rec["status"] == "active" && rec["step"] == "green" && failure["check"] == LaneScope
}

// ToIntegrationGreen is for a reopened lane whose green was refused for writing outside its owns:
// it skips the lane's remaining attempts and merges it again, onto the current integration tip, for
// the integration green. It returns what happened.
func (e Engine) ToIntegrationGreen(rec map[string]any) (string, error) {
	lh, err := e.laneHost()
	if err != nil {
		return "", err
	}
	tdd, unit := model.Obj(e.Run["tdd"]), model.Str(rec["unit"])
	if model.Str(e.Run["phase"]) != "tdd" || tdd["step"] != "lanes" {
		return "", fmt.Errorf("the run is at tdd step %s; it cannot take an integration green now", repr(tdd["step"]))
	}
	reopened := model.Obj(rec["reopened"])
	pre := model.Str(tdd["last_good_commit"])
	if head, err := e.Repo.Head(); err != nil {
		return "", err
	} else if head != pre {
		if err := e.Repo.ResetHard(pre); err != nil {
			return "", err
		}
	}
	commit, files, err := e.mergeInto(rec, pre)
	if err != nil {
		return "", err
	}
	if len(files) > 0 {
		return e.conflict(rec, pre, files)
	}
	lanes, err := mergedLanes(lh, rec)
	if err != nil {
		return "", err
	}
	merged := append(mergedOnes(lanes), rec)
	failure := map[string]any{"check": LaneScope, "message": fmt.Sprintf("the failing merge needs a change outside unit %s's files", unit),
		"exit_code": nil, "tail": reopened["tail"]}
	rec["step"], rec["status"], rec["finished_at"], rec["reopened"] = "final", "done", model.NowS(), nil
	blamed := model.StringList(reopened["failed"])
	e.startIntegrationGreen(rec, merged, commit, pre, blamed, failure)
	failures := model.List(tdd["integration_failures"])
	for i := len(failures) - 1; i >= 0; i-- {
		if f := model.Obj(failures[i]); f["unit"] == unit {
			f["route"], f["failed"] = "scope-refused", model.Anys(blamed)
			break
		}
	}
	detail := map[string]any{"unit": unit, "route": "scope-refused", "failed_lanes": model.Anys(blamed),
		"merge_commit": commit, "next": "integration green next"}
	paused, err := e.countRepair(lh, "tdd-integration-rerouted", detail, rec)
	if err != nil {
		return "", err
	}
	if paused != "" {
		return paused, nil
	}
	return fmt.Sprintf("lane %s's green wrote outside its owns; integration green next on %.12s", unit, commit), nil
}

// integrationGreen is the green role's patch for a merge no lane's tests explain. It may change
// only the merged units' files; when it passes, the pending merge is recorded.
func (e Engine) integrationGreen(patch string) (string, error) {
	lh, err := e.laneHost()
	if err != nil {
		return "", err
	}
	tdd := model.Obj(e.Run["tdd"])
	if phase := model.Str(e.Run["phase"]); phase != "tdd" {
		return "", fmt.Errorf("the run is in phase %s, not 'tdd'", repr(phase))
	}
	pending := model.Obj(tdd["pending_merge"])
	l := lane{tdd: tdd, repo: e.Repo, worktree: model.Str(e.Run["worktree"]), scoped: true, owns: model.StringList(pending["owns"])}
	refuseEmpty := func(message string) (string, error) {
		return e.refuse(l, "green", "tdd-green-failed", "empty-patch", message, refusal{})
	}
	if strings.TrimSpace(patch) == "" {
		return refuseEmpty("green_ready came with no patch; make the change, then call it")
	}
	res, msg, err := e.applyStep(l, "green", patch)
	if err != nil || msg != "" {
		return msg, err
	}
	if !res.changed {
		return refuseEmpty("the patch changes nothing")
	}
	entry := openEntry(tdd)
	entry["green_tests"], entry["green_lint"], entry["open"] = nilRef(res.refs.tests), nilRef(res.refs.lint), false
	model.Obj(entry["commits"])["green"] = res.commit
	tdd["green_commit"] = res.commit
	lanes, err := lh.Lanes()
	if err != nil {
		return "", err
	}
	var rec map[string]any
	for _, lane := range lanes {
		if lane["unit"] == pending["unit"] {
			rec = lane
		}
	}
	if rec == nil {
		return "", fmt.Errorf("run %q has no lane %s", model.Str(e.Run["task_id"]), repr(pending["unit"]))
	}
	all, err := mergedLanes(lh, rec)
	if err != nil {
		return "", err
	}
	return e.completeMerge(lh, rec, all, res.commit, res.refs, "integration-green", true)
}

// grant pays a paused lane the share it ran out of from the pool, when the pool has any.
func grant(tdd, rec map[string]any) map[string]any {
	pending := model.OpenEscalation(rec)
	if rec["status"] != "paused" || pending == nil || pending["kind"] != LaneBudget {
		return nil
	}
	dimension := model.Str(pending["dimension"])
	key := "cycle_limit"
	if dimension == "ops" {
		key = "op_limit"
	}
	pool := model.Obj(tdd["pool"])
	share := model.Int(model.Obj(model.Obj(rec["budget"])["share"])[key])
	amount := min(model.Int(pool[key]), max(share, 1))
	if amount <= 0 {
		return nil
	}
	pool[key] = model.Int(pool[key]) - amount
	budget := model.Obj(rec["budget"])
	budget[key] = model.Int(budget[key]) + amount
	pending["answer"] = fmt.Sprintf("integrate granted %d %s from the pool", amount, dimension)
	pending["answered_at"] = model.NowS()
	rec["status"] = "active"
	if rec["step"] == "final" {
		rec["status"] = "done"
	}
	return map[string]any{"unit": rec["unit"], "dimension": dimension, "amount": amount}
}

// returnTime gives the time a merged lane left unused of its share to the lanes still to merge, by
// item count. It returns the grants and the lanes it changed.
func returnTime(rec map[string]any, lanes map[string]map[string]any) (float64, []any, []map[string]any) {
	unused := model.Float(model.Obj(rec["budget"])["time_s"]) - timeUsed(rec, model.Float(rec["unit_suite_s"]))
	if unused <= 0 {
		return 0, nil, nil
	}
	var running []map[string]any
	weight := 0
	for _, other := range sortedLanes(lanes) {
		if other["unit"] != rec["unit"] && other["status"] != "merged" {
			running = append(running, other)
			weight += len(model.List(other["items"]))
		}
	}
	if weight == 0 {
		return unused, nil, nil
	}
	var grants []any
	for _, other := range running {
		add := roundMs(unused * float64(len(model.List(other["items"]))) / float64(weight))
		budget := model.Obj(other["budget"])
		budget["time_s"] = roundMs(model.Float(budget["time_s"]) + add)
		grants = append(grants, map[string]any{"unit": other["unit"], "added_s": add})
	}
	return unused, grants, running
}

// completeMerge records a lane as merged at commit: its items, history, cycles and operations join
// the run's, its unspent share goes back to the pool and to the lanes still running, and the lanes
// that were waiting on it start, unless startWaiting is false: a merge that left the unit tier over
// its limit holds them back until the tier is repaired, so they fork from the repaired tip.
func (e Engine) completeMerge(lh LaneHost, rec map[string]any, lanes map[string]map[string]any, commit string, refs checkRefs, via string, startWaiting bool) (string, error) {
	tdd, unit := model.Obj(e.Run["tdd"]), model.Str(rec["unit"])
	rec["status"], rec["merged_commit"] = "merged", commit
	order := append(model.List(tdd["merge_order"]), unit)
	tdd["merge_order"] = order
	tdd["last_good_commit"], tdd["red_commit"] = commit, commit
	locked := map[string]any{}
	for _, src := range []any{tdd["locked"], rec["locked"]} {
		for k, v := range model.Obj(src) {
			locked[k] = v
		}
	}
	tdd["locked"] = locked
	created := map[string]bool{}
	for _, p := range append(model.StringList(tdd["created_tests"]), model.StringList(rec["created_tests"])...) {
		created[p] = true
	}
	createdList := make([]string, 0, len(created))
	for p := range created {
		createdList = append(createdList, p)
	}
	sort.Strings(createdList)
	tdd["created_tests"] = model.Anys(createdList)
	tdd["items"] = append(model.List(tdd["items"]), model.Clone(model.List(rec["items"]))...)
	tdd["history"] = append(model.List(tdd["history"]), model.Clone(model.List(rec["history"]))...)
	tdd["cycle"] = model.Int(tdd["cycle"]) + model.Int(rec["cycle"])
	tdd["attempts_peak"] = max(model.Int(tdd["attempts_peak"]), model.Int(rec["attempts_peak"]))
	tdd["lines_since_refactor"] = model.Int(tdd["lines_since_refactor"]) + model.Int(rec["lines_since_refactor"])
	budgets := model.Obj(e.Run["budgets"])
	budgets["ops_used"] = model.Int(budgets["ops_used"]) + model.Int(rec["ops_used"])
	tdd["merges"] = append(model.List(tdd["merges"]), map[string]any{"unit": unit, "commit": commit, "via": via,
		"tests": nilRef(refs.tests), "lint": nilRef(refs.lint)})
	tdd["pending_merge"], tdd["step"], tdd["last_error"] = nil, "lanes", nil
	model.Obj(tdd["attempts"])["green"] = 0
	budget := model.Obj(rec["budget"])
	pool := model.Obj(tdd["pool"])
	if pool == nil {
		pool = map[string]any{"op_limit": 0, "cycle_limit": 0}
		tdd["pool"] = pool
	}
	pool["op_limit"] = model.Int(pool["op_limit"]) + max(0, model.Int(budget["op_limit"])-model.Int(rec["ops_used"]))
	pool["cycle_limit"] = model.Int(pool["cycle_limit"]) + max(0, model.Int(budget["cycle_limit"])-model.Int(rec["cycle"]))
	freed, timeGrants, timed := returnTime(rec, lanes)
	touched := []map[string]any{rec}
	touched = append(touched, timed...)
	var started, grants []any
	for _, other := range sortedLanes(lanes) {
		if other["unit"] == rec["unit"] || other["status"] == "merged" {
			continue
		}
		allMerged := true
		for _, a := range model.StringList(other["after"]) {
			if lanes[a]["status"] != "merged" {
				allMerged = false
			}
		}
		if other["status"] == "waiting" && allMerged {
			if !startWaiting {
				continue
			}
			if err := e.startLane(lh, other); err != nil {
				return "", err
			}
			started = append(started, other["unit"])
			touched = append(touched, other)
		} else if g := grant(tdd, other); g != nil {
			grants = append(grants, g)
			touched = append(touched, other)
		}
	}
	everything := true
	for _, lane := range lanes {
		everything = everything && lane["status"] == "merged"
	}
	if everything {
		tdd["no_cheat"], tdd["current"] = true, nil
		tdd["step"] = "final"
		if len(model.List(tdd["directives"])) > 0 || model.Int(tdd["lines_since_refactor"]) > model.Int(tdd["refactor_skip_max_lines"]) {
			tdd["step"] = "refactor"
		}
	}
	next := "lanes"
	if everything {
		next = model.Str(tdd["step"])
	}
	if err := lh.SaveLanes("tdd-integrated", map[string]any{"unit": unit, "merged_commit": commit, "via": via, "order": order,
		"started": started, "grants": grants, "pool": model.Clone(pool), "time_returned_s": roundMs(freed), "time_grants": timeGrants,
		"next": next}, uniqueLanes(touched)...); err != nil {
		return "", err
	}
	message := fmt.Sprintf("lane %s merged at %.12s", unit, commit)
	if len(started) > 0 {
		names := make([]string, len(started))
		for i, s := range started {
			names[i] = model.Str(s)
		}
		message += "; started " + strings.Join(names, ", ")
	}
	if everything {
		message += "; every lane merged, next step " + model.Str(tdd["step"])
	}
	return message, nil
}

func uniqueLanes(lanes []map[string]any) []map[string]any {
	var out []map[string]any
	seen := map[any]bool{}
	for _, lane := range lanes {
		if !seen[lane["unit"]] {
			seen[lane["unit"]] = true
			out = append(out, lane)
		}
	}
	return out
}

// tierOverflow sends the run to the analyzer to speed up or move tests it created: the merge that
// was just recorded left the unit tier over its limit. It is one repair; past the repair cap the
// run pauses for a person. The loop resumes at the step the merge chose.
func (e Engine) tierOverflow(lh LaneHost, rec map[string]any, commit string, f *failure, merged string) (string, error) {
	tdd, unit := model.Obj(e.Run["tdd"]), model.Str(rec["unit"])
	measured := f.out.DurationS
	killed := f.out.TimedOut
	report := map[string]any{"unit": unit, "merge_commit": commit, "limit_s": TDDLimitS, "measured_s": measured,
		"killed_at_limit": killed, "slowest_tests": f.slowest, "created_tests": model.Anys(model.StringList(tdd["created_tests"])),
		"command": model.Anys(tierCommand(tdd, unitTier))}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	ref, err := lh.WriteEvidence(fmt.Sprintf("tier-overflow-%d.json", model.Int(tdd["integrations"])), data)
	if err != nil {
		return "", err
	}
	tdd["resume_step"], tdd["resume_mode"] = tdd["step"], tdd["mode"]
	phase, err := model.RepairOrPause(e.Run, model.RepairFromTierOverflow, ref)
	if err != nil {
		return "", err
	}
	budgets := model.Obj(e.Run["budgets"])
	if err := e.Host.Save("tdd-tier-overflow", map[string]any{"unit": unit, "merge_commit": commit, "measured_s": measured,
		"limit_s": TDDLimitS, "killed_at_limit": killed, "slowest_tests": f.slowest, "report": ref["name"],
		"repairs_used": budgets["repairs_used"], "repair_cap": budgets["repair_cap"], "next": tdd["step"]}); err != nil {
		return "", err
	}
	if phase == "paused" {
		return fmt.Sprintf("%s; the unit tier is over its limit (%s) and the repair cap is spent; paused: %s",
			merged, tookText(f.out), model.Str(model.OpenEscalation(e.Run)["question"])), nil
	}
	return fmt.Sprintf("%s; the unit tier is over its limit of %ds (%s); the analyzer speeds up or moves tests this run created (tier-fix)",
		merged, TDDLimitS, tookText(f.out)), nil
}

// slowTestsListed is how many of the slowest tests a tier-overflow report names.
const slowTestsListed = 5

// startReadyLanes starts the waiting lanes whose units are all merged, from the integration tip.
// It returns the units it started and the lane records it changed; the caller saves them. A host
// that cannot run lanes has none to start.
func (e Engine) startReadyLanes() ([]any, []map[string]any, error) {
	lh, ok := e.Host.(LaneHost)
	if !ok {
		return nil, nil, nil
	}
	all, err := lh.Lanes()
	if err != nil {
		return nil, nil, err
	}
	byUnit := map[string]map[string]any{}
	for _, lane := range all {
		byUnit[model.Str(lane["unit"])] = lane
	}
	var started []any
	var touched []map[string]any
	for _, lane := range sortedLanes(byUnit) {
		if lane["status"] != "waiting" {
			continue
		}
		ready := true
		for _, a := range model.StringList(lane["after"]) {
			ready = ready && byUnit[a]["status"] == "merged"
		}
		if !ready {
			continue
		}
		if err := e.startLane(lh, lane); err != nil {
			return nil, nil, err
		}
		started = append(started, lane["unit"])
		touched = append(touched, lane)
	}
	return started, touched, nil
}
