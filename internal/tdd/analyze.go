package tdd

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// suiteItemMs is what each new unit-tier item is assumed to add to the unit tier, in
// milliseconds: the analyzer's list is refused when the suite would not stay in its limit.
const suiteItemMs = 100

// spec is a list item as the record stores it, from the tool call's item.
func spec(raw any) map[string]any {
	item := model.Obj(raw)
	criteria := []any{}
	for _, c := range model.List(item["criteria"]) {
		criteria = append(criteria, model.Int(c))
	}
	needed, _ := item["needed"].(string)
	return map[string]any{"text": item["text"], "kind": item["kind"], "tier": item["tier"],
		"source": item["source"], "needed": needed, "criteria": criteria}
}

func specs(raw any) []map[string]any {
	var out []map[string]any
	for _, r := range model.List(raw) {
		out = append(out, spec(r))
	}
	return out
}

// badSpecs names the first thing wrong with the items a role proposed, or "".
func badSpecs(items []map[string]any, criteriaCount int, tiers []string) string {
	for position, item := range items {
		position++
		if strings.TrimSpace(model.Str(item["text"])) == "" {
			return fmt.Sprintf("item %d has empty text", position)
		}
		if tier := model.Str(item["tier"]); !slices.Contains(tiers, tier) {
			return fmt.Sprintf("item %d names tier %s, but this run has only the tiers %s", position, repr(tier), repr(model.Anys(tiers)))
		}
		for _, c := range model.List(item["criteria"]) {
			if index := model.Int(c); index < 0 || index >= criteriaCount {
				return fmt.Sprintf("item %d names unknown criterion %d; criteria are 0..%d", position, index, criteriaCount-1)
			}
		}
	}
	return ""
}

func intList(ints []int) string {
	parts := make([]string, len(ints))
	for i, n := range ints {
		parts[i] = strconv.Itoa(n)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// findingIDs are the ids of the review findings the analyzer must answer; the review's report is read from the
// run's evidence, and a report that is missing or changed is an error.
func findingIDs(h record.Home, run model.Run, tdd map[string]any) ([]string, error) {
	findings := model.Obj(tdd["findings"])
	if ids := model.StringList(findings["ids"]); len(ids) > 0 {
		return ids, nil
	}
	ref := model.Obj(findings["report"])
	if ref == nil {
		return nil, nil
	}
	data, err := evidence.Read(h, model.TaskID(run), ref)
	if err != nil {
		return nil, err
	}
	var report any
	if err := store.Decode(data, &report); err != nil {
		return nil, nil
	}
	var ids []string
	var walk func(node any)
	walk = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			if list, ok := n["findings"].([]any); ok {
				for _, f := range list {
					if m, ok := f.(map[string]any); ok {
						if id, ok := m["id"]; ok {
							ids = append(ids, idString(id))
						}
					}
				}
			}
			for _, k := range sortedKeys(n) {
				walk(n[k])
			}
		case []any:
			for _, v := range n {
				walk(v)
			}
		}
	}
	walk(report)
	return ids, nil
}

func idString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	data, _ := json.Marshal(v)
	return string(data)
}

// SuiteBudgetProblem is the refusal when the unit tier plus this list's new unit items would
// not fit the unit limit: the measured time plus 0.1 s for each new unit item, over the limit.
func SuiteBudgetProblem(suiteS float64, unitItems int) string {
	suiteMs := int(suiteS*1000 + 0.5)
	if suiteMs+suiteItemMs*unitItems <= TDDLimitS*1000 {
		return ""
	}
	return fmt.Sprintf("the unit tier takes %.1fs and each new unit item adds about 0.1s, so %d unit items would pass the %ds limit "+
		"(%.1fs + %.1fs = %.1fs); list fewer unit items, or give an item the e2e tier when its test needs a process, "+
		"a network, a database or the real file system",
		suiteS, unitItems, TDDLimitS, suiteS, float64(suiteItemMs*unitItems)/1000, suiteS+float64(suiteItemMs*unitItems)/1000)
}

// Analyze takes the analyzer's test list: checks it against the criteria, the review's
// findings and the time the unit tier has left, then records the items and moves to red.
func (e Engine) Analyze(args map[string]any) (string, error) {
	if e.Lane != nil {
		return "", fmt.Errorf("the analyzer does not run in a lane")
	}
	l, err := e.enter("analyzer")
	if err != nil {
		return "", err
	}
	tdd := l.tdd
	refuse := func(check, message string) (string, error) {
		return e.refuse(l, "analyzer", "tdd-list-failed", check, message, refusal{})
	}
	items := specs(args["items"])
	units := model.List(args["units"])
	var directives []string
	for _, d := range model.StringList(args["directives"]) {
		if strings.TrimSpace(d) != "" {
			directives = append(directives, d)
		}
	}
	criteriaCount := len(model.List(e.Run["acceptance_criteria"]))
	if bad := badSpecs(items, criteriaCount, TierNames(tdd)); bad != "" {
		return refuse("test-list", bad)
	}
	switch mode := model.Str(tdd["mode"]); mode {
	case "initial":
		if len(items) == 0 {
			return refuse("test-list", "items is empty; list at least one test")
		}
		covered := map[int]bool{}
		for _, item := range items {
			for _, c := range model.List(item["criteria"]) {
				covered[model.Int(c)] = true
			}
		}
		var missing []int
		for i := range criteriaCount {
			if !covered[i] {
				missing = append(missing, i)
			}
		}
		if len(missing) > 0 {
			return refuse("criteria-coverage", fmt.Sprintf("acceptance criteria %s are covered by no item; "+
				"every criterion needs at least one test-list item", intList(missing)))
		}
	case "review-fix":
		if len(items) == 0 && len(directives) == 0 {
			return refuse("test-list", "the review asked for changes; list items or give directives")
		}
		var blob strings.Builder
		for _, item := range items {
			blob.WriteString(model.Str(item["text"]) + "\n" + model.Str(item["source"]) + "\n")
		}
		blob.WriteString(strings.Join(directives, "\n"))
		ids, err := findingIDs(e.Home, e.Run, tdd)
		if err != nil {
			return "", err
		}
		var unanswered []string
		for _, id := range ids {
			if !hasWord(blob.String(), id, '-') {
				unanswered = append(unanswered, id)
			}
		}
		if len(unanswered) > 0 {
			return refuse("finding-coverage", fmt.Sprintf("review findings %s appear in no item text, source or directive",
				repr(model.Anys(unanswered))))
		}
	}
	tierFix := model.Str(tdd["mode"]) == TierFixMode
	if tierFix {
		if problem := tierFixProblem(tdd, items, len(units)); problem != nil {
			return refuse(problem.check, problem.message)
		}
	} else {
		unitItems := 0
		for _, item := range items {
			if item["tier"] == unitTier {
				unitItems++
			}
		}
		if problem := SuiteBudgetProblem(SuiteSeconds(e.Run), unitItems); problem != "" {
			return refuse("suite-budget", problem)
		}
	}
	parallel := len(units) >= 2 && maxLanes(tdd) >= 2
	var stored []map[string]any
	if parallel {
		typed := make([]map[string]any, len(units))
		for i, u := range units {
			typed[i] = model.Obj(u)
		}
		problem, st, err := e.unitProblems(tdd, typed, model.List(args["items"]))
		if err != nil {
			return "", err
		}
		if problem != nil {
			return refuse(problem.check, problem.message)
		}
		stored = st
	} else {
		declared := map[string]bool{}
		for _, u := range units {
			declared[model.Str(model.Obj(u)["id"])] = true
		}
		var unknown []string
		for _, raw := range model.List(args["items"]) {
			if unit, ok := model.Obj(raw)["unit"]; ok && !declared[model.Str(unit)] {
				if !slices.Contains(unknown, model.Str(unit)) {
					unknown = append(unknown, model.Str(unit))
				}
			}
		}
		if len(unknown) > 0 {
			slices.Sort(unknown)
			return refuse("unit-items", fmt.Sprintf("items name units %s that the list does not declare", repr(model.Anys(unknown))))
		}
	}
	tdd["gaps"] = model.Anys(model.StringList(args["gaps"]))
	tdd["directives"] = model.Anys(directives)
	tdd["no_cheat"] = false
	tdd["current"] = nil
	if parallel {
		return e.fanOut(l, stored, model.List(args["items"]), directives)
	}
	var added []any
	for _, item := range items {
		added = append(added, model.NewItem(tdd, item)["id"])
	}
	step := "refactor"
	if len(added) > 0 || hasTodo(tdd) {
		step = "red"
	}
	tdd["step"] = step
	accepted(tdd, "analyzer")
	if e.Run["phase"] == "ready" {
		if err := model.Transition(e.Run, "tdd"); err != nil {
			return "", err
		}
	}
	if added == nil {
		added = []any{}
	}
	if err := e.Host.Save("tdd-list", map[string]any{"items": added, "gaps": tdd["gaps"],
		"directives": tdd["directives"], "mode": tdd["mode"]}); err != nil {
		return "", err
	}
	return fmt.Sprintf("test list ready: %d items, %d gaps, %d directives; next step %s",
		len(added), len(model.List(tdd["gaps"])), len(directives), step), nil
}

func hasTodo(tdd map[string]any) bool {
	for _, i := range model.List(tdd["items"]) {
		if model.Obj(i)["status"] == "todo" {
			return true
		}
	}
	return false
}

// Redundant is the item texts the analyzer pruned, from its `redundant: <text> (<why>)` gaps.
func Redundant(tdd map[string]any) []string {
	out := []string{}
	for _, g := range model.StringList(tdd["gaps"]) {
		if text, ok := strings.CutPrefix(g, RedundantTag); ok {
			text, _, _ = strings.Cut(text, " (")
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out
}
