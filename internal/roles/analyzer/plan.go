package analyzer

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/dag"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
)

var RiskTags = []string{"ui", "auth", "input", "data", "deploy"}

var Tiers = []string{"unit", "e2e"}

var CauseClasses = []string{"code-defect", "qc-miss", "requirement-gap"}

type FileChange struct {
	Path   string `json:"path"`
	Change string `json:"change"`
	Why    string `json:"why"`
}

type Mapping struct {
	ID   string `json:"id"`
	Tier string `json:"tier"`
	Test string `json:"test"`
	Name string `json:"name"`
}

type TestChange struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

type Repro struct {
	Test string `json:"test"`
	Name string `json:"name"`
}

type Part struct {
	ID        string   `json:"id,omitempty"`
	Title     string   `json:"title"`
	Criteria  []string `json:"criteria"`
	DependsOn []string `json:"depends_on,omitempty"`
	Notes     string   `json:"notes,omitempty"`
}

type Plan struct {
	Evidence       []string     `json:"evidence"`
	RootCause      string       `json:"root_cause"`
	CauseClass     string       `json:"cause_class,omitempty"`
	Approach       string       `json:"approach"`
	Files          []FileChange `json:"files"`
	Criteria       []Mapping    `json:"criteria"`
	Screens        []string     `json:"screens"`
	TestChanges    []TestChange `json:"test_changes"`
	RiskTags       []string     `json:"risk_tags"`
	EstimatedLines int          `json:"estimated_lines"`
	Repro          *Repro       `json:"repro,omitempty"`
	Split          []Part       `json:"split"`
	SizeWaiver     string       `json:"size_waiver,omitempty"`
}

type Criterion struct {
	ID        string
	Title     string
	Scenarios []Scenario
}

type Scenario struct {
	ID, Name string
}

type planContext struct {
	worktree       string
	criteria       []Criterion
	needsRepro     bool
	needsRootCause bool
	diffCap        int
	hasEstimate    bool
	hasParent      bool
	testGlobs      []string
	protectedPaths []string
	screens        []string
}

func orderedCriteria(criteria []Criterion) []string {
	_, ordered, _ := criterionIDs(criteria)
	return ordered
}

func criterionIDs(criteria []Criterion) (map[string]bool, []string, []string) {
	known := map[string]bool{}
	var ordered, scenarioIDs []string
	for _, r := range criteria {
		if r.ID != "" && !known[r.ID] {
			known[r.ID] = true
			ordered = append(ordered, r.ID)
		}
		for _, s := range r.Scenarios {
			if s.ID != "" && !known[s.ID] {
				known[s.ID] = true
				ordered = append(ordered, s.ID)
			}
			scenarioIDs = append(scenarioIDs, s.ID)
		}
	}
	return known, ordered, scenarioIDs
}

func validate(p Plan, c planContext) []string {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	if len(p.Evidence) == 0 {
		add("evidence: list what you read or ran that the plan rests on (paths, commands)")
	}
	if strings.TrimSpace(p.Approach) == "" {
		add("approach: say in a few sentences how the change is made")
	}
	known, ordered, scenarioIDs := criterionIDs(c.criteria)
	mapped := map[string]bool{}
	for i, m := range p.Criteria {
		switch {
		case !known[m.ID]:
			add("criteria[%d]: %q is not a requirement or scenario id of this task", i, m.ID)
		case !slices.Contains(Tiers, m.Tier):
			add("criteria[%d] %s: tier must be one of %s", i, m.ID, strings.Join(Tiers, ", "))
		case m.Tier == "e2e" && !slices.Contains(scenarioIDs, m.ID):
			add("criteria[%d] %s: only a scenario is tested end to end; map a requirement to a unit test", i, m.ID)
		}
		if m.Tier == "unit" && !globs.Match(m.Test, c.testGlobs) {
			add("criteria[%d] %s: test %q does not match the test globs %s", i, m.ID, m.Test, strings.Join(c.testGlobs, ", "))
		}
		if strings.TrimSpace(m.Name) == "" {
			add("criteria[%d] %s: name the test case", i, m.ID)
		}
		mapped[m.ID] = true
	}
	for _, id := range ordered {
		if !mapped[id] {
			add("criteria: %s has no test; map every requirement and scenario id", id)
		}
	}
	if len(p.Files) == 0 {
		add("files: name every file the change adds, edits or deletes")
	}
	for i, f := range p.Files {
		problems = append(problems, checkPath(fmt.Sprintf("files[%d]", i), f.Path, f.Change, c)...)
	}
	for i, t := range p.TestChanges {
		if strings.TrimSpace(t.Why) == "" {
			add("test_changes[%d] %s: say why the test is added or changes", i, t.Path)
		}
		// A test change carries no add/edit/delete of its own: a path already in the tree is an edit, any other path a
		// new test. Requiring an edit made the Analyzer stop and ask how to list a new test file.
		change := "add"
		if _, err := os.Stat(filepath.Join(c.worktree, filepath.FromSlash(filepath.Clean(t.Path)))); err == nil {
			change = "edit"
		}
		problems = append(problems, checkPath(fmt.Sprintf("test_changes[%d]", i), t.Path, change, c)...)
	}
	for _, tag := range p.RiskTags {
		if !slices.Contains(RiskTags, tag) {
			add("risk_tags: %q is not one of %s", tag, strings.Join(RiskTags, ", "))
		}
	}
	if slices.Contains(p.RiskTags, "ui") && len(p.Screens) == 0 {
		add("screens: a ui change names the screens expected to change")
	}
	if len(c.screens) > 0 {
		for _, s := range p.Screens {
			if !slices.Contains(c.screens, s) {
				add("screens: %q is not a screen id of the spec; use one of %s", s, strings.Join(c.screens, ", "))
			}
		}
	}
	problems = append(problems, checkDiffCap(p, c, known, ordered, scenarioIDs)...)
	if c.needsRootCause && strings.TrimSpace(p.RootCause) == "" {
		add("root_cause: a bug or a finding needs the root cause you found")
	}
	switch {
	case c.needsRepro && !slices.Contains(CauseClasses, p.CauseClass):
		add("cause_class: say why the bug got through: %s", strings.Join(CauseClasses, ", "))
	case !c.needsRepro && p.CauseClass != "":
		add("cause_class: only a bug a person reported has a cause class; leave it out")
	}
	switch {
	case p.Repro == nil || p.Repro.Test == "":
		if c.needsRepro {
			add("repro: write a test that reproduces the bug and fails on the current code, and name it")
		}
	case !globs.Match(p.Repro.Test, c.testGlobs):
		add("repro: %q does not match the test globs %s", p.Repro.Test, strings.Join(c.testGlobs, ", "))
	default:
		if _, err := os.Stat(filepath.Join(c.worktree, filepath.FromSlash(p.Repro.Test))); err != nil {
			add("repro: %s is not in the worktree; write it before you answer", p.Repro.Test)
		}
	}
	return problems
}

// A plan above SplitCapNum/SplitCapDen of the diff cap must split: estimates run low, and a lane that lands over the
// cap is thrown away after the expensive Engineer session.
const (
	SplitCapNum = 2
	SplitCapDen = 3
)

// SplitAbove is the largest estimate that may stay one lane under the cap.
func SplitAbove(diffCap int) int { return diffCap * SplitCapNum / SplitCapDen }

func checkDiffCap(p Plan, c planContext, known map[string]bool, ordered, scenarioIDs []string) []string {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	waiver := strings.TrimSpace(p.SizeWaiver)
	singleUnit := len(c.criteria) == 1 && len(scenarioIDs) <= 1
	limit := SplitAbove(c.diffCap)
	if singleUnit && c.hasParent {
		limit = c.diffCap
	}
	switch {
	case !c.hasEstimate || p.EstimatedLines < 0:
		add("estimated_lines: estimate the added production source lines")
	case c.diffCap == 0:
		if len(p.Split) > 0 {
			add("split: the diff cap is disabled (0); do not split the task")
		}
		if waiver != "" {
			add("size_waiver: the diff cap is disabled (0); leave size_waiver empty")
		}
	case p.EstimatedLines > limit:
		switch {
		case waiver != "" && len(p.Split) > 0:
			add("size_waiver: choose either a split or a size_waiver, not both")
		case waiver != "":
			if !singleUnit {
				add("size_waiver: only a single-requirement task that cannot be split by criteria may use size_waiver; split the criteria across parts instead")
			}
		case singleUnit && c.hasParent:
			if len(p.Split) > 0 {
				add("split: this task is already a split part and cannot split by seam again; leave split empty and set size_waiver")
			} else {
				add("size_waiver: the estimate is over the split limit and this task is already a split part; set size_waiver instead of splitting again")
			}
		default:
			problems = append(problems, checkSplit(p.Split, singleUnit, known, ordered, scenarioIDs)...)
		}
	default:
		if len(p.Split) > 0 {
			add("split: the estimate %d is within %d lines (two thirds of the cap %d, or the cap itself for a split part with one requirement); split only a larger change", p.EstimatedLines, limit, c.diffCap)
		}
		if waiver != "" {
			add("size_waiver: the estimate %d is within %d lines (two thirds of the cap %d, or the cap itself for a split part with one requirement); leave size_waiver empty", p.EstimatedLines, limit, c.diffCap)
		}
	}
	return problems
}

func checkPath(field, path, change string, c planContext) []string {
	clean := filepath.ToSlash(filepath.Clean(path))
	switch {
	case path == "" || filepath.IsAbs(path) || clean == ".." || strings.HasPrefix(clean, "../"):
		return []string{fmt.Sprintf("%s: %q must be a path inside the worktree, relative to its root", field, path)}
	case globs.Match(clean, c.protectedPaths):
		return []string{fmt.Sprintf("%s: %s is a protected path and cannot change", field, clean)}
	}
	_, err := os.Stat(filepath.Join(c.worktree, filepath.FromSlash(clean)))
	exists := err == nil
	switch change {
	case "add":
		if exists {
			return []string{fmt.Sprintf("%s: %s already exists; the change is edit", field, clean)}
		}
	case "edit", "delete":
		if !exists {
			return []string{fmt.Sprintf("%s: %s does not exist; read the tree again, or the change is add", field, clean)}
		}
	default:
		return []string{fmt.Sprintf("%s %s: change must be add, edit or delete", field, clean)}
	}
	return nil
}

func checkSplit(parts []Part, singleUnit bool, known map[string]bool, ordered, scenarioIDs []string) []string {
	singleID := len(known) < 2
	if len(parts) < 2 {
		if singleUnit {
			return []string{"split: the estimate is over the split limit (two thirds of the diff cap); split into 2+ implementation-seam parts with notes on each part's scope, or set size_waiver explaining why the single requirement cannot be split"}
		}
		return []string{"split: the estimate is over the split limit (two thirds of the diff cap); split the task into parts that each fit, every requirement and scenario id in exactly one part"}
	}
	var problems []string
	seen := map[string]int{}
	allParts := make([]bool, len(parts))
	anyAll := false
	for i, part := range parts {
		if strings.TrimSpace(part.Title) == "" {
			problems = append(problems, fmt.Sprintf("split[%d]: give the part a title", i))
		}
		held := 0
		partSeen := map[string]bool{}
		for _, id := range part.Criteria {
			seen[id]++
			if !known[id] {
				problems = append(problems, fmt.Sprintf("split[%d]: %q is not a requirement or scenario id of this task", i, id))
				continue
			}
			if !partSeen[id] {
				partSeen[id] = true
				held++
			}
		}
		if held == 0 {
			problems = append(problems, fmt.Sprintf("split[%d]: name at least one requirement or scenario id of this task", i))
		} else if held == len(known) {
			allParts[i] = true
			anyAll = true
		}
	}
	cleanPartition := !singleID && !anyAll
	if cleanPartition {
		for _, id := range ordered {
			if seen[id] != 1 {
				cleanPartition = false
				break
			}
		}
	}
	switch {
	case !singleUnit:
		for i, isAll := range allParts {
			if isAll {
				problems = append(problems, fmt.Sprintf("split[%d]: this part holds every requirement and scenario id; it is not a split", i))
			}
		}
		for _, id := range ordered {
			if seen[id] != 1 {
				problems = append(problems, fmt.Sprintf("split: %s is in %d parts; put it in exactly one", id, seen[id]))
			}
		}
	case !cleanPartition:
		for i, part := range parts {
			if strings.TrimSpace(part.Notes) == "" {
				problems = append(problems, fmt.Sprintf("split[%d]: give the part notes naming the implementation seam and files it owns", i))
			}
		}
		if !singleID {
			for _, sid := range scenarioIDs {
				if seen[sid] != 1 {
					problems = append(problems, fmt.Sprintf("split: scenario %s is in %d parts; place each scenario in exactly one seam part", sid, seen[sid]))
				}
			}
		}
		for _, id := range ordered {
			if seen[id] < 1 {
				problems = append(problems, fmt.Sprintf("split: %s is in 0 parts; keep it in the split parts", id))
			}
		}
	}
	byID := map[string]int{}
	depErr := false
	for i, part := range parts {
		id := strings.TrimSpace(part.ID)
		if id == "" {
			continue
		}
		if _, dup := byID[id]; dup {
			problems = append(problems, fmt.Sprintf("split[%d]: duplicate part id %q", i, id))
			depErr = true
			continue
		}
		byID[id] = i
	}
	deps := make([][]int, len(parts))
	for i, part := range parts {
		for _, raw := range part.DependsOn {
			d := strings.TrimSpace(raw)
			if d == "" {
				problems = append(problems, fmt.Sprintf("split[%d]: depends_on has an empty entry", i))
				depErr = true
				continue
			}
			j, ok := byID[d]
			if !ok {
				problems = append(problems, fmt.Sprintf("split[%d]: depends on unknown part %q", i, d))
				depErr = true
				continue
			}
			if j == i {
				problems = append(problems, fmt.Sprintf("split[%d]: part %q cannot depend on itself", i, d))
				depErr = true
				continue
			}
			if !slices.Contains(deps[i], j) {
				deps[i] = append(deps[i], j)
			}
		}
	}
	if _, cyclic := dag.Order(deps); len(cyclic) > 0 {
		problems = append(problems, "split: parts depend on each other in a cycle; remove a dependency so they can be ordered")
		depErr = true
	}
	if singleUnit && !singleID && len(scenarioIDs) > 0 && !depErr {
		for _, sid := range scenarioIDs {
			if seen[sid] != 1 {
				continue
			}
			holder := -1
			for i, part := range parts {
				if slices.Contains(part.Criteria, sid) {
					holder = i
					break
				}
			}
			if holder < 0 {
				continue
			}
			for other := range parts {
				if other != holder && !dag.Reaches(deps, holder, other) {
					problems = append(problems, fmt.Sprintf("split: seam part %q holds scenario %s and must depend on %q so earlier seams merge before the scenario runs",
						partLabel(parts, holder), sid, partLabel(parts, other)))
				}
			}
		}
	}
	return problems
}

func partLabel(parts []Part, idx int) string {
	if id := strings.TrimSpace(parts[idx].ID); id != "" {
		return id
	}
	if title := strings.TrimSpace(parts[idx].Title); title != "" {
		return title
	}
	return fmt.Sprintf("split[%d]", idx)
}
