package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// The mutation check of final, over the engine's fake host. mutHost is a host that can mutate: its
// Mutate answers what the test sets, and RunTierMutated runs the unit tests of the commit with the
// mutant's span really replaced in the file it names.

type mutHost struct {
	*fakeEngineHost
	c      *engCase
	result tdd.MutationResult
	asked  [][]string
	// skipped is what each Mutate call was told to leave out (the mutants claimed equivalent).
	skipped [][]string
}

var (
	_ tdd.MutationHost = (*mutHost)(nil)
	_ tdd.MutantHost   = (*mutHost)(nil)
)

func (h *mutHost) Mutate(_ tdd.Repo, _ string, first, skip []string) (tdd.MutationResult, error) {
	h.asked = append(h.asked, first)
	h.skipped = append(h.skipped, skip)
	return h.result, nil
}

func (h *mutHost) RunTierMutated(commit, _ string, argv []string, name string, m tdd.Mutation) (tdd.Outcome, error) {
	files := copyFiles(h.w.commits[commit])
	mutated, err := m.Apply([]byte(files[m.File]))
	if err != nil {
		return tdd.Outcome{}, err
	}
	files[m.File] = string(mutated)
	out := engPython("tests/")(files)
	out.Ref = map[string]any{"name": name, "observation": map[string]any{"exit_code": out.ExitCode}}
	return out, nil
}

const mutKillTest = "import unittest\n\nfrom app import add\n\n\nclass KillTest(unittest.TestCase):\n" +
	"    def test_kill(self):\n        self.assertEqual(add(2, 3), 5)\n"

func mutSurvivor() tdd.MutationResult {
	const span = "a + b" // the mutant makes add a constant: only a test that adds other numbers than 1 + 2 sees it
	return tdd.MutationResult{
		Record: map[string]any{"outcome": tdd.MutationSurvived, "summary": "1 of 1 mutants survived"},
		Survivor: map[string]any{"description": "app.py:2 add: a + b -> 3", "file": "app.py", "function": "add", "operator": "arithmetic",
			"line": 2, "original": span, "mutated": "3", "fingerprint": "fp-1", "span": span, "repl": "3",
			"start": strings.Index(engAppWith(span), span), "end": strings.Index(engAppWith(span), span) + len(span)},
		Ref: map[string]any{"name": "mutation-output.txt"},
	}
}

func mutFinalCase(t *testing.T, result tdd.MutationResult) (*engCase, *mutHost) {
	t.Helper()
	c := engToFinal(t)
	h := &mutHost{fakeEngineHost: c.host, c: c, result: result}
	c.eng.Host = h
	return c, h
}

func TestMutFinalASurvivingMutantSendsTheRunToRedInMutantMode(t *testing.T) {
	t.Parallel()
	c, _ := mutFinalCase(t, mutSurvivor())
	_, err := c.eng.Final()
	if err == nil || !strings.Contains(err.Error(), "a mutant survived (app.py:2 add: a + b -> 3); back to tdd at red, repairs used 1/") {
		t.Fatalf("err = %v", err)
	}
	engEqual(t, "phase", c.run["phase"], "tdd")
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "mode", c.tdd["mode"], "mutant")
	engEqual(t, "mutant", model.Obj(c.tdd["mutant"])["fingerprint"], "fp-1")
	engEqual(t, "repairs", model.Int(model.Obj(c.run["budgets"])["repairs_used"]), 1)
	engEqual(t, "findings source", model.Obj(c.tdd["findings"])["source"], "mutation")
	engEqual(t, "no candidate", c.run["candidate"], nil)
	engEqual(t, "no final", c.tdd["final"], nil)
	events := c.host.events()
	engEqual(t, "events", events[len(events)-2:], []string{"mutation-survived", "tdd-repair"})
}

func TestMutRedInMutantModeAcceptsATestThatFailsWithTheMutantAndPassesWithoutIt(t *testing.T) {
	t.Parallel()
	c, h := mutFinalCase(t, mutSurvivor())
	if _, err := c.eng.Final(); err == nil {
		t.Fatal("the survivor was not refused")
	}
	c.w.write("tests/test_kill.py", mutKillTest)
	args := c.redArgs("new", map[string]any{"test_file": "tests/test_kill.py", "test_name": "test_kill",
		"add_items": engList(engItemIn("unit", "kills the app.py:2 mutant", 0))})
	if _, err := c.eng.Red(args); err != nil {
		t.Fatalf("red: %v", err)
	}
	engEqual(t, "step", c.step(), "final")
	engEqual(t, "mode", c.tdd["mode"], "initial")
	engEqual(t, "mutant cleared", c.tdd["mutant"], nil)
	entry := model.Obj(model.List(c.tdd["history"])[len(model.List(c.tdd["history"]))-1])
	engEqual(t, "history kind", entry["kind"], "mutation-kill")
	engEqual(t, "history mutant", entry["mutant"], "fp-1")
	h.result = tdd.MutationResult{Record: map[string]any{"outcome": tdd.MutationAllKilled, "summary": "1 mutants, all killed"}}
	if _, err := c.eng.Final(); err != nil {
		t.Fatalf("final: %v", err)
	}
	engEqual(t, "phase", c.run["phase"], "qc")
	engEqual(t, "survivors tried first", h.asked[len(h.asked)-1], []string{"fp-1"})
}

func TestMutRedInMutantModeRefusesATestThatPassesWithTheMutant(t *testing.T) {
	t.Parallel()
	c, _ := mutFinalCase(t, mutSurvivor())
	if _, err := c.eng.Final(); err == nil {
		t.Fatal("the survivor was not refused")
	}
	// add(1, 2) is 3 with the mutant too: this test does not kill it
	weak := strings.Replace(mutKillTest, "add(2, 3), 5", "add(1, 2), 3", 1)
	c.w.write("tests/test_kill.py", weak)
	args := c.redArgs("new", map[string]any{"test_file": "tests/test_kill.py", "test_name": "test_kill",
		"add_items": engList(engItemIn("unit", "kills the app.py:2 mutant", 0))})
	_, err := c.eng.Red(args)
	c.wantRefused(err, "red-tautology")
	engContains(t, "message", c.message(), "does not kill it")
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "mode", c.tdd["mode"], "mutant")
}

func TestMutFinalWithNoSurvivorRecordsTheMutationCheckAndPinsTheCandidate(t *testing.T) {
	t.Parallel()
	c, _ := mutFinalCase(t, tdd.MutationResult{Record: map[string]any{"outcome": tdd.MutationAllKilled, "summary": "4 mutants, all killed"}})
	msg, err := c.eng.Final()
	if err != nil {
		t.Fatal(err)
	}
	engContains(t, "message", msg, "mutation check: 4 mutants, all killed")
	engEqual(t, "phase", c.run["phase"], "qc")
	engEqual(t, "candidate", model.Obj(c.run["candidate"])["commit"], c.head())
	mutation := model.Obj(model.Obj(c.tdd["final"])["mutation"])
	engEqual(t, "outcome", mutation["outcome"], "all-killed")
	engEqual(t, "summary", mutation["summary"], "4 mutants, all killed")
}

func TestMutFinalOnAHostThatCannotMutateSkipsTheCheckAndPinsTheCandidate(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	if _, err := c.eng.Final(); err != nil {
		t.Fatal(err)
	}
	engEqual(t, "phase", c.run["phase"], "qc")
	mutation := model.Obj(model.Obj(c.tdd["final"])["mutation"])
	engEqual(t, "outcome", mutation["outcome"], "not-supported")
	engEqual(t, "candidate", model.Obj(c.run["candidate"])["commit"], c.head())
}
