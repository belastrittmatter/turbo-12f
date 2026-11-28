package unit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func failedBuild() *runner.Observation {
	return &runner.Observation{Argv: []string{"go", "build"}, ExitCode: 2, Stderr: "undefined: Greet\n", Sandbox: "none"}
}

func TestPrepareRefusesAUnitTierSlowerThanTenSeconds(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.tiers.duration["unit"] = 10.01
	e.refuses("profile refused: the full unit tier took 10.01s on the base commit; its limit is 10s (go test ./tests/unit/...)")
	e.untouched("demo-1")
	if len(e.tiers.runs) != 1 || e.git.unchecked != 1 {
		t.Errorf("%d tier runs, %d checkouts removed; want 1 and 1", len(e.tiers.runs), e.git.unchecked)
	}
}

func TestPrepareAcceptsAUnitTierOfExactlyTenSeconds(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.tiers.duration["unit"] = 10.0
	e.mustPrepare()
	if e.run("demo-1")["phase"] != "ready" {
		t.Error("the run is not ready")
	}
}

func TestPrepareRefusesATierThatWasKilledAtItsLimit(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.tiers.timedOut["unit"] = true
	e.refuses("profile refused: the full unit tier was killed at the limit on the base commit")
	e.untouched("demo-1")
}

func prepRunTiers(e *prepEnv) []string {
	var tiers []string
	for _, run := range e.tiers.runs {
		tiers = append(tiers, run.Tier)
	}
	return tiers
}

func TestPrepareTimesTheUnitTierOnlyAndNeverTheE2eTier(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"tiers": map[string]any{
		"unit": map[string]any{"command": []any{"go", "test", "./u"}, "globs": []any{"tests/unit/**"}},
		"e2e":  map[string]any{"command": []any{"go", "test", "./e"}, "globs": []any{"tests/e2e/**"}}}})
	e.mustPrepare()
	if tiers := prepRunTiers(e); !slices.Equal(tiers, []string{"unit"}) {
		t.Errorf("tiers run: %v, want only unit", tiers)
	}
	prepared := model.Obj(e.run("demo-1")["prepare"])
	if len(prepared) != 1 || prepGet(e.run("demo-1"), "prepare", "unit") == nil {
		t.Errorf("prepare = %v, want only the unit tier's evidence", prepared)
	}
}

func TestPrepareRunsOnlyTheUnitTierWhenTheProfileHasNoOtherTier(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.mustPrepare()
	if tiers := prepRunTiers(e); !slices.Equal(tiers, []string{"unit"}) {
		t.Errorf("tiers run: %v", tiers)
	}
	if prepGet(e.run("demo-1"), "prepare", "unit") == nil || prepGet(e.run("demo-1"), "prepare", "integration") != nil {
		t.Errorf("prepare = %v", e.run("demo-1")["prepare"])
	}
}

func TestPrepareBuildsNoTestImpactMapAndKeepsOnlyPrepareEvidence(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.mustPrepare()
	files, _ := filepath.Glob(filepath.Join(e.home, "evidence", "demo-1", "*"))
	if len(files) == 0 {
		t.Fatal("prepare left no evidence")
	}
	for _, f := range files {
		if !strings.HasPrefix(filepath.Base(f), "prepare-unit-") {
			t.Errorf("evidence file %s is not the unit tier's prepare evidence", f)
		}
	}
	for _, run := range e.tiers.runs {
		if run.Tier != "unit" {
			t.Errorf("prepare ran the %s tier", run.Tier)
		}
	}
	if _, has := e.run("demo-1")["tia"]; has {
		t.Error("the run records a test impact map")
	}
}

func TestAProfileWithAnIntegrationTierOrASelectCommandIsRefusedAtPrepare(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"tiers": map[string]any{
		"unit":        map[string]any{"command": []any{"go", "test", "./u"}, "globs": []any{"tests/unit/**"}},
		"integration": map[string]any{"command": []any{"go", "test", "./i"}, "globs": []any{"tests/integration/**"}}}})
	e.refuses(`not "integration"`)
	e.untouched("demo-1")
	e = newPrep(t)
	e.setProfile(map[string]any{"tiers": map[string]any{
		"unit": map[string]any{"command": []any{"go", "test", "./u"}, "globs": []any{"tests/unit/**"}, "select_command": []any{"sel"}}}})
	e.refuses("tiers must be an object of tiers")
	e.untouched("demo-1")
}

func TestPrepareTimesEachTierInACleanCheckoutOfTheBaseUnderTheRunsSandbox(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"test_build_command": []any{"go", "build", "./..."}, "build_timeout_s": 77})
	e.mustPrepare()
	checkout := filepath.Join(e.home, "verify", "demo-1")
	if !slices.Equal(e.git.checkouts, []string{checkout}) || e.git.unchecked != 1 {
		t.Errorf("checkouts %v, removed %d; want one at %s, removed", e.git.checkouts, e.git.unchecked, checkout)
	}
	for _, spec := range e.tiers.runs {
		if spec.Dir != checkout || spec.Sandbox == nil || spec.Sandbox.Worktree != checkout || spec.Sandbox.Adapter != "landlock" {
			t.Errorf("%s: dir %q, sandbox %+v", spec.Tier, spec.Dir, spec.Sandbox)
		}
		if spec.Env["HOME"] == "" || spec.Sandbox.VerifyHome != spec.Env["HOME"] || spec.Env["HOME"] == os.Getenv("HOME") {
			t.Errorf("%s: HOME %q, verify home %q", spec.Tier, spec.Env["HOME"], spec.Sandbox.VerifyHome)
		}
		if !slices.Equal(spec.BuildCommand, []string{"go", "build", "./..."}) || spec.BuildTimeoutS != 77 {
			t.Errorf("%s: build %v timeout %d; the profile's build step did not reach the runner", spec.Tier, spec.BuildCommand, spec.BuildTimeoutS)
		}
	}
	if len(e.tiers.runs) != 1 || !slices.Equal(e.tiers.runs[0].Command, []string{"go", "test", "./tests/unit/..."}) {
		t.Errorf("runs: %+v", e.tiers.runs)
	}
}

func TestAProfileWithoutABuildStepRunsTheTiersWithNoneAndDefaultsTheTimeout(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.mustPrepare()
	if spec := e.tiers.runs[0]; len(spec.BuildCommand) != 0 || spec.BuildTimeoutS != 300 {
		t.Errorf("build %v, timeout %d", spec.BuildCommand, spec.BuildTimeoutS)
	}
}

func TestAFailingBuildRefusesTheProfileAndTheTestsAreNotTimed(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"test_build_command": []any{"go", "build"}})
	e.tiers.build = failedBuild()
	e.tiers.duration["unit"] = 50 // would be refused as slow if the tests had been timed
	e.refuses("profile refused: test_build_command failed on the base commit (exit 2, timed_out false), so the unit tier cannot be timed; see " + filepath.Join(e.home, "evidence", "demo-1"))
	e.untouched("demo-1")
	files, _ := filepath.Glob(filepath.Join(e.home, "evidence", "demo-1", "prepare-*"))
	if len(files) != 1 || !strings.Contains(files[0], "prepare-unit-build-") {
		t.Errorf("evidence files %v, want only the build observation", files)
	}
	data, _ := os.ReadFile(files[0])
	if !strings.Contains(string(data), "undefined: Greet") {
		t.Errorf("the build output was not kept: %q", data)
	}
	if len(e.tiers.runs) != 1 || e.git.unchecked != 1 {
		t.Errorf("%d runs, %d checkouts removed", len(e.tiers.runs), e.git.unchecked)
	}
}

func TestABuildThatTimedOutRefusesTheProfile(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"test_build_command": []any{"go", "build"}})
	e.tiers.build = &runner.Observation{Argv: []string{"go", "build"}, ExitCode: -9, TimedOut: true, Sandbox: "none"}
	e.refuses("test_build_command failed on the base commit (exit -9, timed_out true)")
	e.untouched("demo-1")
}

func TestABuildThatSucceedsLeavesItsObservationAsEvidence(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"test_build_command": []any{"go", "build"}})
	e.mustPrepare()
	files, _ := filepath.Glob(filepath.Join(e.home, "evidence", "demo-1", "prepare-unit-build-*"))
	if len(files) != 1 {
		t.Errorf("build evidence: %v", files)
	}
	if code, out, stderr := t12deps(e.deps(), "verify", "--home", e.home, "--task-id", "demo-1"); code != 0 {
		t.Errorf("verify: exit %d %s %s", code, out, stderr)
	}
}

func TestABaseWhoseTierExitsNonZeroStillPreparesWithAWarning(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.tiers.exit["unit"] = 1
	e.tiers.duration["unit"] = 3
	out := e.mustPrepare()
	for _, want := range []string{
		"warning: the unit tier exited 1 on the base commit; its time (3.0s) is recorded anyway\n",
		"ready: task=demo-1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if obs := prepGet(e.run("demo-1"), "prepare", "unit", "observation"); prepGet(obs, "exit_code") == nil {
		t.Errorf("observation = %v", obs)
	}
}

func TestAPassingBaseSaysNothingOfWarnings(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	if out := e.mustPrepare(); strings.Contains(out, "warning") {
		t.Errorf("stdout %q", out)
	}
}

func TestPrepareKeepsEachTiersObservationAsEvidenceThatVerifyChecks(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.tiers.duration["unit"] = 4.5
	e.mustPrepare()
	var run map[string]any
	data, _ := os.ReadFile(model.RunPath(e.home, "demo-1"))
	if err := json.Unmarshal(data, &run); err != nil {
		t.Fatal(err)
	}
	unit := prepGet(run, "prepare", "unit").(map[string]any)
	obs := unit["observation"].(map[string]any)
	if !strings.HasPrefix(unit["name"].(string), "prepare-unit-") || obs["duration_s"] != 4.5 || obs["exit_code"] != 0.0 || obs["timed_out"] != false {
		t.Errorf("unit ref %v", unit)
	}
	if code, out, stderr := t12deps(e.deps(), "verify", "--home", e.home, "--task-id", "demo-1"); code != 0 || !strings.Contains(out, "PASS evidence-refs") {
		t.Fatalf("verify: exit %d %s %s", code, out, stderr)
	}
	if err := os.WriteFile(unit["path"].(string), []byte("exit=0 duration_s=0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := t12deps(e.deps(), "verify", "--home", e.home, "--task-id", "demo-1"); code != 1 || !strings.Contains(out, "FAIL evidence-refs: prepare.unit: evidence changed") {
		t.Errorf("after tampering: exit %d %s", code, out)
	}
}
