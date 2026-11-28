package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// redRefused calls red and wants exit 1 with the check recorded and the run still in the tdd phase.
func (a *actEnv) redRefused(check, want string, testFile, text string, line int) {
	a.t.Helper()
	a.red(testFile, text, line).refused(a.t, want)
	if a.lastCheck() != check {
		a.t.Errorf("last_error.check %q, want %q", a.lastCheck(), check)
	}
	if a.phase() != "tdd" || a.step() != "red" {
		a.t.Errorf("phase %s step %s after a refused red", a.phase(), a.step())
	}
}

func TestRedCannotPassAPassingTest(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	passing := strings.NewReplacer(`"Hello, Ana!"`, `"Hello!"`, `"Hello, world!"`, `"Hello!"`).Replace(actTestFile)
	a.redRefused("red-tautology", "tautology", actTestPath, passing, actLastLine)
	if a.w.head != strings.Repeat("a", 40) {
		t.Error("a refused red moved the branch")
	}
}

func TestRedRefusesAnErrorInTheTestBodyAsNotARedFailure(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	source := "import unittest\nimport app\nclass T(unittest.TestCase):\n    def test_x(self):\n        app.does_not_exist_yet()\n"
	a.redRefused("red-assertion", "assertion_pattern", actTestPath, source, 5)
}

func TestRedRefusesASetupErrorAsNotARedFailure(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	source := "import unittest\nclass T(unittest.TestCase):\n    def setUp(self):\n        raise RuntimeError('fixture broke')\n" +
		"    def test_x(self):\n        self.assertTrue(True)\n"
	a.redRefused("red-assertion", "assertion_pattern", actTestPath, source, 6)
}

func TestRedThatFailsInSetupInsteadOfAtTheAssertionAsksForAStub(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	for _, exc := range []string{"FileNotFoundError('adapters/new.py')", "ImportError('no module new')"} {
		source := "import unittest\nclass T(unittest.TestCase):\n    def setUp(self):\n        raise " + exc + "\n" +
			"    def test_x(self):\n        self.assertTrue(True)\n"
		r := a.red(actTestPath, source, 6).refused(t, "assertion_pattern")
		if !strings.Contains(r.err, "smallest stub") {
			t.Errorf("%s: stderr %q does not ask for the smallest stub", exc, r.err)
		}
		if a.lastCheck() != "red-assertion" {
			t.Errorf("%s: check %q", exc, a.lastCheck())
		}
	}
}

func TestRedMustFailAtTheNamedLastAssertion(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	r := a.red(actTestPath, actTestFile, 3).refused(t, "test_greet.py:3")
	if a.lastCheck() != "red-location" || !strings.HasPrefix(r.err, "error: refusing red: ") {
		t.Errorf("check %q, stderr %q", a.lastCheck(), r.err)
	}
}

func TestRedRefusedCostsAnOperation(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.red(actTestPath, actTestFile, 3).refused(t, "test_greet.py:3")
	if a.opsUsed() != 2 {
		t.Errorf("ops_used %d, want 2: one for the list, one for the refused red", a.opsUsed())
	}
	if got := model.Int(model.Obj(a.tddRecord()["attempts"])["red"]); got != 1 {
		t.Errorf("red attempts %d, want 1", got)
	}
	failed := model.Obj(a.lastEvent("red-failed")["detail"])
	if failed["check"] != "red-location" || failed["step"] != "red" || failed["item"] != "T1" {
		t.Errorf("red-failed detail %v", failed)
	}
	if !strings.Contains(model.Str(failed["output"]), "AssertionError") {
		t.Errorf("the refusal kept no output: %v", failed["output"])
	}
}

func TestRedRefusesToEditAnExistingTest(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.w.write("tests/__init__.py", "# edited\n")
	a.redRefused("red-existing-test", "red only creates test files", actTestPath, actTestFile, actLastLine)
}

func TestRedAcceptsATestInANewDirectory(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.w.write("tests/unit/__init__.py", "")
	a.red("tests/unit/test_greet.py", actTestFile, actLastLine).ok(t)
	if a.step() != "green" {
		t.Errorf("tdd step %s", a.step())
	}
	created := model.StringList(a.tddRecord()["created_tests"])
	if strings.Join(created, ",") != "tests/unit/__init__.py,tests/unit/test_greet.py" {
		t.Errorf("created_tests %v", created)
	}
}

func TestRedAcceptsATestOutsideTouches(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"touches": []any{"app.py"}}})
	a.analyze().ok(t)
	a.redOK().ok(t)
}

func TestGreenRefusesChangesOutsideTouchesAndAcceptsThemInside(t *testing.T) {
	t.Parallel()
	narrow := newAct(t, actSetup{task: map[string]any{"touches": []any{"tests"}}})
	narrow.analyze().ok(t)
	narrow.redOK().ok(t)
	narrow.greenOK().refused(t, "outside the task's touches: app.py")
	if narrow.lastCheck() != "touches" {
		t.Errorf("check %q", narrow.lastCheck())
	}
	wide := newAct(t, actSetup{task: map[string]any{"touches": []any{"app.py", "tests"}}})
	wide.toFinal()
	wide.tddStep().ok(t)
	if wide.phase() != "qc" {
		t.Errorf("phase %s", wide.phase())
	}
}

func TestFailedGreenRollsBackAndCountsAnAttempt(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	red := a.w.head
	a.green(map[string]string{"app.py": actAppWrong}).refused(t, "tests failed")
	if clean, _ := a.w.IsClean(); !clean || a.w.head != red {
		t.Errorf("the worktree was not rolled back: clean %v, head %s, red %s", clean, a.w.head, red)
	}
	if got := model.Int(model.Obj(a.tddRecord()["attempts"])["green"]); got != 1 {
		t.Errorf("green attempts %d, want 1", got)
	}
	if a.step() != "green" || a.lastCheck() != "tests" {
		t.Errorf("step %s check %q", a.step(), a.lastCheck())
	}
	if event := model.Obj(a.lastEvent("tdd-green-failed")["detail"]); event["check"] != "tests" || event["attempt"] == nil {
		t.Errorf("tdd-green-failed detail %v", event)
	}
}

func TestGreenPausesTheRunAtTheAttemptLimit(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	wrong := map[string]string{"app.py": actAppWrong}
	for range 3 {
		a.green(wrong).refused(t, "tests failed")
	}
	r := a.green(wrong).ok(t)
	if !strings.HasPrefix(r.out, "paused: green was refused 4 times (last check: tests); the attempt limit is 3.") {
		t.Errorf("stdout %q", r.out)
	}
	if a.phase() != "paused" {
		t.Errorf("phase %s", a.phase())
	}
	esc := model.Obj(model.List(a.record()["escalations"])[0])
	if esc["kind"] != "attempt-limit" || esc["answer"] != nil {
		t.Errorf("escalation %v", esc)
	}
	a.greenOK().refused(t, "run is paused; no worker output is accepted")
}

func TestGreenPatchThatTouchesATestIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	red := a.w.head
	a.green(map[string]string{"app.py": actApp2, actTestPath: actTestFile + "# edited\n"}).refused(t, "must not touch tests")
	if clean, _ := a.w.IsClean(); !clean || a.w.head != red {
		t.Errorf("the worktree was not rolled back: clean %v", clean)
	}
	if a.lastCheck() != "tests-touched" {
		t.Errorf("check %q", a.lastCheck())
	}
}

func TestGreenMayNotAddToTheAgentsDir(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.green(map[string]string{"app.py": actApp2, ".agents/mcp_config.json": "{}\n"}).refused(t, ".agents/mcp_config.json")
	if a.lastCheck() != "protected" || a.phase() != "tdd" {
		t.Errorf("check %q phase %s", a.lastCheck(), a.phase())
	}
}

func TestMovingAProtectedFileOutIsRefused(t *testing.T) {
	t.Parallel()
	files := map[string]string{"app.py": actApp1, "tests/__init__.py": "", "guards/check.py": "# QC-owned\n"}
	a := newAct(t, actSetup{files: files, profile: map[string]any{"protected_paths": []any{"guards/"}}})
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.green(map[string]string{"app.py": actApp2, "guards/check.py": deleted, "check.py": "# QC-owned\n"}).refused(t, "guards/check.py")
	if a.lastCheck() != "protected" || a.phase() != "tdd" {
		t.Errorf("check %q phase %s", a.lastCheck(), a.phase())
	}
	if _, ok := a.w.files["guards/check.py"]; !ok {
		t.Error("the protected file is gone from the worktree")
	}
	if _, ok := a.w.files["check.py"]; ok {
		t.Error("the moved copy stayed in the worktree")
	}
}
