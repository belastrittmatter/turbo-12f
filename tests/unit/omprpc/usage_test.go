package omprpc_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

func TestASessionSumsWhatEachModelBilledOverItsMessages(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns = "loop", 2
	o.env = map[string]string{"FAKE_OMP_COST": "0.25"}
	out := r.run(o)
	if out.Turns != 3 {
		t.Fatalf("turns = %d, want 3 (one message each)", out.Turns)
	}
	if len(out.Usage) != 1 {
		t.Fatalf("usage = %+v, want one model", out.Usage)
	}
	got := out.Usage[0]
	cost := got.CostUSD
	got.CostUSD = 0
	// per message: input 10, output 5 (4 reasoning), cache read 3 + 1 orchestration, cache write 2
	want := omprpc.ModelUsage{Model: "fake-model", Input: 30, Output: 15, CacheRead: 12, CacheWrite: 6, Reasoning: 12}
	if got != want || math.Abs(cost-0.75) > 1e-9 {
		t.Errorf("usage = %+v cost %v, want %+v cost 0.75", got, cost, want)
	}
}

func TestACacheRefreshIsBilledToItsOwnModelAfterTheModelsThatCameFirst(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{"x": 1})}
	o.env = map[string]string{"FAKE_OMP_COST": "0.25", "FAKE_OMP_WARM_COST": "0.5"}
	out := r.run(o)
	var models []string
	for _, u := range out.Usage {
		models = append(models, u.Model)
	}
	if !reflect.DeepEqual(models, []string{"fake-model", "model"}) {
		t.Fatalf("models = %v, want the message's model, then the refresh's", models)
	}
	if refresh := out.Usage[1]; refresh.CostUSD != 0.5 || refresh.Input != 10 || refresh.CacheRead != 4 {
		t.Errorf("refresh usage = %+v", refresh)
	}
}

func TestASessionThatReportedNoUsageHasNone(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps = []map[string]any{step(map[string]any{"x": 1})}
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted || out.Usage != nil {
		t.Errorf("outcome = %s usage %+v, want accepted with no usage", out.Status, out.Usage)
	}
}

func TestUsageOfASessionThatDidNotEndAcceptedIsKept(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns = "loop", 1
	o.env = map[string]string{"FAKE_OMP_COST": "0.1"}
	out := r.run(o)
	if out.Status != omprpc.StatusTurnCap || len(out.Usage) != 1 || out.Usage[0].Input != 20 {
		t.Errorf("outcome = %s usage %+v, want turn-cap with the two messages' 20 input tokens", out.Status, out.Usage)
	}
}

func TestAMessageThatFailedBeforeBillingAnythingLeavesNoUsage(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode = "rate-limit"
	o.env = map[string]string{"FAKE_OMP_RATE_STYLE": "stop"}
	out := r.run(o)
	if out.Status != omprpc.StatusRateLimited || out.Usage != nil {
		t.Errorf("outcome = %s usage %+v, want rate-limited with no usage: the refused call billed zero", out.Status, out.Usage)
	}
}
