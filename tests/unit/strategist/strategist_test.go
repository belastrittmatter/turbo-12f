package strategist_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func capability(name, typ string, deps []string, ids ...string) spec.Capability {
	cp := spec.Capability{Name: name, Type: typ, DependsOn: deps}
	for _, id := range ids {
		cp.Requirements = append(cp.Requirements, spec.Requirement{ID: id, Scenarios: []spec.Scenario{{ID: id + "-S"}}})
	}
	return cp
}

func TestEveryCapabilityGetsItsOwnLaneAndQualityWaitsForLeaves(t *testing.T) {
	t.Parallel()
	tasks, err := strategist.Tasks(spec.Change{Capabilities: []spec.Capability{
		capability("posts", "", nil, "R1"),
		capability("hidden-drafts", "bug", nil, "B1"),
		capability("comments", "feature", nil, "R2"),
		capability("wrong-date", "bug", nil, "B2"),
		capability("quality", "", nil, "Q1"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, task := range tasks {
		got = append(got, task.ID+" "+task.Type+" "+strings.Join(task.Capabilities, "+")+" "+strings.Join(task.Criteria, ",")+" after "+strings.Join(task.DependsOn, ","))
	}
	want := []string{
		"t1 feature posts R1,R1-S after ",
		"t2 bug hidden-drafts B1,B1-S after ",
		"t3 feature comments R2,R2-S after ",
		"t4 bug wrong-date B2,B2-S after ",
		"t5 feature quality Q1,Q1-S after t1,t2,t3,t4",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("tasks\n%q\nwant\n%q", got, want)
	}

	diamond, err := strategist.Tasks(spec.Change{Capabilities: []spec.Capability{
		capability("daily-tasks", "feature", []string{"layout"}, "D1"),
		capability("layout", "feature", nil, "L1"),
		capability("settings", "feature", []string{"layout"}, "S1"),
		capability("quality", "", nil, "Q1"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, task := range diamond {
		got = append(got, task.ID+" "+task.Type+" "+strings.Join(task.Capabilities, "+")+" after "+strings.Join(task.DependsOn, ","))
	}
	wantDiamond := []string{
		"t1 feature layout after ",
		"t2 feature settings after t1",
		"t3 feature daily-tasks after t1",
		"t4 feature quality after t3,t2",
	}
	if !slices.Equal(got, wantDiamond) {
		t.Fatalf("diamond\n%q\nwant\n%q", got, wantDiamond)
	}
}

func TestATaskComesAfterTheTasksItDependsOnAndACycleIsRefused(t *testing.T) {
	t.Parallel()
	tasks, err := strategist.Tasks(spec.Change{Capabilities: []spec.Capability{
		capability("fix-feed", "bug", []string{"comments"}, "B1"),
		capability("comments", "feature", nil, "R1"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if tasks[0].Capabilities[0] != "comments" || tasks[1].Capabilities[0] != "fix-feed" || !slices.Equal(tasks[1].DependsOn, []string{tasks[0].ID}) {
		t.Fatalf("tasks %+v", tasks)
	}
	if _, err := strategist.Tasks(spec.Change{Capabilities: []spec.Capability{
		capability("a", "bug", []string{"b"}, "A1"), capability("b", "bug", []string{"a"}, "B1"),
	}}); err == nil {
		t.Fatal("a dependency cycle must be refused")
	}
	if _, err := strategist.Tasks(spec.Change{Capabilities: []spec.Capability{
		capability("a", "feature", []string{"a"}, "A1"),
	}}); err == nil {
		t.Fatal("a self-dependency must be refused")
	}
	if _, err := strategist.Tasks(spec.Change{Capabilities: []spec.Capability{
		capability("a", "feature", nil, "A1"), capability("a", "feature", nil, "A2"),
	}}); err == nil {
		t.Fatal("duplicate capability names must be refused")
	}
}

func TestSplitRunsIndependentPartsInParallelAndOrdersDAGDependencies(t *testing.T) {
	t.Parallel()
	parent := strategist.Task{ID: "t2", Type: "feature", Capabilities: []string{"posts"}, DependsOn: []string{"t1"}, Notes: "parent seam"}
	parallel, err := strategist.Split(parent, []strategist.SplitPart{
		{ID: "list", Title: "list", Criteria: []string{"R1"}, Notes: "owns src/list.ts"},
		{ID: "editor", Title: "editor", Criteria: []string{"R2", "R2-S"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(parallel) != 2 || parallel[0].ID != "t2-1" || parallel[1].ID != "t2-2" || parallel[1].Parent != "t2" || parallel[1].Type != "feature" ||
		!slices.Equal(parallel[0].DependsOn, []string{"t1"}) || !slices.Equal(parallel[1].DependsOn, []string{"t1"}) ||
		parallel[0].Notes != "parent seam\n\nowns src/list.ts" || parallel[1].Notes != "parent seam" {
		t.Fatalf("parallel parts %+v", parallel)
	}

	diamond, err := strategist.Split(parent, []strategist.SplitPart{
		{ID: "finish", Title: "finish", Criteria: []string{"R4"}, DependsOn: []string{"left", "right"}},
		{ID: "left", Title: "left", Criteria: []string{"R2"}, DependsOn: []string{"base"}},
		{ID: "right", Title: "right", Criteria: []string{"R3"}, DependsOn: []string{"base"}},
		{ID: "base", Title: "base", Criteria: []string{"R1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if diamond[0].Title != "base" || !slices.Equal(diamond[0].DependsOn, []string{"t1"}) ||
		diamond[1].Title != "left" || !slices.Equal(diamond[1].DependsOn, []string{"t1", "t2-1"}) ||
		diamond[2].Title != "right" || !slices.Equal(diamond[2].DependsOn, []string{"t1", "t2-1"}) ||
		diamond[3].Title != "finish" || !slices.Equal(diamond[3].DependsOn, []string{"t1", "t2-2", "t2-3"}) {
		t.Fatalf("diamond parts %+v", diamond)
	}

	for _, bad := range [][]strategist.SplitPart{
		{{ID: "a", Title: "a", Criteria: []string{"R1"}, DependsOn: []string{"missing"}}, {ID: "b", Title: "b", Criteria: []string{"R2"}}},
		{{ID: "a", Title: "a", Criteria: []string{"R1"}, DependsOn: []string{"a"}}, {ID: "b", Title: "b", Criteria: []string{"R2"}}},
		{{ID: "a", Title: "a", Criteria: []string{"R1"}}, {ID: "a", Title: "b", Criteria: []string{"R2"}}},
		{{ID: "a", Title: "a", Criteria: []string{"R1"}, DependsOn: []string{"b"}}, {ID: "b", Title: "b", Criteria: []string{"R2"}, DependsOn: []string{"a"}}},
	} {
		if _, err := strategist.Split(parent, bad); err == nil {
			t.Fatalf("expected error for invalid split %+v", bad)
		}
	}
}

func TestTheBaseRulesSendMechanicalFailuresToTheEngineerAndRethinksToTheAnalyzer(t *testing.T) {
	t.Parallel()
	rules, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ by, severity, route string }{
		{"qc", record.Blocking, strategist.ToEngineer},
		{"merge", record.Blocking, strategist.ToEngineer},
		{"code-review", record.Blocking, strategist.ToAnalyzer},
		{"engineer", record.Blocking, strategist.ToAnalyzer},
		{"code-review", record.ShouldFix, strategist.ToChore},
		{"anything", record.Note, strategist.ToReport},
	} {
		if r, ok := rules.Match(c.by, c.severity); !ok || r.Route != c.route {
			t.Errorf("%s %s routes to %+v %v, want %s", c.by, c.severity, r, ok, c.route)
		}
	}
	if _, ok := rules.Match("sre", record.Blocking); ok {
		t.Error("no base rule covers an SRE blocking finding; that is the Strategist agent's case")
	}
}

func TestTheRouteIsADecisionRecordAndAReport(t *testing.T) {
	t.Parallel()
	home, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	tasks := []strategist.Task{{ID: "t1", Type: "feature", Title: "feature: posts", Criteria: []string{"R1"}}, {ID: "t2", Type: "bug", Title: "bug: drafts", Criteria: []string{"B1"}, DependsOn: []string{"t1"}}}
	if err := strategist.Record(home, "r-1", tasks); err != nil {
		t.Fatal(err)
	}
	ds, _ := home.Decisions("r-1")
	reps, _ := home.Reports("r-1")
	if len(ds) != 1 || ds[0].Kind != "route" || !strings.Contains(ds[0].Choice, "t2 bug: drafts (1 criteria) after t1") ||
		len(reps) != 1 || reps[0].Role != "strategist" || reps[0].Stub {
		t.Fatalf("decisions %+v reports %+v", ds, reps)
	}
}

func TestTheTaskHeaderRoundTripsThroughTheSpecFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := spec.Change{ID: "bakery", Title: "Bakery", Why: "x", Capabilities: []spec.Capability{
		{Name: "comments", Story: "As a reader, I want to comment, so that I can say thanks.", Requirements: []spec.Requirement{{ID: "COM-REQ-001", Title: "t", Text: "The blog SHALL keep comments.", Priority: "must", Source: "said"}}},
		{Name: "hidden-drafts", Story: "As Lan, I want drafts hidden, so that readers see only posts.", Type: "bug", DependsOn: []string{"comments"},
			Requirements: []spec.Requirement{{ID: "BUG-REQ-001", Title: "t", Text: "The blog SHALL hide drafts.", Priority: "must", Source: "said"}}},
	}}
	if _, err := spec.Write(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := spec.Load(dir, "bakery")
	if err != nil {
		t.Fatal(err)
	}
	bug := got.Capability("hidden-drafts")
	if bug == nil || bug.Type != "bug" || !slices.Equal(bug.DependsOn, []string{"comments"}) || got.Capability("comments").Type != "" {
		t.Fatalf("capabilities %+v", got.Capabilities)
	}
	text, _ := os.ReadFile(filepath.Join(dir, spec.ChangeDir("bakery"), "specs", "hidden-drafts", "spec.md"))
	if !strings.Contains(string(text), "**Task:** bug | **Depends on:** comments") {
		t.Fatalf("spec file:\n%s", text)
	}
}

func TestTasksAssignsSprintsFromDependencyDAGAndSplitAdvances(t *testing.T) {
	t.Parallel()
	tasks, err := strategist.Tasks(spec.Change{Capabilities: []spec.Capability{
		capability("foundation", "feature", nil, "F1"),
		capability("auth", "feature", []string{"foundation"}, "A1"),
		capability("dashboard", "feature", []string{"foundation"}, "D1"),
		capability("quality", "", nil, "Q1"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	sprintOf := map[string]int{}
	for _, tk := range tasks {
		sprintOf[tk.Capabilities[0]] = tk.Sprint
	}
	if sprintOf["foundation"] != 1 || sprintOf["auth"] != 2 || sprintOf["dashboard"] != 2 || sprintOf["quality"] != 3 {
		t.Fatalf("unexpected sprints %+v (tasks=%+v)", sprintOf, tasks)
	}

	parent := strategist.Task{ID: "t2", Type: "feature", Capabilities: []string{"auth"}, DependsOn: []string{"t1"}, Sprint: 2}
	parts, err := strategist.Split(parent, []strategist.SplitPart{
		{ID: "backend", Title: "backend", Criteria: []string{"A1"}},
		{ID: "frontend", Title: "frontend", Criteria: []string{"A2"}, DependsOn: []string{"backend"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 || parts[0].Sprint != 2 || parts[1].Sprint != 3 {
		t.Fatalf("split sprints = %d, %d; want 2, 3", parts[0].Sprint, parts[1].Sprint)
	}
}
