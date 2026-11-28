package lanes

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// A merge that leaves the unit tier over its limit (plan change 2): the merge is recorded and the
// run goes to the analyzer in tier-fix mode.

// igOverflowSim is the pair of units over the semantic rules, both lanes finished and nothing
// merged. sw is the switch the test turns on for the merge that is slow.
func igOverflowSim(t *testing.T, sw *igSwitch, mutate ...func(*lanesim.Options)) *lanesim.Sim {
	t.Helper()
	sim := newSim(t, append([]func(*lanesim.Options){igTestsOf(sw.wrap(igTests))}, mutate...)...)
	igStart(t, sim, nil, nil)
	igFinish(t, sim, "U1", "a", "", "")
	igFinish(t, sim, "U2", "b", "", "")
	return sim
}

// igSlowMerge is integrate with the unit tier slow on the merge only.
func igSlowMerge(sim *lanesim.Sim, sw *igSwitch, unit string) (string, error) {
	msg, err := igMerge(sim, unit, func() { sw.on = true })
	sw.on = false
	return msg, err
}

// igEvidence decodes the evidence a test of the run wrote.
func igEvidence(t *testing.T, sim *lanesim.Sim, name string) map[string]any {
	t.Helper()
	data, ok := sim.Evidence[name]
	if !ok {
		t.Fatalf("no evidence %s; have %v", name, igEvidenceNames(sim))
	}
	var report map[string]any
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func igEvidenceNames(sim *lanesim.Sim) []string {
	var names []string
	for name := range sim.Evidence {
		names = append(names, name)
	}
	return names
}

func TestAMergeThatLeavesTheUnitTierSlowIsRecordedAndSentToTierFix(t *testing.T) {
	t.Parallel()
	sw := &igSwitch{output: igSlowOutput}
	sim := igOverflowSim(t, sw)
	igIntegrate(t, sim, "U1")
	msg, err := igSlowMerge(sim, sw, "U2")
	igMust(t, msg, err)
	if !strings.Contains(msg, "lane U2 merged") || !strings.Contains(msg, "over its limit of 10s") || !strings.Contains(msg, "tier-fix") {
		t.Fatalf("message %q", msg)
	}

	record := sim.TDD()
	merged := str(sim.Lane("U2")["merged_commit"])
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
	igEq(t, "merge order", record["merge_order"], "[U1 U2]")
	igEq(t, "integration tip", record["last_good_commit"], merged)
	igEq(t, "integration branch head", igHead(sim), merged)
	merges := model.List(record["merges"])
	igEq(t, "merge's tests are recorded", model.Obj(merges[1])["tests"] != nil, true)
	igEq(t, "repairs used", model.Obj(sim.Run["budgets"])["repairs_used"], 1)
	igEq(t, "phase", sim.Run["phase"], "tdd")
	igEq(t, "step", record["step"], "analyzer")
	igEq(t, "mode", record["mode"], tdd.TierFixMode)
	igEq(t, "resume step", record["resume_step"], "final")
	igEq(t, "resume mode", record["resume_mode"], "initial")
	igEq(t, "analyzer attempts", model.Obj(record["attempts"])["analyzer"], 0)
	igEq(t, "unit tier time", tdd.SuiteSeconds(sim.Run), 12)

	findings := model.Obj(record["findings"])
	igEq(t, "findings source", findings["source"], model.RepairFromTierOverflow)
	igEq(t, "findings report", model.Obj(findings["report"])["name"], "tier-overflow-2.json")
	report := igEvidence(t, sim, "tier-overflow-2.json")
	igEq(t, "report measured_s", report["measured_s"], 12)
	igEq(t, "report limit_s", report["limit_s"], 10)
	igEq(t, "report killed_at_limit", report["killed_at_limit"], false)
	igEq(t, "report unit", report["unit"], "U2")
	igEq(t, "report merge commit", report["merge_commit"], merged)
	igEq(t, "report created tests", report["created_tests"], "[tests/test_a.py tests/test_b.py]")
	igEq(t, "report command", report["command"], "[test]")
	var slowest []string
	for _, s := range report["slowest_tests"].([]any) {
		entry := s.(map[string]any)
		slowest = append(slowest, str(entry["test"])+"="+igNum(entry["elapsed_s"]))
	}
	igEq(t, "report slowest tests", slowest, "[TestSlowA=7.8 TestSlowB=3.4 TestSecond=3.1 TestMid=1.2 TestSmall=0.2]")

	detail := sim.Detail("tdd-tier-overflow")
	igEq(t, "event unit", detail["unit"], "U2")
	igEq(t, "event merge commit", detail["merge_commit"], merged)
	igEq(t, "event measured", detail["measured_s"], 12)
	igEq(t, "event limit", detail["limit_s"], 10)
	igEq(t, "event killed", detail["killed_at_limit"], false)
	igEq(t, "event report", detail["report"], "tier-overflow-2.json")
	igEq(t, "event repairs", detail["repairs_used"], 1)
	igEq(t, "event repair cap", detail["repair_cap"], 3)
	igEq(t, "event next", detail["next"], "analyzer")
	igEq(t, "event slowest tests", len(detail["slowest_tests"].([]map[string]any)), 5)
	events := sim.Events()
	igEq(t, "last two events", events[len(events)-2:], "[tdd-integrated tdd-tier-overflow]")
	igEq(t, "merge event next", sim.Detail("tdd-integrated")["next"], "final")
}

func TestAKilledUnitRunIsAnOverflowAndItsTestsAreNotRecorded(t *testing.T) {
	t.Parallel()
	sw := &igSwitch{killed: true, output: "--- PASS: TestSlowA (7.80s)\n"}
	sim := igOverflowSim(t, sw)
	igIntegrate(t, sim, "U1")
	msg, err := igSlowMerge(sim, sw, "U2")
	igMust(t, msg, err)
	if !strings.Contains(msg, "killed at the limit") {
		t.Fatalf("message %q", msg)
	}

	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
	merges := model.List(sim.TDD()["merges"])
	igEq(t, "merge's tests are recorded", model.Obj(merges[1])["tests"], nil)
	igEq(t, "first merge's tests are recorded", model.Obj(merges[0])["tests"] != nil, true)
	igEq(t, "step", sim.TDD()["step"], "analyzer")
	igEq(t, "mode", sim.TDD()["mode"], tdd.TierFixMode)
	report := igEvidence(t, sim, "tier-overflow-2.json")
	igEq(t, "report killed_at_limit", report["killed_at_limit"], true)
	igEq(t, "report measured_s", report["measured_s"], 10)
	igEq(t, "event killed", sim.Detail("tdd-tier-overflow")["killed_at_limit"], true)
	igEq(t, "report slowest", len(report["slowest_tests"].([]any)), 1)
}

func TestTheSlowestTestsAreReadFromGoTestEvents(t *testing.T) {
	t.Parallel()
	events := `{"Action":"run","Test":"TestSlowA"}
{"Action":"pass","Test":"TestFast","Elapsed":0.01}
{"Action":"pass","Test":"TestSlowA","Elapsed":8.5}
{"Action":"pass","Test":"TestSlowA/case","Elapsed":4.25}
{"Action":"pass","Package":"p","Elapsed":9}
`
	sw := &igSwitch{output: events}
	sim := igOverflowSim(t, sw, func(o *lanesim.Options) {
		o.Task = map[string]any{"refactor_skip_max_lines": 100, "test_report": "go-json"}
	},
		igTestsOf(igGoJSON(sw.wrap(igTests))))
	igIntegrate(t, sim, "U1")
	msg, err := igSlowMerge(sim, sw, "U2")
	igMust(t, msg, err)

	report := igEvidence(t, sim, "tier-overflow-2.json")
	var slowest []string
	for _, s := range report["slowest_tests"].([]any) {
		entry := s.(map[string]any)
		slowest = append(slowest, str(entry["test"])+"="+igNum(entry["elapsed_s"]))
	}
	igEq(t, "slowest tests", slowest, "[TestSlowA=8.5 TestSlowA/case=4.25 TestFast=0.01]")
	igEq(t, "step", sim.TDD()["step"], "analyzer")
}

func TestASlowMergeThatAlsoFailsRoutesTheFailureFirst(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, route string
		finish      func(t *testing.T, sim *lanesim.Sim)
		failed      string
		laneStatus  string // of U2 after the failed merge
	}{
		{"the merging lane's tests", "own-tests", func(t *testing.T, sim *lanesim.Sim) {
			igFinish(t, sim, "U1", "a", "", "")
			igFinish(t, sim, "U2", "b", "", igBPatch(igOwnB))
		}, "[U2]", "active"},
		{"a merged lane's tests", "integration-green", func(t *testing.T, sim *lanesim.Sim) {
			igFinish(t, sim, "U1", "a", igTestAByModule, "")
			igFinish(t, sim, "U2", "b", "", igBPatch(igMergedB))
		}, "[U1]", "done"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sw := &igSwitch{output: igSlowOutput}
			sim := newSim(t, igTestsOf(sw.wrap(igTests)))
			igStart(t, sim, nil, nil)
			tc.finish(t, sim)
			igIntegrate(t, sim, "U1")
			msg, err := igSlowMerge(sim, sw, "U2")
			igMust(t, msg, err)

			record := sim.TDD()
			detail := sim.Detail("tdd-integration-failed")
			igEq(t, "route", detail["route"], tc.route)
			igEq(t, "failed lanes", detail["failed_lanes"], tc.failed)
			igEq(t, "check", detail["check"], "tests")
			igEq(t, "mode", record["mode"], "initial")
			igEq(t, "resume step", record["resume_step"], nil)
			igEq(t, "overflow events", len(sim.Details("tdd-tier-overflow")), 0)
			igEq(t, "evidence", len(sim.Evidence), 0)
			igEq(t, "repairs used", model.Obj(sim.Run["budgets"])["repairs_used"], 1)
			igEq(t, "lane U2", sim.Lane("U2")["status"], tc.laneStatus)
		})
	}
}

func TestTheStepTheRunResumesAtIsWhereTheMergeSentIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*lanesim.Options)
		first  string // the lane merged normally before the slow one, "" for none
		slow   string
		step   string
	}{
		{"lanes are still to merge", nil, "", "U1", "lanes"},
		{"every lane is merged", nil, "U1", "U2", "final"},
		{"a refactor is due", igTask(map[string]any{"refactor_skip_max_lines": 3}), "U1", "U2", "refactor"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sw := &igSwitch{output: igSlowOutput}
			var mutate []func(*lanesim.Options)
			if tc.mutate != nil {
				mutate = append(mutate, tc.mutate)
			}
			sim := igOverflowSim(t, sw, mutate...)
			sim.TDD()["mode"] = "review-fix"
			if tc.first != "" {
				igIntegrate(t, sim, tc.first)
			}
			msg, err := igSlowMerge(sim, sw, tc.slow)
			igMust(t, msg, err)
			igEq(t, "step", sim.TDD()["step"], "analyzer")
			igEq(t, "mode", sim.TDD()["mode"], tdd.TierFixMode)
			igEq(t, "resume step", sim.TDD()["resume_step"], tc.step)
			igEq(t, "resume mode", sim.TDD()["resume_mode"], "review-fix")
			igEq(t, "merge event next", sim.Detail("tdd-integrated")["next"], tc.step)
		})
	}
}

func TestPastTheRepairCapATierOverflowPausesTheRun(t *testing.T) {
	t.Parallel()
	sw := &igSwitch{output: igSlowOutput}
	sim := igOverflowSim(t, sw, igBudgets(map[string]any{"repair_cap": 0}))
	igIntegrate(t, sim, "U1")
	msg, err := igSlowMerge(sim, sw, "U2")
	igMust(t, msg, err)
	if !strings.Contains(msg, "repair cap is spent; paused: repair cap exceeded") {
		t.Fatalf("message %q", msg)
	}
	igEq(t, "phase", sim.Run["phase"], "paused")
	escalations := model.List(sim.Run["escalations"])
	last := model.Obj(escalations[len(escalations)-1])
	igEq(t, "escalation kind", last["kind"], "repair-cap")
	if !strings.Contains(str(last["question"]), "tier-overflow-2.json") {
		t.Fatalf("question %q does not name the report", last["question"])
	}
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
	igEq(t, "step", sim.TDD()["step"], "analyzer")
	igEq(t, "resume step", sim.TDD()["resume_step"], "final")
	detail := sim.Detail("tdd-tier-overflow")
	igEq(t, "event repairs", detail["repairs_used"], 1)
	igEq(t, "event repair cap", detail["repair_cap"], 0)
	igEq(t, "report written", len(igEvidence(t, sim, "tier-overflow-2.json")) > 0, true)
}

func TestAnIntegrateIsRefusedWhileTheRunIsInTierFix(t *testing.T) {
	t.Parallel()
	sw := &igSwitch{output: igSlowOutput}
	sim := igOverflowSim(t, sw)
	msg, err := igSlowMerge(sim, sw, "U1")
	igMust(t, msg, err)
	igEq(t, "step", sim.TDD()["step"], "analyzer")

	_, err = integrate(sim, "U2")
	igRefused(t, err, "tdd step 'analyzer'", "only while it is at 'lanes'", "the unit tier repair comes first")
	_, err = sim.Engine("").Integrate(sim.Lane("U2"))
	igRefused(t, err, "the unit tier repair comes first")
	igEq(t, "U2", sim.Lane("U2")["status"], "done")
	igEq(t, "integrations", sim.TDD()["integrations"], 1)
}

func igNum(v any) string { return strconv.FormatFloat(model.Float(v), 'f', -1, 64) }
