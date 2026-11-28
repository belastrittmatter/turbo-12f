package lanes

import (
	"math"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The lane forms of the commands through the binary: status, escalate, resume, context and
// tool-schema each speak for one lane; a paused lane stops alone.
func TestX_LaneCommandsSpeakForOneLaneThroughTheBinary(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	must(t, f.analyzeUnits(units(), unitItem("U1", 0), unitItem("U2", 1), unitItem("U3", 2)))
	flags := func(args ...string) []string { return append(args, f.Flags()...) }

	u1 := xLaneStatus(f, "U1")
	if u1["unit"] != "U1" || u1["status"] != "active" || u1["next"] != "red: red" || model.Obj(u1["tdd"])["step"] != "red" {
		t.Errorf("status --unit U1: %v", u1)
	}
	u3 := xLaneStatus(f, "U3")
	if u3["status"] != "waiting" || u3["next"] != "waiting: after U1, U2" {
		t.Errorf("status --unit U3: %v", u3)
	}
	whole := xJSON(t, must(t, f.T12(flags("status")...)))
	var rows []string
	for _, row := range model.List(whole["lanes"]) {
		rows = append(rows, model.Str(model.Obj(row)["unit"]))
	}
	if strings.Join(rows, ",") != "U1,U2,U3" {
		t.Errorf("status lists the lanes %v", rows)
	}
	if res := f.T12(flags("status", "--unit", "U9")...); res.Code != 1 {
		t.Errorf("status of a lane nobody declared exited %d:\n%s", res.Code, res.Out())
	}

	// the lane's context is the lane's
	red := f.T12(flags("context", "--role", "red", "--phase", "tdd", "--unit", "U2")...)
	context := xContext(t, must(t, red))
	if context["unit"] != "U2" || strings.Join(model.StringList(context["writable"]), ",") != "b.go,b_test.go" {
		t.Errorf("context --unit U2: unit %v writable %v", context["unit"], context["writable"])
	}
	if context["worktree"] != f.laneWT("U2") {
		t.Errorf("context worktree %v, want %s", context["worktree"], f.laneWT("U2"))
	}
	for _, args := range [][]string{
		{"tool-schema", "--role", "reviewer-bugs", "--unit", "U1"},
		{"context", "--role", "analyzer", "--phase", "tdd", "--unit", "U1"},
		{"context", "--role", "red", "--phase", "tdd", "--unit", "U9"},
	} {
		if res := f.T12(flags(args...)...); res.Code != 1 {
			t.Errorf("t12 %s exited %d, want 1:\n%s", strings.Join(args, " "), res.Code, res.Out())
		}
	}
	schema := must(t, f.T12(flags("tool-schema", "--role", "red", "--unit", "U1")...))
	if !strings.Contains(schema.Stdout, "red_test_ready") {
		t.Errorf("the red schema of a lane:\n%s", schema.Stdout)
	}

	// escalate pauses U1 alone
	res := must(t, f.T12(flags("escalate", "--unit", "U1", "--question", "which module?")...))
	if !strings.Contains(res.Stdout, "lane U1 paused") {
		t.Errorf("escalate said:\n%s", res.Out())
	}
	paused := xLaneStatus(f, "U1")
	if paused["status"] != "paused" || paused["next"] != "human: answer 'which module?'" {
		t.Errorf("status --unit U1 after escalate: %v", paused)
	}
	if got := f.Run()["phase"]; got != "tdd" {
		t.Errorf("run phase %v after a lane escalated, want tdd", got)
	}
	if got := xLaneStatus(f, "U2")["next"]; got != "red: red" {
		t.Errorf("U2 next %v, want red: red", got)
	}
	must(t, f.red("U2", "B", moduleTest("B")))
	if res := f.red("U1", "A", moduleTest("A")); res.Code == 0 {
		t.Errorf("a paused lane took an act:\n%s", res.Out())
	}

	// resume needs the answer; the lane then goes on
	if res := f.T12(flags("resume", "--unit", "U1")...); res.Code != 1 {
		t.Errorf("resume --unit without an answer exited %d:\n%s", res.Code, res.Out())
	}
	if res := f.T12(flags("resume", "--op-limit", "100")...); res.Code == 0 || !strings.Contains(res.Stderr, "--op-limit belongs to a lane") {
		t.Errorf("resume --op-limit without --unit:\n%s", res.Out())
	}
	must(t, f.T12(flags("resume", "--unit", "U1", "--answer", "module a")...))
	lane := f.lane("U1")
	escalations := model.List(lane["escalations"])
	if lane["status"] != "active" || len(escalations) != 1 || model.Obj(escalations[0])["answer"] != "module a" {
		t.Errorf("lane U1 after resume: %v %v", lane["status"], escalations)
	}
	must(t, f.red("U1", "A", moduleTest("A")))
	types := strings.Join(f.Events(), " ")
	for _, want := range []string{"human-contact", "human-response", "resumed"} {
		if !strings.Contains(types, want) {
			t.Errorf("no %s event in %s", want, types)
		}
	}
	must(t, f.T12(flags("verify")...))
}

// Each lane has a share of the room under the 10 s unit tier; the share a merged lane did not
// use goes to the lanes still to merge, and status shows it.
func TestX_StatusShowsEachLanesTimeShareAndAMergeReturnsTheUnusedPart(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	must(t, f.analyzeUnits(units(), unitItem("U1", 0), unitItem("U2", 1), unitItem("U3", 2)))

	fanout := xDetails(f, "tdd-fanout")
	if len(fanout) != 1 {
		t.Fatalf("tdd-fanout events: %v", fanout)
	}
	room := model.Float(fanout[0]["time_room_s"])
	if room <= 5 || room > 10 {
		t.Fatalf("the room under the unit tier limit is %.2fs", room)
	}
	budgets := map[string]map[string]any{}
	total := 0.0
	for _, unit := range []string{"U1", "U2", "U3"} {
		budgets[unit] = model.Obj(xLaneStatus(f, unit)["budget"])
		total += model.Float(budgets[unit]["time_s"])
	}
	if math.Abs(total-room) > 0.01 {
		t.Errorf("the lanes' shares add up to %.3fs, the room is %.3fs", total, room)
	}
	if _, ok := budgets["U1"]["time_base_s"]; !ok {
		t.Errorf("a started lane has no time_base_s: %v", budgets["U1"])
	}
	before := model.Float(budgets["U2"]["time_s"])

	f.finish("U1", "A")
	must(t, f.integrate("U1"))
	integrated := xDetails(f, "tdd-integrated")
	if len(integrated) != 1 {
		t.Fatalf("tdd-integrated events: %v", integrated)
	}
	returned := model.Float(integrated[0]["time_returned_s"])
	if returned <= 0 {
		t.Fatalf("U1 used almost none of its %.2fs yet returned %.3fs", model.Float(budgets["U1"]["time_s"]), returned)
	}
	granted, added := 0.0, map[string]float64{}
	for _, g := range model.List(integrated[0]["time_grants"]) {
		grant := model.Obj(g)
		added[model.Str(grant["unit"])] = model.Float(grant["added_s"])
		granted += model.Float(grant["added_s"])
	}
	if len(added) != 2 || added["U2"] <= 0 || added["U3"] <= 0 || math.Abs(granted-returned) > 0.01 {
		t.Errorf("time_grants %v do not hand back the %.3fs to U2 and U3", added, returned)
	}
	after := model.Float(model.Obj(xLaneStatus(f, "U2")["budget"])["time_s"])
	if after <= before || math.Abs(after-before-added["U2"]) > 0.01 {
		t.Errorf("U2's share is %.3fs after U1 merged, was %.3fs, the grant was %.3fs", after, before, added["U2"])
	}
}
