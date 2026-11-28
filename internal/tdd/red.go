package tdd

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// evidenceName is the next evidence file name of this record: tdd-001-red.txt.
func evidenceName(tdd map[string]any, label string) string {
	seq := model.Int(tdd["seq"]) + 1
	tdd["seq"] = seq
	prefix := ""
	if unit := model.Str(tdd["unit"]); unit != "" {
		prefix = unit + "/"
	}
	return fmt.Sprintf("%stdd-%03d-%s.txt", prefix, seq, label)
}

func normalizedText(text string) string {
	head, _, _ := strings.Cut(text, " (")
	return strings.ToLower(oneLine(head))
}

// prunedNote says so when an added case is one the analyzer pruned as redundant.
func prunedNote(tdd map[string]any, adds []map[string]any) string {
	pruned := map[string]bool{}
	for _, r := range Redundant(tdd) {
		pruned[normalizedText(r)] = true
	}
	var repeats []string
	for _, a := range adds {
		if pruned[normalizedText(model.Str(a["text"]))] {
			repeats = append(repeats, model.Str(a["text"]))
		}
	}
	if len(repeats) == 0 {
		return ""
	}
	return fmt.Sprintf("analyzer pruned this as redundant; add it only if the current code fails it (%s). ", strings.Join(repeats, "; "))
}

func filterPaths(paths []string, keep func(string) bool) []string {
	var out []string
	for _, p := range paths {
		if keep(p) {
			out = append(out, p)
		}
	}
	return out
}

// reservedDir reports whether p lies in a top-level directory no worker may change: git's own, and
// `.agents`, whose MCP servers, hooks and plugins agy loads and runs on the host when its next
// session in the worktree starts, before the guard sees any tool call.
func reservedDir(p string) bool {
	switch strings.SplitN(p, "/", 2)[0] {
	case ".git", ".agents":
		return true
	}
	return false
}

// Red takes the red role's test: it must be a new test file of the item's tier, fail
// in that tier at its last assertion, and change no more than a small stub of production code.
func (e Engine) Red(args map[string]any) (string, error) {
	if e.Lane == nil && model.Str(model.Obj(e.Run["tdd"])["mode"]) == TierFixMode {
		return e.redTierFix(args)
	}
	l, err := e.enter("red")
	if err != nil {
		return "", err
	}
	if err := e.atLastGood(l, false); err != nil {
		return "", err
	}
	tdd, repo := l.tdd, l.repo
	base := model.Str(tdd["last_good_commit"])
	testGlobs := TestGlobs(tdd)
	isTest := func(p string) bool { return globs.Match(p, testGlobs) }
	adds := specs(args["add_items"])
	itemID := model.Str(args["item_id"])
	refuse := func(check, message string, r refusal) (string, error) {
		r.item = itemID
		return e.refuse(l, "red", "red-failed", check, message, r)
	}
	if bad := badSpecs(adds, len(model.List(e.Run["acceptance_criteria"])), TierNames(tdd)); bad != "" {
		return refuse("red-item", bad, refusal{})
	}
	mutant := e.Lane == nil && model.Str(tdd["mode"]) == MutantMode
	if mutant && (itemID != "new" || len(adds) != 1) {
		return refuse("red-item", "a surviving mutant needs one new test: call red_test_ready with item_id 'new' and exactly one add_items entry for it", refusal{})
	}
	var target map[string]any
	var text, tier string
	if itemID == "new" {
		if len(adds) == 0 {
			return refuse("red-item", "item_id 'new' needs a non-empty add_items", refusal{})
		}
		text, tier = model.Str(adds[0]["text"]), model.Str(adds[0]["tier"])
	} else {
		for _, i := range model.List(tdd["items"]) {
			if item := model.Obj(i); item["id"] == itemID {
				target = item
			}
		}
		if target == nil || target["status"] != "todo" {
			var todo []string
			for _, i := range model.List(tdd["items"]) {
				if item := model.Obj(i); item["status"] == "todo" {
					todo = append(todo, model.Str(item["id"]))
				}
			}
			unchecked := "none"
			if len(todo) > 0 {
				unchecked = strings.Join(todo, ", ")
			}
			return refuse("red-item", fmt.Sprintf("item_id %s is not an unchecked item (unchecked: %s)", itemID, unchecked), refusal{})
		}
		text, tier = model.Str(target["text"]), model.Str(target["tier"])
	}

	dirty, err := repo.DirtyPaths()
	if err != nil {
		return "", err
	}
	tests := filterPaths(dirty, isTest)
	testFile := path.Clean(model.Str(args["test_file"]))
	if len(tests) == 0 {
		return refuse("red-test-file", "no test file changed; red adds a test", refusal{})
	}
	if !slices.Contains(tests, testFile) {
		return refuse("red-test-file", fmt.Sprintf("test_file %s is not among the changed test files: %s",
			model.Str(args["test_file"]), strings.Join(tests, ", ")), refusal{})
	}
	if !globs.Match(testFile, tierGlobs(tdd, tier)) {
		return refuse("red-test-file", fmt.Sprintf("test_file %s does not match the globs of the %s tier, the tier of this item: %s",
			testFile, tier, strings.Join(tierGlobs(tdd, tier), ", ")), refusal{})
	}
	created := map[string]bool{}
	for _, p := range model.StringList(tdd["created_tests"]) {
		created[p] = true
	}
	var existing []string
	for _, p := range tests {
		if (!created[p] && repo.ExistsAt(base, p)) || !repo.FileExists(p) {
			existing = append(existing, p)
		}
	}
	if len(existing) > 0 {
		return refuse("red-existing-test", "red only creates test files; these existing tests are read-only to it: "+
			strings.Join(existing, ", "), refusal{})
	}
	if l.unit != "" {
		stray := filterPaths(dirty, func(p string) bool {
			if slices.Contains(tests, p) {
				return !model.Under(p, l.tests)
			}
			return !model.Under(p, l.owns)
		})
		if len(stray) > 0 {
			var mine []string
			for p := range created {
				if model.Under(p, l.tests) {
					mine = append(mine, p)
				}
			}
			sort.Strings(mine)
			extend := ""
			if len(mine) > 0 {
				extend = fmt.Sprintf("; you created %s earlier in this run and may add the test there", strings.Join(mine, ", "))
			}
			return refuse(LaneScope, fmt.Sprintf("unit %s may write tests under %s and a stub under %s; changes outside: %s%s",
				l.unit, strings.Join(l.tests, ", "), strings.Join(l.owns, ", "), strings.Join(stray, ", "), extend), refusal{})
		}
	}
	if outside := model.OutsideTouches(e.Run, dirty); len(outside) > 0 {
		return refuse("red-touches", "changes outside the task's touches: "+strings.Join(outside, ", "), refusal{})
	}
	if protected := filterPaths(dirty, func(p string) bool {
		return model.Under(p, model.StringList(e.Run["protected_paths"])) || reservedDir(p)
	}); len(protected) > 0 {
		return refuse("red-protected", "changes to protected paths: "+strings.Join(protected, ", "), refusal{})
	}
	snapshot, err := repo.CommitAll(fmt.Sprintf("tdd(%s): red: %s", model.Str(e.Run["task_id"]), oneLine(text)))
	if err != nil {
		return "", err
	}
	numstat, err := repo.DiffNumstat(base, snapshot)
	if err != nil {
		return "", err
	}
	var production []string
	stub := 0
	for _, f := range numstat {
		if !isTest(f.Path) {
			production = append(production, f.Path)
			stub += f.Added
		}
	}
	if mutant && len(production) > 0 {
		return refuse("red-mutant-scope", fmt.Sprintf("a test that kills a mutant may not change non-test files (%s): the mutant is "+
			"made from the candidate's production code as it stands", strings.Join(production, ", ")), refusal{})
	}
	note := prunedNote(tdd, adds)
	if len(adds) > 0 && len(production) > 0 {
		return refuse("red-stub", fmt.Sprintf("%sa test that adds items may not change non-test files (%s): it must fail "+
			"against the current production code, not against a stub", note, strings.Join(production, ", ")), refusal{})
	}
	if limit := model.Int(tdd["red_stub_max_lines"]); stub > limit {
		return refuse("red-stub", fmt.Sprintf("red added %d lines to non-test files; the limit is %d (a stub, not an implementation)",
			stub, limit), refusal{})
	}

	argv := withReport(model.Str(tdd["test_report"]), tierCommand(tdd, tier))
	var out Outcome
	if mutant {
		mutator, ok := e.Host.(MutantHost)
		if !ok {
			return refuse("red-mutant-host", "this host cannot run a tier against a mutant", refusal{})
		}
		out, err = mutator.RunTierMutated(snapshot, tier, argv, evidenceName(tdd, "red"), MutationOf(model.Obj(tdd["mutant"])))
	} else {
		out, err = e.runTier(l, snapshot, tier, argv, "red")
	}
	e.bumpOp(l)
	if err != nil {
		return "", err
	}
	problem, output, err := checkRed(tdd, args, tier, out, len(adds) > 0)
	if err != nil {
		return "", err
	}
	if problem != nil {
		message := problem.message
		if problem.check == "red-tautology" {
			message = note + message
			if mutant {
				message = "the new test passes with the mutant in, so it does not kill it: " + problem.message
			}
		}
		return refuse(problem.check, message, refusal{exitCode: out.ExitCode, output: output, evidence: out.Ref})
	}
	var clean Outcome
	if mutant {
		if clean, err = e.runTier(l, snapshot, tier, argv, "mutant-clean"); err != nil {
			return "", err
		}
		if !clean.Passed() {
			return refuse("red-mutant-broken", fmt.Sprintf("the new test also fails on the candidate without the mutant (exit %d): "+
				"it must pass there and fail only with the mutant in", clean.ExitCode), refusal{exitCode: clean.ExitCode, output: clean.Output, evidence: clean.Ref})
		}
	}
	if tier == unitTier && l.unit != "" {
		if message := shareProblem(l.tdd, out.DurationS); message != "" {
			return refuse("red-slow", message, refusal{exitCode: out.ExitCode, tail: []string{message}, evidence: out.Ref})
		}
	}

	if target == nil {
		target = model.NewItem(tdd, adds[0])
		adds = adds[1:]
	}
	for _, a := range adds {
		model.NewItem(tdd, a)
	}
	target["status"], target["test_file"] = "red", testFile
	target["test_name"], target["defeats"] = args["test_name"], args["defeats"]
	if err := repo.MoveBranchTo(snapshot); err != nil {
		return "", err
	}
	for _, p := range tests {
		if !repo.ExistsAt(base, p) {
			created[p] = true
		}
	}
	createdList := make([]string, 0, len(created))
	for p := range created {
		createdList = append(createdList, p)
	}
	sort.Strings(createdList)
	tdd["created_tests"] = model.Anys(createdList)
	blobs, err := repo.BlobMap(snapshot, isTest)
	if err != nil {
		return "", err
	}
	locked := map[string]any{}
	for p, b := range blobs {
		locked[p] = b
	}
	tdd["locked"] = locked
	tdd["red_commit"], tdd["last_good_commit"] = snapshot, snapshot
	id := target["id"]
	if mutant {
		return e.mutantKilled(l, target, testFile, snapshot, out, clean)
	}
	tdd["red"] = map[string]any{"item_id": id, "test_file": testFile, "test_name": args["test_name"],
		"last_assertion_line": model.Int(args["last_assertion_line"]), "tier": tier, "commit": snapshot, "output": out.Ref}
	tdd["current"], tdd["last_item"] = id, id
	tdd["no_cheat"] = false
	tdd["step"] = "green"
	tdd["history"] = append(model.List(tdd["history"]), map[string]any{
		"kind": "cycle", "cycle": model.Int(tdd["cycle"]) + 1, "item_id": id, "open": true,
		"red": out.Ref, "green_tests": nil, "green_lint": nil, "refactor_tests": nil, "refactor_lint": nil,
		"commits": map[string]any{"red": snapshot, "green": nil, "refactor": nil}})
	accepted(tdd, "red")
	if err := e.Host.Save("tdd-red", map[string]any{"commit": snapshot, "item": id, "evidence": out.Ref}); err != nil {
		return "", err
	}
	return fmt.Sprintf("red verified for %s: commit %.12s", id, snapshot), nil
}

// NoCheatLeft ends the red phase: valid only when no item is unchecked.
func (e Engine) NoCheatLeft(args map[string]any) (string, error) {
	l, err := e.enter("red")
	if err != nil {
		return "", err
	}
	tdd := l.tdd
	if e.Lane == nil && model.Str(tdd["mode"]) == MutantMode {
		return e.refuse(l, "red", "red-failed", "no-cheat-left", "a mutant survived the tests: "+
			model.Str(model.Obj(tdd["mutant"])["description"])+"; no_cheat_left is not an answer, write the test that kills it", refusal{})
	}
	var todo []string
	for _, i := range model.List(tdd["items"]) {
		if item := model.Obj(i); item["status"] == "todo" {
			todo = append(todo, model.Str(item["id"]))
		}
	}
	if len(todo) > 0 {
		return e.refuse(l, "red", "red-failed", "no-cheat-left", fmt.Sprintf("unchecked items remain (%s); "+
			"no_cheat_left is valid only when none do", strings.Join(todo, ", ")), refusal{})
	}
	tdd["no_cheat"] = true
	tdd["current"] = nil
	tdd["step"] = "final"
	var started []any
	var touched []map[string]any
	if e.Lane == nil && model.Str(tdd["mode"]) == TierFixMode {
		tdd["step"] = leaveTierFix(tdd)
		if started, touched, err = e.startReadyLanes(); err != nil {
			return "", err
		}
	}
	laneDone(tdd)
	accepted(tdd, "red")
	detail := map[string]any{"reason": args["reason"]}
	if len(started) > 0 {
		detail["started"] = started
		err = e.Host.(LaneHost).SaveLanes("tdd-no-cheat", detail, touched...)
	} else {
		err = e.Host.Save("tdd-no-cheat", detail)
	}
	if err != nil {
		return "", err
	}
	return "no cheat left: the final run is next", nil
}
