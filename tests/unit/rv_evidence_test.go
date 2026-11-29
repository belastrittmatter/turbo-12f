package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// evidence.VerifyTDD and VerifyCheck re-read the whole chain before a run is certified: hashes
// alone do not prove a test passed, so the recorded exit codes must agree with the statuses.

type rvChain struct {
	t    *testing.T
	home record.Home
	run  model.Run
}

func (c *rvChain) ref(name string, code int, timedOut bool) evidence.Ref {
	c.t.Helper()
	ref, err := evidence.WriteObservation(c.home, "demo-1", name,
		runner.Observation{Argv: []string{"t"}, ExitCode: code, TimedOut: timedOut, DurationS: 0.1, Stdout: "out\n", Sandbox: "none"}, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	return ref
}

var rvC = strings.Repeat("c", 40)

// rvChainOf is a consistent run waiting in phase qc: one cycle whose red failed and whose green
// passed, a final run on the candidate, no static checks, verification skipped and a verifier run that passed on the candidate.
func rvChainOf(t *testing.T) *rvChain {
	t.Helper()
	c := &rvChain{t: t, home: recordtest.New(t)}
	entry := map[string]any{"kind": "cycle", "cycle": 1, "red": c.ref("red.txt", 1, false), "green_tests": c.ref("green.txt", 0, false),
		"green_lint": nil, "refactor_tests": nil, "refactor_lint": nil}
	c.run = model.Run{"task_id": "demo-1", "phase": "qc", "candidate": map[string]any{"commit": rvC},
		"qc": map[string]any{"commit": rvC, "step": "passed", "static": []any{},
			"verification": map[string]any{"status": "skipped", "reason": "the profile has no e2e tier"},
			"verifier":     map[string]any{"status": "passed", "outcome": "pass", "commit": rvC, "call": c.ref("worker-output-9.json", 0, false)}},
		"tdd": map[string]any{"final": map[string]any{"commit": rvC, "tests": c.ref("final.txt", 0, false), "lint": nil},
			"history": []any{entry}, "lint_command": nil}}
	return c
}

func (c *rvChain) tdd() map[string]any   { return model.Obj(c.run["tdd"]) }
func (c *rvChain) entry() map[string]any { return model.Obj(model.List(c.tdd()["history"])[0]) }
func (c *rvChain) final() map[string]any { return model.Obj(c.tdd()["final"]) }
func (c *rvChain) qc() map[string]any    { return model.Obj(c.run["qc"]) }

// static sets the one static check of the QC record.
func (c *rvChain) static(status string, commit string, code int) {
	c.t.Helper()
	c.qc()["static"] = []any{map[string]any{"name": "unit", "command": []any{"true"}, "status": status, "commit": commit,
		"observation": c.ref("static-unit-output.txt", code, false)}}
}

// verification sets the QC record's verification to a passed run with the given observation.
func (c *rvChain) verification(ref evidence.Ref) {
	c.qc()["verification"] = map[string]any{"status": "passed", "observation": ref}
}

func TestRvAConsistentChainVerifies(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	if err := evidence.VerifyTDD(c.home, c.run); err != nil {
		t.Errorf("VerifyTDD: %v", err)
	}
	if err := evidence.VerifyCheck(c.home, c.run); err != nil {
		t.Errorf("VerifyCheck: %v", err)
	}
	c.static("passed", rvC, 0)
	c.verification(c.ref("verification-output.txt", 0, false))
	if err := evidence.VerifyCheck(c.home, c.run); err != nil {
		t.Errorf("VerifyCheck with a passed static check and a passed verification: %v", err)
	}
}

func TestRvARedThatPassedIsRefused(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.entry()["red"] = c.ref("red.txt", 0, false)
	wantRefused(t, evidence.VerifyTDD(c.home, c.run), "cycle 1 red evidence does not show a failing run")
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "cycle 1 red evidence does not show a failing run")
}

func TestRvAFinalRunOnAnotherCommitIsRefused(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.final()["commit"] = strings.Repeat("d", 40)
	wantRefused(t, evidence.VerifyTDD(c.home, c.run), "the tdd final run was not made on the candidate")
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "the tdd final run was not made on the candidate")
}

func TestRvAChangedArtifactIsRefused(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	rvAppend(t, c.home, "demo-1", model.Obj(c.final()["tests"]), "tampered")
	wantRefused(t, evidence.VerifyTDD(c.home, c.run), "evidence changed: final.txt")
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "evidence changed: final.txt")
}

func TestRvAnArtifactThatTimedOutIsNotAResult(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.entry()["green_tests"] = c.ref("green.txt", 0, true)
	wantRefused(t, evidence.VerifyTDD(c.home, c.run), "cycle 1 green_tests evidence is a timeout, not a result")
}

func TestRvAGreenThatFailedOrALintThatFailedIsRefused(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.entry()["green_tests"] = c.ref("green.txt", 2, false)
	wantRefused(t, evidence.VerifyTDD(c.home, c.run), "cycle 1 green_tests evidence does not show a passing run")
	c = rvChainOf(t)
	c.tdd()["lint_command"] = []any{"ruff"}
	wantRefused(t, evidence.VerifyTDD(c.home, c.run), "lint is configured but the final run has no lint evidence")
	c.final()["lint"] = c.ref("final-lint.txt", 1, false)
	wantRefused(t, evidence.VerifyTDD(c.home, c.run), "final lint evidence does not show a passing run")
	c.final()["lint"] = c.ref("final-lint.txt", 0, false)
	wantRefused(t, evidence.VerifyTDD(c.home, c.run), "cycle 1 has no green lint evidence")
}

func TestRvACheckNeedsThePhaseQCAndAPinnedCandidate(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.run["phase"] = "tdd"
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "check requires phase 'qc', run is 'tdd'")
	c.run["phase"], c.run["candidate"] = "qc", nil
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "check requires a pinned candidate")
}

func TestRvACheckNeedsEveryQCStepPassedOnTheCandidate(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.run["qc"] = nil
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "check requires every QC step passed on the candidate "+rvC[:12])
	c = rvChainOf(t)
	c.qc()["commit"] = strings.Repeat("d", 40)
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "check requires every QC step passed on the candidate")
	c = rvChainOf(t)
	c.qc()["step"] = "review"
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "check requires every QC step passed on the candidate")
}

func TestRvACheckNeedsVerificationPassedOrSkipped(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.qc()["verification"] = nil
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "check requires verification passed or skipped on the candidate "+rvC[:12])
	c.qc()["verification"] = map[string]any{"status": "failed", "observation": c.ref("verification-output.txt", 1, false)}
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "check requires verification passed or skipped")
}

func TestRvACheckReadsTheVerificationObservationItself(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.verification(c.ref("verification-output.txt", 1, false))
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "the verification observation failed or timed out, yet verification is marked passed")
	c.verification(c.ref("verification-output.txt", 0, true))
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "the verification observation failed or timed out")
	ref := c.ref("verification-output.txt", 0, false)
	c.verification(ref)
	rvAppend(t, c.home, "demo-1", ref, "tampered")
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "evidence changed: verification-output.txt")
}

func TestRvACheckRefusesAStaticCheckThatDidNotPassOnTheCandidate(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	c.static("pending", rvC, 0)
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "static check 'unit' has not passed on this candidate")
	c.static("passed", strings.Repeat("d", 40), 0)
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "static check 'unit' was not run on the candidate")
	c.static("passed", rvC, 1)
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "static check 'unit' is marked passed but its observation failed or timed out")
}

func TestRvACheckRereadsTheMutationEvidence(t *testing.T) {
	t.Parallel()
	c := rvChainOf(t)
	ref := c.ref("mutation-output.txt", 0, false)
	c.final()["mutation"] = map[string]any{"outcome": "killed", "summary": "all killed", "evidence": ref}
	if err := evidence.VerifyCheck(c.home, c.run); err != nil {
		t.Fatalf("VerifyCheck: %v", err)
	}
	rvAppend(t, c.home, "demo-1", ref, "tampered")
	wantRefused(t, evidence.VerifyCheck(c.home, c.run), "evidence changed: mutation-output.txt")
}
