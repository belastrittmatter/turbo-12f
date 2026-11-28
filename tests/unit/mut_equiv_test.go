package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// A surviving mutant that no input can tell from the original: red (tdd) or the engineer (deep)
// answers mutant_equivalent instead of writing a test. The claim is recorded, the mutant is cleared,
// no repair and no attempt is counted, and the next final skips the claimed mutant.

func equivArgs(reason string) map[string]any { return map[string]any{"reason": reason} }

// mutSurvivorNamed is mutSurvivor under another fingerprint.
func mutSurvivorNamed(fingerprint string) tdd.MutationResult {
	res := mutSurvivor()
	res.Survivor["fingerprint"] = fingerprint
	res.Survivor["description"] = "app.py:2 add: a + b -> 3 (" + fingerprint + ")"
	return res
}

// toSurvivor drives the case to the state a survivor leaves: red, in mutant mode.
func toSurvivor(t *testing.T, result tdd.MutationResult) (*engCase, *mutHost) {
	t.Helper()
	c, h := mutFinalCase(t, result)
	if _, err := c.eng.Final(); err == nil {
		t.Fatal("the survivor was not refused")
	}
	return c, h
}

func TestMutEquivalentClaimIsRecordedAndSendsTheRunBackToFinalWithoutARepair(t *testing.T) {
	t.Parallel()
	c, h := toSurvivor(t, mutSurvivor())
	engEqual(t, "repairs after the survivor", model.Int(model.Obj(c.run["budgets"])["repairs_used"]), 1)
	// a test the red worker tried and gave up on is not kept
	c.w.write("tests/test_try.py", "# scratch\n")
	msg, err := c.eng.MutantEquivalent(equivArgs("add is only called with a pair the caller has already summed"))
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	engContains(t, "message", msg, "claimed equivalent (1 of 3 claims)")
	engEqual(t, "step", c.step(), "final")
	engEqual(t, "mode", c.tdd["mode"], "initial")
	engEqual(t, "mutant cleared", c.tdd["mutant"], nil)
	engEqual(t, "repairs refunded", model.Int(model.Obj(c.run["budgets"])["repairs_used"]), 0)
	engEqual(t, "attempts", model.Int(model.Obj(c.tdd["attempts"])["red"]), 0)
	engEqual(t, "phase", c.run["phase"], "tdd")
	if !c.clean() {
		t.Error("the scratch file of the failed attempt is still in the worktree")
	}
	claims := tdd.EquivalentClaims(c.tdd)
	if len(claims) != 1 {
		t.Fatalf("claims = %v", claims)
	}
	claim := model.Obj(claims[0])
	engEqual(t, "claim fingerprint", claim["fingerprint"], "fp-1")
	engEqual(t, "claim mutant", claim["mutant"], "app.py:2 add: a + b -> 3")
	engEqual(t, "claim role", claim["role"], "red")
	engContains(t, "claim reason", model.Str(claim["reason"]), "already summed")
	events := c.host.events()
	engEqual(t, "last event", events[len(events)-1], "mutant-equivalent")
	detail := c.host.saves[len(c.host.saves)-1].Detail
	engEqual(t, "event fingerprint", detail["fingerprint"], "fp-1")
	engEqual(t, "event role", detail["role"], "red")

	// the next final skips the claimed mutant and pins the candidate
	h.result = tdd.MutationResult{Record: map[string]any{"outcome": tdd.MutationAllKilled, "equivalent": 1,
		"summary": "killed 0 of 0 mutants (0%); 0 unviable, 0 not run; 1 claimed equivalent: every mutant was killed"}}
	msg, err = c.eng.Final()
	if err != nil {
		t.Fatalf("final: %v", err)
	}
	engContains(t, "final message", msg, "1 claimed equivalent")
	engEqual(t, "phase", c.run["phase"], "qc")
	engEqual(t, "candidate", model.Obj(c.run["candidate"])["commit"], c.head())
	engEqual(t, "skipped", h.skipped[len(h.skipped)-1], []string{"fp-1"})
	engEqual(t, "claim survives the pin", len(tdd.EquivalentClaims(c.tdd)), 1)
}

func TestMutEquivalentIsRefusedWhenNoMutantIsPending(t *testing.T) {
	t.Parallel()
	c := engToFinal(t)
	c.tdd["step"] = "red"
	_, err := c.eng.MutantEquivalent(equivArgs("nothing differs"))
	c.wantRefused(err, "mutant-equivalent")
	engContains(t, "message", c.message(), "no mutant is pending")
	engEqual(t, "claims", len(tdd.EquivalentClaims(c.tdd)), 0)
	engEqual(t, "attempts", model.Int(model.Obj(c.tdd["attempts"])["red"]), 1)
}

func TestMutEquivalentIsRefusedOutsideTheFixStep(t *testing.T) {
	t.Parallel()
	c, _ := toSurvivor(t, mutSurvivor())
	c.tdd["step"] = "green"
	if _, err := c.eng.MutantEquivalent(equivArgs("nothing differs")); err == nil || !strings.Contains(err.Error(), "needs tdd step red") {
		t.Fatalf("err = %v", err)
	}
	engEqual(t, "claims", len(tdd.EquivalentClaims(c.tdd)), 0)
}

func TestMutEquivalentFourthClaimOfARunIsRefusedAndTheWorkerIsToldToTestOrEscalate(t *testing.T) {
	t.Parallel()
	c, h := toSurvivor(t, mutSurvivorNamed("fp-1"))
	for i, fp := range []string{"fp-1", "fp-2", "fp-3"} {
		if i > 0 {
			h.result = mutSurvivorNamed(fp)
			if _, err := c.eng.Final(); err == nil {
				t.Fatalf("survivor %s was not refused", fp)
			}
		}
		if _, err := c.eng.MutantEquivalent(equivArgs("claim " + fp)); err != nil {
			t.Fatalf("claim %s: %v", fp, err)
		}
	}
	engEqual(t, "claims", len(tdd.EquivalentClaims(c.tdd)), 3)
	h.result = mutSurvivorNamed("fp-4")
	if _, err := c.eng.Final(); err == nil {
		t.Fatal("the fourth survivor was not refused")
	}
	engEqual(t, "step", c.step(), "red")
	engEqual(t, "mode", c.tdd["mode"], "mutant")
	_, err := c.eng.MutantEquivalent(equivArgs("claim fp-4"))
	c.wantRefused(err, "mutant-equivalent-cap")
	engContains(t, "message", c.message(), "write a test that kills this one")
	engContains(t, "message", c.message(), "or escalate")
	engEqual(t, "claims", len(tdd.EquivalentClaims(c.tdd)), 3)
	engEqual(t, "mutant still pending", model.Obj(c.tdd["mutant"])["fingerprint"], "fp-4")
	engEqual(t, "claimed", tdd.ClaimedFingerprints(c.tdd), []string{"fp-1", "fp-2", "fp-3"})
	// the refused claim cost an attempt, not a repair beyond the survivor's own
	engEqual(t, "attempts", model.Int(model.Obj(c.tdd["attempts"])["red"]), 1)
}

func TestMutEquivalentSecondClaimOnTheSameMutantIsRefused(t *testing.T) {
	t.Parallel()
	c, _ := toSurvivor(t, mutSurvivor())
	// after a claim the run is at final; a second survivor of another mutant is a fresh task for red
	if _, err := c.eng.MutantEquivalent(equivArgs("one")); err != nil {
		t.Fatal(err)
	}
	_, err := c.eng.MutantEquivalent(equivArgs("two"))
	if err == nil || !strings.Contains(err.Error(), "needs tdd step red") {
		t.Fatalf("a second claim on the same mutant: %v", err)
	}
	engEqual(t, "claims", len(tdd.EquivalentClaims(c.tdd)), 1)
}
