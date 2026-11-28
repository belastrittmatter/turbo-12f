package unit

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The deep Engineer through `act` and `tdd-step`: one engineer_done call over the files the worker
// wrote into the worktree, then the same final step as a tdd run.

func deepSetup() actSetup { return actSetup{task: map[string]any{"engineer": "deep"}} }

// engineerDone writes files into the worktree, as the engineer does, and calls engineer_done.
func (a *actEnv) engineerDone(files map[string]string) res {
	for path, text := range files {
		if text == deleted {
			delete(a.w.files, path)
			continue
		}
		a.w.write(path, text)
	}
	return a.call("engineer", "engineer_done", map[string]any{"summary": actSummary, "tests": []any{"test_default"}}, nil)
}

func deepFiles() map[string]string {
	return map[string]string{"app.py": actApp2, actTestPath: actTestFile}
}

func TestADeepRunIsPreparedAtTheEngineerStepAndRecordsTheMode(t *testing.T) {
	t.Parallel()
	a := newAct(t, deepSetup())
	run := a.record()
	if run["engineer"] != "deep" || a.step() != "engineer" || a.phase() != "ready" {
		t.Errorf("engineer %v step %s phase %s, want deep at the engineer step in ready", run["engineer"], a.step(), a.phase())
	}
	if next := model.NextStep(run); next != "engineer: engineer" {
		t.Errorf("next = %q, want engineer: engineer", next)
	}
	if prepared := a.events()[0]; prepared["type"] != "prepared" || model.Obj(prepared["detail"])["engineer"] != "deep" {
		t.Errorf("first event = %v, want prepared with engineer deep", prepared)
	}
	if plain := newAct(t, actSetup{}); plain.record()["engineer"] != "tdd" || plain.step() != "analyzer" {
		t.Errorf("a task without the key is a tdd run: %v at %s", plain.record()["engineer"], plain.step())
	}
}

func TestADeepEngineerCommitsItsChangeAndFinalPinsTheCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, deepSetup())
	out := a.engineerDone(deepFiles()).ok(t).out
	if !strings.HasPrefix(out, "engineer accepted: commit ") || a.phase() != "tdd" || a.step() != "final" {
		t.Fatalf("out %q phase %s step %s, want an accepted engineer and the final step next", out, a.phase(), a.step())
	}
	if clean, _ := a.w.IsClean(); !clean || a.w.head == a.w.base {
		t.Errorf("the change was not committed: clean %v, head %s, base %s", clean, a.w.head, a.w.base)
	}
	if got := model.NextStep(a.record()); got != "tdd-step" {
		t.Errorf("next after the engineer = %q, want tdd-step", got)
	}
	a.tddStep().ok(t)
	if a.phase() != "qc" || a.step() != "done" {
		t.Fatalf("phase %s step %s after tdd-step, want qc done: tests the engineer wrote are no 'tests-touched'", a.phase(), a.step())
	}
	candidate := model.Str(model.Obj(a.record()["candidate"])["commit"])
	if candidate == "" || candidate != a.w.head {
		t.Errorf("candidate %q, head %q", candidate, a.w.head)
	}
	events := a.eventTypes()
	for _, kind := range []string{"tdd-engineer", "tdd-final"} {
		if count(events, kind) != 1 {
			t.Errorf("%s events: %d in %v", kind, count(events, kind), events)
		}
	}
	if len(a.ts.ran("unit")) == 0 {
		t.Error("final ran no unit tier")
	}
}

func TestADeepEngineerCallThatChangesNothingIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, deepSetup())
	a.engineerDone(nil).refused(t, "no file changed")
	if a.lastCheck() != "nothing-changed" || a.step() != "engineer" || a.phase() != "ready" {
		t.Errorf("check %q step %s phase %s", a.lastCheck(), a.step(), a.phase())
	}
	if n := model.Int(model.Obj(a.tddRecord()["attempts"])["engineer"]); n != 1 {
		t.Errorf("engineer attempts = %d, want 1", n)
	}
}

func TestADeepEngineerMayNotChangeFilesOutsideTouchesBeyondTests(t *testing.T) {
	t.Parallel()
	task := map[string]any{"engineer": "deep", "touches": []any{"app.py"}}
	a := newAct(t, actSetup{task: task})
	a.engineerDone(map[string]string{"app.py": actApp2, "other.py": "x = 1\n"}).refused(t, "outside the task's touches: other.py")
	if a.lastCheck() != "touches" {
		t.Errorf("check %q, want touches", a.lastCheck())
	}
	a.engineerDone(map[string]string{"other.py": deleted, actTestPath: actTestFile}).ok(t)
	if a.step() != "final" {
		t.Errorf("step %s: a test file is never outside touches", a.step())
	}
}

func TestADeepEngineerMayNotChangeProtectedPaths(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app.py": actApp1, "tests/__init__.py": "", "guards/check.py": "# QC-owned\n"}
	a := newAct(t, actSetup{files: files, task: map[string]any{"engineer": "deep"},
		profile: map[string]any{"protected_paths": []any{"guards/"}}})
	a.engineerDone(map[string]string{"app.py": actApp2, "guards/check.py": "# weakened\n"}).refused(t, "protected paths: guards/check.py")
	if a.lastCheck() != "protected" || a.step() != "engineer" {
		t.Errorf("check %q step %s", a.lastCheck(), a.step())
	}
}

func TestADeepEngineerMayNotChangeTheAgentsDir(t *testing.T) {
	t.Parallel()
	a := newAct(t, deepSetup())
	a.engineerDone(map[string]string{"app.py": actApp2, ".agents/hooks.json": "{}\n"}).refused(t, "protected paths: .agents/hooks.json")
	if a.lastCheck() != "protected" || a.step() != "engineer" {
		t.Errorf("check %q step %s", a.lastCheck(), a.step())
	}
}

func TestEngineerDoneBelongsToDeepRunsOnly(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.engineerDone(deepFiles()).refused(t, "engineer_done belongs to a run prepared with engineer")
	if a.phase() != "ready" || a.step() != "analyzer" {
		t.Errorf("phase %s step %s: a tdd run does not move", a.phase(), a.step())
	}
}

func TestAFailingFinalSendsADeepRunBackToTheEngineerWithThePlainFailure(t *testing.T) {
	t.Parallel()
	a := newAct(t, deepSetup())
	a.engineerDone(map[string]string{"app.py": actAppWrong, actTestPath: actTestFile}).ok(t)
	a.tddStep().refused(t, "tests failed")
	if a.step() != "engineer" || a.phase() != "tdd" || a.lastCheck() != "tests" {
		t.Fatalf("step %s phase %s check %q, want the engineer at tdd after a failed final", a.step(), a.phase(), a.lastCheck())
	}
	if n := model.Int(model.Obj(a.tddRecord()["attempts"])["engineer"]); n != 1 {
		t.Errorf("engineer attempts = %d, want 1", n)
	}
	if got := model.NextStep(a.record()); got != "engineer: engineer" {
		t.Errorf("next = %q", got)
	}
	_, context := a.context("engineer")
	tail := strings.Join(model.StringList(model.Obj(context["last_error"])["tail"]), "\n")
	if !strings.Contains(tail, actTestPath) {
		t.Errorf("last_error tail %q: the engineer sees the test's own path, nothing is sanitized away", tail)
	}
	a.engineerDone(map[string]string{"app.py": actApp2}).ok(t)
	a.tddStep().ok(t)
	if a.phase() != "qc" {
		t.Errorf("phase %s, want qc after the engineer fixed the code", a.phase())
	}
}

func TestTheEngineerContextCarriesTheCriteriaTiersAndTheChangedFiles(t *testing.T) {
	t.Parallel()
	a := newAct(t, deepSetup())
	prompt, context := a.context("engineer")
	if !strings.Contains(prompt, "engineer") {
		t.Errorf("prompt does not read as the engineer's: %.80q", prompt)
	}
	for _, key := range []string{"criteria", "tiers", "touches", "changed_files", "mode", "files", "last_error", "findings", "test_globs"} {
		if _, has := context[key]; !has {
			t.Errorf("context lacks %s: %v", key, context)
		}
	}
	if got := toolNames(context); !slices.Equal(got, []string{"engineer_done", "mutant_equivalent", "escalate"}) {
		t.Errorf("tools = %v, want engineer_done, mutant_equivalent and escalate", got)
	}
	if context["mode"] != "initial" || context["findings"] != nil {
		t.Errorf("mode %v findings %v, want initial with none", context["mode"], context["findings"])
	}
	a.w.write("app.py", actApp2)
	_, context = a.context("engineer")
	if changed := model.StringList(context["changed_files"]); !slices.Equal(changed, []string{"app.py"}) {
		t.Errorf("changed_files = %v, want the file written so far", changed)
	}
}

func TestADeepEngineerEscalationPausesTheRun(t *testing.T) {
	t.Parallel()
	a := newAct(t, deepSetup())
	a.call("engineer", "escalate", map[string]any{"question": "Which greeting?"}, nil).ok(t)
	if a.phase() != "paused" {
		t.Errorf("phase %s, want paused", a.phase())
	}
}
