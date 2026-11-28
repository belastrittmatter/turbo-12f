package runner

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

// Mode "mutant-equivalent" of the fake model writes a Greet with a guard no test reaches, so the
// mutation check of final finds a survivor; red (tdd) or the engineer (deep) answers it with
// mutant_equivalent. The claim is recorded, the next final skips the mutant and pins the candidate,
// and the run goes on to local-verified without a pause.

func wantClaim(t *testing.T, f *runnerfix.Fixture, role string) {
	t.Helper()
	run := f.Run("demo-1")
	record := model.Obj(run["tdd"])
	claims := model.List(record["mutation_equivalent"])
	if len(claims) != 1 {
		t.Fatalf("claims = %v, want one", claims)
	}
	claim := model.Obj(claims[0])
	if claim["role"] != role || model.Str(claim["fingerprint"]) == "" || !strings.Contains(model.Str(claim["mutant"]), "Greet") ||
		!strings.Contains(model.Str(claim["reason"]), "no caller of Greet passes one") {
		t.Errorf("claim = %v", claim)
	}
	if repairs := model.Int(model.Obj(run["budgets"])["repairs_used"]); repairs != 0 {
		t.Errorf("repairs_used = %d, want 0: a claim is not a repair", repairs)
	}
	if len(model.List(run["escalations"])) != 0 {
		t.Errorf("escalations = %v: the run must not pause", run["escalations"])
	}
	events := f.EventTypes("demo-1")
	survived, claimed, final := slices.Index(events, "mutation-survived"), slices.Index(events, "mutant-equivalent"), slices.Index(events, "tdd-final")
	if survived < 0 || claimed < survived || final < claimed {
		t.Errorf("events %v: want mutation-survived, mutant-equivalent, tdd-final in that order", events)
	}
	if slices.Contains(events, "human-contact") || slices.Contains(events, "repair-cap") {
		t.Errorf("events %v: a claim must not pause the run", events)
	}
	mutation := model.Obj(model.Obj(record["final"])["mutation"])
	if !strings.Contains(model.Str(mutation["summary"]), "1 claimed equivalent") || model.Int(mutation["equivalent"]) != 1 ||
		mutation["outcome"] != "all-killed" {
		t.Errorf("final mutation = %v: want the claim counted apart from the killed", mutation)
	}
	if model.Obj(run["candidate"])["commit"] != model.Obj(record["final"])["commit"] {
		t.Errorf("candidate %v, final %v", run["candidate"], record["final"])
	}
}

func TestASurvivingMutantRedClaimsEquivalentIsSkippedAndTheRunReachesLocalVerified(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Mode: "mutant-equivalent"})
	wantPhase(t, f, "local-verified")
	reds := f.RoleCalls("red")
	if last := reds[len(reds)-1]; last.Mode != "mutant" {
		t.Fatalf("red calls %+v: the last must be the mutant-mode one", reds)
	}
	wantClaim(t, f, "red")
	for _, c := range f.Calls() {
		if c.Role == "reviewer-bugs" || c.Role == "reviewer-quality" {
			if !slices.Contains(c.Keys, "equivalent_claims") {
				t.Errorf("%s context keys %v lack equivalent_claims", c.Role, c.Keys)
			}
		}
	}
}

func TestASurvivingMutantTheEngineerClaimsEquivalentIsSkippedAndTheRunReachesLocalVerified(t *testing.T) {
	t.Parallel()
	f := driven(t, deepTask, runnerfix.Drive{Mode: "mutant-equivalent"})
	wantPhase(t, f, "local-verified")
	engineers := f.RoleCalls("engineer")
	if len(engineers) != 2 || engineers[1].Mode != "mutant" {
		t.Fatalf("engineer calls %+v, want the first delivery and a mutant-mode second", engineers)
	}
	wantClaim(t, f, "engineer")
}
