package omprpc_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

func TestASessionWhoseAssistantMessagesCostMoreThanTheCapIsAbortedWithTheCapAndTheSpend(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns, o.maxCost = "loop", 1_000_000, new(1.0)
	o.env = map[string]string{"FAKE_OMP_COST": "0.3"}
	out := r.run(o)
	want := "spent $1.2000, over the --omp-max-cost cap of $1"
	if out.Status != omprpc.StatusCostCap || out.Detail != want {
		t.Errorf("outcome = %s %q, want cost-cap %q", out.Status, out.Detail, want)
	}
	if out.Turns != 3 {
		t.Errorf("turns = %d, want 3 ended: the fourth message (0.3 x 4) is the first past $1 and ends the session inside its turn", out.Turns)
	}
	if n := len(r.frames("abort")); n != 1 {
		t.Errorf("%d abort frames, want 1", n)
	}
	if r.killed() {
		t.Errorf("the driver killed the fake; an abort and a closed input should end it")
	}
}

func TestASessionThatStaysUnderTheCapIsNotAborted(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps, o.maxCost = []map[string]any{step(map[string]any{"x": 1})}, new(1.0)
	o.env = map[string]string{"FAKE_OMP_COST": "0.4"}
	out := r.run(o)
	if out.Status != omprpc.StatusAccepted {
		t.Fatalf("outcome = %s %q, want accepted", out.Status, out.Detail)
	}
	if n := len(r.frames("abort")); n != 1 {
		t.Errorf("%d abort frames, want 1 (the ordinary one after the accepted call)", n)
	}
}

func TestSpendingExactlyTheCapIsNotOverIt(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.steps, o.maxCost = []map[string]any{step(map[string]any{})}, new(0.5)
	o.env = map[string]string{"FAKE_OMP_COST": "0.5"}
	if out := r.run(o); out.Status != omprpc.StatusAccepted {
		t.Errorf("outcome = %s %q, want accepted: $0.5 spent of a $0.5 cap", out.Status, out.Detail)
	}
}

func TestWithoutACapNoSpendEndsTheSession(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns = "loop", 5
	o.env = map[string]string{"FAKE_OMP_COST": "100"}
	out := r.run(o)
	if out.Status != omprpc.StatusTurnCap {
		t.Errorf("outcome = %s %q, want the turn cap: no --omp-max-cost, no cost cap", out.Status, out.Detail)
	}
}

func TestACacheWarmingRefreshCountsTowardsTheCap(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns, o.maxCost = "loop", 1_000_000, new(1.0)
	o.env = map[string]string{"FAKE_OMP_WARM_COST": "0.6"}
	out := r.run(o)
	want := "spent $1.2000, over the --omp-max-cost cap of $1"
	if out.Status != omprpc.StatusCostCap || out.Detail != want || out.Turns != 1 {
		t.Errorf("outcome = %s %q turns %d, want cost-cap %q inside turn 2", out.Status, out.Detail, out.Turns, want)
	}
}

func TestAMessageThatReportsNoCostCostsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	o := defaults()
	o.mode, o.maxTurns, o.maxCost = "loop", 5, new(0.01)
	out := r.run(o)
	if out.Status != omprpc.StatusTurnCap {
		t.Errorf("outcome = %s %q, want the turn cap: omp reported no cost", out.Status, out.Detail)
	}
}
