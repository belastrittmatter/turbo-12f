package unit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

func TestTddStepNeedsTheFinalStep(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.tddStep().refused(t, "needs tdd step final")
	a.analyze().ok(t)
	r := a.tddStep().refused(t, "needs tdd step final")
	if !strings.Contains(r.err, "phase 'tdd', step 'red'") {
		t.Errorf("stderr %q", r.err)
	}
	if a.step() != "red" || a.phase() != "tdd" {
		t.Errorf("phase %s step %s: the refused call moved the run", a.phase(), a.step())
	}
}

func TestTddStepRefusesADirtyWorktreeWithoutCostingAnAttempt(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toFinal()
	a.w.write("NOTES.md", "uncommitted\n")
	events := len(a.events())
	a.tddStep().refused(t, "uncommitted changes")
	if a.step() != "final" || len(a.events()) != events {
		t.Errorf("step %s, events %v: a dirty worktree is not a refusal of the step", a.step(), a.eventTypes())
	}
	delete(a.w.files, "NOTES.md")
	a.tddStep().ok(t)
}

func TestTddStepRefusesAHeadThatMovedAwayFromTheLastGoodCommit(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toFinal()
	a.w.head = a.w.snapshot()
	a.tddStep().refused(t, "is not the last good commit")
	if a.phase() != "tdd" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestTddStepFailingTheFinalRunSendsTheRunBackToGreen(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toFinal()
	a.ts.tests = func(files map[string]string, tier string, argv []string) tdd.Outcome {
		return failing("AssertionError: 'Hello' != 'Hello, world!'\n")
	}
	a.tddStep().refused(t, "tests failed on the tip")
	record := a.tddRecord()
	if a.step() != "green" || a.phase() != "tdd" || a.lastCheck() != "tests" || record["final"] != nil || a.record()["candidate"] != nil {
		t.Errorf("step %s phase %s check %q final %v", a.step(), a.phase(), a.lastCheck(), record["final"])
	}
	if got := model.Obj(a.lastEvent("tdd-final-failed")["detail"]); got["check"] != "tests" || got["step"] != "green" {
		t.Errorf("tdd-final-failed %v", got)
	}
}

func TestTddStepPinsTheTipAsTheCandidateAndMovesToQC(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toFinal()
	tip := a.w.head
	a.tddStep().ok(t)
	run := a.record()
	final := model.Obj(a.tddRecord()["final"])
	if a.candidate() != tip || final["commit"] != tip || run["phase"] != "qc" || a.step() != "done" {
		t.Errorf("candidate %q, final %v, phase %v", a.candidate(), final, run["phase"])
	}
	qc := model.Obj(run["qc"])
	if qc["commit"] != tip || qc["step"] != "static" || qc["verification"] != nil {
		t.Errorf("qc %v", qc)
	}
	for _, g := range model.List(qc["static"]) {
		if check := model.Obj(g); check["status"] != "pending" || check["commit"] != nil {
			t.Errorf("static check %v", check)
		}
	}
	if mutation := model.Obj(final["mutation"]); mutation["outcome"] != "not-supported" {
		t.Errorf("mutation %v: a Python unit tier is not mutated", final["mutation"])
	}
	if tests := model.Obj(final["tests"]); !strings.HasPrefix(model.Str(tests["name"]), "tdd-") || !strings.HasSuffix(model.Str(tests["name"]), "-final-tests.txt") || final["lint"] != nil {
		t.Errorf("final tests ref %v lint %v", tests, final["lint"])
	}
	if last := model.Obj(a.lastEvent("tdd-final")["detail"]); last["commit"] != tip {
		t.Errorf("tdd-final detail %v", last)
	}
	a.tddStep().refused(t, "needs tdd step final")
}

// ---- the host that runs a tier on a commit: stepHost ----

func TestATierRunsOnACleanCheckoutOfTheCommitUnderTestInTheRunsSandbox(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: map[string]any{
		"test_build_command": []any{"go", "vet", "./..."}, "build_timeout_s": 77, "qc_timeout_s": 900}})
	a.analyze().ok(t)
	a.redOK().ok(t)
	runs := a.ts.ran("unit")
	if len(runs) != 1 {
		t.Fatalf("%d unit runs", len(runs))
	}
	spec := runs[0].Spec
	checkout := filepath.Join(a.home, "verify", actTaskID)
	record := a.tddRecord()
	if runs[0].Commit != model.Str(record["red_commit"]) || runs[0].Commit == a.w.base {
		t.Errorf("the tier ran on %q, the red commit is %v", runs[0].Commit, record["red_commit"])
	}
	if spec.Dir != checkout || spec.Sandbox.Worktree != checkout || spec.Sandbox.Adapter != "landlock" {
		t.Errorf("dir %s, sandbox %+v", spec.Dir, spec.Sandbox)
	}
	if home := spec.Env["HOME"]; !strings.HasPrefix(home, a.home) || spec.Sandbox.VerifyHome != home {
		t.Errorf("HOME %q, sandbox verify home %q", home, spec.Sandbox.VerifyHome)
	}
	if strings.Join(spec.Command, " ") != "python3 -m unittest discover -s tests -q" || spec.Tier != "unit" {
		t.Errorf("tier %s command %v", spec.Tier, spec.Command)
	}
	if strings.Join(spec.BuildCommand, " ") != "go vet ./..." || spec.BuildTimeoutS != 77 || spec.Timeout != 900*time.Second {
		t.Errorf("build %v timeout %d, qc timeout %v", spec.BuildCommand, spec.BuildTimeoutS, spec.Timeout)
	}
	if len(a.ag.checkouts) != 2 || a.ag.unchecked != 2 {
		// one checkout for prepare's timing, one for red; both are given back
		t.Errorf("checkouts %v, removed again %d", a.ag.checkouts, a.ag.unchecked)
	}
	if _, err := os.Stat(checkout); err == nil {
		t.Error("the checkout was left behind")
	}
	ev := model.Obj(model.Obj(a.lastEvent("tdd-red")["detail"])["evidence"])
	if ev["name"] != "tdd-001-red.txt" || model.Obj(ev["observation"])["exit_code"] == nil {
		t.Errorf("red evidence %v", ev)
	}
	if _, err := os.Stat(filepath.Join(a.home, "evidence", actTaskID, "tdd-001-red-build.txt")); err != nil {
		t.Errorf("the build observation was not kept: %v", err)
	}
	if r := a.t12(a.base("verify")...); r.code != 0 {
		t.Errorf("verify: %s %s", r.out, r.err)
	}
}

func TestARedTierRunThatPassesTheBuildButFailsToBuildIsRefusedAsRedBuild(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: map[string]any{"test_build_command": []any{"go", "vet", "./..."}}})
	a.analyze().ok(t)
	a.ts.buildExit = 2
	a.redRefused("red-build", "test_build_command failed (exit 2)", actTestPath, actTestFile, actLastLine)
	if _, err := os.Stat(filepath.Join(a.home, "evidence", actTaskID, "tdd-001-red-build.txt")); err != nil {
		t.Errorf("the failed build's evidence: %v", err)
	}
	if len(a.ts.ran("unit")) != 1 {
		t.Error("the runner was asked for more than the one run")
	}
}

func TestATierOverItsLimitIsSlowAndAtTheLimitIsNot(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		seconds  float64
		timedOut bool
		slow     bool
	}{{"killed at the limit", 10, true, true}, {"ran 10.5 s", 10.5, false, true}, {"ran 10 s", 10, false, false}, {"ran 0.5 s", 0.5, false, false}} {
		a := newAct(t, actSetup{})
		a.analyze().ok(t)
		a.ts.tests = func(files map[string]string, tier string, argv []string) tdd.Outcome {
			out := pyTests(files, tier, argv)
			out.DurationS, out.TimedOut = c.seconds, c.timedOut
			return out
		}
		a.red(actTestPath, actTestFile, actLastLine)
		if got := a.lastCheck() == "red-slow"; got != c.slow {
			t.Errorf("%s: last check %q, slow = %v", c.name, a.lastCheck(), c.slow)
		}
	}
}

func TestAnItemOfAnotherTierRunsInThatTiersRunnerWithItsOwnCommand(t *testing.T) {
	t.Parallel()
	e2e := map[string]any{"command": []any{"go", "test", "./tests/e2e/..."}, "globs": []any{"tests/e2e/**"}}
	a := newAct(t, actSetup{profile: map[string]any{"tiers": map[string]any{
		"unit": map[string]any{"command": actTestCommand, "globs": []any{"tests/unit/**"}},
		"e2e":  e2e}}})
	item := actItem()
	item["tier"] = "e2e"
	a.analyze(item).ok(t)
	a.red("tests/e2e/test_greet.py", actTestFile, actLastLine).ok(t)
	if got := a.ts.ran("e2e"); len(got) != 1 || strings.Join(got[0].Spec.Command, " ") != "go test ./tests/e2e/..." {
		t.Errorf("e2e runs %v", got)
	}
	a.greenOK().ok(t)
	if len(a.ts.ran("e2e")) != 2 || len(a.ts.ran("unit")) != 1 {
		t.Errorf("red then green ran e2e %d and unit %d times; want 2 and 1: green runs the unit tier and the item's tier", len(a.ts.ran("e2e")), len(a.ts.ran("unit")))
	}
	if got := a.ts.ran("unit")[0].Spec.Command; strings.Contains(strings.Join(got, " "), "e2e") {
		t.Errorf("a unit run used %v", got)
	}
}

func TestLintRunsOnACheckoutOfTheCommitThroughTheRunnerAndFailsTheStep(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"lint_command": []any{"ruff", "check", "."}}})
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.greenOK().ok(t)
	if len(a.lints) != 1 {
		t.Fatalf("%d lint runs", len(a.lints))
	}
	spec := a.lints[0]
	if strings.Join(spec.Argv, " ") != "ruff check ." || spec.Dir != filepath.Join(a.home, "verify", actTaskID) || spec.Sandbox == nil || spec.Env["HOME"] == "" {
		t.Errorf("lint spec %+v", spec)
	}
	if spec.Timeout < 3500*time.Second || spec.Timeout > 3600*time.Second {
		t.Errorf("lint timeout %v, want what is left of the time budget", spec.Timeout)
	}
	matches, _ := filepath.Glob(filepath.Join(a.home, "evidence", actTaskID, "tdd-*-green-lint.txt"))
	if len(matches) != 1 {
		t.Errorf("lint evidence %v", matches)
	}
	a.lintExit = 1
	a.refactor(map[string]string{"app.py": actApp2 + "# tidy\n"}).refused(t, "lint failed on the refactor commit")
	if a.lastCheck() != "lint" {
		t.Errorf("check %q", a.lastCheck())
	}
}

func TestDeclaredDependenciesAreLinkedIntoTheCheckoutReadOnlyAndGoneAfterwards(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: map[string]any{"verify_deps": []any{"vendor"}}})
	vendor := filepath.Join(a.worktree, "vendor")
	if err := os.MkdirAll(vendor, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendor, "helper.py"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.analyze().ok(t)
	var link string
	a.ts.tests = func(files map[string]string, tier string, argv []string) tdd.Outcome {
		link, _ = os.Readlink(filepath.Join(a.home, "verify", actTaskID, "vendor"))
		return pyTests(files, tier, argv)
	}
	a.redOK().ok(t)
	realVendor, _ := filepath.EvalSymlinks(vendor)
	if link != realVendor {
		t.Errorf("vendor in the checkout links to %q, want %q", link, realVendor)
	}
	spec := a.ts.ran("unit")[0].Spec
	if len(spec.Sandbox.ReadOnly) != 1 || spec.Sandbox.ReadOnly[0] != realVendor {
		t.Errorf("sandbox read-only paths %v", spec.Sandbox.ReadOnly)
	}
	data, _ := os.ReadFile(filepath.Join(a.home, "evidence", actTaskID, "tdd-001-red.txt"))
	if !strings.Contains(string(data), "deps=vendor") {
		t.Errorf("the observation does not name the dependency: %q", data)
	}
	if _, err := os.Stat(filepath.Join(vendor, "helper.py")); err != nil {
		t.Errorf("cleaning up the checkout touched the worker's dependency folder: %v", err)
	}
}

func TestADeclaredDependencyTheWorktreeLacksOrTheCommitTracksIsAnError(t *testing.T) {
	t.Parallel()
	missing := newAct(t, actSetup{profile: map[string]any{"verify_deps": []any{"vendor"}}})
	missing.analyze().ok(t)
	missing.red(actTestPath, actTestFile, actLastLine).refused(t, "declared dependency missing in the worktree: vendor")
	if len(missing.ts.ran("unit")) != 0 {
		t.Error("the tier ran without its dependency")
	}
	tracked := newAct(t, actSetup{profile: map[string]any{"verify_deps": []any{"vendor"}}})
	if err := os.MkdirAll(filepath.Join(tracked.worktree, "vendor"), 0o755); err != nil {
		t.Fatal(err)
	}
	tracked.ag.tracked = []string{"vendor/helper.py"}
	tracked.analyze().ok(t)
	tracked.red(actTestPath, actTestFile, actLastLine).refused(t, "declared dependency vendor is tracked in the commit")
	if len(tracked.ts.ran("unit")) != 0 {
		t.Error("the tier ran over a tracked dependency")
	}
}

// A worker can leave an ignored symlink in the worktree; naming it in verify_deps would open its
// target, outside the worktree, to the tests.
func TestADeclaredDependencyThatLeavesTheWorktreeThroughASymlinkIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: map[string]any{"verify_deps": []any{".venv"}}})
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(a.worktree, ".venv")); err != nil {
		t.Fatal(err)
	}
	a.analyze().ok(t)
	a.red(actTestPath, actTestFile, actLastLine).refused(t, "declared dependency .venv resolves outside the worktree")
	if len(a.ts.ran("unit")) != 0 {
		t.Error("the tier ran with a dependency that leaves the worktree")
	}
}
