package lanes

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// Every rule of the unit list: the list is refused under the rule's check, on record as
// tdd-list-failed, with no lane, no worktree and the analyzer still to act.
func TestEachUnitRuleRefusesTheList(t *testing.T) {
	t.Parallel()
	list := func(first map[string]any, second map[string]any) []any {
		return []any{lnUnit("U1", "a", first), lnUnit("U2", "b", second)}
	}
	cases := []struct {
		name  string
		check string
		units []any
	}{
		{"an exact path owned twice", "unit-overlap", lnTwo(map[string]any{"owns": []any{"a.py"}})},
		{"a directory prefix of another unit's path", "unit-overlap",
			list(map[string]any{"owns": []any{"pkg/"}}, map[string]any{"owns": []any{"pkg/inner.py"}})},
		{"a test path shared with another unit's owns", "unit-overlap", lnTwo(map[string]any{"tests": []any{"a.py"}})},
		{"a glob in owns", "unit-paths", lnTwo(map[string]any{"owns": []any{"*.py"}})},
		{"a glob in tests", "unit-paths", lnTwo(map[string]any{"tests": []any{"tests/test_*.py"}})},
		{"an absolute path", "unit-paths", lnTwo(map[string]any{"owns": []any{"/etc/passwd"}})},
		{"a path that leaves the worktree", "unit-paths", lnTwo(map[string]any{"owns": []any{"../b.py"}})},
		{"an empty owns", "unit-paths", lnTwo(map[string]any{"owns": []any{}})},
		{"owns outside the task's touches", "unit-touches", lnTwo(map[string]any{"owns": []any{"d.py"}})},
		{"a tests path that does not match test_globs", "unit-tests", lnTwo(map[string]any{"tests": []any{"b_check.py"}})},
		{"a tests path that exists at the base", "unit-tests", lnTwo(map[string]any{"tests": []any{"tests/test_old.py"}})},
		{"a tests directory holding an existing test", "unit-tests",
			list(map[string]any{"tests": []any{"tests/"}}, map[string]any{"tests": []any{"pkg/test_b.py"}})},
		{"an unknown unit in after", "unit-after", lnTwo(map[string]any{"after": []any{"U9"}})},
		{"a cycle in after", "unit-after", list(map[string]any{"after": []any{"U2"}}, map[string]any{"after": []any{"U1"}})},
		{"a unit after itself", "unit-after", lnTwo(map[string]any{"after": []any{"U2"}})},
		{"a second unit with no needed", "unit-needed", lnTwo(map[string]any{"needed": "  "})},
		{"a repeated unit id", "unit-id", []any{unitSpec("U1", "a"), lnUnit("U1", "a", map[string]any{"owns": []any{"b.py"}})}},
		{"a unit id that is not an id", "unit-id", list(map[string]any{}, map[string]any{"id": "U 2"})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			lnRefused(t, lnSim(t), c.units, lnTwoItems(), c.check)
		})
	}
}

// A tests directory that holds no test at the base is fine, and a test path that does not exist yet.
func TestUnitTestPathsThatAreNewAreAccepted(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	units := lnTwo(map[string]any{"tests": []any{"tests/newdir/"}})
	if _, err := analyze(sim, units, lnTwoItems()); err != nil {
		t.Fatal(err)
	}
	if got := lnStrings(sim.Lane("U2")["tests"]); got != "tests/newdir" {
		t.Fatalf("U2 tests %q: the stored path is the cleaned one", got)
	}
}

func TestItemsMustNameDeclaredUnitsAndEveryUnitNeedsOne(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		items []any
	}{
		{"an item names an undeclared unit", []any{item("U1", 0), item("U9", 1), item("U1", 2)}},
		{"a declared unit has no item", []any{item("U1", 0), item("U1", 1), item("U1", 2)}},
		{"an item names no unit", []any{item("U1", 0), lnWithoutUnit(item("U2", 1)), item("U1", 2)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			lnRefused(t, lnSim(t), lnTwo(nil), c.items, "unit-items")
		})
	}
}

func TestARefusedUnitListIsOnRecordAsTddListFailed(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	if _, err := analyze(sim, lnTwo(map[string]any{"owns": []any{"a.py"}}), lnTwoItems()); err == nil {
		t.Fatal("the overlap was accepted")
	}
	failed := sim.Detail("tdd-list-failed")
	if failed == nil || str(failed["check"]) != "unit-overlap" {
		t.Fatalf("tdd-list-failed %v in %v", failed, sim.Events())
	}
	if got := model.Int(model.Obj(sim.TDD()["attempts"])["analyzer"]); got != 1 {
		t.Fatalf("the refusal cost %d analyzer attempts, want 1", got)
	}
}

func TestTheFirstUnitNeedsNoNeeded(t *testing.T) {
	t.Parallel()
	sim := lnSim(t)
	units := []any{lnUnit("U1", "a", map[string]any{"needed": ""}), unitSpec("U2", "b")}
	if _, err := analyze(sim, units, lnTwoItems()); err != nil {
		t.Fatal(err)
	}
	if got := str(sim.TDD()["step"]); got != "lanes" {
		t.Fatalf("step %q", got)
	}
}

// A tests directory is refused for the existing test it holds, not for another reason: the other
// unit's tests path is a valid one here.
func TestATestsDirectoryHoldingAnExistingTestIsRefusedForThatTest(t *testing.T) {
	t.Parallel()
	sim := lnSim(t, lnPkgTests)
	units := []any{lnUnit("U1", "a", map[string]any{"tests": []any{"tests/"}}), lnUnit("U2", "b", map[string]any{"tests": []any{"pkg/test_b.py"}})}
	lnRefused(t, sim, units, lnTwoItems(), "unit-tests")
	if message := str(model.Obj(sim.TDD()["last_error"])["message"]); !strings.Contains(message, "tests/test_old.py") {
		t.Fatalf("the refusal does not name the existing test: %s", message)
	}
	fresh := lnSim(t, lnPkgTests)
	units = []any{unitSpec("U1", "a"), lnUnit("U2", "b", map[string]any{"tests": []any{"pkg/"}})}
	if _, err := analyze(fresh, units, lnTwoItems()); err != nil {
		t.Fatalf("a tests directory with no test in it was refused: %v", err)
	}
}
