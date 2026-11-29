package limits

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// Floors keep a handful of toy runs from calibrating the factory down to nothing.
var Floors = map[string]int{"time_limit_s": 600, "op_limit": 20, "repair_cap": 2, "cycle_limit": 5, "attempt_limit": 2}

// Steps are what a recommendation is rounded up to.
var Steps = map[string]int{"time_limit_s": 60, "op_limit": 5, "repair_cap": 1, "cycle_limit": 1, "attempt_limit": 1}

// MinSample is how many completed runs it takes to say anything: one run cannot set the defaults.
const MinSample = 3

// Measured names the measurement of a finished run that each budget is calibrated from.
var Measured = map[string]string{"time_limit_s": "wall_used_s", "op_limit": "ops_used", "repair_cap": "repairs_used",
	"cycle_limit": "cycles", "attempt_limit": "tdd_attempts"}

// Percentile is the nearest-rank percentile of a non-empty list.
func Percentile(values []float64, pct int) float64 {
	ordered := slices.Sorted(slices.Values(values))
	rank := max(1, int(math.Ceil(float64(pct)/100*float64(len(ordered)))))
	return ordered[min(rank, len(ordered))-1]
}

func RoundUp(value float64, step int) int {
	return int(math.Ceil(value/float64(step)) * float64(step))
}

// Summary is the distribution of one measurement over completed runs.
type Summary struct {
	N   int     `json:"n"`
	P50 float64 `json:"p50"`
	P90 float64 `json:"p90"`
	Max float64 `json:"max"`
}

// Summarize is nil for no values.
func Summarize(values []float64) *Summary {
	if len(values) == 0 {
		return nil
	}
	return &Summary{N: len(values), P50: Percentile(values, 50), P90: Percentile(values, 90), Max: slices.Max(values)}
}

// Recommendation is the defaults a sample of completed runs supports.
type Recommendation struct {
	Sample      int                 `json:"sample"`
	Stats       map[string]*Summary `json:"stats"`
	Recommended map[string]int      `json:"recommended"`
}

// Recommend is the p90 of each measurement rounded up to a sane step, never below the floor, or
// nil when the sample is too small. A key no completed run measured keeps its built-in default.
func Recommend(completed []Run) *Recommendation {
	if len(completed) < MinSample {
		return nil
	}
	rec := &Recommendation{Sample: len(completed), Stats: map[string]*Summary{}, Recommended: map[string]int{}}
	for _, key := range Keys {
		var values []float64
		for _, r := range completed {
			if v, ok := num(r.Measurements[Measured[key]]); ok {
				values = append(values, v)
			}
		}
		summary := Summarize(values)
		rec.Stats[key] = summary
		if summary == nil {
			rec.Recommended[key] = Builtin[key]
		} else {
			rec.Recommended[key] = max(Floors[key], RoundUp(summary.P90, Steps[key]))
		}
	}
	return rec
}

// Lanes thresholds: the merge failure rate up to which a home keeps that many lanes.
const (
	DefaultLanesMaxFailureRate = 0.2
	TwoLanesMaxFailureRate     = 0.5
	SerialLanes                = 1
)

// LaneSteps are the failure rate ceilings and the lanes each allows; above the last, one lane.
var LaneSteps = []struct {
	Ceiling float64
	Lanes   int
}{{DefaultLanesMaxFailureRate, 3}, {TwoLanesMaxFailureRate, 2}}

// LaneRecommendation is the max_lanes the merge attempts of a home's runs support.
type LaneRecommendation struct {
	MaxLanes int     `json:"max_lanes"`
	Attempts int     `json:"attempts"`
	Failures int     `json:"failures"`
	Rate     float64 `json:"rate"`
}

// RecommendLanes is nil before MinSample merge attempts (one project's runs are all a home holds).
func RecommendLanes(integration map[string]*Project) *LaneRecommendation {
	attempts, failures := 0, 0
	for _, p := range integration {
		attempts += p.Attempts
		failures += p.Failures
	}
	if attempts < MinSample {
		return nil
	}
	rate := float64(failures) / float64(attempts)
	lanes := SerialLanes
	for _, step := range LaneSteps {
		if rate <= step.Ceiling {
			lanes = step.Lanes
			break
		}
	}
	return &LaneRecommendation{MaxLanes: lanes, Attempts: attempts, Failures: failures, Rate: rate}
}

// Save writes the recommendation, and the lane recommendation when there is one, as the home's
// limits document, and returns what it wrote.
func Save(h record.Home, rec *Recommendation, lanes *LaneRecommendation) (map[string]any, error) {
	data := map[string]any{}
	for _, key := range Keys {
		data[key] = rec.Recommended[key]
	}
	if lanes != nil {
		data["max_lanes"] = lanes.MaxLanes
		data["lanes_calibrated_from"] = map[string]any{"attempts": lanes.Attempts, "failures": lanes.Failures, "rate": lanes.Rate}
	}
	data["calibrated_from"] = map[string]any{"runs": rec.Sample, "at": float64(time.Now().UnixMicro()) / 1e6, "stats": rec.Stats}
	_, err := h.DB.PutDoc(context.Background(), Kind, Key, data, db.Any)
	return data, err
}

// num reads a stored number: just built (int, float64) or loaded (json.Number).
func num(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	case int:
		return float64(t), true
	}
	return 0, false
}
