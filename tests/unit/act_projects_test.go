package unit

import "testing"

// actProject is a profile whose one project owns paths, with the tier the act fixture uses.
func actProject(paths ...any) map[string]any {
	return map[string]any{"tiers": nil, "projects": map[string]any{
		"app": map[string]any{"paths": paths, "tiers": map[string]any{"unit": map[string]any{
			"command": actTestCommand, "globs": []any{"tests/**"}}}},
		"other": map[string]any{"paths": []any{"other/**"}},
	}}
}

func TestRedRefusesATestOutsideTheProjectsPathsEvenWithoutTouches(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: actProject("app.py"), task: map[string]any{"project": "app"}})
	a.analyze().ok(t)
	a.redRefused("red-touches", "outside the task's touches: tests/test_greet.py", actTestPath, actTestFile, actLastLine)
}

func TestGreenRefusesAChangeOutsideTheProjectsPathsAndAcceptsOneInside(t *testing.T) {
	t.Parallel()
	narrow := newAct(t, actSetup{profile: actProject("tests/**"), task: map[string]any{"project": "app"}})
	narrow.analyze().ok(t)
	narrow.redOK().ok(t)
	narrow.greenOK().refused(t, "outside the task's touches: app.py")
	if narrow.lastCheck() != "touches" {
		t.Errorf("check %q", narrow.lastCheck())
	}
	wide := newAct(t, actSetup{profile: actProject("app.py", "tests/**"), task: map[string]any{"project": "app"}})
	wide.toFinal()
	wide.tddStep().ok(t)
	if wide.phase() != "qc" {
		t.Errorf("phase %s", wide.phase())
	}
}

func TestATaskInsideItsProjectStillStaysInsideItsTouches(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: actProject("app.py", "tests/**"), task: map[string]any{"project": "app", "touches": []any{"tests"}}})
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.greenOK().refused(t, "outside the task's touches: app.py")
}
