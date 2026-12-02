package model

import (
	"encoding/json"
	"fmt"
	"math"
)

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

func Float(v any) float64 { return number(v) }

func Str(v any) string { s, _ := v.(string); return s }

func Obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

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

func Anys(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

func NowS() float64 { return nowS() }

func budgets(run Run) map[string]any { return Obj(run["budgets"]) }

func WallUsedS(run Run) float64 {
	b := budgets(run)
	now := nowS()
	if run["phase"] == "paused" && run["paused_at"] != nil {
		now = number(run["paused_at"])
	}
	return now - number(b["started_at"]) - number(b["paused_s"])
}

func TimeLeftS(run Run) float64 {
	return math.Max(0, number(budgets(run)["time_limit_s"])-WallUsedS(run))
}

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

func BumpOp(run Run) {
	b := budgets(run)
	b["ops_used"] = Int(b["ops_used"]) + 1
}
