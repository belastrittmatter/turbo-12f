package analyzer_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const req = "r-20261122-000000-0001"

type fixture struct {
	t        *testing.T
	home     record.Home
	worktree string
	base     string
	ran      []runner.Spec
	exitCode int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	wt := filepath.Join(root, "lane")
	for rel, text := range map[string]string{"src/index.ts": "export const posts = [];\n", "test/index.test.ts": "it('x', () => {});\n"} {
		path := filepath.Join(wt, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "base"}} {
		if out, err := exec.Command("git", append([]string{"-C", wt}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	base, err := exec.Command("git", "-C", wt, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "bakery"}); err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, home: home, worktree: wt, base: strings.TrimSpace(string(base)), exitCode: 1}
}

func (f *fixture) input(calls ...func(spec omprpc.Spec) (bool, string)) analyzer.Input {
	return analyzer.Input{
		Home: f.home, Request: req, Lane: "l1", Worktree: f.worktree, BaseCommit: f.base,
		Type: "feature", Title: "Posts on the home page", Brief: "# Posts\n\nR1 the home page lists posts.",
		Criteria:     []analyzer.Criterion{{ID: "R1", Title: "Home lists posts", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}, {ID: "R1-S2", Name: "two posts"}}}},
		DiffCapLines: 200, TestGlobs: []string{"test/**/*.test.ts"}, SourceGlobs: []string{"src/**"}, ProtectedPaths: []string{".t12/**", ".agents/**"},
		UnitFiles: []string{"npx", "vitest", "run", "{files}"}, Adapter: "docker", Image: "node:26-bookworm",
		Exec: func(spec runner.Spec) (runner.Observation, error) {
			f.ran = append(f.ran, spec)
			return runner.Observation{ExitCode: f.exitCode, Sandbox: "docker", Stdout: "1 failed"}, nil
		},
		Session: func(spec omprpc.Spec) omprpc.Outcome {
			for _, call := range calls {
				if accepted, _ := call(spec); accepted {
					return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 2, Usage: []omprpc.ModelUsage{{Input: 10, Output: 5}}}
				}
			}
			return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: "too many refusals"}
		},
	}
}

func goodPlan() map[string]any {
	return map[string]any{
		"evidence":   []any{"read src/index.ts: posts is an empty list"},
		"root_cause": "",
		"approach":   "Render the posts list on the home page from the D1 query.",
		"files": []any{
			map[string]any{"path": "src/index.ts", "change": "edit", "why": "list posts"},
			map[string]any{"path": "src/home.tsx", "change": "add", "why": "the page"},
		},
		"criteria": []any{
			map[string]any{"id": "R1", "tier": "unit", "test": "test/home.test.ts", "name": "lists posts"},
			map[string]any{"id": "R1-S1", "tier": "unit", "test": "test/home.test.ts", "name": "empty"},
			map[string]any{"id": "R1-S2", "tier": "e2e", "test": "e2e/home.feature", "name": "two posts"},
		},
		"screens": []any{"home"}, "test_changes": []any{}, "risk_tags": []any{"ui"}, "estimated_lines": 120, "split": []any{},
	}
}

func answer(tool string, args map[string]any, want func(ok bool, msg string)) func(spec omprpc.Spec) (bool, string) {
	return func(spec omprpc.Spec) (bool, string) {
		ok, msg, _ := spec.OnCall(tool, args)
		want(ok, msg)
		return ok, msg
	}
}

func refused(t *testing.T, want string) func(bool, string) {
	t.Helper()
	return func(ok bool, msg string) {
		t.Helper()
		if ok || !strings.Contains(msg, want) {
			t.Fatalf("want a refusal with %q, got %v %s", want, ok, msg)
		}
	}
}

func (f *fixture) accepts(ok bool, msg string) {
	if !ok {
		f.t.Fatalf("the plan was refused: %s", msg)
	}
}

func TestAValidPlanIsAcceptedStoredAndRecordedAsTheApproach(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	res, err := analyzer.Run(f.input(answer(analyzer.ToolPlan, goodPlan(), f.accepts)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || res.Plan == nil || len(res.Plan.Criteria) != 3 || res.Cost.Tokens != 15 {
		t.Fatalf("result %+v", res)
	}
	data, err := f.home.ReadBlob(req, res.PlanRef)
	if err != nil {
		t.Fatal(err)
	}
	var stored analyzer.Plan
	if err := json.Unmarshal(data, &stored); err != nil || stored.Approach != res.Plan.Approach {
		t.Fatalf("stored plan %s: %v", data, err)
	}
	decisions, err := f.home.Decisions(req)
	if err != nil || len(decisions) != 1 || decisions[0].Kind != "analyzer-approach" || decisions[0].Choice != res.Plan.Approach {
		t.Fatalf("decisions %+v %v", decisions, err)
	}
	if len(f.ran) != 0 {
		t.Fatal("a feature plan has no repro to run")
	}
	md := res.Plan.Markdown()
	for _, want := range []string{"edit src/index.ts", "R1-S2: e2e test in e2e/home.feature", "Risk tags: ui"} {
		if !strings.Contains(md, want) {
			t.Errorf("the Engineer's plan text lacks %q:\n%s", want, md)
		}
	}
	if problems := f.home.Verify(req); len(problems) != 0 {
		t.Fatalf("record: %v", problems)
	}
}

// The Analyzer lists the tests a change adds next to the ones it edits; a new test file is not a mistake to refuse,
// while a protected path still is.
func TestAPlanMayListANewTestFileInTestChanges(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	plan := goodPlan()
	plan["test_changes"] = []any{map[string]any{"path": "test/home.test.ts", "why": "assert the list of posts"}}
	if _, err := analyzer.Run(f.input(answer(analyzer.ToolPlan, plan, f.accepts))); err != nil {
		t.Fatal(err)
	}
	bad := goodPlan()
	bad["test_changes"] = []any{map[string]any{"path": ".agents/test.json", "why": "x"}}
	if _, err := analyzer.Run(f.input(answer(analyzer.ToolPlan, bad, refused(t, ".agents/test.json is a protected path")),
		answer(analyzer.ToolPlan, goodPlan(), f.accepts))); err != nil {
		t.Fatal(err)
	}
}

func TestARefusedPlanNamesEveryProblemAndTheSessionCanFixIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	bad := goodPlan()
	bad["files"] = []any{map[string]any{"path": "src/missing.ts", "change": "edit", "why": "x"}, map[string]any{"path": "../out.ts", "change": "add", "why": "x"},
		map[string]any{"path": ".agents/hooks.json", "change": "add", "why": "x"}}
	bad["criteria"] = []any{map[string]any{"id": "R1", "tier": "e2e", "test": "e2e/a.feature", "name": "x"}, map[string]any{"id": "R9", "tier": "unit", "test": "src/a.ts", "name": "x"}}
	bad["risk_tags"] = []any{"ui", "perf"}
	bad["screens"] = []any{}
	var refusal string
	res, err := analyzer.Run(f.input(
		answer(analyzer.ToolPlan, bad, func(ok bool, msg string) {
			if ok {
				t.Fatal("a bad plan was accepted")
			}
			refusal = msg
		}),
		answer(analyzer.ToolPlan, goodPlan(), f.accepts)))
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res)
	}
	for _, want := range []string{"src/missing.ts does not exist", `"../out.ts" must be a path inside the worktree`, ".agents/hooks.json is a protected path",
		"only a scenario is tested end to end", `"R9" is not a requirement or scenario id`, "R1-S1 has no test", "R1-S2 has no test",
		`does not match the test globs`, `"perf" is not one of`, "a ui change names the screens"} {
		if !strings.Contains(refusal, want) {
			t.Errorf("the refusal lacks %q:\n%s", want, refusal)
		}
	}
}

func TestAPlanOverTheCapMustSplitEveryIDIntoExactlyOnePart(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	big := goodPlan()
	big["estimated_lines"] = 900
	overlap := goodPlan()
	overlap["estimated_lines"] = 900
	overlap["split"] = []any{map[string]any{"title": "list", "criteria": []any{"R1", "R1-S1"}}, map[string]any{"title": "seed", "criteria": []any{"R1-S1", "R1-S2"}}}
	unknownID := goodPlan()
	unknownID["estimated_lines"] = 900
	unknownID["split"] = []any{map[string]any{"title": "list", "criteria": []any{"R1", "R99"}}, map[string]any{"title": "seed", "criteria": []any{"R1-S1", "R1-S2"}}}
	split := goodPlan()
	split["estimated_lines"] = 900
	split["split"] = []any{map[string]any{"title": "list", "criteria": []any{"R1", "R1-S1"}}, map[string]any{"title": "seed", "criteria": []any{"R1-S2"}}}
	res, err := analyzer.Run(f.input(answer(analyzer.ToolPlan, big, refused(t, "split the task")),
		answer(analyzer.ToolPlan, overlap, refused(t, "R1-S1 is in 2 parts")),
		answer(analyzer.ToolPlan, unknownID, refused(t, `"R99" is not a requirement or scenario id`)),
		answer(analyzer.ToolPlan, split, f.accepts)))
	if err != nil || res.Verdict != record.Pass || len(res.Plan.Split) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestAnEstimateAboveTwoThirdsOfTheCapMustSplit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	margin := goodPlan()
	margin["estimated_lines"] = 134
	atLimit := goodPlan()
	atLimit["estimated_lines"] = 133
	split := goodPlan()
	split["estimated_lines"] = 134
	split["split"] = []any{map[string]any{"title": "list", "criteria": []any{"R1", "R1-S1"}}, map[string]any{"title": "seed", "criteria": []any{"R1-S2"}}}
	splitWithinLimit := goodPlan()
	splitWithinLimit["split"] = split["split"]
	var prompt string
	in := f.input(
		answer(analyzer.ToolPlan, margin, refused(t, "over the split limit")),
		answer(analyzer.ToolPlan, splitWithinLimit, refused(t, "within 133 lines")),
		func(spec omprpc.Spec) (bool, string) {
			prompt = spec.Prompt
			return answer(analyzer.ToolPlan, split, f.accepts)(spec)
		},
	)
	res, err := analyzer.Run(in)
	if err != nil || res.Verdict != record.Pass || len(res.Plan.Split) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
	if !strings.Contains(prompt, "above 133**") {
		t.Fatalf("prompt lacks the split limit:\n%s", prompt)
	}
	fLimit := newFixture(t)
	if res, err := analyzer.Run(fLimit.input(answer(analyzer.ToolPlan, atLimit, fLimit.accepts))); err != nil || res.Verdict != record.Pass || len(res.Plan.Split) != 0 {
		t.Fatalf("an estimate at the limit must stay one lane: %v %+v", err, res)
	}

	fChild := newFixture(t)
	child := goodPlan()
	child["criteria"] = []any{map[string]any{"id": "R1", "tier": "unit", "test": "test/home.test.ts", "name": "lists posts"}}
	child["estimated_lines"] = 180
	childIn := fChild.input(answer(analyzer.ToolPlan, child, fChild.accepts))
	childIn.Parent = "t1"
	childIn.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home lists posts"}}
	if res, err := analyzer.Run(childIn); err != nil || res.Verdict != record.Pass || res.Plan.SizeWaiver != "" {
		t.Fatalf("a single-requirement split part may use the whole cap: %v %+v", err, res)
	}
}

func TestASplitPartNeedsAnIDOfTheTaskAndNoPartTakesAll(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	plan := func(parts ...any) map[string]any {
		p := goodPlan()
		p["estimated_lines"] = 900
		p["split"] = parts
		return p
	}
	part := func(title string, ids ...any) map[string]any {
		return map[string]any{"title": title, "criteria": append([]any{}, ids...)}
	}
	res, err := analyzer.Run(f.input(
		answer(analyzer.ToolPlan, plan(part("all", "R1", "R1-S1", "R1-S2"), part("docs")), refused(t, "name at least one requirement or scenario id")),
		answer(analyzer.ToolPlan, plan(part("all", "R1", "R1-S1", "R1-S2"), part("docs", "R9")), refused(t, "holds every requirement and scenario id")),
		answer(analyzer.ToolPlan, plan(part("list", "R1", "R1-S1"), part("seed", "R1-S2")), f.accepts)))
	if err != nil || res.Verdict != record.Pass || len(res.Plan.Split) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestABugNeedsARootCauseAndARepro(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := f.input()
	in.Type = "bug"
	plan := goodPlan()
	plan["root_cause"] = "the list query ignores the published flag"
	plan["cause_class"] = "qc-miss"
	plan["repro"] = map[string]any{"test": "test/repro.test.ts", "name": "drafts are hidden"}
	refusals := 0
	write := func(spec omprpc.Spec) (bool, string) {
		if err := os.WriteFile(filepath.Join(f.worktree, "test", "repro.test.ts"), []byte("it('hides drafts', () => {});\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return false, ""
	}
	noRepro := goodPlan()
	in.Session = func(spec omprpc.Spec) omprpc.Outcome {
		if ok, msg, _ := spec.OnCall(analyzer.ToolPlan, noRepro); ok || !strings.Contains(msg, "root_cause") || !strings.Contains(msg, "repro: write a test") || !strings.Contains(msg, "cause_class") {
			t.Fatalf("a bug plan without a repro: %v %s", ok, msg)
		}
		if ok, msg, _ := spec.OnCall(analyzer.ToolPlan, plan); ok || !strings.Contains(msg, "test/repro.test.ts is not in the worktree") {
			t.Fatalf("a repro that is not written: %v %s", ok, msg)
		}
		write(spec)
		f.exitCode = 0
		if ok, msg, _ := spec.OnCall(analyzer.ToolPlan, plan); ok || !strings.Contains(msg, "passes on the current code") {
			t.Fatalf("a repro that passes on base: %v %s", ok, msg)
		}
		refusals = 3
		f.exitCode = 1
		if ok, msg, _ := spec.OnCall(analyzer.ToolPlan, plan); !ok {
			t.Fatalf("a repro that fails on base was refused: %s", msg)
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	res, err := analyzer.Run(in)
	if err != nil || res.Verdict != record.Pass || refusals != 3 {
		t.Fatalf("%v %+v", err, res)
	}
	if len(f.ran) != 2 || !slices.Equal(f.ran[1].Argv, []string{"npx", "vitest", "run", "test/repro.test.ts"}) ||
		f.ran[1].Sandbox == nil || f.ran[1].Sandbox.Adapter != "docker" || f.ran[1].Sandbox.Image != "node:26-bookworm" || f.ran[1].Dir != f.worktree {
		t.Fatalf("repro runs %+v", f.ran)
	}
	rep := lastReport(t, f.home)
	if !strings.Contains(strings.Join(rep.Done, " "), "The repro test/repro.test.ts fails on base") {
		t.Fatalf("report %+v", rep)
	}
	ds, _ := f.home.Decisions(req)
	if !slices.ContainsFunc(ds, func(d record.Decision) bool { return d.Kind == "cause-class" && d.Choice == "qc-miss" && d.Changeable }) {
		t.Fatalf("decisions %+v: want the cause class recorded, changeable by a person", ds)
	}
}

func TestAnEscalationBlocksWithTheQuestion(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	res, err := analyzer.Run(f.input(answer(analyzer.ToolEscalate, map[string]any{"question": "Should drafts be visible to the owner?"}, f.accepts)))
	if err != nil || res.Verdict != record.Blocked || res.Question != "Should drafts be visible to the owner?" || len(res.Findings) != 1 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestARealSessionRefusesToStartWithoutALaneCage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := f.input()
	in.Session = nil
	if _, err := analyzer.Run(in); err == nil || !strings.Contains(err.Error(), "no lane cage") {
		t.Fatalf("err = %v", err)
	}
}

func lastReport(t *testing.T, home record.Home) record.RoleReport {
	t.Helper()
	reports, err := home.Reports(req)
	if err != nil || len(reports) == 0 {
		t.Fatalf("reports %v %v", reports, err)
	}
	return reports[len(reports)-1]
}

func TestATaskWithFewerThanTwoIDsSupportsSeamSplitOrSizeWaiver(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	plan := func(lines int, waiver string, parts ...any) map[string]any {
		p := goodPlan()
		p["criteria"] = []any{map[string]any{"id": "R1", "tier": "unit", "test": "test/home.test.ts", "name": "lists posts"}}
		p["estimated_lines"] = lines
		p["split"] = parts
		if waiver != "" {
			p["size_waiver"] = waiver
		}
		return p
	}
	in := f.input(
		answer(analyzer.ToolPlan, plan(900, ""), refused(t, "implementation-seam")),
		answer(analyzer.ToolPlan, plan(900, "", map[string]any{"title": "schema", "criteria": []any{"R1"}}, map[string]any{"title": "ui", "criteria": []any{"R1"}}), refused(t, "give the part notes")),
		answer(analyzer.ToolPlan, plan(900, "tightly coupled", map[string]any{"id": "a", "title": "schema", "criteria": []any{"R1"}, "notes": "owns schema"}, map[string]any{"id": "b", "title": "ui", "criteria": []any{"R1"}, "notes": "owns ui", "depends_on": []any{"a"}}), refused(t, "not both")),
		answer(analyzer.ToolPlan, plan(900, "", map[string]any{"id": "a", "title": "schema", "criteria": []any{"R1"}, "notes": "owns src/schema.ts"}, map[string]any{"id": "b", "title": "ui", "criteria": []any{"R1"}, "notes": "owns src/ui.tsx", "depends_on": []any{"a"}}), f.accepts),
	)
	in.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home lists posts"}}
	res, err := analyzer.Run(in)
	if err != nil || res.Verdict != record.Pass || len(res.Plan.Split) != 2 || res.Plan.Split[0].Notes != "owns src/schema.ts" {
		t.Fatalf("%v %+v", err, res)
	}

	f2 := newFixture(t)
	in2 := f2.input(answer(analyzer.ToolPlan, plan(900, "  single atomic parser rewrite  "), f2.accepts))
	in2.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home lists posts"}}
	res2, err := analyzer.Run(in2)
	if err != nil || res2.Verdict != record.Pass || res2.Plan.SizeWaiver != "single atomic parser rewrite" {
		t.Fatalf("waiver plan failed: %v %+v", err, res2)
	}
	if !strings.Contains(res2.Plan.Markdown(), "Diff cap waived: single atomic parser rewrite") {
		t.Fatalf("markdown lacks waiver:\n%s", res2.Plan.Markdown())
	}
	ds, err := f2.home.Decisions(req)
	if err != nil || !slices.ContainsFunc(ds, func(d record.Decision) bool {
		return d.Kind == "diff-cap-waiver" && d.Reason == "single atomic parser rewrite" && d.Changeable
	}) {
		t.Fatalf("decisions %+v (%v): want diff-cap-waiver", ds, err)
	}

	fMust := newFixture(t)
	mustPlan := func(waiver string, parts ...any) map[string]any {
		p := goodPlan()
		p["criteria"] = p["criteria"].([]any)[:2]
		p["estimated_lines"] = 900
		p["split"] = parts
		if waiver != "" {
			p["size_waiver"] = waiver
		}
		return p
	}
	mustIn := fMust.input(
		answer(analyzer.ToolPlan, mustPlan("",
			map[string]any{"id": "schema", "title": "schema", "criteria": []any{"R1", "R1-S1"}, "notes": "owns schema"},
			map[string]any{"id": "ui", "title": "ui", "criteria": []any{"R1", "R1-S1"}, "notes": "owns ui", "depends_on": []any{"schema"}},
		), refused(t, "place each scenario in exactly one seam part")),
		answer(analyzer.ToolPlan, mustPlan("",
			map[string]any{"id": "schema", "title": "schema", "criteria": []any{"R1"}, "notes": "owns src/schema.ts"},
			map[string]any{"id": "ui", "title": "ui", "criteria": []any{"R1", "R1-S1"}, "notes": "owns src/ui.tsx", "depends_on": []any{"schema"}},
		), fMust.accepts),
	)
	mustIn.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home lists posts", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}}}}
	if resMust, err := analyzer.Run(mustIn); err != nil || resMust.Verdict != record.Pass || len(resMust.Plan.Split) != 2 {
		t.Fatalf("single-requirement Must seam split failed: err=%v res=%+v", err, resMust)
	}

	fMustWaiver := newFixture(t)
	mustWaiverIn := fMustWaiver.input(answer(analyzer.ToolPlan, mustPlan("single atomic Must handler"), fMustWaiver.accepts))
	mustWaiverIn.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home lists posts", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}}}}
	if resW, err := analyzer.Run(mustWaiverIn); err != nil || resW.Verdict != record.Pass || resW.Plan.SizeWaiver != "single atomic Must handler" {
		t.Fatalf("single-requirement Must waiver failed: err=%v res=%+v", err, resW)
	}

	fScen := newFixture(t)
	scenPlan := func(parts ...any) map[string]any {
		p := goodPlan()
		p["criteria"] = []any{map[string]any{"id": "R1-S1", "tier": "unit", "test": "test/home.test.ts", "name": "empty"}}
		p["estimated_lines"] = 900
		p["split"] = parts
		return p
	}
	scenIn := fScen.input(answer(analyzer.ToolPlan, scenPlan(
		map[string]any{"id": "s1", "title": "part 1", "criteria": []any{"R1-S1"}, "notes": "owns store"},
		map[string]any{"id": "s2", "title": "part 2", "criteria": []any{"R1-S1"}, "notes": "owns view", "depends_on": []any{"s1"}},
	), fScen.accepts))
	scenIn.Criteria = []analyzer.Criterion{{ID: "", Title: "Home lists posts", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}}}}
	if resS, err := analyzer.Run(scenIn); err != nil || resS.Verdict != record.Pass || len(resS.Plan.Split) != 2 {
		t.Fatalf("scenario-only seam split failed: err=%v res=%+v", err, resS)
	}
}

func TestDiffCapDisabledAndSizeWaiverValidation(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	big := goodPlan()
	big["estimated_lines"] = 1200
	withSplit := goodPlan()
	withSplit["estimated_lines"] = 1200
	withSplit["split"] = []any{map[string]any{"title": "a", "criteria": []any{"R1"}}, map[string]any{"title": "b", "criteria": []any{"R1-S1", "R1-S2"}}}
	withWaiver := goodPlan()
	withWaiver["estimated_lines"] = 1200
	withWaiver["size_waiver"] = "not needed"
	var prompt string
	in := f.input(
		answer(analyzer.ToolPlan, withSplit, refused(t, "disabled (0)")),
		answer(analyzer.ToolPlan, withWaiver, refused(t, "disabled (0)")),
		func(spec omprpc.Spec) (bool, string) {
			prompt = spec.Prompt
			return answer(analyzer.ToolPlan, big, f.accepts)(spec)
		},
	)
	in.DiffCapLines = 0
	res, err := analyzer.Run(in)
	if err != nil || res.Verdict != record.Pass || len(res.Plan.Split) != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	if !strings.Contains(prompt, "disabled (`0`)") {
		t.Fatalf("prompt lacks disabled diff cap text:\n%s", prompt)
	}

	neg := f.input()
	neg.DiffCapLines = -1
	if _, err := analyzer.Run(neg); err == nil {
		t.Fatal("negative DiffCapLines must be rejected")
	}

	fMulti := newFixture(t)
	multiWaiver := goodPlan()
	multiWaiver["estimated_lines"] = 900
	multiWaiver["size_waiver"] = "do not split"
	withinWaiver := goodPlan()
	withinWaiver["estimated_lines"] = 50
	withinWaiver["size_waiver"] = "unnecessary"
	blankWaiverSplit := goodPlan()
	blankWaiverSplit["estimated_lines"] = 900
	blankWaiverSplit["size_waiver"] = "   "
	resMulti, err := analyzer.Run(fMulti.input(
		answer(analyzer.ToolPlan, multiWaiver, refused(t, "only a single-requirement task")),
		answer(analyzer.ToolPlan, withinWaiver, refused(t, "within 133 lines")),
		answer(analyzer.ToolPlan, blankWaiverSplit, refused(t, "split the task")),
		answer(analyzer.ToolPlan, goodPlan(), fMulti.accepts),
	))
	if err != nil || resMulti.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, resMulti)
	}

	fZero := newFixture(t)
	missingEst := goodPlan()
	delete(missingEst, "estimated_lines")
	negEst := goodPlan()
	negEst["estimated_lines"] = -1
	zeroEst := goodPlan()
	zeroEst["estimated_lines"] = 0
	resZero, err := analyzer.Run(fZero.input(
		answer(analyzer.ToolPlan, missingEst, refused(t, "estimated_lines: estimate")),
		answer(analyzer.ToolPlan, negEst, refused(t, "estimated_lines: estimate")),
		answer(analyzer.ToolPlan, zeroEst, fZero.accepts),
	))
	if err != nil || resZero.Verdict != record.Pass || resZero.Plan.EstimatedLines != 0 {
		t.Fatalf("zero estimated_lines failed: err=%v res=%+v", err, resZero)
	}
}

func TestASplitChildCannotSeamSplitAgainAndMustUseSizeWaiver(t *testing.T) {
	t.Parallel()
	childPlan := func(waiver string, parts ...any) map[string]any {
		p := goodPlan()
		p["criteria"] = []any{map[string]any{"id": "R1", "tier": "unit", "test": "test/home.test.ts", "name": "lists posts"}}
		p["estimated_lines"] = 900
		p["split"] = parts
		if waiver != "" {
			p["size_waiver"] = waiver
		}
		return p
	}
	f0 := newFixture(t)
	var promptSeen string
	in0 := f0.input(
		func(spec omprpc.Spec) (bool, string) {
			promptSeen = spec.Prompt
			return answer(analyzer.ToolPlan, childPlan("",
				map[string]any{"id": "a", "title": "schema", "criteria": []any{"R1"}, "notes": "owns schema"},
				map[string]any{"id": "b", "title": "ui", "criteria": []any{"R1"}, "notes": "owns ui", "depends_on": []any{"a"}},
			), refused(t, "already a split part and cannot split by seam again"))(spec)
		},
		answer(analyzer.ToolPlan, childPlan(""), refused(t, "already a split part; set size_waiver")),
		answer(analyzer.ToolPlan, childPlan("child seam still exceeds cap cleanly"), f0.accepts),
	)
	in0.Parent = "t1"
	in0.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home lists posts"}}
	res0, err := analyzer.Run(in0)
	if err != nil || res0.Verdict != record.Pass || res0.Plan.SizeWaiver != "child seam still exceeds cap cleanly" || len(res0.Plan.Split) != 0 {
		t.Fatalf("0-scen child waiver failed: err=%v res=%+v", err, res0)
	}
	if !strings.Contains(promptSeen, "already a split part") {
		t.Fatalf("prompt lacks child-part guidance:\n%s", promptSeen)
	}

	f1 := newFixture(t)
	childMustPlan := func(waiver string, parts ...any) map[string]any {
		p := goodPlan()
		p["criteria"] = p["criteria"].([]any)[:2]
		p["estimated_lines"] = 900
		p["split"] = parts
		if waiver != "" {
			p["size_waiver"] = waiver
		}
		return p
	}
	in1 := f1.input(
		answer(analyzer.ToolPlan, childMustPlan("",
			map[string]any{"id": "a", "title": "schema", "criteria": []any{"R1"}, "notes": "owns schema"},
			map[string]any{"id": "b", "title": "ui", "criteria": []any{"R1", "R1-S1"}, "notes": "owns ui", "depends_on": []any{"a"}},
		), refused(t, "already a split part and cannot split by seam again")),
		answer(analyzer.ToolPlan, childMustPlan("single requirement child requires waiver"), f1.accepts),
	)
	in1.Parent = "t1"
	in1.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home lists posts", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}}}}
	res1, err := analyzer.Run(in1)
	if err != nil || res1.Verdict != record.Pass || res1.Plan.SizeWaiver != "single requirement child requires waiver" {
		t.Fatalf("1-scen child waiver failed: err=%v res=%+v", err, res1)
	}

	f2 := newFixture(t)
	in2 := f2.input(answer(analyzer.ToolPlan, func() map[string]any {
		p := goodPlan()
		p["criteria"] = []any{
			map[string]any{"id": "R1", "tier": "unit", "test": "test/r1.test.ts", "name": "req 1"},
			map[string]any{"id": "R2", "tier": "unit", "test": "test/r2.test.ts", "name": "req 2"},
		}
		p["estimated_lines"] = 900
		p["split"] = []any{
			map[string]any{"id": "p1", "title": "part 1", "criteria": []any{"R1"}},
			map[string]any{"id": "p2", "title": "part 2", "criteria": []any{"R2"}},
		}
		return p
	}(), f2.accepts))
	in2.Parent = "t1"
	in2.Criteria = []analyzer.Criterion{{ID: "R1", Title: "One"}, {ID: "R2", Title: "Two"}}
	res2, err := analyzer.Run(in2)
	if err != nil || res2.Verdict != record.Pass || len(res2.Plan.Split) != 2 {
		t.Fatalf("2-req child criteria split failed: err=%v res=%+v", err, res2)
	}
}

func TestSeamSplitRequiresScenarioHolderToDependOnEarlierSeams(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	seamPlan := func(parts ...any) map[string]any {
		p := goodPlan()
		p["criteria"] = p["criteria"].([]any)[:2]
		p["estimated_lines"] = 900
		p["split"] = parts
		return p
	}
	in := f.input(
		answer(analyzer.ToolPlan, seamPlan(
			map[string]any{"id": "foundation", "title": "foundation", "criteria": []any{"R1", "R1-S1"}, "notes": "owns store"},
			map[string]any{"id": "ui", "title": "ui", "criteria": []any{"R1"}, "notes": "owns ui", "depends_on": []any{"foundation"}},
		), refused(t, "must depend on")),
		answer(analyzer.ToolPlan, seamPlan(
			map[string]any{"id": "schema", "title": "schema", "criteria": []any{"R1"}, "notes": "owns schema"},
			map[string]any{"id": "ui", "title": "ui", "criteria": []any{"R1", "R1-S1"}, "notes": "owns ui"},
		), refused(t, "must depend on")),
		answer(analyzer.ToolPlan, seamPlan(
			map[string]any{"id": "first", "title": "req", "criteria": []any{"R1"}},
			map[string]any{"id": "second", "title": "scen", "criteria": []any{"R1-S1"}},
		), refused(t, "must depend on")),
		answer(analyzer.ToolPlan, seamPlan(
			map[string]any{"id": "schema", "title": "schema", "criteria": []any{"R1"}, "notes": "owns schema"},
			map[string]any{"id": "api", "title": "api", "criteria": []any{"R1"}, "notes": "owns api", "depends_on": []any{"schema"}},
			map[string]any{"id": "ui", "title": "ui", "criteria": []any{"R1", "R1-S1"}, "notes": "owns ui", "depends_on": []any{"api"}},
		), f.accepts),
	)
	in.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home lists posts", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}}}}
	res, err := analyzer.Run(in)
	if err != nil || res.Verdict != record.Pass || len(res.Plan.Split) != 3 {
		t.Fatalf("transitive seam split failed: err=%v res=%+v", err, res)
	}
}

func TestTheReportRecordsTheModelAndTheReasoningTheSessionUsed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := f.input(answer(analyzer.ToolPlan, goodPlan(), f.accepts))
	in.Harness, in.Model, in.Thinking = "omp", "some-model", "high"
	res, err := analyzer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cost.Model != "some-model" || res.Cost.Thinking != "high" {
		t.Errorf("cost %+v", res.Cost)
	}
}

func TestDefaultAgyAnalyzerNormalizesModelAndDefaultsThinkingToMedium(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := f.input(answer(analyzer.ToolPlan, goodPlan(), f.accepts))
	in.Model = "gemini-4-neon-high"
	res, err := analyzer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cost.Model != "gemini-4-neon" || res.Cost.Thinking != "high" {
		t.Errorf("cost = %+v, want gemini-4-neon + high", res.Cost)
	}

	inDefault := f.input(answer(analyzer.ToolPlan, goodPlan(), f.accepts))
	resDefault, err := analyzer.Run(inDefault)
	if err != nil {
		t.Fatal(err)
	}
	if resDefault.Cost.Model != "gemini-4-neon" || resDefault.Cost.Thinking != "medium" {
		t.Errorf("default cost = %+v, want gemini-4-neon + medium", resDefault.Cost)
	}
}

func TestSplitDependsOnValidatesIDsAndRejectsCycles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	twoIDIn := f.input(answer(analyzer.ToolPlan, func() map[string]any {
		p := goodPlan()
		p["criteria"] = p["criteria"].([]any)[:2]
		p["estimated_lines"] = 900
		p["split"] = []any{
			map[string]any{"id": "first", "title": "part one", "criteria": []any{"R1"}},
			map[string]any{"id": "second", "title": "part two", "criteria": []any{"R1-S1"}, "depends_on": []any{"first"}},
		}
		return p
	}(), f.accepts))
	twoIDIn.Criteria = []analyzer.Criterion{{ID: "R1", Title: "Home", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}}}}
	if twoRes, twoErr := analyzer.Run(twoIDIn); twoErr != nil || twoRes.Verdict != record.Pass || len(twoRes.Plan.Split) != 2 {
		t.Fatalf("2-id split boundary failed: err=%v res=%+v", twoErr, twoRes)
	}
	planWithSplit := func(parts ...any) map[string]any {
		p := goodPlan()
		p["estimated_lines"] = 900
		p["split"] = parts
		return p
	}
	part := func(id, title string, ids []any, deps ...any) map[string]any {
		m := map[string]any{"id": id, "title": title, "criteria": ids}
		if len(deps) > 0 {
			m["depends_on"] = deps
		}
		return m
	}
	res, err := analyzer.Run(f.input(
		answer(analyzer.ToolPlan, planWithSplit(part("a", "shell", []any{"R1"}, "missing"), part("b", "page", []any{"R1-S1", "R1-S2"})), refused(t, "unknown part \"missing\"")),
		answer(analyzer.ToolPlan, planWithSplit(part("a", "shell", []any{"R1"}, "a"), part("b", "page", []any{"R1-S1", "R1-S2"})), refused(t, "cannot depend on itself")),
		answer(analyzer.ToolPlan, planWithSplit(part("a", "shell", []any{"R1"}), part("a", "page", []any{"R1-S1", "R1-S2"})), refused(t, "duplicate part id \"a\"")),
		answer(analyzer.ToolPlan, planWithSplit(part("a", "shell", []any{"R1"}, "b"), part("b", "page", []any{"R1-S1", "R1-S2"}, "a")), refused(t, "depend on each other in a cycle")),
		answer(analyzer.ToolPlan, planWithSplit(
			part("shell", "Shared layout", []any{"R1"}),
			part("tasks", "Today tasks", []any{"R1-S1"}, "shell"),
			part("settings", "Settings", []any{"R1-S2"}, "shell"),
		), f.accepts),
	))
	if err != nil || res.Verdict != record.Pass || len(res.Plan.Split) != 3 {
		t.Fatalf("%v %+v", err, res)
	}
	if res.Plan.Split[0].ID != "shell" || len(res.Plan.Split[0].DependsOn) != 0 ||
		res.Plan.Split[1].ID != "tasks" || !slices.Equal(res.Plan.Split[1].DependsOn, []string{"shell"}) ||
		res.Plan.Split[2].ID != "settings" || !slices.Equal(res.Plan.Split[2].DependsOn, []string{"shell"}) {
		t.Fatalf("unexpected parsed split DAG: %+v", res.Plan.Split)
	}
}

func TestAnalyzerLoadsDiagnosingBugsOnlyWhenRootCauseNeeded(t *testing.T) {
	t.Parallel()
	hasSkill := func(items []record.ContextItem) bool {
		return slices.ContainsFunc(items, func(it record.ContextItem) bool { return it.Name == "skill diagnosing-bugs" })
	}

	fFeat := newFixture(t)
	var featPrompt string
	resFeat, err := analyzer.Run(fFeat.input(func(spec omprpc.Spec) (bool, string) {
		featPrompt = spec.Prompt
		return answer(analyzer.ToolPlan, goodPlan(), fFeat.accepts)(spec)
	}))
	if err != nil || resFeat.Verdict != record.Pass {
		t.Fatalf("feature run: %v %+v", err, resFeat)
	}
	if strings.Contains(featPrompt, "### Skill: diagnosing-bugs") || hasSkill(lastReport(t, fFeat.home).Context) {
		t.Fatalf("greenfield feature unexpectedly loaded diagnosing-bugs")
	}

	fBug := newFixture(t)
	inBug := fBug.input()
	inBug.Type = "bug"
	bugPlan := goodPlan()
	bugPlan["root_cause"] = "missing filter"
	bugPlan["cause_class"] = "qc-miss"
	bugPlan["repro"] = map[string]any{"test": "test/repro.test.ts", "name": "fails on base"}
	var bugPrompt string
	inBug.Session = func(spec omprpc.Spec) omprpc.Outcome {
		bugPrompt = spec.Prompt
		if err := os.WriteFile(filepath.Join(fBug.worktree, "test", "repro.test.ts"), []byte("it('x',()=>{});\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if ok, msg, _ := spec.OnCall(analyzer.ToolPlan, bugPlan); !ok {
			t.Fatalf("bug plan refused: %s", msg)
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	resBug, err := analyzer.Run(inBug)
	if err != nil || resBug.Verdict != record.Pass {
		t.Fatalf("bug run: %v %+v", err, resBug)
	}
	if !strings.Contains(bugPrompt, "### Skill: diagnosing-bugs") || !hasSkill(lastReport(t, fBug.home).Context) {
		t.Fatalf("bug run omitted diagnosing-bugs")
	}

	fFinding := newFixture(t)
	findingPlan := goodPlan()
	findingPlan["root_cause"] = "missing validation"
	inFinding := fFinding.input(func(spec omprpc.Spec) (bool, string) {
		if !strings.Contains(spec.Prompt, "### Skill: diagnosing-bugs") {
			t.Errorf("feature with finding omitted diagnosing-bugs")
		}
		return answer(analyzer.ToolPlan, findingPlan, fFinding.accepts)(spec)
	})
	inFinding.Finding = "R1 fails in production"
	resFinding, err := analyzer.Run(inFinding)
	if err != nil || resFinding.Verdict != record.Pass || !hasSkill(lastReport(t, fFinding.home).Context) {
		t.Fatalf("finding run: %v %+v", err, resFinding)
	}
}
