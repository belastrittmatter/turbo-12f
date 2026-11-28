package model

import (
	"encoding/json"
	"fmt"
	"math"
)

// The run record is open-ended JSON: a value just set by the code is an int,
// a float64 or a []string, the same value loaded from disk is a json.Number
// or a []any. These readers accept both, so a handler never cares which.

// Int reads a stored whole number; 0 for anything else.
func Int(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return int(i)
		}
		f, _ := t.Float64()
		return int(f)
	}
	return 0
}

// Float reads a stored number; 0 for anything else.
func Float(v any) float64 { return number(v) }

// Str reads a stored string; "" for anything else.
func Str(v any) string { s, _ := v.(string); return s }

// Obj reads a stored object; nil for anything else.
func Obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

// List reads a stored list; nil for anything else.
func List(v any) []any {
	switch t := v.(type) {
	case []any:
		return t
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out
	}
	return nil
}

// StringList reads a stored list of strings, skipping anything that is not one.
func StringList(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Anys is a list of strings as the record stores it (never nil, so it saves as [] and not null).
func Anys(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

// NowS is the time as the record stores it: seconds since the epoch, with microseconds.
func NowS() float64 { return nowS() }

func budgets(run Run) map[string]any { return Obj(run["budgets"]) }

// WallUsedS is the seconds spent against the time budget; time in `paused` is free.
func WallUsedS(run Run) float64 {
	b := budgets(run)
	now := nowS()
	if run["phase"] == "paused" && run["paused_at"] != nil {
		now = number(run["paused_at"])
	}
	return now - number(b["started_at"]) - number(b["paused_s"])
}

// TimeLeftS is the seconds left of the time budget.
func TimeLeftS(run Run) float64 {
	return math.Max(0, number(budgets(run)["time_limit_s"])-WallUsedS(run))
}

// CheckBudgets fails closed when a budget is exhausted. Call it before any step.
func CheckBudgets(run Run) error {
	b := budgets(run)
	if wall := WallUsedS(run); wall > number(b["time_limit_s"]) {
		return fmt.Errorf("time budget exhausted: %.0fs used of %ds", wall, Int(b["time_limit_s"]))
	}
	if Int(b["ops_used"]) >= Int(b["op_limit"]) {
		return fmt.Errorf("operation budget exhausted: %d of %d", Int(b["ops_used"]), Int(b["op_limit"]))
	}
	if Int(b["repairs_used"]) > Int(b["repair_cap"]) {
		return fmt.Errorf("repair cap exceeded: %d of %d", Int(b["repairs_used"]), Int(b["repair_cap"]))
	}
	return nil
}

// BumpOp counts one operation against the run's budget.
func BumpOp(run Run) {
	b := budgets(run)
	b["ops_used"] = Int(b["ops_used"]) + 1
}
