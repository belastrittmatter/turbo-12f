package strategist_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestShouldPlanSkipsTrivialSingleCapabilityChanges(t *testing.T) {
	t.Parallel()
	if strategist.ShouldPlan(spec.Change{}) {
		t.Fatal("empty change must not run planner")
	}
	small := spec.Change{Capabilities: []spec.Capability{
		capability("posts", "feature", nil, "R1", "R2"),
		capability("quality", "", nil, "Q1", "Q2", "Q3"),
	}}
	if strategist.ShouldPlan(small) {
		t.Fatal("single 2-req non-quality capability should use script routing")
	}
	bigSingle := spec.Change{Capabilities: []spec.Capability{
		capability("posts", "feature", nil, "R1", "R2", "R3"),
		capability("quality", "", nil, "Q1"),
	}}
	if !strategist.ShouldPlan(bigSingle) {
		t.Fatal("single capability with 3+ requirements should run planner")
	}
	multi := spec.Change{Capabilities: []spec.Capability{
		capability("layout", "feature", nil, "L1"),
		capability("posts", "feature", nil, "R1"),
	}}
	if !strategist.ShouldPlan(multi) {
		t.Fatal("multi-capability change should run planner")
	}
}

func TestParallelContextNamesSiblingsDownstreamAndNotes(t *testing.T) {
	t.Parallel()
	solo := []strategist.Task{{ID: "t1", Title: "feature: posts"}}
	if got := strategist.ParallelContext(solo, solo[0]); got != "" {
		t.Fatalf("expected empty context for solo lane, got %q", got)
	}

	tasks := []strategist.Task{
		{ID: "t1", Title: "feature: layout", Notes: "Own src/Layout.tsx and routes"},
		{ID: "t1-1", Parent: "t1", Title: "nav"},
		{ID: "t2", Title: "feature: today", DependsOn: []string{"t1"}, Notes: "Own src/pages/Today.tsx"},
		{ID: "t3", Title: "feature: settings", DependsOn: []string{"t1"}},
		{ID: "t4", Title: "feature: quality", Capabilities: []string{"quality"}, DependsOn: []string{"t2", "t3"}},
	}
	parentCtx := strategist.ParallelContext(tasks, tasks[0])
	if !strings.Contains(parentCtx, "Own src/Layout.tsx") || !strings.Contains(parentCtx, "Waiting on this lane: t2 (feature: today), t3 (feature: settings)") {
		t.Fatalf("parent context:\n%s", parentCtx)
	}
	todayCtx := strategist.ParallelContext(tasks, tasks[2])
	if !strings.Contains(todayCtx, "Strategist notes: Own src/pages/Today.tsx") ||
		!strings.Contains(todayCtx, "Running in parallel with: t3 (feature: settings)") ||
		strings.Contains(todayCtx, "t1 (") || strings.Contains(todayCtx, "t4 (") || strings.Contains(todayCtx, "t1-1") {
		t.Fatalf("today context:\n%s", todayCtx)
	}
	childCtx := strategist.ParallelContext(tasks, tasks[1])
	if strings.Contains(childCtx, "Running in parallel") || !strings.Contains(childCtx, "Waiting on this lane: t2 (feature: today), t3 (feature: settings)") {
		t.Fatalf("downstream t2/t3 depending on split parent t1 must appear as Waiting on this lane, not Running in parallel:\n%s", childCtx)
	}
	diamond := []strategist.Task{
		{ID: "t1", Title: "core"},
		{ID: "t2", Title: "mid", DependsOn: []string{"t1"}},
		{ID: "t3", Title: "leaf", DependsOn: []string{"t2"}},
	}
	if got := strategist.ParallelContext(diamond, diamond[0]); !strings.Contains(got, "Waiting on this lane: t2 (mid).") || strings.Contains(got, "Running in parallel") || strings.Contains(got, "t3") {
		t.Fatalf("expected single downstream waiter and excluded transitive dependent:\n%s", got)
	}
}

func TestRouteSelectsScriptOrFallbackWithWarnings(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	req := "r-20261124-000000-0002"
	if _, err := h.Create(req, map[string]any{"title": "Small"}); err != nil {
		t.Fatal(err)
	}
	small := spec.Change{Capabilities: []spec.Capability{
		capability("posts", "feature", nil, "P-1"),
	}}
	tasks, planned, warn, err := strategist.Route(strategist.RouteInput{
		Home: h, Request: req, Change: small,
	})
	if err != nil || planned || warn != "" || len(tasks) != 1 {
		t.Fatalf("small Route got tasks=%+v planned=%v warn=%q err=%v", tasks, planned, warn, err)
	}

	req2 := "r-20261124-000000-0003"
	if _, err := h.Create(req2, map[string]any{"title": "Fallback"}); err != nil {
		t.Fatal(err)
	}
	multi := spec.Change{Capabilities: []spec.Capability{
		capability("a", "feature", nil, "A-1"),
		capability("b", "feature", nil, "B-1"),
	}}
	tasks2, planned2, warn2, err2 := strategist.Route(strategist.RouteInput{
		Home: h, Request: req2, Repo: t.TempDir(), Staging: "staging", Change: multi,
	})
	if err2 != nil || planned2 || !strings.Contains(warn2, "strategist planner skipped") || len(tasks2) != 2 {
		t.Fatalf("fallback Route got tasks=%+v planned=%v warn=%q err=%v", tasks2, planned2, warn2, err2)
	}
}

func TestPlanAgentValidatesPartitionCyclesAndRecordsRoute(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	req := "r-20261124-000000-0001"
	if _, err := h.Create(req, map[string]any{"title": "SproutDo"}); err != nil {
		t.Fatal(err)
	}

	bugCap := capability("crash", "bug", nil, "BUG-1")
	bugCap.Severity = "sev-1"
	change := spec.Change{
		ID: "sproutdo", Title: "SproutDo", Design: "Shared App shell + two tabs",
		Capabilities: []spec.Capability{
			capability("today", "feature", nil, "TOD-1"),
			capability("settings", "feature", nil, "SET-1"),
			bugCap,
			capability("quality", "", nil, "Q-1"),
		},
	}

	mkTask := func(id, title, typ string, crits, deps []string, notes string) map[string]any {
		rawCrits := make([]any, len(crits))
		for i, c := range crits {
			rawCrits[i] = c
		}
		rawDeps := make([]any, len(deps))
		for i, d := range deps {
			rawDeps[i] = d
		}
		return map[string]any{
			"id": id, "title": title, "type": typ, "criteria": rawCrits, "depends_on": rawDeps, "notes": notes,
		}
	}

	invalidPlans := []struct {
		name string
		want string
		args map[string]any
	}{
		{
			name: "missing criterion",
			want: "missing",
			args: map[string]any{"reason": "r", "tasks": []any{
				mkTask("t", "today", "feature", []string{"TOD-1", "TOD-1-S"}, nil, ""),
			}},
		},
		{
			name: "duplicate criterion",
			want: "multiple tasks",
			args: map[string]any{"reason": "r", "tasks": []any{
				mkTask("a", "today", "feature", []string{"TOD-1", "TOD-1-S"}, nil, ""),
				mkTask("b", "settings", "feature", []string{"TOD-1", "SET-1", "SET-1-S", "BUG-1", "BUG-1-S", "Q-1", "Q-1-S"}, nil, ""),
			}},
		},
		{
			name: "split requirement and scenario",
			want: "same task",
			args: map[string]any{"reason": "r", "tasks": []any{
				mkTask("a", "today", "feature", []string{"TOD-1"}, nil, ""),
				mkTask("b", "today-s", "feature", []string{"TOD-1-S", "SET-1", "SET-1-S"}, nil, ""),
				mkTask("c", "bug", "bug", []string{"BUG-1", "BUG-1-S"}, nil, ""),
				mkTask("q", "quality", "feature", []string{"Q-1", "Q-1-S"}, nil, ""),
			}},
		},
		{
			name: "mix bug with feature",
			want: "bug capability",
			args: map[string]any{"reason": "r", "tasks": []any{
				mkTask("a", "mixed", "feature", []string{"TOD-1", "TOD-1-S", "BUG-1", "BUG-1-S"}, nil, ""),
				mkTask("b", "settings", "feature", []string{"SET-1", "SET-1-S"}, nil, ""),
				mkTask("q", "quality", "feature", []string{"Q-1", "Q-1-S"}, nil, ""),
			}},
		},
		{
			name: "bug type on non-bug",
			want: "no bug capability",
			args: map[string]any{"reason": "r", "tasks": []any{
				mkTask("a", "today", "bug", []string{"TOD-1", "TOD-1-S"}, nil, ""),
				mkTask("b", "settings", "feature", []string{"SET-1", "SET-1-S"}, nil, ""),
				mkTask("c", "crash", "bug", []string{"BUG-1", "BUG-1-S"}, nil, ""),
				mkTask("q", "quality", "feature", []string{"Q-1", "Q-1-S"}, nil, ""),
			}},
		},
		{
			name: "depend on quality",
			want: "quality task",
			args: map[string]any{"reason": "r", "tasks": []any{
				mkTask("a", "today", "feature", []string{"TOD-1", "TOD-1-S"}, []string{"q"}, ""),
				mkTask("b", "settings", "feature", []string{"SET-1", "SET-1-S"}, nil, ""),
				mkTask("c", "bug", "bug", []string{"BUG-1", "BUG-1-S"}, nil, ""),
				mkTask("q", "quality", "feature", []string{"Q-1", "Q-1-S"}, nil, ""),
			}},
		},
		{
			name: "cycle",
			want: "cycle",
			args: map[string]any{"reason": "r", "tasks": []any{
				mkTask("a", "today", "feature", []string{"TOD-1", "TOD-1-S"}, []string{"b"}, ""),
				mkTask("b", "settings", "feature", []string{"SET-1", "SET-1-S"}, []string{"a"}, ""),
				mkTask("c", "bug", "bug", []string{"BUG-1", "BUG-1-S"}, nil, ""),
				mkTask("q", "quality", "feature", []string{"Q-1", "Q-1-S"}, nil, ""),
			}},
		},
	}

	validPlan := map[string]any{
		"reason": "Run settings, today, and crash in parallel after foundation.",
		"tasks": []any{
			mkTask("q", "Quality guards", "feature", []string{"Q-1", "Q-1-S"}, nil, "Verify budgets last"),
			mkTask("set", "Settings page", "feature", []string{"SET-1", "SET-1-S"}, []string{"tod"}, "Own src/Settings.tsx"),
			mkTask("tod", "Today core", "feature", []string{"TOD-1", "TOD-1-S"}, nil, "Own src/Today.tsx and shared shell"),
			mkTask("fix", "Crash bug", "bug", []string{"BUG-1", "BUG-1-S"}, nil, "Fix null guard in parser"),
		},
	}

	var capturedPrompt string
	session := func(s omprpc.Spec) omprpc.Outcome {
		capturedPrompt = s.Prompt
		for _, bad := range invalidPlans {
			if ok, msg, _ := s.OnCall(strategist.PlanTool, bad.args); ok || !strings.Contains(msg, bad.want) {
				t.Errorf("%s: got ok=%v msg=%q, want failure containing %q", bad.name, ok, msg, bad.want)
			}
		}
		if ok, msg, _ := s.OnCall(strategist.PlanTool, validPlan); !ok {
			t.Fatalf("valid plan rejected: %s", msg)
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}

	tasks, err := strategist.Plan(strategist.PlanInput{
		Home: h, Request: req, Worktree: t.TempDir(), Change: change, DiffCapLines: 800, AgentSlots: 4,
		Agent: readonlysession.Options{Harness: "omp", Session: session},
	})
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if !strings.Contains(capturedPrompt, `"diff_cap_lines":800`) || !strings.Contains(capturedPrompt, `"agent_slots":4`) {
		t.Fatalf("missing context metadata in prompt:\n%s", capturedPrompt)
	}
	if len(tasks) != 4 {
		t.Fatalf("got %d tasks, want 4: %+v", len(tasks), tasks)
	}
	if tasks[0].ID != "t1" || tasks[0].Title != "Today core" || tasks[0].Notes != "Own src/Today.tsx and shared shell" ||
		tasks[1].ID != "t2" || tasks[1].Title != "Crash bug" || tasks[1].Type != "bug" || tasks[1].Severity != "sev-1" ||
		tasks[2].ID != "t3" || tasks[2].Title != "Settings page" || !slices.Equal(tasks[2].DependsOn, []string{"t1"}) ||
		tasks[3].ID != "t4" || !slices.Equal(tasks[3].Capabilities, []string{"quality"}) || !slices.Equal(tasks[3].DependsOn, []string{"t3", "t2"}) {
		t.Fatalf("unexpected planned tasks: %+v", tasks)
	}
	ds, err := h.Decisions(req)
	if err != nil || len(ds) != 1 || ds[0].Kind != "route" || !strings.Contains(ds[0].Reason, "parallel") {
		t.Fatalf("decisions=%+v err=%v", ds, err)
	}
	reps, err := h.Reports(req)
	if err != nil || len(reps) != 1 || reps[0].Role != strategist.Role || reps[0].Step != strategist.Step || reps[0].Verdict != record.Pass {
		t.Fatalf("reports=%+v err=%v", reps, err)
	}
}
