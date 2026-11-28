// Package lanes holds the unit tests of parallel lanes: the TDD engine over the in-memory
// repository of tests/support/lanesim, with no git and no process.
package lanes

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// The task of the Python LaneCase: three modules a, b, c, each with a function f<name> that
// returns 0, and a test per module that wants 1. Red writes tests/test_<name>.py, green changes
// <name>.py.

// moduleTestLine is the line of the failing assertion in a module test.
const moduleTestLine = 6

var returnsOne = regexp.MustCompile(`return 1\b`)

// moduleTest is the red test of module name.
func moduleTest(name string) string {
	return fmt.Sprintf("import unittest\nfrom %[1]s import f%[1]s\n\nclass Test%[2]s(unittest.TestCase):\n"+
		"    def test_%[1]s(self):\n        self.assertEqual(f%[1]s(), 1)\n", name, strings.ToUpper(name))
}

func moduleSource(name string, value int) string {
	return fmt.Sprintf("def f%s():\n    return %d\n", name, value)
}

// greenPatch makes module name return one.
func greenPatch(name string) string {
	return lanesim.PatchOf(map[string]string{name + ".py": moduleSource(name, 1)})
}

// pyTests runs the module tests the way unittest would: a test file tests/test_<name>.py passes
// when <name>.py returns one, and otherwise fails at its assertion on line 6.
func pyTests(files map[string]string, tier string, argv []string) tdd.Outcome {
	var failed []string
	for path := range files {
		name, ok := strings.CutPrefix(path, "tests/test_")
		if !ok {
			continue
		}
		name = strings.TrimSuffix(name, ".py")
		source, has := files[name+".py"]
		if has && !returnsOne.MatchString(source) {
			failed = append(failed, fmt.Sprintf("FAIL: test_%[1]s (tests.test_%[1]s.Test%[2]s.test_%[1]s)\n"+
				"Traceback (most recent call last):\n  File \"tests/test_%[1]s.py\", line %[3]d, in test_%[1]s\n"+
				"AssertionError: 0 != 1\n", name, strings.ToUpper(name), moduleTestLine))
		}
	}
	if len(failed) == 0 {
		return lanesim.Passing()
	}
	return lanesim.Failing(strings.Join(failed, "\n") + "\nFAILED (failures=" + fmt.Sprint(len(failed)) + ")\n")
}

var baseFiles = map[string]string{
	"a.py": moduleSource("a", 0), "b.py": moduleSource("b", 0), "c.py": moduleSource("c", 0),
	"tests/__init__.py": "", "tests/test_old.py": "import unittest\n\n\nclass Old(unittest.TestCase):\n    def test_old(self):\n        self.assertTrue(True)\n",
}

// newSim is the run of the three modules, ready for the analyzer.
func newSim(t *testing.T, mutate ...func(*lanesim.Options)) *lanesim.Sim {
	t.Helper()
	o := lanesim.Options{Files: baseFiles, Tests: pyTests, Task: map[string]any{"refactor_skip_max_lines": 100}}
	for _, m := range mutate {
		m(&o)
	}
	return lanesim.New(t, o)
}

func unitSpec(id, name string, after ...string) map[string]any {
	a := []any{}
	for _, x := range after {
		a = append(a, x)
	}
	return map[string]any{"id": id, "owns": []any{name + ".py"}, "tests": []any{"tests/test_" + name + ".py"},
		"after": a, "needed": "owns its own module"}
}

func item(unit string, criterion int) map[string]any {
	return map[string]any{"text": fmt.Sprintf("f%c returns 1", 'a'+criterion), "kind": "behavior", "tier": "unit",
		"source": "criterion", "needed": "a constant", "criteria": []any{criterion}, "unit": unit}
}

// threeUnits is the usual list: c follows a and b.
func threeUnits() (units, items []any) {
	return []any{unitSpec("U1", "a"), unitSpec("U2", "b"), unitSpec("U3", "c", "U1", "U2")},
		[]any{item("U1", 0), item("U2", 1), item("U3", 2)}
}

// analyze is the analyzer's test_list_ready call.
func analyze(sim *lanesim.Sim, units, items []any) (string, error) {
	args := map[string]any{"items": items, "gaps": []any{}, "directives": []any{}}
	if units != nil {
		args["units"] = units
	}
	return sim.Engine("").Analyze(args)
}

func mustAnalyze(t *testing.T, sim *lanesim.Sim) {
	t.Helper()
	units, items := threeUnits()
	if _, err := analyze(sim, units, items); err != nil {
		t.Fatal(err)
	}
}

// red writes the module's test in the lane's worktree and calls red_test_ready for the lane's first item.
func red(sim *lanesim.Sim, unit, name string) (string, error) {
	sim.Worlds[unit].Write("tests/test_"+name+".py", moduleTest(name))
	return sim.Engine(unit).Red(map[string]any{
		"item_id": unit + "-T1", "test_file": "tests/test_" + name + ".py", "test_name": "test_" + name,
		"last_assertion_line": moduleTestLine, "defeats": "a constant zero", "add_items": []any{}})
}

func green(sim *lanesim.Sim, unit, patch string) (string, error) {
	return sim.Engine(unit).Green(patch)
}

func noCheat(sim *lanesim.Sim, unit string) (string, error) {
	return sim.Engine(unit).NoCheatLeft(map[string]any{"reason": "every case is covered"})
}

// finish takes a lane through red, green and no_cheat_left.
func finish(t *testing.T, sim *lanesim.Sim, unit, name string) {
	t.Helper()
	for _, step := range []func() (string, error){
		func() (string, error) { return red(sim, unit, name) },
		func() (string, error) { return green(sim, unit, greenPatch(name)) },
		func() (string, error) { return noCheat(sim, unit) },
	} {
		if _, err := step(); err != nil {
			t.Fatalf("lane %s: %v", unit, err)
		}
	}
}

// integrate is `tdd-step --unit`: the lane's own checks, then the merge.
func integrate(sim *lanesim.Sim, unit string) (string, error) {
	if paused, err := sim.Engine(unit).LaneFinal(); err != nil || paused != "" {
		return paused, err
	}
	return sim.Engine("").Integrate(sim.Lanes[unit])
}

func str(v any) string { return model.Str(v) }
