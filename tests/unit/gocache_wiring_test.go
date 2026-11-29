package unit

import (
	"os"
	"path/filepath"
	"testing"
)

// The core gives a tier's untimed build the project's shared Go build cache, and only a tier that
// runs the go tool: a pytest or vitest project never sees one.

func TestPrepareTimesTheUnitTierOfAGoProjectWithThatProjectsBuildCache(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepProjects(e)
	e.mustPrepare()
	want := filepath.Join(e.home, "go-cache", "factory")
	if len(e.tiers.runs) != 1 {
		t.Fatalf("%d tier runs, want 1", len(e.tiers.runs))
	}
	for _, spec := range e.tiers.runs {
		if spec.GoCache != want {
			t.Errorf("%s tier run has cache %q, want %q", spec.Tier, spec.GoCache, want)
		}
		if spec.Sandbox == nil || spec.Sandbox.GoCache != "" {
			t.Errorf("%s tier run's sandbox already holds the cache: %+v", spec.Tier, spec.Sandbox)
		}
	}
	if info, err := os.Stat(want); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the project cache: %v, %v; want a 0700 directory", info, err)
	}
	if _, err := os.Stat(filepath.Join(e.home, "go-cache", "web")); err == nil {
		t.Error("another project's cache was made")
	}
}

func TestPrepareGivesNoBuildCacheToAProjectThatDoesNotRunGo(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepProjects(e)
	e.setTask(map[string]any{"project": "web"})
	e.mustPrepare()
	if len(e.tiers.runs) != 1 || e.tiers.runs[0].GoCache != "" {
		t.Errorf("tier runs %+v; want one without a cache", e.tiers.runs)
	}
	if _, err := os.Stat(filepath.Join(e.home, "go-cache")); err == nil {
		t.Error("a project that does not run go got a go-cache folder")
	}
}

func TestPrepareOfARepoWithoutProjectsUsesTheNoProjectCache(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.mustPrepare()
	if len(e.tiers.runs) != 1 || e.tiers.runs[0].GoCache != filepath.Join(e.home, "go-cache", "_none") {
		t.Errorf("tier runs %+v; want the no-project cache", e.tiers.runs)
	}
}

func TestATddStepRunsTheTierWithTheProjectsBuildCacheAndNeverGivesTheSandboxOne(t *testing.T) {
	t.Parallel()
	goTier := map[string]any{"unit": map[string]any{"command": []any{"go", "test", "./..."}, "globs": []any{"tests/**"}}}
	a := newAct(t, actSetup{profile: map[string]any{"tiers": goTier}})
	a.analyze().ok(t)
	a.redOK()
	runs := a.ts.ran("unit")
	if len(runs) != 1 {
		t.Fatalf("%d red runs, want 1", len(runs))
	}
	if want := filepath.Join(a.home, "go-cache", "_none"); runs[0].Spec.GoCache != want {
		t.Errorf("the red run's cache = %q, want %q", runs[0].Spec.GoCache, want)
	}
	if runs[0].Spec.Sandbox.GoCache != "" {
		t.Errorf("the sandbox the timed run shares holds the cache: %+v", runs[0].Spec.Sandbox)
	}
}

func TestATddStepOfANonGoProjectGetsNoBuildCache(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK()
	for _, run := range a.ts.ran("unit") {
		if run.Spec.GoCache != "" {
			t.Errorf("a python tier got the cache %q", run.Spec.GoCache)
		}
	}
	if _, err := os.Stat(filepath.Join(a.home, "go-cache")); err == nil {
		t.Error("a python run made a go-cache folder")
	}
}
