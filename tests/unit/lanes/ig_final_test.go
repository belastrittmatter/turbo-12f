package lanes

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// CrossUnitRefactorTest and EndToEndTest of the Python lane tests: what follows the last merge.

// igMergeAll merges the lanes in the order given, each after its own work.
func igMergeAll(t *testing.T, sim *lanesim.Sim, names map[string]string, order ...string) {
	t.Helper()
	for _, unit := range order {
		igFinish(t, sim, unit, names[unit], "", "")
		igIntegrate(t, sim, unit)
	}
}

var igModules = map[string]string{"U1": "a", "U2": "b", "U3": "c"}

func TestLinesOverTheThresholdSendTheMergedRunToOneRefactor(t *testing.T) {
	t.Parallel()
	sim := newSim(t, igTask(map[string]any{"refactor_skip_max_lines": 5}))
	mustAnalyze(t, sim)
	igMergeAll(t, sim, igModules, "U1", "U2", "U3")
	record := sim.TDD()
	igEq(t, "run step", record["step"], "refactor")
	igEq(t, "lines since the refactor", record["lines_since_refactor"], 6)
	igEq(t, "event next", sim.Detail("tdd-integrated")["next"], "refactor")

	msg, err := sim.Engine("").Refactor(map[string]any{"summary": "nothing to clean", "changed": false}, "")
	igMust(t, msg, err)
	igEq(t, "run step after the refactor", record["step"], "final")
	igEq(t, "lines since the refactor", record["lines_since_refactor"], 0)
	msg, err = igFinal(sim)
	igMust(t, msg, err)
	igEq(t, "phase", sim.Run["phase"], "qc")
}

func TestASmallChangeWithoutDirectivesGoesStraightToFinal(t *testing.T) {
	t.Parallel()
	sim := newSim(t, igTask(map[string]any{"refactor_skip_max_lines": 5}))
	igStart(t, sim, nil, nil)
	igMergeAll(t, sim, igModules, "U1", "U2")
	igEq(t, "run step", sim.TDD()["step"], "final")
	igEq(t, "lines since the refactor", sim.TDD()["lines_since_refactor"], 4)
	igEq(t, "event next", sim.Detail("tdd-integrated")["next"], "final")
}

func TestAPendingDirectiveSendsTheMergedRunToTheRefactor(t *testing.T) {
	t.Parallel()
	sim := newSim(t, igTask(map[string]any{"refactor_skip_max_lines": 5}))
	units, items := igPair()
	args := map[string]any{"units": units, "items": items, "gaps": []any{}, "directives": []any{"R1: rename fa"}}
	if _, err := sim.Engine("").Analyze(args); err != nil {
		t.Fatal(err)
	}
	igMergeAll(t, sim, igModules, "U1", "U2")
	igEq(t, "run step", sim.TDD()["step"], "refactor")
	igEq(t, "directives", sim.TDD()["directives"], "[R1: rename fa]")
}

func TestThreeUnitsRunFromFanOutThroughIntegrationToFinal(t *testing.T) {
	t.Parallel()
	sim := newSim(t)
	mustAnalyze(t, sim)
	finish(t, sim, "U1", "a")
	finish(t, sim, "U2", "b")
	igEq(t, "next of U3", igNext(sim, "U3"), "waiting: after U1, U2")
	for _, unit := range igFinishOrder(sim) {
		igIntegrate(t, sim, unit)
	}
	igEq(t, "next of U3", igNext(sim, "U3"), "red: red")
	finish(t, sim, "U3", "c")
	igIntegrate(t, sim, "U3")

	record := sim.TDD()
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged U3:merged")
	igEq(t, "run step", record["step"], "final")
	var done []string
	for _, i := range model.List(record["items"]) {
		if item := model.Obj(i); item["status"] == "done" {
			done = append(done, str(item["id"]))
		}
	}
	igEq(t, "done items", done, "[U1-T1 U2-T1 U3-T1]")
	order := igStrings(record["merge_order"])
	igEq(t, "last merged", order[len(order)-1], "U3")
	igEq(t, "integrations", record["integrations"], 3)

	msg, err := igFinal(sim)
	igMust(t, msg, err)
	igEq(t, "phase", sim.Run["phase"], "qc")
	candidate := str(model.Obj(sim.Run["candidate"])["commit"])
	igEq(t, "candidate is the integration tip", candidate, igHead(sim))
	for _, name := range []string{"a", "b", "c"} {
		igEq(t, name+".py at the candidate", sim.Main.FilesAt(candidate)[name+".py"], moduleSource(name, 1))
	}
	igEq(t, "tdd step", record["step"], "done")
	igEq(t, "final commit", model.Obj(record["final"])["commit"], candidate)
	igEq(t, "final event", len(sim.Details("tdd-final")), 1)
}

// igFinishOrder is the lanes ready to integrate, the one that finished first first (finish time,
// then unit id).
func igFinishOrder(sim *lanesim.Sim) []string {
	var units []string
	for _, unit := range sim.Units() {
		if sim.Lane(unit)["status"] == "done" {
			units = append(units, unit)
		}
	}
	for i := range units {
		for j := i + 1; j < len(units); j++ {
			a, b := model.Float(sim.Lane(units[i])["finished_at"]), model.Float(sim.Lane(units[j])["finished_at"])
			if b < a || (a == b && units[j] < units[i]) {
				units[i], units[j] = units[j], units[i]
			}
		}
	}
	return units
}
