package limits

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Run is what the budget report reads of one run record.
type Run struct {
	TaskID       string `json:"task_id"`
	Repo         string `json:"repo"`
	Phase        string `json:"phase"`
	StopReason   any    `json:"stop_reason"`
	RepairCapHit bool   `json:"repair_cap_hit"`
	Superseded   bool   `json:"superseded"`
	// Measurements are what the run used, set when it finished; nil for a run that never did.
	Measurements        map[string]any   `json:"measurements"`
	Budgets             map[string]any   `json:"budgets"`
	BudgetSource        any              `json:"budget_source"`
	Integrations        int              `json:"integrations"`
	IntegrationFailures []map[string]any `json:"integration_failures"`
	// UnitS is the unit tier's latest measured time in the run; nil when the run measured none.
	UnitS *float64 `json:"unit_s"`
}

// Project is the lane merges of one project's runs.
type Project struct {
	Attempts int `json:"attempts"`
	Failures int `json:"failures"`
	// Rate is failures per attempt; Routes counts failures by the route they took through integrate.
	Rate   float64        `json:"rate"`
	Routes map[string]int `json:"routes"`
}

// CapHits counts the runs that ran into each budget.
type CapHits struct {
	Repair int `json:"repair"`
	Ops    int `json:"ops"`
	Time   int `json:"time"`
}

// Data is every run record in a state home, split into what can calibrate defaults and what cannot.
type Data struct {
	Runs        []Run               `json:"runs"`
	Unreadable  []string            `json:"unreadable"`
	Integration map[string]*Project `json:"integration"`
	Completed   []Run               `json:"completed"`
	Censored    []Run               `json:"censored"`
	CapHits     CapHits             `json:"cap_hits"`
	TierReport
}

func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

func list(v any) []any { l, _ := v.([]any); return l }

func text(v any) string { s, _ := v.(string); return s }

func intOf(v any) int { f, _ := num(v); return int(f) }

// hitRepairCap: the run paused or stopped on the repair cap, so what it really needed is unknown.
func hitRepairCap(record map[string]any) bool {
	escalations := list(record["escalations"])
	if phase := text(record["phase"]); (phase != "paused" && phase != "stopped") || len(escalations) == 0 {
		return false
	}
	return text(obj(escalations[len(escalations)-1])["kind"]) == "repair-cap"
}

// unitSeconds is the unit tier's latest measured time: the last run's in the tdd loop, or the one
// prepare measured on the base commit.
func unitSeconds(record map[string]any) *float64 {
	if v, ok := num(obj(record["tdd"])["unit_suite_s"]); ok {
		return &v
	}
	if v, ok := num(obj(obj(obj(record["prepare"])["unit"])["observation"])["duration_s"]); ok {
		return &v
	}
	return nil
}

// runStream is the prefix of the event streams of the run logs (model.RunStream; limits cannot import model).
const runStream = "run:"

// readRuns reads every run record, archived (superseded) ones too. A record that cannot be decoded is listed in
// unreadable by name; a database that cannot be read is an error.
func readRuns(h record.Home) (runs []Run, unreadable []string, err error) {
	runs, unreadable = []Run{}, []string{}
	res, err := h.DB.Query(context.Background(), `SELECT id, doc FROM runs ORDER BY id COLLATE "C"`)
	if err != nil {
		return nil, nil, err
	}
	err = res.Each(func(r db.Row) error {
		var name string
		var raw json.RawMessage
		if err := r.Scan(&name, &raw); err != nil {
			return err
		}
		var record map[string]any
		if err := store.Decode(raw, &record); err != nil || record == nil {
			unreadable = append(unreadable, name)
			return nil
		}
		tdd := obj(record["tdd"])
		run := Run{
			TaskID: "?", Repo: text(record["repo"]), Phase: text(record["phase"]), StopReason: record["stop_reason"],
			RepairCapHit: hitRepairCap(record), Superseded: strings.Contains(name, ".superseded-"),
			Measurements: obj(record["measurements"]), Budgets: obj(record["budgets"]), BudgetSource: record["budget_source"],
			Integrations: intOf(tdd["integrations"]), UnitS: unitSeconds(record),
		}
		if id, ok := record["task_id"]; ok {
			run.TaskID = text(id)
		}
		if run.Budgets == nil {
			run.Budgets = map[string]any{}
		}
		for _, f := range list(tdd["integration_failures"]) {
			run.IntegrationFailures = append(run.IntegrationFailures, obj(f))
		}
		runs = append(runs, run)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return runs, unreadable, nil
}

// Collect reads every run record in the database. Completed runs (local-verified, with
// measurements) calibrate; runs that paused on the repair cap are censored (their true need is
// unknown) and are reported as such, not folded into the numbers.
func Collect(h record.Home) (Data, error) {
	runs, unreadable, err := readRuns(h)
	if err != nil {
		return Data{}, err
	}
	slow, err := slowRefusals(h)
	if err != nil {
		return Data{}, err
	}
	data := Data{Runs: runs, Unreadable: unreadable, Integration: integrationByProject(runs), Completed: []Run{}, Censored: []Run{},
		Tiers: tierStats(runs), Slow: slow}
	for _, r := range runs {
		if r.Phase == "local-verified" && len(r.Measurements) > 0 && !r.Superseded {
			data.Completed = append(data.Completed, r)
		}
		if r.RepairCapHit && !r.Superseded {
			data.Censored = append(data.Censored, r)
		}
		opLimit, timeLimit := intOf(r.Budgets["op_limit"]), intOf(r.Budgets["time_limit_s"])
		if opLimit != 0 && intOf(r.Budgets["ops_used"]) >= opLimit {
			data.CapHits.Ops++
		}
		if wall, _ := num(r.Measurements["wall_used_s"]); len(r.Measurements) > 0 && timeLimit != 0 && wall >= float64(timeLimit) {
			data.CapHits.Time++
		}
	}
	data.CapHits.Repair = len(data.Censored)
	return data, nil
}

// integrationByProject merges the merge attempts and failures of the runs' lanes per project (the
// run's repo). Runs that never merged a lane are left out.
func integrationByProject(runs []Run) map[string]*Project {
	projects := map[string]*Project{}
	for _, r := range runs {
		if r.Integrations == 0 {
			continue
		}
		p := projects[r.Repo]
		if p == nil {
			p = &Project{Routes: map[string]int{}}
			projects[r.Repo] = p
		}
		p.Attempts += r.Integrations
		p.Failures += len(r.IntegrationFailures)
		for _, f := range r.IntegrationFailures {
			p.Routes[text(f["route"])]++
		}
	}
	for _, p := range projects {
		p.Rate = float64(p.Failures) / float64(p.Attempts)
	}
	return projects
}

// TierStat is the measured time of one fast tier over the runs of a home, against its limit.
type TierStat struct {
	LimitS  int     `json:"limit_s"`
	N       int     `json:"n"`
	MedianS float64 `json:"median_s"`
	MaxS    float64 `json:"max_s"`
}

// TierReport is how the fast tiers have behaved: the unit tier's measured
// time per run, and how often a step was refused for running a tier past its limit, by check.
type TierReport struct {
	Tiers map[string]TierStat `json:"tiers"`
	Slow  map[string]int      `json:"slow_refusals"`
}

// Median of a non-empty list.
func Median(values []float64) float64 {
	ordered := slices.Sorted(slices.Values(values))
	if n := len(ordered); n%2 == 0 {
		return (ordered[n/2-1] + ordered[n/2]) / 2
	}
	return ordered[len(ordered)/2]
}

func tierStats(runs []Run) map[string]TierStat {
	stats := map[string]TierStat{}
	for tier, pick := range map[string]func(Run) *float64{
		"unit": func(r Run) *float64 { return r.UnitS }} {
		limit, _ := runner.Limit(tier)
		stat := TierStat{LimitS: int(limit.Seconds())}
		var times []float64
		for _, r := range runs {
			if v := pick(r); v != nil {
				times = append(times, *v)
			}
		}
		if len(times) > 0 {
			stat.N, stat.MedianS, stat.MaxS = len(times), Median(times), slices.Max(times)
		}
		stats[tier] = stat
	}
	return stats
}

// slowRefusals counts, over every event log of the runs, the refusals whose check ends in "-slow". A log that
// cannot be read is skipped; logs that cannot be listed are an error.
func slowRefusals(h record.Home) (map[string]int, error) {
	counts := map[string]int{}
	ctx := context.Background()
	streams, err := h.DB.EventStreams(ctx, runStream)
	if err != nil {
		return nil, err
	}
	for _, stream := range streams {
		rows, err := h.DB.ReadEvents(ctx, stream, 0, 0)
		if err != nil {
			continue
		}
		for _, row := range rows {
			var event map[string]any
			if store.Decode(row.Line, &event) != nil {
				continue
			}
			if check := text(obj(event["detail"])["check"]); strings.HasSuffix(check, "-slow") {
				counts[check]++
			}
		}
	}
	return counts, nil
}

// Tiers reads the tier report of the runs without the rest of the budget report.
func Tiers(h record.Home) (TierReport, error) {
	runs, _, err := readRuns(h)
	if err != nil {
		return TierReport{}, err
	}
	slow, err := slowRefusals(h)
	if err != nil {
		return TierReport{}, err
	}
	return TierReport{Tiers: tierStats(runs), Slow: slow}, nil
}
