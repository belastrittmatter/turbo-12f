package core

import (
	"os"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func newLoop(t *testing.T) map[string]any {
	t.Helper()
	loop, err := model.NewTDD(profile.Profile{}, map[string]any{"tiers": map[string]any{}}, "abc", model.DefaultMaxLanes)
	if err != nil {
		t.Fatal(err)
	}
	return loop
}

// Python NewTddTest.test_items_get_ids_that_are_never_reused.
func TestItemsGetIdsThatAreNeverReused(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	spec := map[string]any{"text": "greets", "kind": "behavior", "tier": "unit", "source": "AC 1", "needed": "", "criteria": []any{0}}
	first, second := model.NewItem(loop, spec), model.NewItem(loop, spec)
	if first["id"] != "T1" || second["id"] != "T2" {
		t.Errorf("ids %v, %v; want T1, T2", first["id"], second["id"])
	}
	if first["status"] != "todo" || first["test_file"] != nil || first["defeats"] != nil {
		t.Errorf("a new item is %v", first)
	}
	if got := toJSON(t, first["criteria"]); got != "[0]" {
		t.Errorf("criteria %s", got)
	}
	if n := len(model.List(loop["items"])); n != 2 {
		t.Errorf("the record holds %d items, want both", n)
	}
	loop["unit"] = "U1"
	if third := model.NewItem(loop, spec); third["id"] != "U1-T3" {
		t.Errorf("a lane's item id %v, want the unit's prefix on the next number", third["id"])
	}
}

// Python NewTddTest.test_attempts_count_and_remember_their_peak.
func TestAttemptsCountAndRememberTheirPeak(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	if got := model.BumpAttempt(loop, "green"); got != 1 {
		t.Errorf("first green attempt = %d", got)
	}
	if got := model.BumpAttempt(loop, "green"); got != 2 {
		t.Errorf("second green attempt = %d", got)
	}
	loop["attempts"].(map[string]any)["green"] = 0
	if got := model.BumpAttempt(loop, "red"); got != 1 {
		t.Errorf("first red attempt = %d: each step counts by itself", got)
	}
	if got := model.Int(loop["attempts_peak"]); got != 2 {
		t.Errorf("attempts_peak = %d, want 2: a reset count keeps the peak", got)
	}
}

// Python IntegrationStateTest.test_a_run_counts_its_merge_attempts_and_failures_in_its_measurements.
func TestARunCountsItsMergeAttemptsAndFailuresInItsMeasurements(t *testing.T) {
	t.Parallel()
	w := newWorld(t, profileDoc(""), nil)
	loop := model.Obj(w.run["tdd"])
	if loop["integrations"] != 0 || len(model.List(loop["integration_failures"])) != 0 {
		t.Fatalf("a new run has integrations %v and failures %v", loop["integrations"], loop["integration_failures"])
	}
	loop["integrations"] = 4
	loop["integration_failures"] = []any{map[string]any{"route": "own-tests"}, map[string]any{"route": "conflict"}}
	measured := model.RecordMeasurements(w.run)
	if model.Int(measured["integrations"]) != 4 || model.Int(measured["integration_failures"]) != 2 {
		t.Errorf("measurements integrations %v, integration_failures %v; want 4 and 2", measured["integrations"], measured["integration_failures"])
	}
}

func intakeOf(t *testing.T, text string) (profile.Profile, error) {
	t.Helper()
	return profile.Parse([]byte(profileDoc(`"intake": ` + text)))
}

// Python ProfileTest.test_intake_is_validated_and_only_the_profile_may_set_it.
func TestIntakeIsValidatedAndOnlyTheProfileMaySetIt(t *testing.T) {
	t.Parallel()
	good := `{"adapter": "github-issues", "repo": "o/r", "label": "factory"}`
	p, err := intakeOf(t, good)
	if err != nil || p.Intake == nil || *p.Intake != (profile.Intake{Adapter: "github-issues", Repo: "o/r", Label: "factory"}) {
		t.Fatalf("a valid intake: %+v, %v", p.Intake, err)
	}
	p, err = intakeOf(t, `{"adapter": "gitlab-issues", "repo": "g/s/p"}`)
	if err != nil || p.Intake == nil || *p.Intake != (profile.Intake{Adapter: "gitlab-issues", Repo: "g/s/p"}) {
		t.Fatalf("an intake with no label: %+v, %v", p.Intake, err)
	}
	for name, bad := range map[string]string{
		"a bare string":    `"github-issues"`,
		"an empty object":  `{}`,
		"an extra token":   `{"adapter": "github-issues", "repo": "o/r", "label": "factory", "token": "x"}`,
		"a repo no owner":  `{"adapter": "github-issues", "repo": "o", "label": "factory"}`,
		"a repo with room": `{"adapter": "github-issues", "repo": "o r/x", "label": "factory"}`,
		"a path adapter":   `{"adapter": "../x", "repo": "o/r", "label": "factory"}`,
		"an empty label":   `{"adapter": "github-issues", "repo": "o/r", "label": ""}`,
		"a numeric label":  `{"adapter": "github-issues", "repo": "o/r", "label": 3}`,
	} {
		if _, err := intakeOf(t, bad); err == nil || !strings.Contains(err.Error(), "intake") {
			t.Errorf("%s: %v, want an intake refusal", name, err)
		}
	}
	prof, err := profile.Parse([]byte(profileDoc("")))
	if err != nil {
		t.Fatal(err)
	}
	task := map[string]any{"id": "t", "intake": map[string]any{"adapter": "github-issues", "repo": "o/r"}}
	if _, err := profile.Apply(prof, task); err == nil || !strings.Contains(err.Error(), "intake belongs in .t12/project.json") {
		t.Errorf("a task that carries intake: %v, want it refused", err)
	}
}

// Python ProfileTest.test_the_example_task_is_a_valid_task: the shipped example task is
// accepted by a profile and builds a run.
func TestTheExampleTaskIsAValidTask(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../examples/task.json")
	if err != nil {
		t.Fatal(err)
	}
	var task map[string]any
	if err := store.Decode(data, &task); err != nil {
		t.Fatal(err)
	}
	prof, err := profile.Parse([]byte(profileDoc("")))
	if err != nil {
		t.Fatal(err)
	}
	merged, err := profile.Apply(prof, task)
	if err != nil {
		t.Fatalf("the example task is refused: %v", err)
	}
	run, err := model.NewRun(merged, "/repo", "/home", "abc", prof.Roles, model.NewRunOptions{})
	if err != nil {
		t.Fatalf("the example task builds no run: %v", err)
	}
	if got := toJSON(t, run["required_reviews"]); got != `["reviewer-bugs","reviewer-quality"]` {
		t.Errorf("required_reviews = %s", got)
	}
	if _, err := model.NewTDD(prof, merged, "abc", model.DefaultMaxLanes); err != nil {
		t.Errorf("the example task builds no tdd record: %v", err)
	}
}
