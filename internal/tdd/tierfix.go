package tdd

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// A merge that pushes the unit tier past its limit sends the run back to the analyzer in tier-fix
// mode (model.RepairFromTierOverflow). The analyzer may only list items that speed up or move tests
// this run created, and red edits those files: there is no failing test to prove, so the proof is
// the unit tier passing again inside its limit. Green is never visited; no production code changes.

// tierFixProblem is what is wrong with a tier-fix list, nil when it is allowed.
func tierFixProblem(tdd map[string]any, items []map[string]any, units int) *unitProblem {
	if units > 0 {
		return &unitProblem{"tier-fix-units", "the unit tier repair does not fan out: send one list without units"}
	}
	if len(items) == 0 {
		return &unitProblem{"test-list", "items is empty; list at least one item that speeds up or moves a test this run created"}
	}
	created := model.StringList(tdd["created_tests"])
	for position, item := range items {
		source := model.Str(item["source"])
		if !slices.ContainsFunc(created, func(p string) bool { return strings.Contains(source, p) }) {
			return &unitProblem{"tier-fix-scope", fmt.Sprintf("item %d must name in its source a test file this run created: the "+
				"unit tier repair may only speed up or move those tests (created: %s)", position+1, strings.Join(created, ", "))}
		}
	}
	return nil
}

// leaveTierFix ends the repair: the loop goes on where the merge left it. It returns that step.
func leaveTierFix(tdd map[string]any) string {
	step := model.Str(tdd["resume_step"])
	if step == "" {
		step = "final"
	}
	delete(tdd, "resume_step")
	tdd["mode"] = "initial"
	if mode := model.Str(tdd["resume_mode"]); mode != "" {
		tdd["mode"] = mode
	}
	delete(tdd, "resume_mode")
	return step
}

// redTierFix takes one edit of tests this run created: sped up, or moved to another tier. The
// snapshot must pass the unit tier (and the item's own tier) inside the limits.
func (e Engine) redTierFix(args map[string]any) (string, error) {
	l, err := e.enter("red")
	if err != nil {
		return "", err
	}
	if err := e.atLastGood(l, false); err != nil {
		return "", err
	}
	tdd, repo := l.tdd, l.repo
	base := model.Str(tdd["last_good_commit"])
	itemID := model.Str(args["item_id"])
	refuse := func(check, message string, r refusal) (string, error) {
		r.item = itemID
		return e.refuse(l, "red", "red-failed", check, message, r)
	}
	if len(model.List(args["add_items"])) > 0 {
		return refuse("red-item", "a unit tier repair adds no items: edit a test an item names", refusal{})
	}
	var target map[string]any
	var todo []string
	for _, i := range model.List(tdd["items"]) {
		item := model.Obj(i)
		if item["status"] != "todo" {
			continue
		}
		todo = append(todo, model.Str(item["id"]))
		if item["id"] == itemID {
			target = item
		}
	}
	if target == nil {
		unchecked := "none"
		if len(todo) > 0 {
			unchecked = strings.Join(todo, ", ")
		}
		return refuse("red-item", fmt.Sprintf("item_id %s is not an unchecked item (unchecked: %s)", itemID, unchecked), refusal{})
	}
	dirty, err := repo.DirtyPaths()
	if err != nil {
		return "", err
	}
	testGlobs := TestGlobs(tdd)
	isTest := func(p string) bool { return globs.Match(p, testGlobs) }
	created := map[string]bool{}
	for _, p := range model.StringList(tdd["created_tests"]) {
		created[p] = true
	}
	var edited, added, foreign, production []string
	for _, p := range dirty {
		switch {
		case !isTest(p):
			production = append(production, p)
		case created[p]:
			edited = append(edited, p)
		case repo.ExistsAt(base, p):
			foreign = append(foreign, p)
		default:
			added = append(added, p)
		}
	}
	if len(production) > 0 {
		return refuse("tier-fix-scope", "a unit tier repair changes test files only; changes outside them: "+strings.Join(production, ", "), refusal{})
	}
	if len(foreign) > 0 {
		return refuse("red-existing-test", "a unit tier repair edits only tests this run created; these tests are read-only to it: "+
			strings.Join(foreign, ", "), refusal{})
	}
	if len(edited) == 0 {
		return refuse("red-test-file", "no test file this run created changed; a unit tier repair speeds up or moves one", refusal{})
	}
	if outside := model.OutsideTouches(e.Run, dirty); len(outside) > 0 {
		return refuse("red-touches", "changes outside the task's touches: "+strings.Join(outside, ", "), refusal{})
	}
	if protected := filterPaths(dirty, func(p string) bool {
		return model.Under(p, model.StringList(e.Run["protected_paths"])) || reservedDir(p)
	}); len(protected) > 0 {
		return refuse("red-protected", "changes to protected paths: "+strings.Join(protected, ", "), refusal{})
	}
	snapshot, err := repo.CommitAll(fmt.Sprintf("tdd(%s): tier-fix: %s", model.Str(e.Run["task_id"]), oneLine(model.Str(target["text"]))))
	if err != nil {
		return "", err
	}
	tiers := []string{unitTier}
	if tier := model.Str(target["tier"]); tier != unitTier {
		tiers = append(tiers, tier)
	}
	var proof Outcome
	for _, tier := range tiers {
		label := "red"
		if tier != unitTier {
			label += "-" + tier
		}
		out, err := e.runTier(l, snapshot, tier, tierCommand(tdd, tier), label)
		if err != nil {
			e.bumpOp(l)
			return "", err
		}
		if tier == unitTier {
			proof = out
		}
		if check := checkOf("red", out); check != "" {
			e.bumpOp(l)
			message := failureMessage(&failure{check: check, tier: tier, out: out}, "red", "the snapshot")
			return refuse(check, message, refusal{exitCode: out.ExitCode, output: out.Output, evidence: out.Ref})
		}
	}
	e.bumpOp(l)

	blobs, err := repo.BlobMap(snapshot, isTest)
	if err != nil {
		return "", err
	}
	for p := range created {
		if _, ok := blobs[p]; !ok {
			delete(created, p)
		}
	}
	for _, p := range added {
		created[p] = true
	}
	createdList := make([]string, 0, len(created))
	for p := range created {
		createdList = append(createdList, p)
	}
	sort.Strings(createdList)
	locked := map[string]any{}
	for p, b := range blobs {
		locked[p] = b
	}
	if err := repo.MoveBranchTo(snapshot); err != nil {
		return "", err
	}
	target["status"], target["test_file"] = "done", args["test_file"]
	target["test_name"], target["defeats"] = args["test_name"], args["defeats"]
	tdd["created_tests"], tdd["locked"] = model.Anys(createdList), locked
	tdd["red_commit"], tdd["last_good_commit"] = snapshot, snapshot
	tdd["history"] = append(model.List(tdd["history"]), map[string]any{
		"kind": "tier-fix", "cycle": model.Int(tdd["cycle"]) + 1, "item_id": target["id"], "open": false,
		"red": nil, "tier_fix": proof.Ref, "green_tests": nil, "green_lint": nil, "refactor_tests": nil, "refactor_lint": nil,
		"commits": map[string]any{"red": snapshot, "green": nil, "refactor": nil}})
	tdd["red"], tdd["current"], tdd["last_item"] = nil, nil, target["id"]
	tdd["cycle"] = model.Int(tdd["cycle"]) + 1
	tdd["step"] = "red"
	var started []any
	var touched []map[string]any
	if !hasTodo(tdd) {
		tdd["step"] = leaveTierFix(tdd)
		if started, touched, err = e.startReadyLanes(); err != nil {
			return "", err
		}
	}
	accepted(tdd, "red")
	detail := map[string]any{"commit": snapshot, "item": target["id"], "evidence": proof.Ref,
		"unit_tier_s": proof.DurationS, "next": tdd["step"], "started": started}
	if len(touched) > 0 {
		err = e.Host.(LaneHost).SaveLanes("tdd-tier-fix", detail, touched...)
	} else {
		err = e.Host.Save("tdd-tier-fix", detail)
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("tier-fix verified for %s: commit %.12s; the unit tier took %.1fs; next step %s",
		model.Str(target["id"]), snapshot, proof.DurationS, model.Str(tdd["step"])), nil
}
