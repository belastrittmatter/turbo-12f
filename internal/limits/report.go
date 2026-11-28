package limits

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// show prints a stored value as Python's str() did: a missing value is None.
func show(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case json.Number:
		return t.String()
	}
	return fmt.Sprint(v)
}

func statText(label string, s *Summary, format string) string {
	if s == nil {
		return label + " n/a"
	}
	return fmt.Sprintf("%s p50 "+format+" p90 "+format+" max "+format, label, s.P50, s.P90, s.Max)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// RouteText is a project's merge failures by route, as "route n, route n".
func RouteText(routes map[string]int) string {
	var parts []string
	for _, route := range sortedKeys(routes) {
		parts = append(parts, fmt.Sprintf("%s %d", route, routes[route]))
	}
	return strings.Join(parts, ", ")
}

// Percent is a rate as a whole percentage, as Python's "{:.0%}".
func Percent(rate float64) string { return fmt.Sprintf("%.0f%%", rate*100) }

// TierLines say how long the fast tiers took per run against their limits, and how often a
// step was refused for running one past its limit.
func TierLines(tr TierReport) []string {
	var lines []string
	for _, line := range []struct{ tier, label string }{{"unit", "unit tier"}} {
		stat := tr.Tiers[line.tier]
		if stat.N == 0 {
			lines = append(lines, fmt.Sprintf("%s: no measured runs (limit %ds)", line.label, stat.LimitS))
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: median %.1fs, max %.1fs over %d runs (limit %ds)",
			line.label, stat.MedianS, stat.MaxS, stat.N, stat.LimitS))
	}
	var refusals []string
	for _, check := range sortedKeys(tr.Slow) {
		refusals = append(refusals, fmt.Sprintf("%s %d", check, tr.Slow[check]))
	}
	if len(refusals) == 0 {
		refusals = []string{"none"}
	}
	return append(lines, "-slow refusals: "+strings.Join(refusals, ", "))
}

// ReportText is the budget report: what runs used against their budgets, the tier times, the
// merge failure rate, and the calibration (rec is nil when the sample is too small).
func ReportText(home string, data Data, rec *Recommendation) string {
	count := func(match func(Run) bool) (n int) {
		for _, r := range data.Runs {
			if match(r) {
				n++
			}
		}
		return n
	}
	lines := []string{"budget report — home: " + home}
	lines = append(lines, fmt.Sprintf("runs: %d total (%d verified, %d stopped, %d superseded)", len(data.Runs),
		count(func(r Run) bool { return r.Phase == "local-verified" }),
		count(func(r Run) bool { return r.Phase == "stopped" }),
		count(func(r Run) bool { return r.Superseded })))
	if len(data.Unreadable) > 0 {
		lines = append(lines, "unreadable run records: "+strings.Join(data.Unreadable, ", "))
	}
	for _, r := range data.Runs {
		superseded := ""
		if r.Superseded {
			superseded = " (superseded)"
		}
		if len(r.Measurements) == 0 {
			lines = append(lines, fmt.Sprintf("  %s: %s (no measurements)%s", r.TaskID, r.Phase, superseded))
			continue
		}
		m, b := r.Measurements, r.Budgets
		wall, _ := num(m["wall_used_s"])
		cycles := "0"
		if v, ok := m["cycles"]; ok {
			cycles = show(v)
		}
		lines = append(lines, fmt.Sprintf("  %s: %s wall %.1fs/%ss ops %s/%s repairs %s/%s cycles %s/%s%s", r.TaskID, r.Phase,
			wall, show(b["time_limit_s"]), show(m["ops_used"]), show(b["op_limit"]), show(m["repairs_used"]), show(b["repair_cap"]),
			cycles, show(b["cycle_limit"]), superseded))
	}
	lines = append(lines, fmt.Sprintf("cap hits: repairs %d, ops %d, time %d", data.CapHits.Repair, data.CapHits.Ops, data.CapHits.Time))
	if len(data.Censored) > 0 {
		var ids []string
		for _, r := range data.Censored {
			ids = append(ids, r.TaskID)
		}
		lines = append(lines, "censored from calibration (paused on the repair cap): "+strings.Join(ids, ", "))
	}
	if data.Tiers != nil {
		lines = append(lines, TierLines(data.TierReport)...)
	}
	for _, repo := range sortedKeys(data.Integration) {
		p := data.Integration[repo]
		routes := RouteText(p.Routes)
		if routes != "" {
			routes = "; routes: " + routes
		}
		lines = append(lines, fmt.Sprintf("integration failures: %s: %d of %d merges (%s)%s", repo, p.Failures, p.Attempts, Percent(p.Rate), routes))
	}
	if lanes := RecommendLanes(data.Integration); lanes != nil {
		lines = append(lines, fmt.Sprintf("recommended max_lanes=%d (merge failure rate %s over %d merges)", lanes.MaxLanes, Percent(lanes.Rate), lanes.Attempts))
	}
	if rec == nil {
		lines = append(lines, fmt.Sprintf("calibration: not enough data (%d completed runs, need at least %d)", len(data.Completed), MinSample))
		return strings.Join(lines, "\n") + "\n"
	}
	lines = append(lines, fmt.Sprintf("calibration: from %d completed runs — %s; %s; %s; %s; %s", rec.Sample,
		statText("wall", rec.Stats["time_limit_s"], "%.1fs"), statText("ops", rec.Stats["op_limit"], "%v"),
		statText("repairs", rec.Stats["repair_cap"], "%v"), statText("cycles", rec.Stats["cycle_limit"], "%v"),
		statText("attempts", rec.Stats["attempt_limit"], "%v")))
	var defaults []string
	for _, key := range Keys {
		defaults = append(defaults, fmt.Sprintf("%s=%d", key, rec.Recommended[key]))
	}
	lines = append(lines, "recommended defaults: "+strings.Join(defaults, " "))
	return strings.Join(lines, "\n") + "\n"
}
