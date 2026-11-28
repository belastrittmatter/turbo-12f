package lanes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// LaneRunTest: a lane's lock is per lane; a command on a locked lane is refused, a command on a
// sibling goes through.
func TestALaneRunsWhileASiblingHoldsItsLockAndTheLockedLaneRefusesActs(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	err := model.WithLaneLock(f.Home, f.ID, "U2", func() error {
		if !model.IsLaneBusy(f.Home, f.ID, "U2") || model.IsLaneBusy(f.Home, f.ID, "U1") {
			t.Errorf("busy: U2 %v, U1 %v; want true and false", model.IsLaneBusy(f.Home, f.ID, "U2"), model.IsLaneBusy(f.Home, f.ID, "U1"))
		}
		clMust(t, f.clRed("U1", "a", clModuleTest("a")))
		clMust(t, f.clGreen("U1", f.clGreenPatch("U1", "a")))
		clRefused(t, f.clAct("U2", "red", "no_cheat_left", map[string]any{"reason": "x"}, nil), "busy")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if model.IsLaneBusy(f.Home, f.ID, "U2") {
		t.Error("U2 is still busy after the lock was released")
	}
	lane := f.clLane("U1")
	item := model.Obj(model.List(lane["items"])[0])
	if item["status"] != "done" || model.Int(lane["cycle"]) != 1 || lane["step"] != "red" {
		t.Errorf("U1: item %v, cycle %v, step %v; want done, 1, red", item["status"], lane["cycle"], lane["step"])
	}
	if lane2 := f.clLane("U2"); lane2["step"] != "red" || model.Int(lane2["ops_used"]) != 0 {
		t.Errorf("the refused call changed U2: step %v, ops %v", lane2["step"], lane2["ops_used"])
	}
}

// clInterval is the START and END nanosecond marks a timing test script printed.
func clInterval(t *testing.T, output string) (start, end int64) {
	t.Helper()
	for line := range strings.SplitSeq(output, "\n") {
		var n int64
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "START "); ok {
			if err := json.Unmarshal([]byte(rest), &n); err == nil {
				start = n
			}
		}
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "END "); ok {
			if err := json.Unmarshal([]byte(rest), &n); err == nil {
				end = n
			}
		}
	}
	if start == 0 || end == 0 || end < start {
		t.Fatalf("no START and END marks in the test output:\n%s", output)
	}
	return start, end
}

// clTimedTest is a module test that marks when its process starts and ends and holds for half a second.
func clTimedTest(name string) string {
	return ". ./" + name + ".sh; echo \"START $(date +%s%N)\"; sleep 0.5\n" +
		"[ \"$(f" + name + ")\" = 1 ] && exit 0\n" +
		"echo \"FAIL " + name + ".sh:3: f" + name + " is not 1\" >&2; echo \"END $(date +%s%N)\"; exit 1\n"
}

// Two lanes run at the same time: neither blocks the other, the run record stays chained, and the
// machine-wide lock lets only one timed test process run at a time, so the two red runs' processes
// never overlap.
func TestTwoLanesRunAtTheSameTimeAndTheirTimedProcessesNeverOverlap(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	toyrepo.WriteFile(t, f.clWT("U1"), clTestFile("a"), clTimedTest("a"))
	toyrepo.WriteFile(t, f.clWT("U2"), clTestFile("b"), clTimedTest("b"))
	call := func(unit, name string) toyrepo.Result {
		return f.clAct(unit, "red", "red_test_ready", clRedArgs(unit, name), nil)
	}
	results := make(chan toyrepo.Result, 2)
	go func() { results <- call("U1", "a") }()
	go func() { results <- call("U2", "b") }()
	for range 2 {
		if res := <-results; res.Code != 0 {
			t.Fatalf("a concurrent red exited %d:\n%s", res.Code, res.Out())
		}
	}
	if f.clLane("U1")["step"] != "green" || f.clLane("U2")["step"] != "green" {
		t.Fatalf("lane steps %v and %v, want green and green", f.clLane("U1")["step"], f.clLane("U2")["step"])
	}
	f.clVerifyChain()
	var spans [2][2]int64
	for i, unit := range []string{"U1", "U2"} {
		ref := model.Obj(model.Obj(f.clLane(unit)["red"])["output"])
		data, err := os.ReadFile(model.Str(ref["path"]))
		if err != nil {
			t.Fatal(err)
		}
		spans[i][0], spans[i][1] = clInterval(t, string(data))
	}
	first, second := spans[0], spans[1]
	if second[0] < first[0] {
		first, second = second, first
	}
	if second[0] < first[1] {
		t.Errorf("the timed processes overlapped: [%d,%d] and [%d,%d]", first[0], first[1], second[0], second[1])
	}
	if first[1]-first[0] < 400_000_000 {
		t.Errorf("a timed process lasted %d ns; the script sleeps half a second", first[1]-first[0])
	}
}

func TestLanesDoNotShareCommitsOrTheRunWorktree(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	clMust(t, f.clRed("U1", "a", clModuleTest("a")))
	clMust(t, f.clGreen("U1", f.clGreenPatch("U1", "a")))
	fork := model.Str(f.clLane("U2")["fork_commit"])
	if got := toyrepo.Git(t, f.clWT("U1"), "rev-parse", "HEAD"); got == fork {
		t.Error("U1's worktree did not move off the fork commit after its red and green")
	}
	if got := toyrepo.Git(t, f.clWT("U2"), "rev-parse", "HEAD"); got != fork {
		t.Errorf("U2's worktree is at %s, want its fork commit %s", got, fork)
	}
	if _, err := os.Stat(filepath.Join(f.clWT("U2"), clTestFile("a"))); !os.IsNotExist(err) {
		t.Errorf("U1's test reached U2's worktree (stat error %v)", err)
	}
	if got, want := toyrepo.Git(t, f.Worktree, "rev-parse", "HEAD"), model.Str(f.Run()["base_commit"]); got != want {
		t.Errorf("the run worktree is at %s, want the base commit %s", got, want)
	}
}

func TestLaneEvidenceAndEventsCarryTheUnit(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	clMust(t, f.clRed("U2", "b", clModuleTest("b")))
	lane := f.clLane("U2")
	if id := model.Str(model.Obj(model.List(lane["items"])[0])["id"]); id != "U2-T1" {
		t.Errorf("item id %q, want U2-T1", id)
	}
	ref := model.Obj(model.Obj(lane["red"])["output"])
	if !strings.HasPrefix(model.Str(ref["name"]), "U2/") {
		t.Errorf("red evidence is named %q, want it under U2/", ref["name"])
	}
	if want := filepath.Join(f.Home, "evidence", f.ID, "U2"); !strings.HasPrefix(model.Str(ref["path"]), want+string(filepath.Separator)) {
		t.Errorf("red evidence path %q is not under %s", ref["path"], want)
	}
	if _, err := os.Stat(model.Str(ref["path"])); err != nil {
		t.Errorf("red evidence file: %v", err)
	}
	units, types := map[string]bool{}, []string{}
	for _, e := range f.clEvents() {
		detail := model.Obj(e["detail"])
		if unit := model.Str(detail["unit"]); unit != "" {
			units[unit] = true
			types = append(types, model.Str(e["type"]))
		}
	}
	if len(units) != 1 || !units["U2"] {
		t.Errorf("events carry units %v, want only U2", units)
	}
	for _, want := range []string{"tdd-red", "worker-output"} {
		if !slices.Contains(types, want) {
			t.Errorf("no %s event carries the unit; those that do: %v", want, types)
		}
	}
	if row := model.Obj(model.List(f.Run()["lanes"])[1]); row["unit"] != "U2" || row["status"] != "active" {
		t.Errorf("run lane row %v", row)
	}
	f.clVerifyChain()
}

func (f *clFix) clContext(role, unit string) map[string]any {
	f.t.Helper()
	res := clMust(f.t, f.clCmd("context", "--role", role, "--phase", "tdd", "--unit", unit))
	_, body, ok := strings.Cut(res.Stdout, "--- context (JSON) ---\n")
	if !ok {
		f.t.Fatalf("no context marker:\n%s", res.Stdout)
	}
	var context map[string]any
	if err := json.Unmarshal([]byte(body), &context); err != nil {
		f.t.Fatalf("context is not JSON: %v\n%s", err, body)
	}
	return context
}

func TestTheContextOfALaneIsTheLanes(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	red := f.clContext("red", "U2")
	if red["worktree"] != f.clWT("U2") || red["unit"] != "U2" || red["branch"] != f.clBranch("U2") {
		t.Errorf("red context: worktree %v, unit %v, branch %v", red["worktree"], red["unit"], red["branch"])
	}
	if ids := itemIDs(red["items"]); !slices.Equal(ids, []string{"U2-T1"}) {
		t.Errorf("red context items %v, want [U2-T1]", ids)
	}
	writable := model.StringList(red["writable"])
	slices.Sort(writable)
	if !slices.Equal(writable, []string{"b.sh", "tests/unit/b.sh"}) {
		t.Errorf("red writable %v, want b.sh and tests/unit/b.sh", writable)
	}
	clMust(t, f.clRed("U2", "b", clModuleTest("b")))
	green := f.clContext("green", "U2")
	current := model.Obj(green["current_item"])
	if current["id"] != "U2-T1" || !slices.Equal(model.StringList(green["writable"]), []string{"b.sh"}) {
		t.Errorf("green context: item %v, writable %v; want U2-T1 and [b.sh]", current["id"], green["writable"])
	}
	if shown, _ := json.Marshal(current); strings.Contains(string(shown), clTestFile("b")) {
		t.Errorf("the green's current item shows the test file: %s", shown)
	}
}

func itemIDs(v any) []string {
	var ids []string
	for _, i := range model.List(v) {
		ids = append(ids, model.Str(model.Obj(i)["id"]))
	}
	return ids
}

// Only red, green and refactor work in a lane; a unit the run does not have is refused.
func TestOnlyRedGreenAndRefactorWorkInALaneAndTheUnitMustExist(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	clRefused(t, f.clCmd("context", "--role", "analyzer", "--phase", "tdd", "--unit", "U1"), "does not work in a lane")
	clRefused(t, f.clCmd("tool-schema", "--role", "reviewer-bugs", "--unit", "U1"), "does not work in a lane")
	if schema := clMust(t, f.clCmd("tool-schema", "--role", "red", "--unit", "U1")).Stdout; !strings.Contains(schema, "red_test_ready") {
		t.Errorf("the red schema of a lane lacks red_test_ready:\n%s", schema)
	}
	clRefused(t, f.clCmd("context", "--role", "red", "--phase", "tdd", "--unit", "U9"), "no lane")
	clRefused(t, f.clAct("U1", "analyzer", "test_list_ready", toyrepo.ListReady(), nil), "does not work in a lane")
	clRefused(t, f.clAct("U9", "red", "no_cheat_left", map[string]any{"reason": "x"}, nil), "no lane")
	if f.clLane("U1")["acts"] != nil && model.Int(f.clLane("U1")["acts"]) != 0 {
		t.Errorf("a refused role was recorded as an act: %v", f.clLane("U1")["acts"])
	}
}

func TestStatusNamesTheLane(t *testing.T) {
	t.Parallel()
	f := clNew(t, clOptions{})
	f.clFanOut()
	var status map[string]any
	if err := json.Unmarshal([]byte(clMust(t, f.clCmd("status", "--unit", "U3")).Stdout), &status); err != nil {
		t.Fatal(err)
	}
	if status["unit"] != "U3" || status["status"] != "waiting" || status["next"] != "waiting: after U1, U2" {
		t.Errorf("status --unit U3: unit %v, status %v, next %v", status["unit"], status["status"], status["next"])
	}
	var run map[string]any
	if err := json.Unmarshal([]byte(clMust(t, f.clCmd("status")).Stdout), &run); err != nil {
		t.Fatal(err)
	}
	var units []string
	for _, row := range model.List(run["lanes"]) {
		units = append(units, model.Str(model.Obj(row)["unit"]))
	}
	if !slices.Equal(units, []string{"U1", "U2", "U3"}) {
		t.Errorf("status lists lanes %v", units)
	}
	if got := f.clNext("U1"); got != "red: red" {
		t.Errorf("next of U1 is %q, want red: red", got)
	}
}
