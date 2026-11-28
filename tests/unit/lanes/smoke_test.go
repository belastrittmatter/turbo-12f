package lanes

import (
	"testing"
)

func TestThreeUnitsFanOutRunAndIntegrate(t *testing.T) {
	t.Parallel()
	sim := newSim(t)
	mustAnalyze(t, sim)
	if got := str(sim.TDD()["step"]); got != "lanes" {
		t.Fatalf("step %q", got)
	}
	if got := sim.String(); got != "U1:active/red U2:active/red U3:waiting/red " {
		t.Fatalf("lanes %q", got)
	}
	finish(t, sim, "U1", "a")
	finish(t, sim, "U2", "b")
	for _, unit := range []string{"U1", "U2"} {
		if msg, err := integrate(sim, unit); err != nil {
			t.Fatal(err)
		} else {
			t.Log(msg)
		}
	}
	if got := str(sim.Lane("U3")["status"]); got != "active" {
		t.Fatalf("U3 is %q", got)
	}
	finish(t, sim, "U3", "c")
	if msg, err := integrate(sim, "U3"); err != nil {
		t.Fatal(err)
	} else {
		t.Log(msg)
	}
	if got := str(sim.TDD()["step"]); got != "final" {
		t.Fatalf("step %q, events %v", got, sim.Events())
	}
}
