package strategist

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/dag"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const (
	Role = "strategist"
	Step = "route"

	RulesFile = "strategist/rules.json"
)

type Task struct {
	ID           string   `json:"id"`
	Type         string   `json:"type"`
	Severity     string   `json:"severity,omitempty"`
	Title        string   `json:"title"`
	Capabilities []string `json:"capabilities"`
	Criteria     []string `json:"criteria"`
	DependsOn    []string `json:"depends_on,omitempty"`
	Parent       string   `json:"parent,omitempty"`
	Notes        string   `json:"notes,omitempty"`
	Sprint       int      `json:"sprint,omitempty"`
}

// AssignSprints assigns 1-indexed sprint checkpoint waves to tasks from their dependency DAG.
func AssignSprints(tasks []Task) []Task {
	out := slices.Clone(tasks)
	byID := make(map[string]int, len(out))
	for i, t := range out {
		byID[t.ID] = i
	}
	memo := make([]int, len(out))
	visiting := make([]bool, len(out))
	var waveOf func(int) int
	waveOf = func(i int) int {
		if memo[i] > 0 {
			return memo[i]
		}
		if visiting[i] {
			return 1
		}
		visiting[i] = true
		wave := 1
		for _, depID := range out[i].DependsOn {
			if j, ok := byID[depID]; ok {
				if w := waveOf(j) + 1; w > wave {
					wave = w
				}
			}
		}
		visiting[i] = false
		if out[i].Sprint > wave {
			wave = out[i].Sprint
		}
		memo[i] = wave
		return wave
	}
	for i := range out {
		out[i].Sprint = waveOf(i)
	}
	return out
}

func Tasks(c spec.Change) ([]Task, error) {
	tasks := make([]Task, len(c.Capabilities))
	taskOf := map[string]int{}
	for i, cp := range c.Capabilities {
		if _, dup := taskOf[cp.Name]; dup {
			return nil, fmt.Errorf("duplicate capability %s", cp.Name)
		}
		t := Task{
			Type:         cp.TaskType(),
			Severity:     cp.Severity,
			Capabilities: []string{cp.Name},
		}
		for _, r := range cp.Requirements {
			t.Criteria = append(t.Criteria, r.ID)
			for _, s := range r.Scenarios {
				t.Criteria = append(t.Criteria, s.ID)
			}
		}
		tasks[i] = t
		taskOf[cp.Name] = i
	}
	deps := make([][]int, len(tasks))
	for _, cp := range c.Capabilities {
		i := taskOf[cp.Name]
		for _, d := range cp.DependsOn {
			if d == cp.Name {
				return nil, fmt.Errorf("capability %s cannot depend on itself", cp.Name)
			}
			j, ok := taskOf[d]
			if !ok {
				return nil, fmt.Errorf("capability %s depends on %s, which the change does not have", cp.Name, d)
			}
			if !slices.Contains(deps[i], j) {
				deps[i] = append(deps[i], j)
			}
		}
	}
	if q, ok := taskOf[spec.QualityCapability]; ok {
		hasDependent := make([]bool, len(tasks))
		for i, list := range deps {
			if i == q {
				continue
			}
			for _, j := range list {
				hasDependent[j] = true
			}
		}
		for j := range tasks {
			if j != q && !hasDependent[j] && !dag.Reaches(deps, j, q) && !slices.Contains(deps[q], j) {
				deps[q] = append(deps[q], j)
			}
		}
	}
	order, cyclic := dag.Order(deps)
	if len(cyclic) > 0 {
		return nil, fmt.Errorf("the capabilities depend on each other in a cycle")
	}
	out := make([]Task, len(tasks))
	id := map[int]string{}
	for n, i := range order {
		id[i] = fmt.Sprintf("t%d", n+1)
	}
	for n, i := range order {
		t := tasks[i]
		t.ID = id[i]
		t.Title = fmt.Sprintf("%s: %s", t.Type, strings.Join(t.Capabilities, ", "))
		for _, j := range deps[i] {
			t.DependsOn = append(t.DependsOn, id[j])
		}
		out[n] = t
	}
	return AssignSprints(out), nil
}

type SplitPart struct {
	ID        string
	Title     string
	Criteria  []string
	DependsOn []string
	Notes     string
}

func Split(parent Task, parts []SplitPart) ([]Task, error) {
	byID := map[string]int{}
	for i, part := range parts {
		id := strings.TrimSpace(part.ID)
		if id == "" {
			continue
		}
		if _, dup := byID[id]; dup {
			return nil, fmt.Errorf("split: duplicate part id %q", id)
		}
		byID[id] = i
	}
	deps := make([][]int, len(parts))
	for i, part := range parts {
		for _, raw := range part.DependsOn {
			d := strings.TrimSpace(raw)
			if d == "" {
				return nil, fmt.Errorf("split: part %d has an empty depends_on entry", i)
			}
			j, ok := byID[d]
			if !ok {
				return nil, fmt.Errorf("split: part %q depends on unknown part %q", part.Title, d)
			}
			if j == i {
				return nil, fmt.Errorf("split: part %q cannot depend on itself", d)
			}
			if !slices.Contains(deps[i], j) {
				deps[i] = append(deps[i], j)
			}
		}
	}
	order, cyclic := dag.Order(deps)
	if len(cyclic) > 0 {
		return nil, fmt.Errorf("split: the parts depend on each other in a cycle")
	}
	idOf := make([]string, len(parts))
	for n, i := range order {
		idOf[i] = fmt.Sprintf("%s-%d", parent.ID, n+1)
	}
	baseSprint := max(parent.Sprint, 1)
	splitWave := make([]int, len(parts))
	for _, i := range order {
		w := 0
		for _, j := range deps[i] {
			if splitWave[j]+1 > w {
				w = splitWave[j] + 1
			}
		}
		splitWave[i] = w
	}
	out := make([]Task, len(order))
	for n, i := range order {
		part := parts[i]
		partDeps := slices.Clone(parent.DependsOn)
		for _, j := range deps[i] {
			depID := idOf[j]
			if !slices.Contains(partDeps, depID) {
				partDeps = append(partDeps, depID)
			}
		}
		notes := strings.TrimSpace(parent.Notes)
		if partNote := strings.TrimSpace(part.Notes); partNote != "" {
			if notes != "" {
				notes += "\n\n"
			}
			notes += partNote
		}
		out[n] = Task{
			ID:           idOf[i],
			Type:         parent.Type,
			Severity:     parent.Severity,
			Title:        part.Title,
			Capabilities: slices.Clone(parent.Capabilities),
			Criteria:     slices.Clone(part.Criteria),
			DependsOn:    partDeps,
			Parent:       parent.ID,
			Notes:        notes,
			Sprint:       baseSprint + splitWave[i],
		}
	}
	return out, nil
}

func ParallelContext(all []Task, current Task) string {
	idx := map[string]int{}
	hasChild := map[string]bool{}
	childrenOf := map[string][]int{}
	for i, t := range all {
		idx[t.ID] = i
		if t.Parent != "" {
			hasChild[t.Parent] = true
			childrenOf[t.Parent] = append(childrenOf[t.Parent], i)
		}
	}
	curIdx, ok := idx[current.ID]
	if !ok {
		return ""
	}
	waits := make([][]int, len(all))
	var addWait func(u int, depID string)
	addWait = func(u int, depID string) {
		j, exists := idx[depID]
		if !exists || j == u {
			return
		}
		if !slices.Contains(waits[u], j) {
			waits[u] = append(waits[u], j)
		}
		for _, ch := range childrenOf[depID] {
			addWait(u, all[ch].ID)
		}
	}
	for i, t := range all {
		for _, d := range t.DependsOn {
			addWait(i, d)
		}
	}
	isQuality := func(t Task) bool {
		return len(t.Capabilities) == 1 && t.Capabilities[0] == spec.QualityCapability
	}
	var parallel, downstream []string
	for i, t := range all {
		if i == curIdx || hasChild[t.ID] || isQuality(t) {
			continue
		}
		switch {
		case dag.Reaches(waits, i, curIdx):
			if slices.Contains(t.DependsOn, current.ID) || (current.Parent != "" && slices.Contains(t.DependsOn, current.Parent)) {
				downstream = append(downstream, fmt.Sprintf("%s (%s)", t.ID, t.Title))
			}
		case !dag.Reaches(waits, curIdx, i):
			parallel = append(parallel, fmt.Sprintf("%s (%s)", t.ID, t.Title))
		}
	}
	notes := strings.TrimSpace(current.Notes)
	if notes == "" && len(parallel) == 0 && len(downstream) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Parallel lanes\n")
	if notes != "" {
		fmt.Fprintf(&b, "\nStrategist notes: %s\n", notes)
	}
	if len(parallel) > 0 {
		fmt.Fprintf(&b, "\nRunning in parallel with: %s. Isolate new code into capability-scoped files and keep edits to shared wiring files minimal so parallel lanes merge cleanly onto staging.\n",
			strings.Join(parallel, ", "))
	}
	if len(downstream) > 0 {
		fmt.Fprintf(&b, "\nWaiting on this lane: %s. Expose clean exports, routes, and shared structures these waiting lanes can build against once merged.\n",
			strings.Join(downstream, ", "))
	}
	return b.String()
}

type Rule struct {
	FoundBy  string `json:"found_by"`
	Severity string `json:"severity"`
	Route    string `json:"route"`
	Tokens   int    `json:"tokens"`
	Why      string `json:"why"`
}

const (
	ToEngineer = "engineer"
	ToAnalyzer = "analyzer"
	ToChore    = "chore"
	ToReport   = "report"
)

type Rules struct {
	Version int    `json:"version"`
	Rules   []Rule `json:"rules"`
}

func BaseRules() (Rules, error) {
	data, err := factory.Files.ReadFile(RulesFile)
	if err != nil {
		return Rules{}, err
	}
	var rs Rules
	if err := json.Unmarshal(data, &rs); err != nil {
		return Rules{}, fmt.Errorf("%s: %w", RulesFile, err)
	}
	return rs, rs.check()
}

func (rs Rules) check() error {
	seen := map[[2]string]bool{}
	for i, r := range rs.Rules {
		key := [2]string{r.FoundBy, r.Severity}
		switch {
		case r.FoundBy == "" || r.Severity == "":
			return fmt.Errorf("rule %d needs found_by and severity", i)
		case !slices.Contains([]string{ToEngineer, ToAnalyzer, ToChore, ToReport}, r.Route):
			return fmt.Errorf("rule %d: unknown route %q", i, r.Route)
		case r.Tokens < 0:
			return fmt.Errorf("rule %d: tokens cannot be negative", i)
		case seen[key]:
			return fmt.Errorf("rules %s/%s tie: a finding must match one most specific rule", r.FoundBy, r.Severity)
		}
		seen[key] = true
	}
	return nil
}

func (rs Rules) Match(foundBy, severity string) (Rule, bool) {
	var wild *Rule
	for i, r := range rs.Rules {
		if r.Severity != severity {
			continue
		}
		if r.FoundBy == foundBy {
			return r, true
		}
		if r.FoundBy == "*" {
			wild = &rs.Rules[i]
		}
	}
	if wild != nil {
		return *wild, true
	}
	return Rule{}, false
}

func RuleText(foundBy, severity, route string) string { return foundBy + "/" + severity + "=" + route }

func ProductRule(entry string) (Rule, error) {
	key, route, ok := strings.Cut(strings.TrimSpace(entry), "=")
	foundBy, severity, ok2 := strings.Cut(key, "/")
	if !ok || !ok2 || foundBy == "" || severity == "" {
		return Rule{}, fmt.Errorf("product rule %q is not STEP/SEVERITY=ROUTE", entry)
	}
	r := Rule{FoundBy: foundBy, Severity: severity, Route: route, Why: "product rule"}
	if route == ToAnalyzer {
		r.Tokens = 1
	}
	return r, Rules{Rules: []Rule{r}}.check()
}

func (rs Rules) WithProduct(entries []string) (Rules, error) {
	var product []Rule
	for _, e := range entries {
		r, err := ProductRule(e)
		if err != nil {
			return Rules{}, err
		}
		product = append(product, r)
	}
	if err := (Rules{Rules: product}).check(); err != nil {
		return Rules{}, err
	}
	out := Rules{Version: rs.Version, Rules: product}
	for _, r := range rs.Rules {
		if !slices.ContainsFunc(product, func(p Rule) bool { return p.FoundBy == r.FoundBy && p.Severity == r.Severity }) {
			out.Rules = append(out.Rules, r)
		}
	}
	return out, nil
}

func routeSummary(tasks []Task) ([]string, string) {
	var lines, roots []string
	for _, t := range tasks {
		line := fmt.Sprintf("%s %s (%d criteria)", t.ID, t.Title, len(t.Criteria))
		if len(t.DependsOn) > 0 {
			line += " after " + strings.Join(t.DependsOn, ", ")
		} else {
			roots = append(roots, t.ID)
		}
		lines = append(lines, line)
	}
	next := "none"
	switch {
	case len(roots) > 0:
		next = "Analyzer of " + strings.Join(roots, ", ")
	case len(tasks) > 0:
		next = "Analyzer of " + tasks[0].ID
	}
	return lines, next
}

func writeRouteDecision(home record.Home, req string, options []string, reason string, tasks []Task) ([]string, string, error) {
	lines, next := routeSummary(tasks)
	_, err := home.WriteDecision(record.Decision{
		Request:  req,
		Kind:     "route",
		Question: "Which tasks does the change become, and in what order?",
		Options:  options,
		Choice:   strings.Join(lines, "; "),
		Reason:   reason,
		By:       "factory:" + Role,
	})
	return lines, next, err
}

func Record(home record.Home, req string, tasks []Task) error {
	started := time.Now()
	lines, next, err := writeRouteDecision(home, req,
		[]string{"one lane per capability (the rule)", "one lane per task type", "one task for the whole change"},
		"Every capability gets its own lane so independent work runs in parallel; a lane starts as soon as the lanes it depends on have merged.",
		tasks,
	)
	if err != nil {
		return err
	}
	rep := record.RoleReport{Role: Role, Request: req, Step: Step, Verdict: record.Pass, Started: started.UTC(), Ended: time.Now().UTC(),
		Did:     []string{"Made one task per capability from the confirmed change", "Ordered them by their dependencies"},
		Done:    lines,
		NotDone: []string{"Entry steps for security, devops and incident tasks (D15)"},
		Next:    next}
	_, err = home.WriteReport(rep)
	return err
}
