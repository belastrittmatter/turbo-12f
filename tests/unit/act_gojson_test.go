package unit

import (
	"slices"
	"testing"
)

// The tier host tells the runner which runs hold `go test -json` events, so that it can drop the
// output events of passing tests while they stream: a red run of a go-json profile, and nothing else.
func TestTheRedRunOfAGoJSONProfileIsMarkedForTheRunnersEventFilter(t *testing.T) {
	t.Parallel()
	goTier := map[string]any{"unit": map[string]any{"command": []any{"go", "test", "./..."}, "globs": []any{"tests/**"}}}
	a := newAct(t, actSetup{profile: map[string]any{"tiers": goTier, "test_report": "go-json"}})
	a.analyze().ok(t)
	a.redOK()
	runs := a.ts.ran("unit")
	if len(runs) != 1 || !runs[0].Spec.GoJSON || !slices.Contains(runs[0].Spec.Command, "-json") {
		t.Fatalf("red runs: %+v", runs)
	}
}

func TestOtherRunsAreNotMarkedForTheRunnersEventFilter(t *testing.T) {
	t.Parallel()
	goTier := map[string]any{"unit": map[string]any{"command": []any{"go", "test", "./..."}, "globs": []any{"tests/**"}}}
	for name, profile := range map[string]map[string]any{
		"a text profile":                   {"tiers": goTier},
		"a go-json profile, a non-go test": {"test_report": "go-json"},
	} {
		a := newAct(t, actSetup{profile: profile})
		a.analyze().ok(t)
		a.redOK()
		for _, run := range a.ts.ran("unit") {
			if run.Spec.GoJSON {
				t.Errorf("%s: %v is marked", name, run.Spec.Command)
			}
		}
		if len(a.ts.ran("unit")) == 0 {
			t.Errorf("%s: nothing ran", name)
		}
	}
	// Green runs the plain command: no flag, no filter.
	a := newAct(t, actSetup{profile: map[string]any{"tiers": goTier, "test_report": "go-json"}})
	a.analyze().ok(t)
	a.redOK()
	a.greenOK()
	for _, run := range a.ts.ran("unit")[1:] {
		if run.Spec.GoJSON || slices.Contains(run.Spec.Command, "-json") {
			t.Errorf("a later run: %+v", run.Spec)
		}
	}
}
