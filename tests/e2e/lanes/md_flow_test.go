package lanes

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// stepOf is the run's tdd step.
func (f *mdFix) stepOf() string { return model.Str(f.TDD()["step"]) }

func TestMdVerifyPassesInEveryPhaseOfTheLanes(t *testing.T) {
	t.Parallel()
	f := mdNewFix(t)
	f.mdFanOut(2)
	f.mdVerified("after the fan-out")

	mdMust(t, f.mdRed("U1", "a"))
	f.mdVerified("after a lane's red")
	mdMust(t, f.mdGreen("U1", "a", true))
	f.mdVerified("after a lane's green")
	mdMust(t, f.mdNoCheat("U1"))
	f.mdVerified("with a lane waiting to integrate")
	f.mdFinish("U2", "b", true)

	res := mdMust(t, f.mdIntegrate("U1"))
	if !strings.Contains(res.Stdout, "lane U1 merged") || f.stepOf() != "lanes" {
		t.Fatalf("U1 did not merge (step %s):\n%s", f.stepOf(), res.Out())
	}
	f.mdVerified("after the first merge, the second lane still in flight")

	res = mdMust(t, f.mdIntegrate("U2"))
	if !strings.Contains(res.Stdout, "integration green next") || f.stepOf() != model.IntegrationGreen {
		t.Fatalf("the two tags did not fail z_pair on the merge (step %s):\n%s", f.stepOf(), res.Out())
	}
	if pending := model.PendingMerge(f.Run()); pending == nil || pending["unit"] != "U2" {
		t.Fatalf("pending merge %v, want the merge of U2", pending)
	}
	f.mdVerified("with an integration green pending")

	mdMust(t, f.mdAct("", "green", "green_ready", map[string]any{"summary": "drop the tag"},
		f.mdPatch(f.Worktree, "b.sh", "fb() { echo 1; }\n")))
	if got := f.mdLane("U2")["status"]; got != "merged" || f.stepOf() != "final" {
		t.Fatalf("after the integration green: U2 %v, step %s; want merged and final", got, f.stepOf())
	}
	f.mdVerified("after the integration green merged the lane")

	mdMust(t, f.mdCmd("tdd-step"))
	if phase := f.Run()["phase"]; phase != "qc" {
		t.Fatalf("phase %v after the final run, want qc", phase)
	}
	f.mdVerified("after every lane merged and the run reached QC")
}

// verify holds a merge's recorded unit-tier run to its exit code, as it does a green's.
func TestMdVerifyFailsWhenAMergeRecordsATierRunThatDidNotPass(t *testing.T) {
	t.Parallel()
	f := mdNewFix(t)
	f.mdFanOut(2)
	f.mdFinish("U1", "a", false)
	mdMust(t, f.mdIntegrate("U1"))
	f.mdVerified("before the record is changed")
	run := f.Run()
	record := model.Obj(run["tdd"])
	merge := model.Obj(model.List(record["merges"])[0])
	red := model.Obj(model.List(record["history"])[0])["red"]
	if merge["tests"] == nil || red == nil {
		t.Fatalf("the merge records tests %v and the history a red %v", merge["tests"], red)
	}
	merge["tests"] = red
	if err := model.SaveRun(f.Home, run); err != nil {
		t.Fatal(err)
	}
	res := f.mdCmd("verify")
	if res.Code != 1 || !strings.Contains(res.Stdout, "FAIL exit-codes: merge of lane U1: tests did not pass") {
		t.Errorf("verify exited %d:\n%s", res.Code, res.Out())
	}
}

func TestMdStatusNamesTheLaneAndTheRunHasALaneTable(t *testing.T) {
	t.Parallel()
	f := mdNewFix(t)
	if rows := f.mdJSONOf(f.mdCmd("status"))["lanes"]; !reflect.DeepEqual(rows, []any{}) {
		t.Errorf("a run before the fan-out shows lanes %#v, want an empty list", rows)
	}
	f.mdFanOut(3)
	waiting := f.mdJSONOf(mdMust(t, f.mdCmd("status", "--unit", "U3")))
	if waiting["unit"] != "U3" || waiting["status"] != "waiting" || waiting["next"] != "waiting: after U1, U2" {
		t.Errorf("U3: unit %v status %v next %v", waiting["unit"], waiting["status"], waiting["next"])
	}
	if waiting["fork_commit"] != nil || !reflect.DeepEqual(waiting["after"], []any{"U1", "U2"}) {
		t.Errorf("a waiting lane has no fork yet and names what it follows: fork %v after %v", waiting["fork_commit"], waiting["after"])
	}

	mdMust(t, f.mdRed("U1", "a"))
	status := f.mdJSONOf(mdMust(t, f.mdCmd("status", "--unit", "U1")))
	for key, want := range map[string]any{"unit": "U1", "status": "active", "branch": "t12/toy-1/U1", "next": "green: green",
		"worktree": f.mdWT("U1"), "task_id": "toy-1"} {
		if status[key] != want {
			t.Errorf("status --unit U1: %s = %v, want %v", key, status[key], want)
		}
	}
	for _, key := range []string{"owns", "tests", "after", "fork_commit", "budget", "ops_used", "tdd"} {
		if _, ok := status[key]; !ok {
			t.Errorf("status --unit U1 has no %q", key)
		}
	}
	if got := model.Obj(status["tdd"]); got["step"] != "green" || model.Int(got["items_total"]) != 1 || model.Int(got["items_done"]) != 0 {
		t.Errorf("status --unit U1 tdd = %v, want the lane at green with one item not done", got)
	}
	if status["ops_used"] != json.Number("1") && model.Int(status["ops_used"]) != 1 {
		t.Errorf("ops_used %v after one act, want 1", status["ops_used"])
	}
	run := f.mdJSONOf(mdMust(t, f.mdCmd("status")))
	var units []string
	for _, row := range model.List(run["lanes"]) {
		units = append(units, model.Str(model.Obj(row)["unit"]))
	}
	if !reflect.DeepEqual(units, []string{"U1", "U2", "U3"}) {
		t.Errorf("the run's lane table lists %v, want U1 U2 U3", units)
	}
	if row := model.Obj(model.List(run["lanes"])[0]); row["status"] != "active" || row["tip"] != f.mdLane("U1")["last_good_commit"] {
		t.Errorf("U1's row %v does not follow the lane", row)
	}
	if got, want := model.Int(model.Obj(run["budgets"])["ops_used"]), 1; got != want {
		t.Errorf("the run's own ops_used is %d, want %d: a lane's operations stay in its record until it merges", got, want)
	}

	res := f.mdCmd("status", "--unit", "U9")
	if res.Code == 0 || !strings.Contains(res.Out(), `no lane "U9"`) {
		t.Errorf("status of an unknown unit exited %d:\n%s", res.Code, res.Out())
	}
}

// contextOf is the JSON a role's context ends with.
func (f *mdFix) contextOf(args ...string) map[string]any {
	f.t.Helper()
	res := mdMust(f.t, f.mdCmd(append([]string{"context", "--phase", "tdd"}, args...)...))
	const marker = "--- context (JSON) ---\n"
	i := strings.LastIndex(res.Stdout, marker)
	if i < 0 {
		f.t.Fatalf("no context in the output:\n%s", res.Stdout)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Stdout[i+len(marker):]), &out); err != nil {
		f.t.Fatalf("the context is not JSON: %v", err)
	}
	return out
}

func TestMdContextForALaneIsTheLanes(t *testing.T) {
	t.Parallel()
	f := mdNewFix(t)
	f.mdFanOut(3)
	red := f.contextOf("--role", "red", "--unit", "U2")
	if red["worktree"] != f.mdWT("U2") || red["branch"] != "t12/toy-1/U2" || red["unit"] != "U2" {
		t.Errorf("red context: worktree %v branch %v unit %v", red["worktree"], red["branch"], red["unit"])
	}
	var ids []any
	for _, item := range model.List(red["items"]) {
		ids = append(ids, model.Obj(item)["id"])
	}
	if !reflect.DeepEqual(ids, []any{"U2-T1"}) || !reflect.DeepEqual(red["writable"], []any{"b.sh", "tests/unit/b.sh"}) {
		t.Errorf("red context: items %v writable %v, want the lane's item and its own files only", ids, red["writable"])
	}
	if model.Float(red["time_share_s"]) <= 0 {
		t.Errorf("red context: time_share_s %v, a lane is told its share of the unit tier's time", red["time_share_s"])
	}
	before := model.Int(model.Obj(red["budgets"])["ops_left"])

	mdMust(t, f.mdRed("U2", "b"))
	green := f.contextOf("--role", "green", "--unit", "U2")
	if item := model.Obj(green["current_item"]); item["id"] != "U2-T1" || !reflect.DeepEqual(green["writable"], []any{"b.sh"}) {
		t.Errorf("green context: current_item %v writable %v, want U2-T1 and its production file", item, green["writable"])
	}
	if strings.Contains(mdJSONString(green["current_item"]), "tests/unit/b.sh") {
		t.Errorf("the green role is shown the red test: %v", green["current_item"])
	}
	if after := model.Int(model.Obj(green["budgets"])["ops_left"]); after != before-1 {
		t.Errorf("ops_left %d after the lane's red, was %d: a lane's operations count against the run's limit", after, before)
	}
}

func mdJSONString(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestMdALaneRoleMustBeRedGreenOrRefactor(t *testing.T) {
	t.Parallel()
	f := mdNewFix(t)
	f.mdFanOut(2)
	refuse := func(res toyrepo.Result, want string) {
		t.Helper()
		if res.Code == 0 || !strings.Contains(res.Out(), want) {
			t.Errorf("exited %d, want a refusal with %q:\n%s", res.Code, want, res.Out())
		}
	}
	refuse(f.mdCmd("context", "--role", "analyzer", "--phase", "tdd", "--unit", "U1"), "does not work in a lane")
	refuse(f.mdCmd("tool-schema", "--role", "reviewer-bugs", "--unit", "U1"), "does not work in a lane")
	refuse(f.mdCmd("tool-schema", "--role", "analyzer", "--host-tools", "--unit", "U1"), "does not work in a lane")
	refuse(f.mdCmd("context", "--role", "red", "--phase", "tdd", "--unit", "U9"), `no lane "U9"`)
	refuse(f.mdCmd("tool-schema", "--role", "red", "--unit", "U9"), `no lane "U9"`)
	refuse(f.mdCmd("context", "--role", "painter", "--phase", "tdd", "--unit", "U1"), "is not in this run")
	for _, role := range []string{"red", "green", "refactor"} {
		if res := mdMust(t, f.mdCmd("tool-schema", "--role", role, "--unit", "U1")); !strings.Contains(res.Stdout, "properties") {
			t.Errorf("tool-schema for %s is not a schema:\n%s", role, res.Stdout)
		}
	}
	if res := mdMust(t, f.mdCmd("tool-schema", "--role", "red", "--unit", "U1")); !strings.Contains(res.Stdout, "red_test_ready") {
		t.Errorf("the red schema does not name red_test_ready:\n%s", res.Stdout)
	}
	// the same roles work for the run itself
	mdMust(t, f.mdCmd("tool-schema", "--role", "reviewer-bugs"))
}
