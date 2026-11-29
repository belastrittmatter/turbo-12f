package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestAnalyzerCriteriaRespectsSplitChildOwnership(t *testing.T) {
	t.Parallel()
	change := spec.Change{
		Capabilities: []spec.Capability{{
			Name: "posts",
			Requirements: []spec.Requirement{{
				ID:    "R1",
				Title: "Home lists posts",
				Scenarios: []spec.Scenario{
					{ID: "R1-S1", Name: "empty"},
					{ID: "R1-S2", Name: "two posts"},
				},
			}},
		}},
	}

	parent := analyzerCriteria(change, strategist.Task{ID: "t1", Criteria: []string{"R1", "R1-S1"}})
	wantParent := []analyzer.Criterion{{ID: "R1", Title: "Home lists posts", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}}}}
	if !slices.EqualFunc(parent, wantParent, equalCriterion) {
		t.Fatalf("parent = %+v, want %+v", parent, wantParent)
	}

	scenarioOnly := analyzerCriteria(change, strategist.Task{ID: "t1-2", Criteria: []string{"R1-S1"}})
	wantScen := []analyzer.Criterion{{ID: "", Title: "Home lists posts", Scenarios: []analyzer.Scenario{{ID: "R1-S1", Name: "empty"}}}}
	if !slices.EqualFunc(scenarioOnly, wantScen, equalCriterion) {
		t.Fatalf("scenario-only child = %+v, want %+v", scenarioOnly, wantScen)
	}

	reqOnly := analyzerCriteria(change, strategist.Task{ID: "t1-1", Criteria: []string{"R1"}})
	wantReq := []analyzer.Criterion{{ID: "R1", Title: "Home lists posts"}}
	if !slices.EqualFunc(reqOnly, wantReq, equalCriterion) {
		t.Fatalf("req-only child = %+v, want %+v", reqOnly, wantReq)
	}
}

func equalCriterion(a, b analyzer.Criterion) bool {
	return a.ID == b.ID && a.Title == b.Title && slices.Equal(a.Scenarios, b.Scenarios)
}

func TestE2EScenarioIDsNeverReturnsNil(t *testing.T) {
	t.Parallel()
	change := spec.Change{
		Capabilities: []spec.Capability{{
			Name: "posts",
			Requirements: []spec.Requirement{{
				ID:    "R1",
				Title: "Home",
				Scenarios: []spec.Scenario{
					{ID: "R1-S1", Name: "empty", Given: []string{"none"}, When: []string{"visit"}, Then: []string{"empty"}},
					{ID: "R1-S2", Name: "one", Given: []string{"one"}, When: []string{"visit"}, Then: []string{"one"}},
				},
			}},
		}},
	}
	for _, p := range []*analyzer.Plan{
		nil,
		{},
		{Criteria: []analyzer.Mapping{{ID: "R1-S1", Tier: "unit", Test: "t.ts", Name: "empty"}}},
	} {
		ids := e2eScenarioIDs(p)
		if ids == nil || len(ids) != 0 {
			t.Fatalf("plan %+v gave %#v, want non-nil empty slice", p, ids)
		}
		if files := e2e.Features(change, ids); len(files) != 0 {
			t.Fatalf("unit-only or nil plan must filter to 0 feature files, got %v", files)
		}
	}
	e2eIDs := e2eScenarioIDs(&analyzer.Plan{Criteria: []analyzer.Mapping{
		{ID: "R1-S1", Tier: "unit", Test: "t.ts", Name: "empty"},
		{ID: "R1-S2", Tier: "e2e", Test: "e2e/features/posts/R1-S2.feature", Name: "one"},
	}})
	if !slices.Equal(e2eIDs, []string{"R1-S2"}) {
		t.Fatalf("e2e ids = %v, want [R1-S2]", e2eIDs)
	}
}

func TestDiffCapWaiverAsksBelowTurboAndResumesAfterApprove(t *testing.T) {
	t.Parallel()
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "repo")
	prefs := project.DefaultPreferences()
	if err := project.Write(repo, cat.NewProject("bakery-blog"), prefs); err != nil {
		t.Fatal(err)
	}
	home := recordtest.New(t)
	const req, lane = "r-20261126-000000-0001", "t1"
	if _, err := home.Create(req, map[string]any{"title": "Blog", "opened_by": "person:alice"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Type: record.EvConfirmed, Detail: map[string]any{"by": "alice"}},
	} {
		if _, err := home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	plan := &analyzer.Plan{
		Approach:       "implement editor",
		EstimatedLines: 950,
		SizeWaiver:     "atomic editor rewrite",
	}

	for _, au := range []project.Autonomy{
		func() project.Autonomy {
			p := project.DefaultPreferences()
			p.Autonomy.Level = project.AutonomyReview
			return p.ResolveAutonomy("")
		}(),
		func() project.Autonomy {
			p := project.DefaultPreferences()
			p.Autonomy.Level = project.AutonomyDefault
			p.MergePolicy.Mode = "auto"
			return p.ResolveAutonomy("")
		}(),
		func() project.Autonomy {
			p := project.DefaultPreferences()
			p.Autonomy.Level = project.AutonomyAuto
			return p.ResolveAutonomy("")
		}(),
	} {
		diffCap, parked, err := resolveDiffCapGate(home, req, lane, 800, plan, au)
		if err != nil || diffCap != 0 || parked == nil || !parked.Parked ||
			len(parked.Findings) != 1 || parked.Findings[0].Rule != mergepolicy.DiffCapWaiver {
			t.Fatalf("autonomy %s: diffCap=%d parked=%+v err=%v", au.Level, diffCap, parked, err)
		}
	}
	events, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	lastMatch := events[len(events)-1]
	if lastMatch.Type != mergepolicy.EvMatch || lastMatch.Step != orchestrator.Engineer ||
		lastMatch.Detail["rule"] != mergepolicy.DiffCapWaiver ||
		lastMatch.Detail["approver"] != mergepolicy.ByAcceptor ||
		lastMatch.Detail["would_wait"] != false {
		t.Fatalf("unexpected EvMatch: %+v", lastMatch)
	}

	if _, err := home.Append(req, record.Event{
		Lane: lane, Step: orchestrator.Engineer, Type: orchestrator.EvParked,
		Detail: map[string]any{"waiting_for": parkedWaiting(home, req)},
	}); err != nil {
		t.Fatal(err)
	}

	runCLI := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		deps := Real()
		deps.DB = home.DB
		code := Main(args, &out, &errOut, deps)
		return code, out.String() + errOut.String()
	}
	if code, out := runCLI("approve", "--home", home.Dir, "--request", req, "--lane", lane, "--by", "bob"); code == 0 {
		t.Fatalf("non-acceptor should be refused: %s", out)
	}
	if code, out := runCLI("approve", "--home", home.Dir, "--request", req, "--lane", lane, "--by", "alice"); code != 0 {
		t.Fatalf("acceptor approval failed (%d): %s", code, out)
	}

	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded analyzer.Plan
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	diffCap, parked, err := resolveDiffCapGate(home, req, lane, 800, &reloaded, project.DefaultPreferences().ResolveAutonomy(""))
	if err != nil || diffCap != 0 || parked != nil {
		t.Fatalf("approved reloaded plan should lift cap without parking: diffCap=%d parked=%+v err=%v", diffCap, parked, err)
	}

	reloaded.SizeWaiver = "expanded scope"
	diffCap, parked, err = resolveDiffCapGate(home, req, lane, 800, &reloaded, project.DefaultPreferences().ResolveAutonomy(""))
	if err != nil || diffCap != 0 || parked == nil || !parked.Parked {
		t.Fatalf("modified plan should require fresh waiver approval: diffCap=%d parked=%+v err=%v", diffCap, parked, err)
	}
	if _, err := home.Append(req, record.Event{
		Lane: lane, Step: orchestrator.Engineer, Type: orchestrator.EvParked,
		Detail: map[string]any{"waiting_for": "waiver review"},
	}); err != nil {
		t.Fatal(err)
	}
	if code, out := runCLI("approve", "--home", home.Dir, "--request", req, "--lane", lane, "--by", "alice", "--send-back", "try smaller scope"); code != 0 {
		t.Fatalf("send-back failed (%d): %s", code, out)
	}
	lanes, err := parkedLanes(home, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, stillParked := lanes[lane]; stillParked {
		t.Fatalf("lane %s still parked after send-back: %v", lane, lanes)
	}
	events, err = home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Type != orchestrator.EvSendBack || last.Detail["from"] != orchestrator.Engineer ||
		last.Detail["to"] != orchestrator.Analyze || last.Detail["hash"] != "approval-"+lane {
		t.Fatalf("unexpected send-back event: %+v", last)
	}

	turboPrefs := project.DefaultPreferences()
	turboPrefs.Autonomy.Level = project.AutonomyTurbo
	diffCap, parked, err = resolveDiffCapGate(home, req, lane, 800, &reloaded, turboPrefs.ResolveAutonomy(""))
	if err != nil || diffCap != 0 || parked != nil {
		t.Fatalf("turbo should waive without parking: diffCap=%d parked=%+v err=%v", diffCap, parked, err)
	}
	events, err = home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	last = events[len(events)-1]
	if last.Type != mergepolicy.EvMatch || last.Detail["would_wait"] != true {
		t.Fatalf("turbo EvMatch should set would_wait=true, got %+v", last)
	}
}

func parkedWaiting(h record.Home, req string) string {
	events, err := h.Events(req)
	if err != nil || len(events) == 0 {
		return "a person's OK"
	}
	if why, ok := events[len(events)-1].Detail["why"].(string); ok && why != "" {
		return why
	}
	return "a person's OK"
}

func TestRecordOutcomesBestEffortWritesOutcomesAndWarnsOnError(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	req := "r-20261126-000001-0001"
	if _, err := h.Create(req, map[string]any{"brief": "auto outcomes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{Type: record.EvStepDone, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDecision(record.Decision{
		Request: req, Kind: "route", Question: "Which tasks?", Options: []string{"a", "b"}, Choice: "a", Reason: "best", By: "factory:strategist",
	}); err != nil {
		t.Fatal(err)
	}

	otherReq := "r-20261126-000000-0001"
	if _, err := h.Create(otherReq, map[string]any{"brief": "older untouched"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(otherReq, record.Event{Type: record.EvStepDone, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDecision(record.Decision{
		Request: otherReq, Kind: "route", Question: "Which tasks?", Options: []string{"a", "b"}, Choice: "a", Reason: "best", By: "factory:strategist",
	}); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	e := env{stdout: &bytes.Buffer{}, stderr: &stderr}
	if err := withRunLocks(h, req, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	recordOutcomesBestEffort(e, h, req)
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr warning: %s", stderr.String())
	}
	events, err := h.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range events {
		if ev.Type == rollup.EvOutcome && ev.Detail["kind"] == "route" && ev.Detail["value"] == rollup.Good {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected EvOutcome in request events, got %+v", events)
	}
	otherEvents, err := h.Events(otherReq)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range otherEvents {
		if ev.Type == rollup.EvOutcome {
			t.Fatalf("unrelated request %s should not be touched by scoped recording: %+v", otherReq, ev)
		}
	}

	badHome := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(badHome, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	unreachable, err := db.New(db.Config{URL: "postgres://u:p@127.0.0.1:1/x", Endpoint: "http://127.0.0.1:1/sql", Retries: -1})
	if err != nil {
		t.Fatal(err)
	}
	recordOutcomesBestEffort(e, record.Home{DB: unreachable, Dir: badHome}, req)
	if !strings.Contains(stderr.String(), "warning: could not record decision outcomes:") {
		t.Fatalf("expected stderr warning on broken home, got %q", stderr.String())
	}
}

func TestReportBugCompletesWithoutSpecGate(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("T12_HARNESS", "omp")
	t.Setenv("T12_MODEL", "anthropic/claude-sonnet-5-5")

	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "repo")
	prefs := project.DefaultPreferences()
	prefs.Roles.Judge = project.RoleModel{Harness: "claude", Model: "claude-opus-5-5", Thinking: "high"}
	if err := project.Write(repo, cat.NewProject("bakery-blog"), prefs); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "-A"},
		{"commit", "-q", "-m", "init"},
		{"branch", "staging"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	h := recordtest.New(t)
	parentReq := "r-20261127-000001-0001"
	if _, err := h.Create(parentReq, map[string]any{"title": "Blog"}); err != nil {
		t.Fatal(err)
	}

	var gateModels []string
	session := func(s omprpc.Spec) omprpc.Outcome {
		if strings.HasPrefix(s.Prompt, "<change>") {
			gateModels = append(gateModels, s.Argv[0])
			return omprpc.Outcome{Status: omprpc.StatusError, Detail: "unexpected spec gate session"}
		}
		var turn map[string]any
		if err := json.Unmarshal([]byte(`{
			"message": "The fix plan is ready.",
			"must_haves": {
				"goal": {"text": "Fix broken submit button", "quote": "Submit button does nothing"},
				"users": {"text": "Customers", "quote": "Customers"},
				"pages": {"text": "Home page", "quote": "Home page"},
				"core_journey": {"text": "Click submit", "quote": "Click submit"},
				"look": {"text": "Existing bakery style", "quote": "Existing"},
				"out_of_scope": {"text": "No redesign", "quote": "No redesign"}
			},
			"questions": [],
			"defaults_used": [],
			"change": {
				"id": "fix-submit",
				"title": "Fix submit button",
				"project": "Bakery blog",
				"why": "Customers can submit.",
				"capabilities": [{
					"name": "submit",
					"story": "As a customer, I want submit to work, so that my form is saved.",
					"type": "feature",
					"requirements": [{
						"id": "BLOG-REQ-001", "title": "Submit works", "priority": "must", "source": "said", "turn": 1,
						"text": "The blog SHALL save the form when submit is clicked.",
						"scenarios": [
							{"id": "BLOG-SC-001", "name": "Valid form", "given": ["valid input"], "when": ["click submit"], "then": ["form saved"]},
							{"id": "BLOG-SC-002", "name": "Empty input", "error": true, "given": ["empty input"], "when": ["click submit"], "then": ["error shown"]}
						]
					}]
				}],
				"glossary": [{"term": "form", "meaning": "contact form"}]
			}
		}`), &turn); err != nil {
			t.Fatal(err)
		}
		if ok, msg, _ := s.OnCall(rolecontext.ToolName, turn); !ok {
			return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1, Usage: []omprpc.ModelUsage{{Model: "fake", Input: 10, Output: 5}}}
	}

	e := env{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, Deps: Deps{AskSession: session}}
	if err := reportBug(e, h, release.Bound{Repo: repo}, parentReq, "alice", "r-20261127-000002-0001",
		"Submit button does nothing for Customers on the Home page when they Click submit. Keep Existing style and No redesign."); err != nil {
		t.Fatalf("reportBug: %v", err)
	}
	if len(gateModels) != 0 {
		t.Fatalf("gate models = %v, want 0 (blind spec gate removed)", gateModels)
	}
}
