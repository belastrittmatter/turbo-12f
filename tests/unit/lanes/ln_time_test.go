package lanes

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// lnTimeSim is two lanes over a unit tier that took 1 s at the base: room 9 s. U1 has one unit
// item and U2 two e2e items, so U1's share is 3 s (a third of the room) and its time base 1 s.
// The unit and e2e runs take the seconds the test sets through the returned pointers.
func lnTimeSim(t *testing.T, options ...lnOption) (sim *lanesim.Sim, unit, e2e *float64) {
	t.Helper()
	unit, e2e = new(float64), new(float64)
	all := []lnOption{lnTwoTiers, lnSuite(1), func(o *lanesim.Options) { o.Tests = lnTimed(unit, e2e) }}
	sim = lnSim(t, append(all, options...)...)
	items := []any{item("U1", 0), lnTier("U2", 1, "e2e"), lnTier("U2", 2, "e2e")}
	if _, err := analyze(sim, lnTwo(nil), items); err != nil {
		t.Fatal(err)
	}
	if got := lnSecs(lnBudgetOf(sim, "U1")["time_s"]); !lnAbout(got, 3) {
		t.Fatalf("U1's share is %v s, want 3", got)
	}
	return sim, unit, e2e
}

func TestARedThatTakesMoreThanTheLanesTimeShareIsRefusedAsSlow(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		duration float64
		accepted bool
	}{
		{"a unit run quicker than the base", 0.4, true},
		{"a unit run exactly at the base", 1, true},
		{"a unit run that adds half the share", 2.5, true},
		{"a unit run that adds exactly the share", 4, true},
		{"a unit run a millisecond over the share", 4.001, false},
		{"a unit run far over the share", 30, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sim, unit, _ := lnTimeSim(t)
			*unit = c.duration
			_, err := red(sim, "U1", "a")
			lane := sim.Lane("U1")
			if c.accepted {
				if err != nil || lane["step"] != "green" {
					t.Fatalf("red refused: %v (step %v)", err, lane["step"])
				}
				return
			}
			if err == nil {
				t.Fatal("a red over the share was accepted")
			}
			lnLaneIs(t, sim, "U1", "red-slow")
			message := str(model.Obj(lane["last_error"])["message"])
			if !strings.Contains(message, "lane U1") || !strings.Contains(message, "share of 3.0s") {
				t.Fatalf("the refusal does not name the lane and its share: %s", message)
			}
			if lane["step"] != "red" || lane["red"] != nil || model.Int(model.Obj(lane["attempts"])["red"]) != 1 {
				t.Fatalf("step %v, red %v, attempts %v: a slow red costs an attempt and leaves the item to do", lane["step"], lane["red"], lane["attempts"])
			}
			if got := str(model.Obj(model.List(lane["items"])[0])["status"]); got != "todo" {
				t.Fatalf("the item is %q after a slow red", got)
			}
			if got := model.Int(lane["ops_used"]); got != 1 {
				t.Fatalf("the slow run cost %d operations, want 1", got)
			}
			last := sim.Saves[len(sim.Saves)-1]
			if last.Event != "red-failed" || last.Unit != "U1" || str(last.Detail["check"]) != "red-slow" {
				t.Fatalf("last save %s for %q: %v", last.Event, last.Unit, last.Detail)
			}
		})
	}
}

func TestAQuickerRedAfterASlowOneIsAccepted(t *testing.T) {
	t.Parallel()
	sim, unit, _ := lnTimeSim(t)
	*unit = 6
	if _, err := red(sim, "U1", "a"); err == nil {
		t.Fatal("a slow red was accepted")
	}
	*unit = 2
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatalf("the quicker red was refused: %v", err)
	}
	if model.Int(model.Obj(sim.Lane("U1")["attempts"])["red"]) != 0 {
		t.Fatalf("the accepted red leaves %v attempts", model.Obj(sim.Lane("U1")["attempts"])["red"])
	}
}

func TestARedOfAnotherTierIsNotHeldToTheTimeShare(t *testing.T) {
	t.Parallel()
	sim, unit, e2e := lnTimeSim(t)
	*unit, *e2e = 0.1, 100
	if _, err := red(sim, "U2", "b"); err != nil {
		t.Fatalf("an e2e-tier red that took 100 s was refused: %v", err)
	}
	if got := str(sim.Lane("U2")["step"]); got != "green" {
		t.Fatalf("step %q", got)
	}
}

func TestALaneWithNoTimeShareIsNotHeldToOne(t *testing.T) {
	t.Parallel()
	sim, unit, _ := lnTimeSim(t)
	delete(lnBudgetOf(sim, "U1"), "time_s")
	*unit = 100
	if _, err := red(sim, "U1", "a"); err != nil {
		t.Fatalf("a lane record with no time_s refused a slow red: %v", err)
	}
}

func TestSlowRedsPauseTheLaneAtTheAttemptLimit(t *testing.T) {
	t.Parallel()
	sim, unit, _ := lnTimeSim(t, lnBudget("attempt_limit", 1))
	*unit = 9
	if _, err := red(sim, "U1", "a"); err == nil {
		t.Fatal("a slow red was accepted")
	}
	message, err := red(sim, "U1", "a")
	if err != nil || !strings.HasPrefix(message, "paused") {
		t.Fatalf("second slow red: %q, %v; want a pause", message, err)
	}
	lane, pause := sim.Lane("U1"), lnPause(sim.Lane("U1"))
	if lane["status"] != "paused" || pause["kind"] != "attempt-limit" || lnLast(lane) != "red-slow" {
		t.Fatalf("lane %v, pause %v, last check %q", lane["status"], pause, lnLast(lane))
	}
	if str(sim.Run["phase"]) != "tdd" || sim.Lane("U2")["status"] != "active" {
		t.Fatalf("run %v, U2 %v", sim.Run["phase"], sim.Lane("U2")["status"])
	}
}

// The serial run has no time share: the unit tier's own limit is its only time rule.
func TestTheSerialRunHasNoTimeShare(t *testing.T) {
	t.Parallel()
	unit, e2e := new(float64), new(float64)
	sim := lnSim(t, lnTwoTiers, lnSuite(1), func(o *lanesim.Options) { o.Tests = lnTimed(unit, e2e) })
	if _, err := analyze(sim, []any{unitSpec("U1", "a")}, []any{item("U1", 0), item("U1", 1), item("U1", 2)}); err != nil {
		t.Fatal(err)
	}
	if _, has := model.Obj(sim.TDD()["budget"])["time_s"]; has {
		t.Fatalf("the run's record has a time share: %v", sim.TDD()["budget"])
	}
	*unit = 100
	sim.Main.Write("tests/test_a.py", moduleTest("a"))
	if _, err := sim.Engine("").Red(map[string]any{"item_id": "T1", "test_file": "tests/test_a.py", "test_name": "test_a",
		"last_assertion_line": moduleTestLine, "defeats": "x", "add_items": []any{}}); err != nil {
		t.Fatalf("the serial red was held to a time share: %v", err)
	}
}
