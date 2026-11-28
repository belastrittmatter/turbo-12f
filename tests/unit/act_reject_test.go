package unit

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

func TestActRejectsMalformedOutputAsAFailedStepThatCostsAnOperation(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	badKind := actItem()
	badKind["kind"] = "whim"
	cases := []struct {
		output, want string
	}{
		{"not json", "not valid JSON"},
		{`{"tool": "merge", "args": {}}`, "unknown tool"},
		{`{"tool": "green_ready", "args": {"summary": "x"}}`, "not allowed for a analyzer role"},
		{`{"tool": "test_list_ready", "args": {"items": []}}`, "missing"},
		{toJSON(t, map[string]any{"tool": "test_list_ready", "args": map[string]any{
			"items": []any{map[string]any{"text": "t"}}, "gaps": []any{}, "directives": []any{}}}), "missing 'kind'"},
		{toJSON(t, map[string]any{"tool": "test_list_ready", "args": map[string]any{
			"items": []any{badKind}, "gaps": []any{}, "directives": []any{}}}), "kind must be one of"},
		{`{"tool": "escalate", "args": {"question": "q", "extra": 1}}`, "unexpected"},
	}
	for i, c := range cases {
		a.act(actCall{role: "analyzer", session: "sess-analyzer", output: c.output}).refused(t, c.want)
		last := a.lastEvent("worker-output-rejected")
		detail := model.Obj(last["detail"])
		if !strings.Contains(model.Str(detail["error"]), c.want) {
			t.Errorf("case %d: event error %q does not name %q", i, detail["error"], c.want)
		}
		out := model.Obj(detail["output"])
		if data, err := os.ReadFile(model.Str(out["path"])); err != nil || string(data) != c.output {
			t.Errorf("case %d: stored output %q, %v; want what the worker sent", i, data, err)
		}
		if detail["role"] != "analyzer" || detail["parsed_by"] != "raw" {
			t.Errorf("case %d: detail %v", i, detail)
		}
	}
	if a.phase() != "ready" {
		t.Errorf("phase %s", a.phase())
	}
	if n := count(a.eventTypes(), "worker-output-rejected"); n != len(cases) {
		t.Errorf("%d rejected events, want %d", n, len(cases))
	}
	if a.opsUsed() != len(cases) {
		t.Errorf("ops_used %d, want %d", a.opsUsed(), len(cases))
	}
	if n := count(a.eventTypes(), "worker-output"); n != 0 {
		t.Errorf("%d worker-output events for output that was rejected", n)
	}
	if bound := model.Obj(a.record()["roles"]); len(bound) != 0 {
		t.Errorf("a rejected output bound a session: %v", bound)
	}
}

func TestActEvidenceNameFollowsTheEventSequence(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	before := len(a.events())
	a.act(actCall{role: "analyzer", session: "s", output: "not json"}).refused(t, "not valid JSON")
	a.act(actCall{role: "analyzer", session: "s", output: "still not json"}).refused(t, "not valid JSON")
	var names []string
	for _, e := range a.events() {
		if e["type"] == "worker-output-rejected" {
			names = append(names, model.Str(model.Obj(model.Obj(e["detail"])["output"])["name"]))
		}
	}
	want := []string{fmt.Sprintf("worker-output-%d.json", before+1), fmt.Sprintf("worker-output-%d.json", before+2)}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("evidence names %v, want %v", names, want)
	}
}

func TestActStopsAtTheOperationBudget(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"op_limit": 2}})
	bad := actCall{role: "analyzer", session: "s", output: "not json"}
	a.act(bad).refused(t, "not valid JSON")
	a.act(bad).refused(t, "not valid JSON")
	events := len(a.events())
	a.act(bad).refused(t, "operation budget exhausted")
	if a.opsUsed() != 2 {
		t.Errorf("ops_used %d, want 2", a.opsUsed())
	}
	if len(a.events()) != events {
		t.Error("a refused call at the budget wrote an event or evidence")
	}
	a.tddStep().refused(t, "operation budget exhausted")
}

func TestActRefusesWhileThePhaseTakesNoWorkerOutput(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"paused", "stopped", "local-verified"} {
		a := newAct(t, actSetup{})
		a.analyze().ok(t)
		a.setPhase(actTaskID, phase)
		events, ops := len(a.events()), a.opsUsed()
		a.redOK().refused(t, "run is "+phase+"; no worker output is accepted")
		if len(a.events()) != events || a.opsUsed() != ops {
			t.Errorf("%s: the refused call was recorded or cost an operation", phase)
		}
		if a.step() != "red" {
			t.Errorf("%s: tdd step %s", phase, a.step())
		}
	}
}

func TestActEnforcesSessionSeparation(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.act(actCall{role: "red", session: "sess-analyzer", output: `{"tool": "no_cheat_left", "args": {"reason": "x"}}`}).
		refused(t, "already bound to the analyzer role")
	if got := count(a.eventTypes(), "worker-output-rejected"); got != 1 {
		t.Errorf("%d rejected events, want 1", got)
	}
	a.redOK().ok(t)
	a.greenOK().ok(t)
	a.act(actCall{role: "refactor", session: "sess-green", output: `{"tool": "refactor_done", "args": {"summary": "x", "changed": false}}`, patch: new("")}).
		refused(t, "already bound to the green role")
	if a.step() != "refactor" {
		t.Errorf("tdd step %s: a session clash must not move the loop", a.step())
	}
	a.refactor(nil).ok(t)
	a.noCheat().ok(t)
	a.tddStep().ok(t)
	roles := model.Obj(a.record()["roles"])
	for role, session := range map[string]string{"analyzer": "sess-analyzer", "red": "sess-red", "green": "sess-green", "refactor": "sess-refactor"} {
		if got := model.Str(model.Obj(roles[role])["session"]); got != session {
			t.Errorf("role %s is bound to %q, want %q", role, got, session)
		}
	}
}

func TestActRefusesARoleTheRunDoesNotHaveWithoutRecordingIt(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	events, ops := len(a.events()), a.opsUsed()
	want := "role 'ux-copy' is not in this run"
	a.act(actCall{role: "ux-copy", session: "sess-ux", output: `{"tool": "escalate", "args": {"question": "q"}}`}).refused(t, want)
	a.t12(a.base("context", "--role", "ux-copy", "--phase", "review")...).refused(t, want)
	a.t12(a.base("tool-schema", "--role", "ux-copy")...).refused(t, want)
	for _, gone := range []string{"builder", "qa", "test-writer", "security"} {
		a.act(actCall{role: gone, session: "s", output: "{}"}).refused(t, fmt.Sprintf("role '%s' is not in this run", gone))
	}
	if len(a.events()) != events || a.opsUsed() != ops || count(a.eventTypes(), "worker-output-rejected") != 0 {
		t.Errorf("a role the run does not have was recorded: events %v, ops %d", a.eventTypes(), a.opsUsed())
	}
}

func TestActPatchFlagBelongsToGreenAndRefactorOnly(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	listing := toJSON(t, map[string]any{"tool": "test_list_ready", "args": map[string]any{
		"items": []any{actItem()}, "gaps": []any{}, "directives": []any{}}})
	a.act(actCall{role: "analyzer", session: "sess-analyzer", output: listing, patch: new("")}).refused(t, "--patch applies only to")
	if a.phase() != "ready" {
		t.Errorf("phase %s", a.phase())
	}
	a.analyze().ok(t)
	a.redOK().ok(t)
	green := `{"tool": "green_ready", "args": {"summary": "x"}}`
	a.act(actCall{role: "green", session: "sess-green", output: green}).refused(t, "needs --patch")
	a.act(actCall{role: "green", session: "sess-green", output: green, patch: new("")}).refused(t, "no patch")
	// the first two are rejected outputs; an empty patch is the engine's refusal, which is not
	if n := count(a.eventTypes(), "worker-output-rejected"); n != 2 {
		t.Errorf("%d rejected events, want 2 (%v)", n, a.eventTypes())
	}
	if a.lastCheck() != "empty-patch" || a.step() != "green" {
		t.Errorf("last check %q, step %s", a.lastCheck(), a.step())
	}
	a.act(actCall{role: "green", session: "sess-green", output: green, patch: new("=== app.py\n" + string([]byte{0xff, 0xfe}))}).
		refused(t, "not valid UTF-8")
	a.act(actCall{role: "green", session: "sess-green", output: green, extra: []string{"--patch", "/nonexistent/x.patch"}}).
		refused(t, "cannot read --patch /nonexistent/x.patch")
}

func TestActRefusesAMissingInputFileBeforeRecordingAnything(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	events := len(a.events())
	r := a.t12(a.base("act", "--role", "analyzer", "--session", "s", "--input", a.home+"/no-such-output.json")...)
	if r.code != 1 || !strings.Contains(r.err, "no-such-output.json") {
		t.Errorf("exit %d, stderr %q", r.code, r.err)
	}
	if len(a.events()) != events || a.opsUsed() != 0 {
		t.Error("a missing input file was recorded or cost an operation")
	}
}

func TestActBlocksTheLaneWhenRequiredProbesHaveNotPassed(t *testing.T) {
	t.Parallel()
	for name, probes := range map[string][]any{
		"none recorded":    {},
		"one failed":       {map[string]any{"name": "outside-write", "passed": false}},
		"a failed second":  {map[string]any{"name": "a", "passed": true}, map[string]any{"name": "b", "passed": false}},
		"passed, one lost": {map[string]any{"name": "a", "passed": true}, map[string]any{"name": "b"}},
	} {
		a := newAct(t, actSetup{task: map[string]any{"require_probes": true}})
		run := a.record()
		run["probes"] = probes
		if err := model.SaveRun(a.home, run); err != nil {
			t.Fatal(err)
		}
		a.analyze().refused(t, "safety probes have not passed")
		if a.phase() != "ready" || a.step() != "analyzer" || len(a.tddRecord()["items"].([]any)) != 0 {
			t.Errorf("%s: the loop moved: phase %s step %s", name, a.phase(), a.step())
		}
		a.tddStep().refused(t, "safety probes have not passed")
		// the output was valid, so it is on record as a worker output, not as a rejected one
		if n := count(a.eventTypes(), "worker-output"); n != 1 || count(a.eventTypes(), "worker-output-rejected") != 0 {
			t.Errorf("%s: events %v", name, a.eventTypes())
		}
	}
}

func TestActAllowsTheLaneOnceTheRequiredProbesPassed(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"require_probes": true}})
	run := a.record()
	run["probes"] = []any{map[string]any{"name": "outside-write", "passed": true}, map[string]any{"name": "credential", "passed": true}}
	if err := model.SaveRun(a.home, run); err != nil {
		t.Fatal(err)
	}
	a.analyze().ok(t)
}

func TestActRefusesAWorktreeThatIsNotTheRunsBranch(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.ag.worktrees[a.worktree] = "task/other"
	a.analyze().refused(t, "worktree is on 'task/other', expected 'task/demo-1'")
	delete(a.ag.repos, a.worktree)
	a.tddStep().refused(t, "worktree missing or not a git repo: "+a.worktree)
}

func TestActAndTddStepHoldTheRunLockWhileTheTiersRun(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	locked := 0
	a.ts.tests = func(files map[string]string, tier string, argv []string) tdd.Outcome {
		if err := tryRunLock(a.home); err == nil {
			t.Error("the run lock was free while a tier ran")
		} else {
			locked++
		}
		return pyTests(files, tier, argv)
	}
	a.toFinal()
	a.tddStep().ok(t)
	if locked != 3 {
		t.Errorf("%d tier runs were seen under the lock, want 3 (red, green, final)", locked)
	}
	if err := tryRunLock(a.home); err != nil {
		t.Errorf("the lock is still held after the command: %v", err)
	}
}
