package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/instructions"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/internal/tools"
)

const (
	carriedPatchChars = 12000
	reportTailChars   = 4000
)

func pickFields(item map[string]any, fields ...string) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		out[f] = item[f]
	}
	return out
}

func readEvidence(home string, run model.Run, ref map[string]any) (string, error) {
	if err := evidence.VerifyRef(home, ref); err != nil {
		return "", err
	}
	data, err := os.ReadFile(model.Str(ref["path"]))
	return string(data), err
}

// reportFindings are the findings of a review report: the list when the report is a review call,
// else the report's tail.
func reportFindings(home string, run model.Run, ref map[string]any) (any, error) {
	text, err := readEvidence(home, run, ref)
	if err != nil {
		return nil, err
	}
	if _, args, err := tools.Parse(text, "review"); err == nil {
		if findings, ok := args["findings"].([]any); ok {
			return findings, nil
		}
	}
	return lastChars(text, reportTailChars), nil
}

func lastChars(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[len(runes)-n:])
}

func analyzerContext(e env, home string, run model.Run) (map[string]any, error) {
	record := model.Obj(run["tdd"])
	var findings any
	if report := model.Obj(model.Obj(record["findings"])["report"]); (record["mode"] == "review-fix" || record["mode"] == tdd.TierFixMode) && report != nil {
		var err error
		if findings, err = reportFindings(home, run, report); err != nil {
			return nil, err
		}
	}
	files, err := e.Trees(model.Str(run["worktree"])).TrackedFiles()
	if err != nil {
		return nil, err
	}
	if len(files) > tdd.FileListLimit {
		files = files[:tdd.FileListLimit]
	}
	items := []any{}
	for _, i := range model.List(record["items"]) {
		items = append(items, pickFields(model.Obj(i), "id", "text", "kind", "tier", "status", "criteria"))
	}
	context := map[string]any{
		"mode": record["mode"], "criteria": run["acceptance_criteria"], "items": items,
		"findings": findings, "files": model.Anys(files), "last_error": record["last_error"],
		"max_lanes": maxLanes(record),
		"tiers":     tdd.Tiers(record), "tdd_limit_s": tdd.TDDLimitS, "tdd_suite_s": tdd.SuiteSeconds(run),
		"qc_timeout_s": record["qc_timeout_s"],
	}
	if record["mode"] == tdd.TierFixMode {
		context["created_tests"] = model.Anys(model.StringList(record["created_tests"]))
	}
	if carried := model.Obj(model.Obj(run["carried"])["patch"]); carried != nil {
		text, err := readEvidence(home, run, carried)
		if err != nil {
			return nil, err
		}
		context["carried_patch"] = map[string]any{
			"from": model.Obj(run["carried"])["from"], "text": firstChars(text, carriedPatchChars),
			"truncated": len([]rune(text)) > carriedPatchChars}
	}
	return context, nil
}

// maxLanes is how many lanes the run may split into, as its record says.
func maxLanes(record map[string]any) any {
	if v, ok := record["max_lanes"]; ok {
		return v
	}
	return model.DefaultMaxLanes
}

func firstChars(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[:n])
}

func ran(ref any) any {
	obs := model.Obj(model.Obj(ref)["observation"])
	if obs == nil {
		return nil
	}
	return map[string]any{"command": obs["argv"], "exit_code": obs["exit_code"], "sha256": model.Obj(ref)["sha256"]}
}

var failureEvents = []string{"static-failed", "verification-failed", "verifier-failed", "mutation-survived", "red-failed", "tdd-list-failed", "tdd-green-failed", "tdd-refactor-failed", "tdd-engineer-failed", "tdd-final-failed"}

// lastCompactedError is the last refusal event of the run, with the tail of its output.
func lastCompactedError(home string, run model.Run) any {
	events, err := model.ReadEvents(model.EventsPath(home, model.TaskID(run)), model.TaskID(run))
	if err != nil {
		return nil
	}
	var last model.Event
	for _, event := range events {
		for _, t := range failureEvents {
			if event["type"] == t {
				last = event
			}
		}
	}
	if last == nil {
		return nil
	}
	detail := model.Obj(last["detail"])
	lines := strings.Split(model.Str(detail["output"]), "\n")
	if len(lines) > tdd.FailureLines {
		lines = lines[len(lines)-tdd.FailureLines:]
	}
	return map[string]any{"event": last["type"], "step": detail["step"], "exit_code": detail["exit_code"], "output_tail": model.Anys(lines)}
}

func reviewContext(e env, home string, run model.Run, role string) (map[string]any, error) {
	var prior any
	reviews := model.List(run["reviews"])
	for _, review := range slices.Backward(reviews) {
		review := model.Obj(review)
		if review["role"] != role {
			continue
		}
		report := model.Obj(review["report"])
		findings, err := reportFindings(home, run, report)
		if err != nil {
			return nil, err
		}
		prior = map[string]any{"verdict": review["verdict"], "commit": review["commit"], "report": report["name"],
			"voided": review["voided"], "voided_reason": review["voided_reason"], "findings": findings}
		break
	}
	var candidate any
	if c := model.Obj(run["candidate"]); c != nil {
		candidate = c["commit"]
	}
	static := []any{}
	qc := model.Obj(run["qc"])
	for _, s := range model.List(qc["static"]) {
		check := model.Obj(s)
		entry := map[string]any{"name": check["name"], "status": check["status"]}
		if ref := model.Obj(check["observation"]); candidate != nil && ref != nil && check["commit"] == candidate {
			entry["command"], entry["commit"] = check["command"], check["commit"]
			entry["exit_code"], entry["sha256"] = model.Obj(ref["observation"])["exit_code"], ref["sha256"]
		}
		static = append(static, entry)
	}
	var verification any
	if v := model.Obj(qc["verification"]); v != nil {
		verification = map[string]any{"status": v["status"], "reason": v["reason"]}
	}
	var verifier any
	if v := model.Obj(qc["verifier"]); v != nil {
		verifier = map[string]any{"outcome": v["outcome"], "features": v["features"], "formal": v["formal"], "summary": v["summary"]}
	}
	var mutation any
	if m := model.Obj(model.Obj(model.Obj(run["tdd"])["final"])["mutation"]); m != nil {
		mutation = map[string]any{"outcome": m["outcome"], "summary": m["summary"]}
	}
	record := model.Obj(run["tdd"])
	summary := model.TDDSummary(run)
	var final any
	if f := model.Obj(record["final"]); f != nil && f["commit"] == candidate {
		final = map[string]any{"commit": f["commit"], "tests": ran(f["tests"]), "lint": ran(f["lint"])}
	}
	items := []any{}
	for _, i := range model.List(record["items"]) {
		items = append(items, pickFields(model.Obj(i), "id", "text", "kind", "tier", "status", "test_file", "test_name", "defeats"))
	}
	changed := []string{}
	if info, err := os.Stat(model.Str(run["worktree"])); err == nil && info.IsDir() {
		var err error
		if changed, err = e.Trees(model.Str(run["worktree"])).DirtyPaths(); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"task_id": run["task_id"], "title": run["title"], "acceptance_criteria": run["acceptance_criteria"],
		"base": run["base"], "touches": run["touches"], "project": run["project"], "candidate": candidate,
		"static": static, "verification": verification, "verifier": verifier, "mutation": mutation,
		"equivalent_claims":      equivalentClaims(record),
		"tdd":                    map[string]any{"cycles": summary["cycles"], "items": items, "final": final, "lint_command": record["lint_command"]},
		"security_paths_touched": model.Anys(model.StringList(run["security_paths_touched"])),
		"prior_review":           prior, "changed_files": model.Anys(changed),
		"last_compacted_error": lastCompactedError(home, run),
	}, nil
}

// equivalentClaims are the mutants the run's workers claimed equivalent, for the reviewers to judge;
// an empty list, not null, when there are none.
func equivalentClaims(record map[string]any) []any {
	if claims := tdd.EquivalentClaims(record); len(claims) > 0 {
		return claims
	}
	return []any{}
}

// engineerContext is the deep engineer's context: tdd.EngineerContext plus the findings of the
// failed QC step or the review that sent the run back, when it is in a repair.
func engineerContext(e env, home string, run model.Run) (map[string]any, error) {
	context, err := tdd.EngineerContext(run, e.Trees(model.Str(run["worktree"])))
	if err != nil {
		return nil, err
	}
	found := model.Obj(model.Obj(run["tdd"])["findings"])
	if report := model.Obj(found["report"]); report != nil {
		if context["findings"], err = reportFindings(home, run, report); err != nil {
			return nil, err
		}
		context["findings_source"] = found["source"]
	} else {
		context["findings"] = nil
	}
	return context, nil
}

// verifierContext is what the verifier sees: the candidate, the files its diff changes (the live checks
// cover the features that own them, plus a smoke feature), where the project's verify and formal skills
// are, and what the earlier QC steps found.
func verifierContext(e env, run model.Run) (map[string]any, error) {
	commit := candidateCommit(run)
	changed, err := e.Trees(model.Str(run["worktree"])).ChangedPaths(model.Str(run["base_commit"]), commit)
	if err != nil {
		return nil, err
	}
	var verification any
	qc := model.Obj(run["qc"])
	if v := model.Obj(qc["verification"]); v != nil {
		verification = map[string]any{"status": v["status"], "reason": v["reason"]}
	}
	skill := model.Obj(run["verify_skill"])
	return map[string]any{
		"candidate": commit, "base": run["base"], "changed_files": model.Anys(changed),
		"verify_skill": skill["path"], "formal_skill": skill["formal"], "skill_folders": model.Anys(skillFolders(run)),
		"verification": verification, "static": len(model.List(qc["static"])),
		"security_paths_touched": model.Anys(model.StringList(run["security_paths_touched"])),
	}, nil
}

func humanResponses(run model.Run, escalations any) []any {
	out := append([]any{}, model.List(model.Obj(run["carried"])["answers"])...)
	for _, esc := range model.List(escalations) {
		if x := model.Obj(esc); x["answer"] != nil {
			out = append(out, map[string]any{"question": x["question"], "answer": x["answer"]})
		}
	}
	return out
}

// profileAt is the project profile at the run's trunk commit.
func profileAt(e env, run model.Run) (profile.Profile, error) {
	text, err := e.Git.FileAt(model.Str(run["repo"]), model.Str(run["trunk_commit"]), profile.Path)
	if err != nil {
		return profile.Profile{}, err
	}
	return profile.Parse(text)
}

// runSource is the project repo as profile.Source: the commands' git for files, the tree for paths.
type runSource struct {
	e    env
	repo string
}

func (s runSource) FileAt(commit, path string) ([]byte, error) {
	return s.e.Git.FileAt(s.repo, commit, path)
}

func (s runSource) Paths(commit string) ([]string, error) {
	blobs, err := s.e.Trees(s.repo).BlobMap(commit, func(string) bool { return true })
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(blobs))
	for path := range blobs {
		paths = append(paths, path)
	}
	return paths, nil
}

// cmdContext prints the role's prompt, its skills and the context the host feeds the model.
func cmdContext(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home")
	taskID := set.String("task-id", "", "task id")
	role := set.String("role", "", "a role of the run")
	phase := set.String("phase", "", "the phase the host believes the run is in")
	unit := set.String("unit", "", "a lane of the run: the context is that lane's")
	if err := parse(set, args, "home", "task-id", "role", "phase"); err != nil {
		return err
	}
	homeDir, err := absHome(*home)
	if err != nil {
		return err
	}
	run, err := model.LoadRun(homeDir, *taskID)
	if err != nil {
		return err
	}
	kind, err := laneRole(run, *role, *unit)
	if err != nil {
		return err
	}
	roles, err := model.RoleMap(run)
	if err != nil {
		return err
	}
	used, err := instructions.Resolve(e.Git, model.Str(run["repo"]), model.Str(run["trunk_commit"]), roles, *role, e.factory())
	if err != nil {
		return err
	}
	record := model.Obj(run["tdd"])
	if record == nil {
		return fmt.Errorf("this run has no tdd state; stop it and prepare it again with --supersede")
	}
	var lane map[string]any
	worktree, branch, escalations := run["worktree"], run["branch"], run["escalations"]
	if *unit != "" {
		if lane, err = model.LoadLane(homeDir, *taskID, *unit); err != nil {
			return err
		}
		run = laneRunOf(homeDir, run)
		record, worktree, branch, escalations = lane, lane["worktree"], lane["branch"], lane["escalations"]
	}
	budgets := model.Obj(run["budgets"])
	context := map[string]any{
		"role": *role, "tools": tools.SchemaFor(kind),
		"budgets": map[string]any{
			"time_left_s":  int(model.TimeLeftS(run)),
			"ops_left":     model.Int(budgets["op_limit"]) - model.Int(budgets["ops_used"]),
			"repairs_left": model.Int(budgets["repair_cap"]) - model.Int(budgets["repairs_used"]),
		},
		"human_responses": humanResponses(run, escalations),
		"worktree":        worktree,
		"test_globs":      model.Anys(tdd.TestGlobs(record)),
		"protected_paths": run["protected_paths"],
	}
	pins, err := profileAt(e, run)
	if err != nil {
		return err
	}
	skills, err := pins.ApplicableSkills(*role, runSource{e, model.Str(run["repo"])}, model.Str(run["base_commit"]))
	if err != nil {
		return err
	}
	context["skills"] = skills
	merge := func(extra map[string]any) {
		maps.Copy(context, extra)
	}
	switch kind {
	case "green":
		extra, err := tdd.GreenContext(run, lane)
		if err != nil {
			return err
		}
		merge(extra)
	case "refactor":
		extra, err := tdd.RefactorContext(run, e.Trees(model.Str(worktree)), lane)
		if err != nil {
			return err
		}
		merge(extra)
	default:
		var extra map[string]any
		switch kind {
		case "analyzer":
			extra, err = analyzerContext(e, homeDir, run)
		case "red":
			extra, err = tdd.RedContext(run, e.Trees(model.Str(worktree)), lane)
		case "verifier":
			extra, err = verifierContext(e, run)
		case "engineer":
			extra, err = engineerContext(e, homeDir, run)
		default:
			extra, err = reviewContext(e, homeDir, run, *role)
		}
		if err != nil {
			return err
		}
		merge(extra)
		entries := make([]any, len(used))
		for i, u := range used {
			entries[i] = map[string]any{"source": u.Source, "path": u.Path, "sha256": u.SHA256}
		}
		carried := model.Obj(run["carried"])
		merge(map[string]any{
			"task_id": run["task_id"], "title": run["title"], "phase": run["phase"], "requested_phase": *phase,
			"branch": branch, "touches": run["touches"], "project": run["project"],
			"carried_open_questions": append([]any{}, model.List(carried["open_questions"])...), "instructions": entries,
		})
		if _, ok := context["criteria"]; !ok {
			context["criteria"] = run["acceptance_criteria"]
		}
	}
	fmt.Fprintln(e.stdout, used[0].Text)
	for _, skill := range used[1:] {
		fmt.Fprintf(e.stdout, "--- skill: %s (%s) ---\n", skill.Path, skill.Source)
		fmt.Fprintln(e.stdout, skill.Text)
	}
	fmt.Fprintln(e.stdout, "--- context (JSON) ---")
	return writeJSON(e, context)
}

func writeJSON(e env, v any) error {
	return printJSON(e, v, "  ")
}

// printJSON writes a value as JSON, keys sorted, without HTML escaping.
func printJSON(e env, v any, indent string) error {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := e.stdout.Write(out.Bytes())
	return err
}

// cmdToolSchema prints the JSON Schema of one tool call for a role of the run.
func cmdToolSchema(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home")
	taskID := set.String("task-id", "", "task id")
	role := set.String("role", "", "a role of the run")
	host := set.Bool("host-tools", false, "print one definition per tool instead, for agent hosts that register the factory's tools as real tools")
	unit := set.String("unit", "", "a lane of the run")
	if err := parse(set, args, "home", "task-id", "role"); err != nil {
		return err
	}
	homeDir, err := absHome(*home)
	if err != nil {
		return err
	}
	run, err := model.LoadRun(homeDir, *taskID)
	if err != nil {
		return err
	}
	kind, err := laneRole(run, *role, *unit)
	if err != nil {
		return err
	}
	if *unit != "" {
		if _, err := model.LoadLane(homeDir, *taskID, *unit); err != nil {
			return err
		}
	}
	if *host {
		return printJSON(e, tools.HostTools(kind), "")
	}
	return printJSON(e, tools.JSONSchema(kind), "")
}
