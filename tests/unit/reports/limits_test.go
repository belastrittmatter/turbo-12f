package reports_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var repairCapEscalation = map[string]any{"question": "repair cap exceeded", "kind": "repair-cap", "answer": nil}

func TestNearestRankPercentile(t *testing.T) {
	t.Parallel()
	ten := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	for _, c := range []struct {
		values []float64
		pct    int
		want   float64
	}{{ten, 50, 5}, {ten, 90, 9}, {[]float64{42}, 90, 42}, {[]float64{3, 1, 2}, 50, 2}} {
		if got := limits.Percentile(c.values, c.pct); got != c.want {
			t.Errorf("p%d of %v = %v, want %v", c.pct, c.values, got, c.want)
		}
	}
}

func TestRoundUpGoesToTheNextStep(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		value float64
		step  int
		want  int
	}{{61, 60, 120}, {60, 60, 60}, {0, 5, 0}, {7, 5, 10}} {
		if got := limits.RoundUp(c.value, c.step); got != c.want {
			t.Errorf("RoundUp(%v, %d) = %d, want %d", c.value, c.step, got, c.want)
		}
	}
}

func TestSummarizeIsNilForNoValuesAndNamesTheDistributionOtherwise(t *testing.T) {
	t.Parallel()
	if limits.Summarize(nil) != nil {
		t.Error("no values must summarize to nil")
	}
	if got := limits.Summarize([]float64{10, 20, 30}); *got != (limits.Summary{N: 3, P50: 20, P90: 30, Max: 30}) {
		t.Errorf("summary = %+v", got)
	}
}

func completed(rows ...[5]float64) []limits.Run {
	var runs []limits.Run
	for _, r := range rows {
		runs = append(runs, limits.Run{Measurements: measurements(r[0], int(r[1]), int(r[2]), int(r[3]), int(r[4]))})
	}
	return runs
}

func TestTooFewRunsRecommendNothing(t *testing.T) {
	t.Parallel()
	if limits.Recommend(completed([5]float64{10, 5, 0}, [5]float64{20, 6, 0})) != nil || limits.Recommend(nil) != nil {
		t.Error("two runs must not calibrate")
	}
}

func TestFloorsApplyToToyRuns(t *testing.T) {
	t.Parallel()
	rec := limits.Recommend(completed([5]float64{10, 5, 0}, [5]float64{20, 6, 0}, [5]float64{30, 7, 1}))
	want := map[string]int{"time_limit_s": 600, "op_limit": 20, "repair_cap": 2, "cycle_limit": 5, "attempt_limit": 2}
	if rec.Sample != 3 || !reflect.DeepEqual(rec.Recommended, want) {
		t.Errorf("sample %d, recommended %v, want %v", rec.Sample, rec.Recommended, want)
	}
}

func TestTheP90DrivesTheRecommendation(t *testing.T) {
	t.Parallel()
	rec := limits.Recommend(completed([5]float64{900, 40, 1, 4, 1}, [5]float64{1200, 50, 2, 6, 1}, [5]float64{1500, 60, 2, 8, 2},
		[5]float64{1800, 70, 3, 9, 2}, [5]float64{2000, 80, 3, 12, 3}))
	want := map[string]int{"time_limit_s": 2040, "op_limit": 80, "repair_cap": 3, "cycle_limit": 12, "attempt_limit": 3}
	if !reflect.DeepEqual(rec.Recommended, want) || rec.Stats["cycle_limit"].Max != 12 {
		t.Errorf("recommended %v (want %v), cycle stats %+v", rec.Recommended, want, rec.Stats["cycle_limit"])
	}
}

func TestRunsWithoutTddMeasurementsLeaveThoseKeysAtTheBuiltins(t *testing.T) {
	t.Parallel()
	var runs []limits.Run
	for range 3 {
		runs = append(runs, limits.Run{Measurements: map[string]any{"wall_used_s": 10.0, "ops_used": 5, "repairs_used": 0}})
	}
	rec := limits.Recommend(runs)
	if rec.Recommended["cycle_limit"] != limits.Builtin["cycle_limit"] || rec.Recommended["attempt_limit"] != limits.Builtin["attempt_limit"] {
		t.Errorf("recommended %v", rec.Recommended)
	}
	if rec.Stats["cycle_limit"] != nil {
		t.Errorf("cycle stats %+v, want none", rec.Stats["cycle_limit"])
	}
	text := limits.ReportText("/h", limits.Data{Completed: runs, Integration: map[string]*limits.Project{}}, rec)
	if !strings.Contains(text, "cycles n/a") {
		t.Errorf("report:\n%s", text)
	}
}

func TestTheBuiltinDefaults(t *testing.T) {
	t.Parallel()
	want := map[string]int{"time_limit_s": 3600, "op_limit": 300, "repair_cap": 3, "cycle_limit": 50, "attempt_limit": 3}
	if !reflect.DeepEqual(limits.Builtin, want) {
		t.Errorf("builtin %v", limits.Builtin)
	}
	for _, key := range limits.Keys {
		if _, ok := want[key]; !ok || limits.Measured[key] == "" || limits.Floors[key] == 0 || limits.Steps[key] == 0 {
			t.Errorf("key %s is missing a default, a measurement, a floor or a step", key)
		}
	}
	if len(limits.Keys) != len(want) || len(limits.Measured) != len(want) {
		t.Errorf("keys %v, measured %v", limits.Keys, limits.Measured)
	}
}

func TestTheReportNamesCensoredRunsAndTheTddBudgets(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	for i := range 3 {
		id := []string{"v0", "v1", "v2"}[i]
		writeRun(t, home, id+".json", budgetRun(id, "local-verified", measurements(float64(10+i), 5+i, 0, 2, 1)))
	}
	capped := budgetRun("capped", "paused", nil)
	capped["escalations"] = []any{repairCapEscalation}
	writeRun(t, home, "capped.json", capped)
	data := collect(t, home)
	text := limits.ReportText(home.Dir, data, limits.Recommend(data.Completed))
	for _, want := range []string{"paused on the repair cap): capped", "cycles 2/50", "cycle_limit=5", "attempt_limit=2"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
}

func TestCollectSplitsCompletedCensoredAndSuperseded(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	for _, id := range []string{"v0", "v1", "v2"} {
		writeRun(t, home, id+".json", budgetRun(id, "local-verified", measurements(10, 5, 0, 0, 0)))
	}
	capped := budgetRun("capped", "paused", nil)
	capped["escalations"] = []any{repairCapEscalation}
	writeRun(t, home, "capped.json", capped)
	abandoned := budgetRun("abandoned", "stopped", nil)
	abandoned["stop_reason"] = "bad approach"
	writeRun(t, home, "abandoned.json", abandoned)
	writeRun(t, home, "old.superseded-123.json", budgetRun("old", "local-verified", measurements(5, 5, 0, 0, 0)))
	writeRaw(t, home, "broken", "[1, 2]")
	data := collect(t, home)
	superseded := 0
	for _, r := range data.Runs {
		if r.Superseded {
			superseded++
		}
	}
	if len(data.Completed) != 3 || len(data.Censored) != 1 || data.Censored[0].TaskID != "capped" || superseded != 1 ||
		!reflect.DeepEqual(data.Unreadable, []string{"broken"}) || data.CapHits.Repair != 1 {
		t.Errorf("completed %d, censored %v, superseded %d, unreadable %v, cap hits %+v",
			len(data.Completed), data.Censored, superseded, data.Unreadable, data.CapHits)
	}
	if rec := limits.Recommend(data.Completed); rec == nil || rec.Sample != 3 {
		t.Errorf("recommendation %+v", rec)
	}
}

func TestARunPausedOnTheRepairCapIsCensoredNotCalibrated(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	capped := budgetRun("capped", "paused", measurements(300, 50, 4, 0, 0))
	capped["escalations"] = []any{repairCapEscalation}
	writeRun(t, home, "capped.json", capped)
	data := collect(t, home)
	if len(data.Censored) != 1 || data.Censored[0].TaskID != "capped" || len(data.Completed) != 0 {
		t.Errorf("censored %v, completed %v", data.Censored, data.Completed)
	}
}

func TestACappedRunAHumanThenStoppedIsStillCensored(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	capped := budgetRun("capped", "stopped", nil)
	capped["stop_reason"] = "gave up"
	capped["escalations"] = []any{repairCapEscalation}
	writeRun(t, home, "capped.json", capped)
	if data := collect(t, home); len(data.Censored) != 1 || data.Censored[0].TaskID != "capped" {
		t.Errorf("censored %v", data.Censored)
	}
}

func TestOtherPausesAndAnsweredLaterRunsAreNotCensored(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	human := map[string]any{"question": "which?", "answer": nil, "kind": "human"}
	asked := budgetRun("asked", "paused", nil)
	asked["escalations"] = []any{human}
	writeRun(t, home, "asked.json", asked)
	writeRun(t, home, "plain.json", budgetRun("plain", "paused", nil))
	answered := map[string]any{"question": "repair cap exceeded", "kind": "repair-cap", "answer": "try X"}
	recovered := budgetRun("recovered", "local-verified", measurements(5, 5, 1, 0, 0))
	recovered["escalations"] = []any{answered}
	writeRun(t, home, "recovered.json", recovered)
	later := budgetRun("later", "paused", nil)
	later["escalations"] = []any{repairCapEscalation, human}
	writeRun(t, home, "later.json", later)
	data := collect(t, home)
	if len(data.Censored) != 0 || len(data.Completed) != 1 || data.Completed[0].TaskID != "recovered" {
		t.Errorf("censored %v, completed %v", data.Censored, data.Completed)
	}
}

func TestAStopReasonOfRepairCapNoLongerCensors(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	old := budgetRun("old", "stopped", nil)
	old["stop_reason"] = "repair-cap"
	writeRun(t, home, "old.json", old)
	if data := collect(t, home); len(data.Censored) != 0 {
		t.Errorf("censored %v", data.Censored)
	}
}

func TestAnEmptyHomeHasNoRunsAndNoRecommendation(t *testing.T) {
	t.Parallel()
	data := collect(t, newHome(t))
	if len(data.Runs) != 0 || limits.Recommend(data.Completed) != nil {
		t.Errorf("runs %v", data.Runs)
	}
}

func TestACalibratedLimitsFileSavesAndLoadsBack(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	recommended := map[string]int{"time_limit_s": 600, "op_limit": 20, "repair_cap": 2, "cycle_limit": 5, "attempt_limit": 2}
	rec := &limits.Recommendation{Sample: 3, Stats: map[string]*limits.Summary{"time_limit_s": {N: 3, P50: 20, P90: 30, Max: 30}}, Recommended: recommended}
	if _, err := limits.Save(home, rec, nil); err != nil {
		t.Fatal(err)
	}
	loaded, err := limits.Load(home)
	if err != nil || !reflect.DeepEqual(loaded.Values, recommended) {
		t.Fatalf("loaded %+v, %v", loaded, err)
	}
	doc, err := home.DB.GetDoc(context.Background(), limits.Kind, limits.Key)
	var file map[string]any
	if err == nil {
		err = store.Decode(doc.Data, &file)
	}
	if err != nil || model.Int(model.Obj(file["calibrated_from"])["runs"]) != 3 {
		t.Errorf("document %v, %v", file, err)
	}
}

func integration(attempts, failures int) map[string]*limits.Project {
	rate := 0.0
	if attempts > 0 {
		rate = float64(failures) / float64(attempts)
	}
	return map[string]*limits.Project{"/p": {Attempts: attempts, Failures: failures, Rate: rate, Routes: map[string]int{}}}
}

func laneRun(t *testing.T, home record.Home, name, repo string, attempts int, failures ...string) {
	t.Helper()
	rec := budgetRun(name, "stopped", nil)
	rec["repo"] = repo
	var failed []any
	for _, route := range failures {
		failed = append(failed, map[string]any{"unit": "U1", "route": route})
	}
	rec["tdd"] = map[string]any{"integrations": attempts, "integration_failures": failed}
	writeRun(t, home, name+".json", rec)
}

func TestCollectCountsMergeAttemptsAndFailuresPerProjectAndRoute(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	laneRun(t, home, "a1", "/p/a", 2)
	laneRun(t, home, "a2", "/p/a", 3, "own-tests", "integration-green")
	laneRun(t, home, "b1", "/p/b", 1, "conflict")
	laneRun(t, home, "serial", "/p/a", 0)
	projects := collect(t, home).Integration
	a := projects["/p/a"]
	if a.Attempts != 5 || a.Failures != 2 || a.Rate != 0.4 || !reflect.DeepEqual(a.Routes, map[string]int{"own-tests": 1, "integration-green": 1}) {
		t.Errorf("/p/a = %+v", a)
	}
	if !reflect.DeepEqual(projects["/p/b"].Routes, map[string]int{"conflict": 1}) || len(projects) != 2 {
		t.Errorf("projects %v", projects)
	}
}

func TestAHomeWithoutLaneMergesReportsNone(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	laneRun(t, home, "serial", "/p/a", 0)
	data := collect(t, home)
	if len(data.Integration) != 0 || limits.RecommendLanes(data.Integration) != nil {
		t.Errorf("integration %v", data.Integration)
	}
	if text := limits.ReportText(home.Dir, data, nil); strings.Contains(text, "integration failures") {
		t.Errorf("report:\n%s", text)
	}
}

func TestMaxLanesFallsWithTheFailureRate(t *testing.T) {
	t.Parallel()
	if limits.RecommendLanes(integration(2, 2)) != nil {
		t.Error("two merges must not recommend")
	}
	for _, c := range []struct{ attempts, failures, want int }{{10, 0, 3}, {10, 2, 3}, {10, 3, 2}, {10, 5, 2}, {10, 6, 1}, {3, 3, 1}} {
		rec := limits.RecommendLanes(integration(c.attempts, c.failures))
		if rec.MaxLanes != c.want || rec.Attempts != c.attempts || rec.Failures != c.failures {
			t.Errorf("%d of %d: %+v, want %d lanes", c.failures, c.attempts, rec, c.want)
		}
	}
	if limits.LaneSteps[0].Lanes != model.DefaultMaxLanes {
		t.Errorf("the first step is %d lanes, the default is %d", limits.LaneSteps[0].Lanes, model.DefaultMaxLanes)
	}
}

func TestTheReportNamesTheRateAndTheRecommendedMaxLanes(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	laneRun(t, home, "a2", "/p/a", 5, "own-tests", "integration-green")
	text := limits.ReportText(home.Dir, collect(t, home), nil)
	for _, want := range []string{"integration failures: /p/a: 2 of 5 merges (40%); routes: integration-green 1, own-tests 1", "recommended max_lanes=2"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
}

func TestACalibratedMaxLanesIsSavedAndLoaded(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	rec := &limits.Recommendation{Sample: 3, Stats: map[string]*limits.Summary{},
		Recommended: map[string]int{"time_limit_s": 600, "op_limit": 20, "repair_cap": 2, "cycle_limit": 5, "attempt_limit": 2}}
	saved, err := limits.Save(home, rec, limits.RecommendLanes(integration(10, 6)))
	if err != nil || saved["max_lanes"] != 1 || model.Obj(saved["lanes_calibrated_from"])["rate"] != 0.6 {
		t.Fatalf("saved %v, %v", saved, err)
	}
	if loaded, err := limits.Load(home); err != nil || loaded.MaxLanes == nil || *loaded.MaxLanes != 1 {
		t.Fatalf("loaded %+v, %v", loaded, err)
	}
	if _, err := limits.Save(home, rec, nil); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := limits.Load(home); loaded.MaxLanes != nil {
		t.Errorf("a file saved without lanes still has max_lanes %d", *loaded.MaxLanes)
	}
	if _, err := home.DB.PutDoc(context.Background(), limits.Kind, limits.Key, map[string]any{"max_lanes": 0}, db.Any); err != nil {
		t.Fatal(err)
	}
	if _, err := limits.Load(home); err == nil {
		t.Error("max_lanes 0 must be refused")
	}
}

// The tier times of the report: what the unit tier took per run, against its fixed limit.

// timedRun is a run record with the time the factory keeps: the unit tier's latest in the tdd loop
// (nil: none, so the base measure of prepare counts).
func timedRun(name string, unit, base *float64) map[string]any {
	rec := budgetRun(name, "local-verified", measurements(10, 5, 0, 1, 1))
	tdd := map[string]any{}
	if unit != nil {
		tdd["unit_suite_s"] = *unit
	}
	rec["tdd"] = tdd
	if base != nil {
		rec["prepare"] = map[string]any{"unit": map[string]any{"observation": map[string]any{"duration_s": *base}}}
	}
	rec["static"] = []any{map[string]any{"name": "build", "command": []any{"true"}}}
	rec["qc"] = map[string]any{"step": "passed", "static": []any{map[string]any{"name": "build", "status": "passed",
		"observation": map[string]any{"observation": map[string]any{"duration_s": 99.0}}}}}
	return rec
}

func TestTierTimesAreTheMedianAndMaxOfEachRunsLatestMeasure(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeRun(t, home, "a.json", timedRun("a", new(1.0), nil))
	writeRun(t, home, "b.json", timedRun("b", new(3.0), nil))
	writeRun(t, home, "c.json", timedRun("c", nil, new(5.0)))
	writeRun(t, home, "d.json", timedRun("d", new(9.5), nil))
	tiers := collect(t, home).Tiers
	if want := (limits.TierStat{LimitS: 10, N: 4, MedianS: 4, MaxS: 9.5}); tiers["unit"] != want {
		t.Errorf("unit = %+v, want %+v (a static check's time is not a tier time)", tiers["unit"], want)
	}
	if len(tiers) != 1 {
		t.Errorf("tiers = %+v, want the unit tier only", tiers)
	}
}

func TestARunThatMeasuredNoTierAddsNothingToTheTierTimes(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeRun(t, home, "none.json", budgetRun("none", "paused", nil))
	tiers := collect(t, home).Tiers
	if len(tiers) != 1 || tiers["unit"] != (limits.TierStat{LimitS: 10}) {
		t.Errorf("tiers %+v", tiers)
	}
	text := limits.ReportText(home.Dir, collect(t, home), nil)
	for _, want := range []string{"unit tier: no measured runs (limit 10s)", "-slow refusals: none"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "integration") {
		t.Errorf("report still names an integration tier:\n%s", text)
	}
}

func TestSlowRefusalsAreCountedByCheckAcrossEveryEventLog(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	slow := func(step, check string) event {
		return event{Type: "red-failed", Detail: map[string]any{"step": step, "check": check}}
	}
	writeEvents(t, home, "one", slow("red", "red-slow"), slow("red", "red-location"), event{Type: "tdd-green-failed", Detail: map[string]any{"step": "green", "check": "green-slow"}})
	writeEvents(t, home, "two", slow("red", "red-slow"), event{Type: "tdd-final-failed", Detail: map[string]any{"step": "green", "check": "final-slow"}})
	writeEvents(t, home, "old.superseded-5", slow("red", "red-slow"))
	if got, want := collect(t, home).Slow, map[string]int{"red-slow": 3, "green-slow": 1, "final-slow": 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("slow refusals %v, want %v", got, want)
	}
}

func TestTheReportShowsTheTierTimesAndTheSlowRefusals(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeRun(t, home, "a.json", timedRun("a", new(1.0), nil))
	writeRun(t, home, "b.json", timedRun("b", new(3.0), nil))
	writeEvents(t, home, "a", event{Type: "red-failed", Detail: map[string]any{"step": "red", "check": "red-slow"}})
	text := limits.ReportText(home.Dir, collect(t, home), nil)
	for _, want := range []string{"unit tier: median 2.0s, max 3.0s over 2 runs (limit 10s)", "-slow refusals: red-slow 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
}

func TestTheJSONReportCarriesTheTierTimesAndTheSlowRefusals(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeRun(t, home, "a.json", timedRun("a", new(2.5), nil))
	writeEvents(t, home, "a", event{Type: "red-failed", Detail: map[string]any{"step": "red", "check": "red-slow"}})
	code, stdout, stderr := t12(home, "report", "--home", home.Dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var out struct {
		Report struct {
			Tiers map[string]map[string]float64 `json:"tiers"`
			Slow  map[string]int                `json:"slow_refusals"`
		} `json:"report"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatal(err)
	}
	if out.Report.Tiers["unit"]["max_s"] != 2.5 || out.Report.Tiers["unit"]["limit_s"] != 10 || len(out.Report.Tiers) != 1 ||
		out.Report.Slow["red-slow"] != 1 {
		t.Errorf("tiers %v, slow %v\n%s", out.Report.Tiers, out.Report.Slow, stdout)
	}
}

func TestASupersededRunThatHitTheRepairCapIsNotCensored(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	capped := budgetRun("old", "paused", nil)
	capped["escalations"] = []any{repairCapEscalation}
	writeRun(t, home, "old.superseded-9.json", capped)
	data := collect(t, home)
	if len(data.Censored) != 0 || data.CapHits.Repair != 0 || !data.Runs[0].RepairCapHit {
		t.Errorf("censored %v, cap hits %+v, the run itself still says it hit the cap: %v", data.Censored, data.CapHits, data.Runs[0].RepairCapHit)
	}
}

func TestARunInAnotherPhaseIsNeverCensoredByAnOpenRepairCapQuestion(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	running := budgetRun("running", "tdd", nil)
	running["escalations"] = []any{repairCapEscalation}
	writeRun(t, home, "running.json", running)
	if data := collect(t, home); len(data.Censored) != 0 {
		t.Errorf("censored %v", data.Censored)
	}
}

func TestARunWithoutMeasurementsNeverCompletes(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeRun(t, home, "bare.json", budgetRun("bare", "local-verified", nil))
	writeRun(t, home, "empty.json", budgetRun("empty", "local-verified", map[string]any{}))
	data := collect(t, home)
	if len(data.Completed) != 0 {
		t.Errorf("completed %v", data.Completed)
	}
	text := limits.ReportText(home.Dir, data, nil)
	if !strings.Contains(text, "bare: local-verified (no measurements)") || !strings.Contains(text, "empty: local-verified (no measurements)") {
		t.Errorf("report:\n%s", text)
	}
}

func TestTheCapHitsCountABudgetReachedExactly(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	atOps := budgetRun("at-ops", "stopped", nil)
	atOps["budgets"].(map[string]any)["ops_used"] = 300
	writeRun(t, home, "at-ops.json", atOps)
	atTime := budgetRun("at-time", "local-verified", measurements(3600, 5, 0, 1, 1))
	writeRun(t, home, "at-time.json", atTime)
	under := budgetRun("under", "local-verified", measurements(3599, 5, 0, 1, 1))
	under["budgets"].(map[string]any)["ops_used"] = 299
	writeRun(t, home, "under.json", under)
	noLimit := budgetRun("no-limit", "stopped", measurements(99999, 5, 0, 1, 1))
	noLimit["budgets"] = map[string]any{"ops_used": 5}
	writeRun(t, home, "no-limit.json", noLimit)
	if hits := collect(t, home).CapHits; hits != (limits.CapHits{Ops: 1, Time: 1}) {
		t.Errorf("cap hits %+v, want one ops and one time", hits)
	}
	if text := limits.ReportText(home.Dir, collect(t, home), nil); !strings.Contains(text, "cap hits: repairs 0, ops 1, time 1") {
		t.Errorf("report:\n%s", text)
	}
}

func TestAMergeRateIsShownAsTheNearestWholePercent(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	laneRun(t, home, "a", "/p/a", 3, "own-tests", "own-tests")
	if text := limits.ReportText(home.Dir, collect(t, home), nil); !strings.Contains(text, "2 of 3 merges (67%)") || !strings.Contains(text, "merge failure rate 67% over 3 merges") {
		t.Errorf("report:\n%s", text)
	}
}

func TestAnEmptyHomesJSONReportHasEmptyListsNotNull(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	_, stdout, _ := t12(home, "report", "--home", home.Dir, "--json")
	for _, want := range []string{`"runs": []`, `"completed": []`, `"censored": []`, `"unreadable": []`, `"integration": {}`, `"recommendation": null`, `"lanes": null`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the report lacks %s:\n%s", want, stdout)
		}
	}
}
