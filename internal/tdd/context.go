package tdd

import (
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func pick(item map[string]any, fields ...string) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		out[f] = item[f]
	}
	return out
}

func currentItem(tdd map[string]any, fields ...string) any {
	id := tdd["current"]
	if id == nil {
		id = tdd["last_item"]
	}
	for _, i := range model.List(tdd["items"]) {
		if item := model.Obj(i); item["id"] == id {
			return pick(item, fields...)
		}
	}
	return nil
}

func lastError(tdd map[string]any) any {
	e := model.Obj(tdd["last_error"])
	if e == nil {
		return nil
	}
	return map[string]any{"check": e["check"], "message": e["message"], "tail": model.Anys(model.StringList(e["tail"]))}
}

// GreenContext is what the blind green role sees: the item, never a test, and on a retry or a
// repair only sanitized failure lines.
//
// For a lane (rec, its record) the context is the lane's: its unit and the files it may write. For
// the integration green it names the merged units' files and says so.
func GreenContext(h record.Home, run model.Run, rec map[string]any) (map[string]any, error) {
	tdd := model.Obj(run["tdd"])
	if rec != nil {
		tdd = rec
	}
	var failure, findings any
	if e := model.Obj(tdd["last_error"]); e != nil {
		failure = model.Anys(model.StringList(e["tail"]))
	}
	if found := model.Obj(tdd["findings"]); tdd["mode"] == "repair" && found != nil {
		report, err := evidence.Read(h, model.TaskID(run), model.Obj(found["report"]))
		if err != nil {
			return nil, err
		}
		lines, err := failureLines(string(report), tdd)
		if err != nil {
			return nil, err
		}
		findings = model.Anys(lines)
	}
	context := map[string]any{
		"current_item": currentItem(tdd, "id", "text", "needed"),
		"failure":      failure,
		"findings":     findings,
		"last_error":   lastError(tdd),
	}
	if rec != nil {
		context["unit"], context["writable"] = rec["unit"], rec["owns"]
	} else if pending := model.PendingMerge(run); pending != nil {
		context["integration"], context["writable"] = true, pending["owns"]
	}
	return context, nil
}

// RefactorContext is what the blind refactor role sees: the production files changed in this run,
// their diff stat, and the structural directives.
func RefactorContext(run model.Run, repo Repo, rec map[string]any) (map[string]any, error) {
	tdd := model.Obj(run["tdd"])
	base := model.Str(run["base_commit"])
	if rec != nil {
		tdd, base = rec, model.Str(rec["fork_commit"])
	}
	files := []string{}
	stat := ""
	if base != "" {
		tip := model.Str(tdd["last_good_commit"])
		changed, err := repo.ChangedPaths(base, tip)
		if err != nil {
			return nil, err
		}
		testGlobs := TestGlobs(tdd)
		files = filterPaths(changed, func(p string) bool { return !globs.Match(p, testGlobs) })
		if len(files) > 0 {
			if stat, err = repo.DiffStat(base, tip, files); err != nil {
				return nil, err
			}
		}
	}
	context := map[string]any{
		"changed_files": model.Anys(files), "diff_stat": stat,
		"directives": model.Anys(model.StringList(tdd["directives"])), "last_error": lastError(tdd),
	}
	if rec != nil {
		context["unit"], context["writable"] = rec["unit"], rec["owns"]
	}
	return context, nil
}

// RedContext is what the red role sees: the list, the next unchecked item (null: the devil pass,
// add a test or call no_cheat_left), the tiers and their limits, and the raw last error.
func RedContext(run model.Run, repo Repo, rec map[string]any) (map[string]any, error) {
	tdd := model.Obj(run["tdd"])
	if rec != nil {
		tdd = rec
	}
	var todo any
	var items []any
	for _, i := range model.List(tdd["items"]) {
		item := model.Obj(i)
		if todo == nil && item["status"] == "todo" {
			todo = pick(item, "id", "text", "kind", "tier", "source", "needed", "criteria")
		}
		items = append(items, pick(item, "id", "text", "kind", "tier", "status", "criteria"))
	}
	files, err := repo.TrackedFiles()
	if err != nil {
		return nil, err
	}
	if len(files) > FileListLimit {
		files = files[:FileListLimit]
	}
	if items == nil {
		items = []any{}
	}
	context := map[string]any{
		"current_item": todo, "items": items,
		"criteria":           run["acceptance_criteria"],
		"tiers":              Tiers(tdd),
		"tdd_limit_s":        TDDLimitS,
		"tdd_suite_s":        SuiteSeconds(run),
		"qc_timeout_s":       tdd["qc_timeout_s"],
		"test_report":        tdd["test_report"],
		"red_stub_max_lines": tdd["red_stub_max_lines"],
		"redundant":          model.Anys(Redundant(tdd)),
		"files":              model.Anys(files),
		"created_tests":      model.Anys(sortedStrings(model.StringList(tdd["created_tests"]))),
		"last_error":         tdd["last_error"],
		"mode":               tdd["mode"],
		"mutant":             mutantContext(model.Obj(tdd["mutant"])),
	}
	if rec != nil {
		context["unit"], context["writable"] = rec["unit"], append(slices.Clone(model.StringList(rec["owns"])), model.StringList(rec["tests"])...)
		context["time_share_s"] = model.Obj(rec["budget"])["time_s"]
	}
	return context, nil
}

// Tiers is the run's tiers as the contexts show them: name to {command, globs}.
func Tiers(tdd map[string]any) map[string]any {
	out := map[string]any{}
	for _, name := range TierNames(tdd) {
		out[name] = map[string]any{"command": model.Anys(tierCommand(tdd, name)), "globs": model.Anys(tierGlobs(tdd, name))}
	}
	return out
}

func sortedStrings(in []string) []string { return slices.Sorted(slices.Values(in)) }
