package lanes

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanestate"
)

func TestMdALaneIsATddRecordWithAUnitAndItsOwnNames(t *testing.T) {
	t.Parallel()
	home := lanestate.Home(t)
	run := lanestate.Run(t)
	lane := model.NewLane(home, run, lanestate.Spec("U1"), "active")
	if lane["unit"] != "U1" || lane["status"] != "active" || lane["step"] != "red" {
		t.Errorf("unit %v status %v step %v, want U1 active red", lane["unit"], lane["status"], lane["step"])
	}
	for key, want := range map[string]any{"owns": []any{"src/a.py"}, "tests": []any{"tests/test_a.py"}, "after": []any{}} {
		if !reflect.DeepEqual(lane[key], want) {
			t.Errorf("%s = %#v, want %#v", key, lane[key], want)
		}
	}
	if lane["branch"] != "t12/demo-1/U1" {
		t.Errorf("branch %v", lane["branch"])
	}
	if want := filepath.Join(home, "worktrees", "demo-1@U1"); lane["worktree"] != want {
		t.Errorf("worktree %v, want %s", lane["worktree"], want)
	}
	if !reflect.DeepEqual(lane["budget"], map[string]any{}) || lane["last_good_commit"] != "abc" || lane["fork_commit"] != nil {
		t.Errorf("budget %#v last_good_commit %v fork_commit %v, want {} abc nil", lane["budget"], lane["last_good_commit"], lane["fork_commit"])
	}
	if model.Int(lane["ops_used"]) != 0 || model.Int(lane["acts"]) != 0 || len(model.List(lane["escalations"])) != 0 {
		t.Errorf("ops_used %v acts %v escalations %v, want a lane with no work yet", lane["ops_used"], lane["acts"], lane["escalations"])
	}
	settings := model.Obj(run["tdd"])
	for _, key := range []string{"tiers", "test_build_command", "build_timeout_s", "qc_timeout_s", "test_report", "not_red_pattern",
		"lint_command", "assertion_pattern", "failure_count_pattern", "red_stub_max_lines", "refactor_skip_max_lines"} {
		if got, want := mdJSON(t, lane[key]), mdJSON(t, settings[key]); got != want {
			t.Errorf("%s: lane %s, run %s; the lane freezes the run's setting", key, got, want)
		}
	}
	for _, key := range []string{"items", "history", "locked", "attempts", "cycle"} {
		if _, ok := lane[key]; !ok {
			t.Errorf("a lane is a tdd record: %s is missing", key)
		}
	}
}

func TestMdALaneCopiesTheRunsSettingsAndTheRunKeepsItsOwn(t *testing.T) {
	t.Parallel()
	run := lanestate.Run(t)
	lane := model.NewLane(lanestate.Home(t), run, lanestate.Spec("U1"), "active")
	tiers := model.Obj(lane["tiers"])
	delete(tiers, "unit")
	if _, ok := model.Obj(model.Obj(run["tdd"])["tiers"])["unit"]; !ok {
		t.Error("changing the lane's tiers changed the run's: the lane must hold a copy")
	}
}

func TestMdLaneItemsArePrefixedWithTheUnit(t *testing.T) {
	t.Parallel()
	run := lanestate.Run(t)
	lane := model.NewLane(lanestate.Home(t), run, lanestate.Spec("U1"), "active")
	var ids []string
	for range 2 {
		ids = append(ids, model.Str(model.NewItem(lane, lanestate.ItemSpec())["id"]))
	}
	if !reflect.DeepEqual(ids, []string{"U1-T1", "U1-T2"}) {
		t.Errorf("lane item ids %v, want U1-T1 U1-T2", ids)
	}
	if id := model.NewItem(model.Obj(run["tdd"]), lanestate.ItemSpec())["id"]; id != "T1" {
		t.Errorf("the run's first item is %v, want T1: only a lane prefixes its items", id)
	}
}

func TestMdALaneRecordRoundTripsAndListsInUnitOrder(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	for _, unit := range []string{"U2", "U10", "U1"} {
		lanestate.Save(t, home, lanestate.Lane(home, run, unit, "waiting", nil))
	}
	var units []string
	lanes, err := model.ListLanes(home, lanestate.Task)
	if err != nil {
		t.Fatal(err)
	}
	for _, lane := range lanes {
		units = append(units, model.Str(lane["unit"]))
	}
	if !reflect.DeepEqual(units, []string{"U1", "U10", "U2"}) {
		t.Errorf("lanes listed as %v, want unit-id order U1 U10 U2", units)
	}
	lane, err := model.LoadLane(home, lanestate.Task, "U1")
	if err != nil || lane["status"] != "waiting" {
		t.Errorf("LoadLane(U1) = %v, %v", lane["status"], err)
	}
	if other, err := model.ListLanes(home, "other"); err != nil || len(other) != 0 {
		t.Errorf("a run without lanes lists %v, %v; want none and no error", other, err)
	}
	if _, err := model.LoadLane(home, lanestate.Task, "U9"); err == nil || !strings.Contains(err.Error(), `no lane "U9"`) {
		t.Errorf("LoadLane(U9) = %v, want an error naming the missing lane", err)
	}
}

func TestMdNumbersSurviveASaveAndALoad(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	lane := lanestate.Lane(home, run, "U1", "active", map[string]any{
		"ops_used": json.Number("9007199254740993"), "finished_at": json.Number("1700000000.123456"),
		"budget": map[string]any{"time_s": json.Number("2.50"), "op_limit": json.Number("12")}})
	lanestate.Save(t, home, lane)
	loaded, err := model.LoadLane(home, lanestate.Task, "U1")
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded["ops_used"]; got != json.Number("9007199254740993") {
		t.Errorf("ops_used %#v: an integer past 2^53 lost digits", got)
	}
	if got := loaded["finished_at"]; got != json.Number("1700000000.123456") {
		t.Errorf("finished_at %#v: a float lost digits", got)
	}
	if got := model.Obj(loaded["budget"])["time_s"]; got != json.Number("2.5") && got != json.Number("2.50") {
		t.Errorf("budget.time_s %#v", got)
	}
	again := model.Clone(loaded)
	if !reflect.DeepEqual(again, loaded) {
		t.Error("a clone of a loaded lane differs from it")
	}
}

func TestMdTheLaneListSkipsLockFiles(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	lanestate.Save(t, home, lanestate.Lane(home, run, "U1", "active", nil))
	if err := model.WithLaneLock(home, lanestate.Task, "U1", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(model.LaneLockPath(home, lanestate.Task, "U1")); err != nil {
		t.Fatalf("the lane lock leaves its file behind in the lanes folder: %v", err)
	}
	lanes, err := model.ListLanes(home, lanestate.Task)
	if err != nil || len(lanes) != 1 {
		t.Errorf("ListLanes = %d lanes, %v; the lock file is not a lane", len(lanes), err)
	}
}

func TestMdTheLaneTableRowFollowsTheLane(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	lane := model.NewLane(home, run, lanestate.Spec("U1"), "waiting")
	model.SyncLaneRow(run, lane)
	want := []any{map[string]any{"unit": "U1", "status": "waiting", "branch": "t12/demo-1/U1",
		"fork_commit": nil, "tip": nil, "merged_commit": nil}}
	if got := model.List(run["lanes"]); !reflect.DeepEqual(got, want) {
		t.Fatalf("lane table %#v, want %#v", got, want)
	}
	lane["status"], lane["fork_commit"], lane["last_good_commit"] = "active", "abc", "def"
	model.SyncLaneRow(run, lane)
	rows := model.List(run["lanes"])
	if len(rows) != 1 {
		t.Fatalf("the table has %d rows after a second sync, want 1", len(rows))
	}
	if row := model.Obj(rows[0]); row["status"] != "active" || row["tip"] != "def" || row["fork_commit"] != "abc" {
		t.Errorf("row %#v: status, fork_commit and tip must follow the lane", row)
	}
	other := model.NewLane(home, run, lanestate.Spec("U2"), "waiting")
	model.SyncLaneRow(run, other)
	if got := model.UnitsOf(run); !reflect.DeepEqual(got, []string{"U1", "U2"}) {
		t.Errorf("units of the table %v, want U1 U2", got)
	}
}

func TestMdALaneLockIsSeparateFromTheRunLock(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	lanestate.Save(t, home, lanestate.Lane(home, run, "U1", "active", nil))
	lanestate.Save(t, home, lanestate.Lane(home, run, "U2", "active", nil))
	err := model.WithLaneLock(home, lanestate.Task, "U1", func() error {
		if !model.IsLaneBusy(home, lanestate.Task, "U1") {
			t.Error("the lane is not busy while its lock is held")
		}
		if model.IsLaneBusy(home, lanestate.Task, "U2") || model.IsBusy(home, lanestate.Task) {
			t.Error("another lane or the run is busy: a lane lock must lock that lane only")
		}
		return model.WithRunLock(home, lanestate.Task, func() error {
			return model.WithLaneLock(home, lanestate.Task, "U2", func() error { return nil })
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	mdEventually(t, "the lane is still busy after its lock was released", func() bool { return !model.IsLaneBusy(home, lanestate.Task, "U1") })
}

func TestMdALaneLockNeedsALane(t *testing.T) {
	t.Parallel()
	home := lanestate.Home(t)
	lanestate.Save(t, home, lanestate.Lane(home, lanestate.Run(t), "U2", "active", nil))
	for name, unit := range map[string]string{"no such lane": "U1", "a path as the unit": "../x"} {
		ran := false
		err := model.WithLaneLock(home, lanestate.Task, unit, func() error { ran = true; return nil })
		if err == nil || ran {
			t.Errorf("%s: WithLaneLock = %v (ran %v), want a refusal", name, err, ran)
		}
	}
	if _, err := os.Stat(model.LaneLockPath(home, lanestate.Task, "U1")); err == nil {
		t.Error("a lock file was made for a lane that does not exist")
	}
}

func TestMdTheIntegrationLockNestsInsideALaneLockAndOutsideTheRunLock(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	lanestate.Save(t, home, lanestate.Lane(home, run, "U1", "active", nil))
	locked := func(path string) bool {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatalf("lock file %s: %v", path, err)
		}
		defer f.Close()
		return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
	}
	err := model.WithLaneLock(home, lanestate.Task, "U1", func() error {
		return model.WithIntegrationLock(home, lanestate.Task, func() error {
			return model.WithRunLock(home, lanestate.Task, func() error {
				for name, path := range map[string]string{"lane": model.LaneLockPath(home, lanestate.Task, "U1"),
					"integration": model.IntegrationLockPath(home, lanestate.Task), "run": model.LockPath(home, lanestate.Task)} {
					if !locked(path) {
						t.Errorf("the %s lock is not held inside the three nested locks", name)
					}
				}
				return nil
			})
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{model.LaneLockPath(home, lanestate.Task, "U1"), model.IntegrationLockPath(home, lanestate.Task), model.LockPath(home, lanestate.Task)} {
		mdEventually(t, path+" is still held after the commands returned", func() bool { return !locked(path) })
	}
}

func TestMdTheIntegrationLockRefusesARunWithoutLanes(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	ran := false
	err := model.WithIntegrationLock(home, lanestate.Task, func() error { ran = true; return nil })
	if err == nil || !strings.Contains(err.Error(), "has no lanes") || ran {
		t.Errorf("the integration lock of a run with no lanes gave %v (ran %v), want %q", err, ran, `run "demo-1" has no lanes`)
	}
	if err := model.WithIntegrationLock(home, "../x", func() error { return nil }); err == nil {
		t.Error("the integration lock took a task id that is a path")
	}
	lanestate.Save(t, home, lanestate.Lane(home, run, "U1", "active", nil))
	if err := model.WithIntegrationLock(home, lanestate.Task, func() error { return nil }); err != nil {
		t.Errorf("the integration lock of a run with lanes: %v", err)
	}
}

func TestMdLaneOpsAreCountedInEachLaneAndMergedOnesAreNotCountedTwice(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		lanes map[string][2]any
		want  int
	}{
		"none":              {nil, 0},
		"two active lanes":  {map[string][2]any{"U1": {"active", 2}, "U2": {"active", 3}}, 5},
		"merged is skipped": {map[string][2]any{"U1": {"merged", 4}, "U2": {"active", 3}}, 3},
		"all merged":        {map[string][2]any{"U1": {"merged", 4}}, 0},
		"paused and done":   {map[string][2]any{"U1": {"paused", 1}, "U2": {"done", 6}}, 7},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home, run := lanestate.Home(t), lanestate.Run(t)
			for unit, v := range tc.lanes {
				lanestate.Save(t, home, lanestate.Lane(home, run, unit, v[0].(string), map[string]any{"ops_used": v[1]}))
			}
			if got := model.LaneOpsUsed(home, lanestate.Task); got != tc.want {
				t.Errorf("LaneOpsUsed = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestMdArchiveTakesTheLanesWithTheRun(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	lanestate.Save(t, home, lanestate.Lane(home, run, "U1", "active", nil))
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	base, err := model.ArchiveRun(home, run)
	if err != nil {
		t.Fatal(err)
	}
	if lanes, err := model.ListLanes(home, lanestate.Task); err != nil || len(lanes) != 0 {
		t.Errorf("after the archive the run still lists %d lanes (%v)", len(lanes), err)
	}
	if _, err := os.Stat(filepath.Join(home, "runs", base, "lanes", "U1.json")); err != nil {
		t.Errorf("the lane did not move with the run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "runs", base+".json")); err != nil {
		t.Errorf("the run record is not archived: %v", err)
	}
	lanestate.Save(t, home, lanestate.Lane(home, run, "U1", "active", nil))
	if lane, err := model.LoadLane(home, lanestate.Task, "U1"); err != nil || lane["status"] != "active" {
		t.Errorf("a superseding run cannot use the unit id again: %v", err)
	}
}

func TestMdARunOfAnOlderVersionIsRefused(t *testing.T) {
	t.Parallel()
	if model.Version != 7 {
		t.Fatalf("model.Version = %d: the Go factory writes run version 7", model.Version)
	}
	for _, version := range []int{2, 3, 4, 5} {
		home, run := lanestate.Home(t), lanestate.Run(t)
		run["version"] = version
		if err := model.SaveRun(home, run); err != nil {
			t.Fatal(err)
		}
		if _, err := model.LoadRun(home, lanestate.Task); err == nil || !strings.Contains(err.Error(), "unsupported run version") {
			t.Errorf("version %d: LoadRun = %v, want an unsupported-version error", version, err)
		}
	}
}

func TestMdCloneDeepCopiesARecordWithNumbersAndNestedValues(t *testing.T) {
	t.Parallel()
	original := map[string]any{
		"n": json.Number("9007199254740993"), "f": json.Number("0.1"), "s": "text", "nil": nil, "b": true,
		"nested": map[string]any{"list": []any{json.Number("1"), map[string]any{"deep": json.Number("2.50")}}},
	}
	clone := model.Clone(original)
	if !reflect.DeepEqual(clone, original) {
		t.Fatalf("clone %#v differs from %#v", clone, original)
	}
	if _, ok := clone["n"].(json.Number); !ok {
		t.Errorf("a number became %T; clones keep json.Number so no digit is lost", clone["n"])
	}
	deep := model.Obj(model.List(model.Obj(clone["nested"])["list"])[1])
	deep["deep"] = "changed"
	model.List(model.Obj(clone["nested"])["list"])[0] = "changed"
	model.Obj(clone["nested"])["extra"] = 1
	inner := model.Obj(original["nested"])
	if model.Obj(model.List(inner["list"])[1])["deep"] != json.Number("2.50") || model.List(inner["list"])[0] != json.Number("1") || inner["extra"] != nil {
		t.Errorf("changing the clone changed the original: %#v", original)
	}
}

func TestMdApplyChangesCarriesOnlyWhatTheMergeChangedOntoARecordOthersChanged(t *testing.T) {
	t.Parallel()
	base := map[string]any{"step": "red", "cycle": 1, "status": "paused", "ops_used": 3,
		"budget":      map[string]any{"time_s": 10, "op_limit": 5, "cycle_limit": 4},
		"escalations": []any{map[string]any{"answer": nil}}}
	mine := model.Clone(base)
	mineBudget := model.Obj(mine["budget"])
	mineBudget["time_s"], mineBudget["op_limit"] = 12.5, 7
	mine["status"] = "active"
	model.Obj(model.List(mine["escalations"])[0])["answer"] = "integrate granted"
	fresh := model.Clone(base)
	fresh["step"], fresh["cycle"], fresh["ops_used"] = "green", 2, 4
	model.Obj(fresh["budget"])["op_limit"] = 9

	model.ApplyChanges(fresh, base, mine)

	if fresh["step"] != "green" || model.Int(fresh["cycle"]) != 2 || model.Int(fresh["ops_used"]) != 4 {
		t.Errorf("progress of the lane was rolled back: %v", fresh)
	}
	budget := model.Obj(fresh["budget"])
	if model.Float(budget["time_s"]) != 12.5 || model.Int(budget["op_limit"]) != 9 || model.Int(budget["cycle_limit"]) != 4 {
		t.Errorf("budget %v, want time_s taken from the merge and op_limit kept from the human's raise", budget)
	}
	if fresh["status"] != "active" || model.Obj(model.List(fresh["escalations"])[0])["answer"] != "integrate granted" {
		t.Errorf("an unchanged status and open question must take the merge's grant: %v", fresh)
	}
}

func TestMdTheLaneThatFinishedFirstIntegratesFirstAndTiesGoByUnitID(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	done := map[string]any{"status": "done", "step": "final"}
	with := func(unit string, finished float64, extra map[string]any) model.Run {
		f := map[string]any{"finished_at": finished}
		maps.Copy(f, extra)
		return lanestate.Lane(home, run, unit, "active", f)
	}
	lanes := []model.Run{with("U1", 5.0, done), with("U2", 3.0, done), lanestate.Lane(home, run, "U3", "active", map[string]any{"step": "red"})}
	if got := model.IntegrateHead(lanes); got != "U2" {
		t.Errorf("head %q, want U2 (finished first)", got)
	}
	lanes[0]["finished_at"] = 3.0
	if got := model.IntegrateHead(lanes); got != "U1" {
		t.Errorf("head %q, want U1 (a tie goes to the lower unit id)", got)
	}
	if got := model.IntegrateHead([]model.Run{lanes[1], lanes[0]}); got != "U1" {
		t.Errorf("head %q with the lanes listed the other way round, want U1: the answer must not depend on the order", got)
	}
	for name, lane := range map[string]model.Run{
		"paused at its final":   with("U0", 0.5, map[string]any{"status": "paused", "step": "final"}),
		"done but not at final": with("U0", 0.5, map[string]any{"status": "done", "step": "red"}),
	} {
		if got := model.IntegrateHead(append([]model.Run{lane}, lanes...)); got != "U1" {
			t.Errorf("a lane %s makes %q the head: only a done lane at its final waits to integrate", name, got)
		}
	}
	lanes[0]["status"], lanes[1]["status"] = "merged", "merged"
	if got := model.IntegrateHead(lanes); got != "" {
		t.Errorf("head %q with every finished lane merged, want none", got)
	}
}

func TestMdAFinishedLaneWaitsForTheHeadAndForTheIntegrationGreen(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	done := func(unit string, at float64) model.Run {
		return lanestate.Lane(home, run, unit, "done", map[string]any{"step": "final", "finished_at": at})
	}
	lanes := []model.Run{done("U1", 1.0), done("U2", 2.0)}
	if got := model.LaneNext(run, lanes[0], lanes); got != "tdd-step: integrate" {
		t.Errorf("the head lane's next is %q", got)
	}
	if got := model.LaneNext(run, lanes[1], lanes); got != "waiting: after U1" {
		t.Errorf("the second lane's next is %q", got)
	}
	tdd := model.Obj(run["tdd"])
	tdd["step"], tdd["pending_merge"] = model.IntegrationGreen, map[string]any{"unit": "U1", "owns": []any{}}
	if got := model.LaneNext(run, lanes[0], lanes); got != "green: green" {
		t.Errorf("the lane whose merge is pending: %q, want green: green", got)
	}
	if got := model.LaneNext(run, lanes[1], lanes); got != "waiting: after integration-green" {
		t.Errorf("the other lane while the green repairs: %q", got)
	}
	if pending := model.PendingMerge(run); pending == nil || pending["unit"] != "U1" {
		t.Errorf("PendingMerge = %v, want the merge of U1", pending)
	}
	tdd["step"] = "lanes"
	if pending := model.PendingMerge(run); pending != nil {
		t.Errorf("PendingMerge = %v once the loop left the integration green, want none", pending)
	}
	if got := model.LaneNext(run, lanestate.Lane(home, run, "U1", "merged", nil), nil); got != "merged" {
		t.Errorf("a merged lane's next is %q", got)
	}
}

func TestMdLaneNextSteps(t *testing.T) {
	t.Parallel()
	home, run := lanestate.Home(t), lanestate.Run(t)
	spec := lanestate.Spec("U1")
	spec["after"] = []any{"U0"}
	lane := model.NewLane(home, run, spec, "waiting")
	check := func(want string) {
		t.Helper()
		if got := model.LaneNext(run, lane, nil); got != want {
			t.Errorf("status %v step %v: next %q, want %q", lane["status"], lane["step"], got, want)
		}
	}
	check("waiting: after U0")
	spec["after"] = []any{"U0", "U9"}
	lane = model.NewLane(home, run, spec, "waiting")
	check("waiting: after U0, U9")
	lane["status"] = "active"
	for _, step := range []string{"red", "green", "refactor"} {
		lane["step"] = step
		check(step + ": " + step)
	}
	lane["step"], lane["status"] = "final", "done"
	check("tdd-step: integrate")
	lane["step"], lane["status"] = "red", "paused"
	lane["escalations"] = []any{map[string]any{"question": "which?", "answer": nil}}
	check("human: answer 'which?'")
	lane["escalations"] = []any{map[string]any{"question": "which?", "answer": "this"}}
	check("human: resume")
	lane["status"] = "merged"
	check("merged")
}

func TestMdTheRunWaitsOnLanesUntilEveryOneIsMerged(t *testing.T) {
	t.Parallel()
	run := lanestate.Run(t)
	run["lanes"] = []any{map[string]any{"unit": "U1", "status": "merged"}, map[string]any{"unit": "U2", "status": "done"}}
	if got := model.NextStep(run); got != "lanes: in flight" {
		t.Errorf("next step %q, want lanes: in flight", got)
	}
	model.Obj(model.List(run["lanes"])[1])["status"] = "merged"
	if got := model.NextStep(run); got != "tdd-step" {
		t.Errorf("next step %q with every lane merged, want tdd-step", got)
	}
}
