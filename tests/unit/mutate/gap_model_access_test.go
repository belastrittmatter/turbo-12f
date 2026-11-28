package mutate_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// gapModelABudgetRun is a paused run, so the time it has used is fixed: pausedAt - startedAt.
func gapModelABudgetRun(startedAt, pausedAt float64, limit int) model.Run {
	return model.Run{
		"phase":     "paused",
		"paused_at": pausedAt,
		"budgets": map[string]any{
			"started_at": startedAt, "paused_s": 0, "time_limit_s": limit,
			"ops_used": 0, "op_limit": 1000, "repairs_used": 0, "repair_cap": 10,
		},
	}
}

func TestIntReadsAFractionalJSONNumberTruncatedAndALargeOneExactly(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   json.Number
		want int
	}{
		{"3.5", 3},
		{"7", 7},
		{"-2.9", -2},
		{"1e2", 100},
		{"9007199254740993", 9007199254740993}, // 2^53+1: a float64 round trip would lose the last digit
	}
	for _, c := range cases {
		if got := model.Int(c.in); got != c.want {
			t.Errorf("Int(json.Number(%q)) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestTimeLeftIsZeroOnceTheTimeBudgetIsSpent(t *testing.T) {
	t.Parallel()
	if got := model.TimeLeftS(gapModelABudgetRun(1000, 1100, 10)); got != 0 {
		t.Errorf("TimeLeftS of an overspent run = %v, want 0", got)
	}
	if got := model.TimeLeftS(gapModelABudgetRun(1000, 1010, 10)); got != 0 {
		t.Errorf("TimeLeftS of a run that used exactly its limit = %v, want 0", got)
	}
	if got := model.TimeLeftS(gapModelABudgetRun(1000, 1040, 100)); got != 60 {
		t.Errorf("TimeLeftS = %v, want 60", got)
	}
}

func TestCheckBudgetsAllowsAWallClockThatEqualsTheLimitAndRefusesOneSecondMore(t *testing.T) {
	t.Parallel()
	if err := model.CheckBudgets(gapModelABudgetRun(1000, 1060, 60)); err != nil {
		t.Errorf("a run at exactly its time limit was refused: %v", err)
	}
	err := model.CheckBudgets(gapModelABudgetRun(1000, 1061, 60))
	if err == nil {
		t.Fatal("a run past its time limit was allowed")
	}
	if want := "time budget exhausted: 61s used of 60s"; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

func TestRepairOrPauseNamesTheSixRepairSourcesInOrderWhenGivenAnUnknownOne(t *testing.T) {
	t.Parallel()
	run := model.Run{"phase": "qc", "budgets": map[string]any{}, "tdd": map[string]any{}}
	phase, err := model.RepairOrPause(run, "nonsense", nil)
	if err == nil {
		t.Fatal("an unknown repair source was accepted")
	}
	if phase != "" {
		t.Errorf("phase = %q, want empty", phase)
	}
	want := "repair source must be one of ['mutation', 'review', 'static', 'static-test', 'tier-overflow', 'verification'], got 'nonsense'"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	if strings.Contains(err.Error(), "[,") || strings.Contains(err.Error(), "'', ") {
		t.Errorf("error lists a blank source: %q", err)
	}
	if run["phase"] != "qc" || len(run["budgets"].(map[string]any)) != 0 {
		t.Errorf("a refused repair changed the run: %v", run)
	}
}
