package reports_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func TestCalibrateRefusesWithTooFewRuns(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	code, stdout, _ := t12("calibrate", "--home", home)
	if code != 1 || !strings.Contains(stdout, "need at least 3") {
		t.Errorf("calibrate: exit %d, %q", code, stdout)
	}
	code, stdout, _ = t12("report", "--home", home)
	if code != 0 || !strings.Contains(stdout, "not enough data") {
		t.Errorf("report: exit %d, %q", code, stdout)
	}
	if _, err := os.Stat(limits.Path(home)); err == nil {
		t.Error("a refused calibrate wrote limits.json")
	}
}

func TestReportAndCalibrateReadTheRunsOfAHome(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	for _, id := range []string{"r1", "r2", "r3"} {
		writeRun(t, home, id+".json", record(id, "local-verified", measurements(12, 8, 0, 1, 1)))
	}
	_, stdout, _ := t12("report", "--home", home)
	for _, want := range []string{"3 verified", "calibration: from 3 completed runs", "r1: local-verified wall 12.0s/3600s ops 8/300 repairs 0/3 cycles 1/50"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("report lacks %q:\n%s", want, stdout)
		}
	}
	code, stdout, _ := t12("calibrate", "--home", home)
	if code != 0 || !strings.Contains(stdout, "recommended defaults: time_limit_s=600 op_limit=20 repair_cap=2 cycle_limit=5 attempt_limit=2") || !strings.Contains(stdout, "dry run") {
		t.Errorf("calibrate: exit %d\n%s", code, stdout)
	}
	if _, err := os.Stat(limits.Path(home)); err == nil {
		t.Fatal("a dry run wrote limits.json")
	}
	code, stdout, _ = t12("calibrate", "--home", home, "--apply")
	if code != 0 || !strings.Contains(stdout, "wrote "+limits.Path(home)+": time_limit_s=600 op_limit=20 repair_cap=2\n") {
		t.Errorf("calibrate --apply: exit %d\n%s", code, stdout)
	}
	var saved map[string]any
	if err := store.LoadJSON(limits.Path(home), &saved); err != nil {
		t.Fatal(err)
	}
	if model.Int(saved["time_limit_s"]) != 600 || model.Int(saved["op_limit"]) != 20 || model.Int(saved["repair_cap"]) != 2 ||
		model.Int(model.Obj(saved["calibrated_from"])["runs"]) != 3 || saved["max_lanes"] != nil {
		t.Errorf("limits.json = %v", saved)
	}
	loaded, err := limits.Load(home)
	if err != nil || loaded.Values["time_limit_s"] != 600 || loaded.Values["cycle_limit"] != 5 {
		t.Errorf("a later prepare would load %+v, %v", loaded, err)
	}
}

func TestCalibrateApplyAlsoSavesTheMaxLanesTheMergesSupport(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	for _, id := range []string{"r1", "r2", "r3"} {
		writeRun(t, home, id+".json", record(id, "local-verified", measurements(12, 8, 0, 1, 1)))
	}
	laneRun(t, home, "merged", "/p", 10, "own-tests", "conflict", "own-tests", "own-tests", "conflict", "own-tests")
	code, stdout, _ := t12("calibrate", "--home", home, "--apply")
	if code != 0 || !strings.HasSuffix(stdout, "repair_cap=2 max_lanes=1\n") {
		t.Errorf("exit %d\n%s", code, stdout)
	}
	if loaded, err := limits.Load(home); err != nil || loaded.MaxLanes == nil || *loaded.MaxLanes != 1 {
		t.Errorf("loaded %+v, %v", loaded, err)
	}
}

func TestTheJSONReportCarriesTheRecommendationAndTheLanes(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	for _, id := range []string{"r1", "r2", "r3"} {
		writeRun(t, home, id+".json", record(id, "local-verified", measurements(12, 8, 0, 1, 1)))
	}
	code, stdout, stderr := t12("report", "--home", home, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var out map[string]any
	if err := store.Decode([]byte(stdout), &out); err != nil {
		t.Fatal(err)
	}
	rec := model.Obj(out["recommendation"])
	if out["home"] != home || model.Int(rec["sample"]) != 3 || model.Int(model.Obj(rec["recommended"])["op_limit"]) != 20 || out["lanes"] != nil ||
		len(model.List(model.Obj(out["report"])["completed"])) != 3 {
		t.Errorf("report = %s", stdout)
	}
	if !strings.Contains(stdout, "\n    \"integration\": {}") {
		t.Errorf("an empty section must print as {}, not null:\n%s", stdout)
	}
}

func TestTheReportReadsUnreadableRecordsAsUnreadable(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	if err := os.WriteFile(filepath.Join(home, "runs", "broken.json"), []byte("[1, 2]"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stdout, _ := t12("report", "--home", home)
	if !strings.Contains(stdout, "unreadable run records: broken.json") || !strings.Contains(stdout, "runs: 0 total") {
		t.Errorf("report:\n%s", stdout)
	}
}

func boardRows(t *testing.T, home string) map[string]map[string]any {
	t.Helper()
	code, stdout, stderr := t12("board", "--home", home, "--json")
	if code != 0 {
		t.Fatalf("board exited %d: %s", code, stderr)
	}
	var rows []map[string]any
	if err := store.Decode([]byte(stdout), &rows); err != nil {
		t.Fatalf("board is not JSON: %v\n%s", err, stdout)
	}
	byTask := map[string]map[string]any{}
	for _, row := range rows {
		byTask[model.Str(row["task_id"])] = row
	}
	return byTask
}

func TestTheBoardShowsEveryRunAndWhatItWaitsOn(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	demo1, demo2 := runRecordV4("demo-1", "ready"), runRecordV4("demo-2", "ready")
	demo1["tdd"] = map[string]any{"step": "analyzer", "cycle": 0}
	saveRun(t, home, demo1)
	saveRun(t, home, demo2)
	rows := boardRows(t, home)
	if rows["demo-1"]["next"] != "analyzer: analyze" || rows["demo-1"]["tdd_step"] != "analyzer" || model.Int(rows["demo-1"]["cycle"]) != 0 {
		t.Errorf("demo-1 = %v", rows["demo-1"])
	}

	// the analyzer's list is in: red is next; demo-2 asks a human
	demo1["phase"], demo1["tdd"] = "tdd", map[string]any{"step": "red", "cycle": 0}
	saveRun(t, home, demo1)
	if got := boardRows(t, home)["demo-1"]["next"]; got != "red: red" {
		t.Errorf("after the list next = %q", got)
	}
	demo1["tdd"] = map[string]any{"step": "green", "cycle": 0}
	saveRun(t, home, demo1)
	demo2["phase"], demo2["prior_phase"] = "paused", "ready"
	demo2["escalations"] = []any{map[string]any{"question": "Which locale?", "answer": nil}}
	saveRun(t, home, demo2)
	rows = boardRows(t, home)
	d1 := rows["demo-1"]
	if d1["phase"] != "tdd" || d1["next"] != "green: green" || d1["tdd_step"] != "green" || model.Int(d1["ops_left"]) != 48 ||
		model.Int(d1["repairs_left"]) != 2 || d1["busy"] != false || d1["candidate"] != nil || d1["unit"] != nil {
		t.Errorf("demo-1 = %v", d1)
	}
	if left := model.Int(d1["time_left_s"]); left <= 590 || left > 600 {
		t.Errorf("time_left_s = %d, want about 600", left)
	}
	if rows["demo-2"]["next"] != "human: answer 'Which locale?'" {
		t.Errorf("demo-2 = %v", rows["demo-2"])
	}

	// QC, static step: the candidate has one static check passed and two pending
	cand := strings.Repeat("c", 40)
	demo1["phase"], demo1["tdd"] = "qc", map[string]any{"step": "done", "cycle": 1}
	demo1["candidate"] = map[string]any{"commit": cand}
	demo1["required_reviews"], demo1["reviews"] = []any{"reviewer-bugs", "reviewer-quality"}, []any{}
	demo1["qc"] = map[string]any{"commit": cand, "step": model.QCStatic, "verification": nil, "static": []any{
		map[string]any{"name": "a", "status": "passed"}, map[string]any{"name": "b", "status": "pending"},
		map[string]any{"name": "c", "status": "pending"}}}
	saveRun(t, home, demo1)
	d1 = boardRows(t, home)["demo-1"]
	if d1["next"] != "qc" || d1["qc_step"] != "static" || model.Int(d1["static_passed"]) != 1 || d1["candidate"] != cand {
		t.Errorf("at the static step demo-1 = %v", d1)
	}
	if _, has := d1["gates_passed"]; has {
		t.Errorf("the row still carries gates_passed: %v", d1)
	}
	if _, text, _ := t12("board", "--home", home); !strings.Contains(text, "qc:static") {
		t.Errorf("the PHASE column does not show the QC step:\n%s", text)
	}

	// every static check passed: verification is next
	statics := model.Obj(demo1["qc"])["static"].([]any)
	for _, s := range statics {
		s.(map[string]any)["status"] = "passed"
	}
	model.Obj(demo1["qc"])["step"] = model.QCVerification
	saveRun(t, home, demo1)
	d1 = boardRows(t, home)["demo-1"]
	if d1["next"] != "qc" || d1["qc_step"] != "verification" || model.Int(d1["static_passed"]) != 3 {
		t.Errorf("at the verification step demo-1 = %v", d1)
	}

	// review: both roles, one after the other
	model.Obj(demo1["qc"])["step"] = model.QCReview
	saveRun(t, home, demo1)
	d1 = boardRows(t, home)["demo-1"]
	if d1["next"] != "reviewer-bugs: review" || d1["qc_step"] != "review" {
		t.Errorf("at review demo-1 = %v", d1)
	}
	demo1["reviews"] = []any{approval("reviewer-bugs", cand)}
	saveRun(t, home, demo1)
	if got := boardRows(t, home)["demo-1"]["next"]; got != "reviewer-quality: review" {
		t.Errorf("after reviewer-bugs next = %q", got)
	}

	// both approved: QC passed, check is next
	demo1["reviews"] = []any{approval("reviewer-bugs", cand), approval("reviewer-quality", cand)}
	model.Obj(demo1["qc"])["step"] = model.QCPassedStep
	saveRun(t, home, demo1)
	d1 = boardRows(t, home)["demo-1"]
	if d1["next"] != "check" || d1["qc_step"] != "passed" {
		t.Errorf("at passed QC demo-1 = %v", d1)
	}

	// outside phase qc the row has no qc step
	demo1["phase"] = "local-verified"
	saveRun(t, home, demo1)
	if got := boardRows(t, home)["demo-1"]["qc_step"]; got != nil {
		t.Errorf("a local-verified run has qc_step %v", got)
	}
}

func TestTheBoardShowsABusyRun(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	saveRun(t, home, runRecordV4("demo-1", "tdd"))
	if boardRows(t, home)["demo-1"]["busy"] != false {
		t.Error("a run nobody holds is busy")
	}
	lock, err := os.OpenFile(model.LockPath(home, "demo-1"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if boardRows(t, home)["demo-1"]["busy"] != true {
		t.Error("a run whose lock is held is not busy")
	}
	if _, text, _ := t12("board", "--home", home); !strings.Contains(text, "tdd (busy)") {
		t.Errorf("board:\n%s", text)
	}
}

func TestTheBoardTableAlignsTheColumnsAndShowsDashesForFinishedRuns(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	waiting := runRecordV4("demo-2", "paused")
	waiting["prior_phase"] = "ready"
	waiting["escalations"] = []any{map[string]any{"question": "Which locale?", "answer": nil}}
	saveRun(t, home, waiting)
	done := runRecordV4("done-run", "local-verified")
	done["candidate"] = map[string]any{"commit": strings.Repeat("d", 40)}
	saveRun(t, home, done)
	stopped := runRecordV4("stopped-run", "stopped")
	stopped["stop_reason"] = "abandoned"
	saveRun(t, home, stopped)
	superseded := runRecordV4("old", "tdd")
	if err := store.SaveJSON(filepath.Join(home, "runs", "old.superseded-5.json"), superseded); err != nil {
		t.Fatal(err)
	}
	code, text, stderr := t12("board", "--home", home)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("want a header and three runs (the superseded one is not shown):\n%s", text)
	}
	want := []string{
		"TASK         PHASE           CANDIDATE     TIME  OPS  REPAIRS  NEXT",
		"demo-2       paused          -             ",
		"done-run     local-verified  dddddddddddd  -     -    -        human: merge",
		"stopped-run  stopped         -             -     -    -        stopped: abandoned",
	}
	if lines[0] != want[0] || !strings.HasPrefix(lines[1], want[1]) || !strings.HasSuffix(lines[1], "  human: answer 'Which locale?'") || lines[2] != want[2] || lines[3] != want[3] {
		t.Errorf("board:\n%s\nwant\n%s", text, strings.Join(want, "\n"))
	}
}

func TestTheBoardRefusesADirectoryThatIsNoStateHome(t *testing.T) {
	t.Parallel()
	code, _, stderr := t12("board", "--home", t.TempDir())
	if code != 1 || !strings.Contains(stderr, "no turbo-12f state home") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestTheBoardRefusesARunOfAnOlderVersion(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	old := runRecordV4("old-run", "tdd")
	old["version"] = 3
	saveRun(t, home, old)
	code, _, stderr := t12("board", "--home", home)
	if code != 1 || !strings.Contains(stderr, "unsupported run version") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestTheBoardJSONListsNoRunsAsAnEmptyList(t *testing.T) {
	t.Parallel()
	_, stdout, _ := t12("board", "--home", newHome(t), "--json")
	var rows []any
	if err := json.Unmarshal([]byte(stdout), &rows); err != nil || rows == nil || len(rows) != 0 {
		t.Errorf("board = %q, %v", stdout, err)
	}
}

func TestTheJSONReportNamesTheLanesTheMergesSupport(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	laneRun(t, home, "merged", "/p", 10, "own-tests", "own-tests", "own-tests")
	_, stdout, _ := t12("report", "--home", home, "--json")
	var out struct {
		Lanes *limits.LaneRecommendation `json:"lanes"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Lanes == nil || *out.Lanes != (limits.LaneRecommendation{MaxLanes: 2, Attempts: 10, Failures: 3, Rate: 0.3}) {
		t.Errorf("lanes = %+v, %v\n%s", out.Lanes, err, stdout)
	}
}

// laneFile writes the record of one lane of a run.
func laneFile(t *testing.T, home, task, unit string, lane map[string]any) {
	t.Helper()
	dir := filepath.Join(home, "runs", task, "lanes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lane["unit"] = unit
	writeJSON(t, filepath.Join(dir, unit+".json"), lane)
}

func TestTheBoardHasARowPerUnmergedLaneAndTakesTheirOpsFromTheRun(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	run := runRecordV4("demo-1", "tdd")
	run["tdd"] = map[string]any{"step": "lanes", "cycle": 0, "max_lanes": 3}
	saveRun(t, home, run)
	laneFile(t, home, "demo-1", "U1", map[string]any{"status": "active", "step": "red", "cycle": 0, "after": []any{}, "ops_used": 3})
	laneFile(t, home, "demo-1", "U2", map[string]any{"status": "waiting", "step": "analyzer", "cycle": 0, "after": []any{"U1"}, "ops_used": 4})
	laneFile(t, home, "demo-1", "U3", map[string]any{"status": "merged", "step": "done", "cycle": 1, "after": []any{}, "ops_used": 9})
	code, stdout, stderr := t12("board", "--home", home, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var rows []map[string]any
	if err := store.Decode([]byte(stdout), &rows); err != nil {
		t.Fatal(err)
	}
	byUnit := map[string]map[string]any{}
	for _, row := range rows {
		byUnit[model.Str(row["unit"])] = row
	}
	if len(rows) != 3 || byUnit["U3"] != nil {
		t.Fatalf("want the run and two lanes (the merged lane is gone), got %d rows:\n%s", len(rows), stdout)
	}
	// 50 ops allowed, 2 used by the run, 3 and 4 by the unmerged lanes: 41 left; a merged lane's are in the run's count
	if got := model.Int(byUnit[""]["ops_left"]); got != 41 || byUnit[""]["next"] != "lanes: in flight" || model.Int(byUnit[""]["max_lanes"]) != 3 {
		t.Errorf("run row = %v", byUnit[""])
	}
	u1, u2 := byUnit["U1"], byUnit["U2"]
	if u1["next"] != "red: red" || u1["tdd_step"] != "red" || u1["waiting"] != nil || u1["busy"] != false || u1["candidate"] != nil || model.Int(u1["ops_left"]) != 41 {
		t.Errorf("U1 = %v", u1)
	}
	if u2["next"] != "waiting: after U1" || u2["waiting"] != "after U1" || u2["max_lanes"] != nil {
		t.Errorf("U2 = %v", u2)
	}
	if _, text, _ := t12("board", "--home", home); !strings.Contains(text, "demo-1@U1") || !strings.Contains(text, "waiting: after U1") {
		t.Errorf("board:\n%s", text)
	}
}

func TestTheBoardShowsABusyLane(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	run := runRecordV4("demo-1", "tdd")
	run["tdd"] = map[string]any{"step": "lanes", "cycle": 0}
	saveRun(t, home, run)
	laneFile(t, home, "demo-1", "U1", map[string]any{"status": "active", "step": "red", "cycle": 0, "after": []any{}, "ops_used": 0})
	laneFile(t, home, "demo-1", "U2", map[string]any{"status": "active", "step": "red", "cycle": 0, "after": []any{}, "ops_used": 0})
	lock, err := os.OpenFile(model.LaneLockPath(home, "demo-1", "U1"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	_, stdout, _ := t12("board", "--home", home, "--json")
	var rows []map[string]any
	if err := store.Decode([]byte(stdout), &rows); err != nil {
		t.Fatal(err)
	}
	busy := map[string]any{}
	for _, row := range rows {
		busy[model.Str(row["unit"])] = row["busy"]
	}
	if busy["U1"] != true || busy["U2"] != false || busy[""] != false {
		t.Errorf("busy = %v, want only U1", busy)
	}
}
