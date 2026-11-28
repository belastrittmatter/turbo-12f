package unit

import (
	"maps"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func budgetRun(over map[string]any) model.Run {
	b := map[string]any{"time_limit_s": 600, "op_limit": 50, "repair_cap": 2, "ops_used": 0, "repairs_used": 0,
		"started_at": model.NowS()}
	maps.Copy(b, over)
	return model.Run{"phase": "tdd", "budgets": b}
}

func TestCheckBudgetsRefusesEachExhaustedBudget(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		over map[string]any
		want string
	}{
		{"time", map[string]any{"started_at": model.NowS() - 700}, "time budget exhausted"},
		{"operations", map[string]any{"ops_used": 50}, "operation budget exhausted: 50 of 50"},
		{"repairs", map[string]any{"repairs_used": 3}, "repair cap exceeded: 3 of 2"},
	} {
		err := model.CheckBudgets(budgetRun(c.over))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	if err := model.CheckBudgets(budgetRun(map[string]any{"ops_used": 49, "repairs_used": 2})); err != nil {
		t.Errorf("a budget with room left was refused: %v", err)
	}
}

// Paused time does not count against the time budget (test_escalate_resume.PausedTimeCase, the budget half).
func TestPausedTimeDoesNotCountAgainstTheTimeBudget(t *testing.T) {
	t.Parallel()
	now := model.NowS()
	run := budgetRun(map[string]any{"started_at": now - 1000, "paused_s": 900.0})
	if err := model.CheckBudgets(run); err != nil {
		t.Errorf("900 s of 1000 paused: %v", err)
	}
	if left := model.TimeLeftS(run); left < 400 || left > 500 {
		t.Errorf("time left = %.0f, want about 500", left)
	}
	run["phase"], run["paused_at"] = "paused", now-100
	run["budgets"].(map[string]any)["paused_s"] = 400.0
	// wall used = (paused_at - started_at) - paused_s = 900 - 400 = 500: the clock stopped at paused_at
	if left := model.TimeLeftS(run); left < 80 || left > 120 {
		t.Errorf("time left while paused = %.0f; the clock stops at paused_at", left)
	}
	over := budgetRun(map[string]any{"started_at": now - 1000})
	if err := model.CheckBudgets(over); err == nil {
		t.Error("1000 s used of 600 with nothing paused was accepted")
	}
}

func TestARunWithoutARoleMapIsRefusedWithTheSupersedeAdvice(t *testing.T) {
	t.Parallel()
	_, err := model.RoleKind(model.Run{"phase": "ready"}, "red")
	if err == nil || !strings.Contains(err.Error(), "prepared before named roles") || !strings.Contains(err.Error(), "--supersede") {
		t.Errorf("err = %v", err)
	}
}
