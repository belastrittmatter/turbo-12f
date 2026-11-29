package unit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func TestActDrivesARunFromWorkerOutputsToTheCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	steps := func(want string) {
		t.Helper()
		if got := a.step(); got != want {
			t.Fatalf("tdd step %s, want %s", got, want)
		}
	}
	a.analyze().ok(t)
	if a.phase() != "tdd" {
		t.Fatalf("phase %s after the analyzer", a.phase())
	}
	steps("red")
	a.redOK().ok(t)
	steps("green")
	a.greenOK().ok(t)
	steps("refactor")
	a.refactor(nil).ok(t)
	steps("red")
	a.noCheat().ok(t)
	steps("final")
	out := a.tddStep().ok(t).out
	if a.phase() != "qc" || a.step() != "done" {
		t.Fatalf("phase %s step %s after tdd-step", a.phase(), a.step())
	}
	if !strings.HasPrefix(out, "final: candidate ") || !strings.Contains(out, " pinned after 1 cycles") {
		t.Errorf("tdd-step printed %q", out)
	}
	events := a.eventTypes()
	if count(events, "worker-output") != 5 {
		t.Errorf("worker-output events: %v", events)
	}
	for _, kind := range []string{"tdd-list", "tdd-red", "tdd-green", "tdd-refactor", "tdd-no-cheat", "tdd-final"} {
		if count(events, kind) != 1 {
			t.Errorf("%s events: %d in %v", kind, count(events, kind), events)
		}
	}
	candidate := model.Str(model.Obj(a.record()["candidate"])["commit"])
	if candidate == "" || candidate != a.w.head {
		t.Errorf("candidate %q, worktree head %q", candidate, a.w.head)
	}
	if code, out, _ := t12deps(a.live(), "verify", "--home", a.home, "--task-id", actTaskID); code != 0 || out != verifyAllPass {
		t.Errorf("verify: %d %q", code, out)
	}
}

func TestActPrintsWhatTheStepDecidedAndNothingElse(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	if out := a.analyze().ok(t).out; out != "test list ready: 1 items, 0 gaps, 0 directives; next step red\n" {
		t.Errorf("analyzer: %q", out)
	}
	if out := a.redOK().ok(t).out; !strings.HasPrefix(out, "red verified for T1: commit ") {
		t.Errorf("red: %q", out)
	}
	if out := a.greenOK().ok(t).out; !strings.HasPrefix(out, "green accepted: commit ") {
		t.Errorf("green: %q", out)
	}
	if out := a.refactor(nil).ok(t).out; out != "refactor accepted (no changes); next red\n" {
		t.Errorf("refactor: %q", out)
	}
	if out := a.noCheat().ok(t).out; out != "no cheat left: the final run is next\n" {
		t.Errorf("no_cheat_left: %q", out)
	}
}

func TestActRecordsEveryOutputAsEvidenceNamedBySequence(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	greenPatch := patchOf(map[string]string{"app.py": actApp2})
	a.greenOK().ok(t)
	events := a.events()
	for i, e := range events {
		if e["type"] != "worker-output" {
			continue
		}
		out := model.Obj(model.Obj(e["detail"])["output"])
		want := fmt.Sprintf("worker-output-%d.json", i+1)
		if out["name"] != want {
			t.Errorf("event %d: output evidence %v, want %s", i+1, out["name"], want)
		}
		if err := evidence.VerifyRef(a.h, actTaskID, out); err != nil {
			t.Errorf("event %d: %v", i+1, err)
		}
		detail := model.Obj(e["detail"])
		if detail["parsed_by"] != "raw" || detail["role"] == nil || detail["tool"] == nil {
			t.Errorf("event %d detail: %v", i+1, detail)
		}
	}
	green := a.lastEvent("worker-output")
	patch := model.Obj(model.Obj(green["detail"])["patch"])
	if !strings.HasPrefix(model.Str(patch["name"]), "worker-patch-") || !strings.HasSuffix(model.Str(patch["name"]), ".patch") {
		t.Fatalf("green patch evidence: %v", patch)
	}
	if data, err := evidence.Read(a.h, actTaskID, patch); err != nil || string(data) != greenPatch {
		t.Errorf("stored patch %q, %v; want the patch the worker sent", data, err)
	}
}

func TestTheAnalyzerMustCoverEveryCriterion(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	item := actItem()
	item["criteria"] = []any{0}
	a.analyze(item).refused(t, "[1]")
	if a.phase() != "ready" || a.lastCheck() != "criteria-coverage" || a.step() != "analyzer" {
		t.Errorf("phase %s check %q step %s", a.phase(), a.lastCheck(), a.step())
	}
	if got := model.Int(model.Obj(a.tddRecord()["attempts"])["analyzer"]); got != 1 {
		t.Errorf("analyzer attempts %d, want 1", got)
	}
	if event := model.Obj(a.lastEvent("tdd-list-failed")["detail"]); event["check"] != "criteria-coverage" {
		t.Errorf("tdd-list-failed %v", event)
	}
}

func TestTheAnalyzerListIsRefusedWhenItsUnitItemsWouldPassTheSuiteBudget(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.ts.seconds["unit"] = 9.95
	a.analyze().ok(t)
	a.redOK().ok(t)
	// the unit tier now measures 9.95 s: one more unit item would pass the 10 s limit
	run := a.record()
	record := model.Obj(run["tdd"])
	record["step"], record["mode"] = "analyzer", "review-fix"
	run["phase"] = "tdd"
	if err := model.SaveRun(a.h, run); err != nil {
		t.Fatal(err)
	}
	a.call("analyzer", "test_list_ready", map[string]any{"items": []any{actItem()}, "gaps": []any{}, "directives": []any{"F1: x"}}, nil).
		refused(t, "9.9s")
	if a.lastCheck() != "suite-budget" {
		t.Errorf("check %q", a.lastCheck())
	}
	if _, ctx := a.context("analyzer"); fmt.Sprint(ctx["tdd_suite_s"]) != "9.95" {
		t.Errorf("tdd_suite_s %v", ctx["tdd_suite_s"])
	}
}

func TestTheAnalyzerListOfTwoUnitsFansOutIntoLanes(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	first, second := actItem(), actItem()
	first["unit"], second["unit"] = "u1", "u2"
	units := []any{
		map[string]any{"id": "u1", "owns": []any{"a.py"}, "tests": []any{"tests/a"}, "after": []any{}, "needed": "x"},
		map[string]any{"id": "u2", "owns": []any{"b.py"}, "tests": []any{"tests/b"}, "after": []any{}, "needed": "y"},
	}
	a.call("analyzer", "test_list_ready", map[string]any{"items": []any{first, second}, "gaps": []any{}, "directives": []any{}, "units": units}, nil).
		ok(t)
	if a.phase() != "tdd" || model.Str(a.tddRecord()["step"]) != "lanes" {
		t.Errorf("phase %s, step %v", a.phase(), a.tddRecord()["step"])
	}
}
