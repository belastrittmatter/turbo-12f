package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The QC flow end to end: where a static failure goes, which calls of `qc` are refused, and the
// whole way static -> verification -> both reviews -> check. The verification step has its own
// tests in pd_qc_test.go (skipped without an e2e tier, failing with one goes back to green).

// qcFails is a static command that always fails with the output.
func qcFails(output string) gtBehave {
	return gtBehave{"bad": func(gtRun) runnerObs { return gtFail(1, output) }}
}

func TestQCStaticFailureNamingNoTestFileGoesBackToGreenInRepairMode(t *testing.T) {
	t.Parallel()
	for name, output := range map[string]string{
		"names a production file":      "app.py:2: undefined name 'x'\n",
		"names no file":                "something broke\n",
		"names a test-like untracked":  "tests/test_other.py:1: boom\n",
		"names a file of another kind": "README.md:1: boom\n",
	} {
		a := newAct(t, staticTask(gtStatic("bad")))
		a.gtRuns(qcFails(output))
		a.toQC()
		a.qc().refused(t, "static check 'bad' failed (exit=1); back to tdd at green, repairs used 1/")
		findings := model.Obj(a.tddRecord()["findings"])
		if a.phase() != "tdd" || a.step() != "green" || a.tddRecord()["mode"] != "repair" || findings["source"] != "static" {
			t.Errorf("%s: phase %s step %s mode %v findings %v", name, a.phase(), a.step(), a.tddRecord()["mode"], findings)
		}
	}
}

func TestQCStaticFailureNamingATrackedTestFileGoesBackToTheAnalyzerInTierFixMode(t *testing.T) {
	t.Parallel()
	for name, output := range map[string]string{
		"the full path":         "tests/test_greet.py:9: E501 line too long\n",
		"a path from a subdir":  "./tests/test_greet.py:9: vet: bad\n",
		"the file name alone":   "test_greet.py:9: vet: bad\n",
		"inside a longer line":  "error in tests/test_greet.py (line 9)\n",
		"among production ones": "app.py:1: ok\ntests/test_greet.py:9: boom\n",
	} {
		a := newAct(t, staticTask(gtStatic("bad")))
		a.gtRuns(qcFails(output))
		a.toQC()
		a.qc().refused(t, "static check 'bad' failed (exit=1); back to tdd at analyzer, repairs used 1/")
		findings := model.Obj(a.tddRecord()["findings"])
		if a.phase() != "tdd" || a.step() != "analyzer" || a.tddRecord()["mode"] != "tier-fix" || findings["source"] != "static-test" {
			t.Errorf("%s: phase %s step %s mode %v findings %v", name, a.phase(), a.step(), a.tddRecord()["mode"], findings)
		}
		if a.budget("repairs_used") != 1 {
			t.Errorf("%s: repairs used %d, want 1", name, a.budget("repairs_used"))
		}
		if d := gtDetail(a.lastEvent("tdd-repair")); d["source"] != "static-test" || d["step"] != "analyzer" || d["mode"] != "tier-fix" || d["static"] != "bad" {
			t.Errorf("%s: tdd-repair detail %v", name, d)
		}
		if !a.gtHasEvidence("static-bad-failed-1.txt") {
			t.Errorf("%s: no failure evidence", name)
		}
	}
}

func TestQCStaticTestFailurePastTheRepairCapPausesAndResumesIntoTheAnalyzer(t *testing.T) {
	t.Parallel()
	setup := staticTask(gtStatic("bad"))
	setup.task["repair_cap"] = 0
	a := newAct(t, setup)
	a.gtRuns(qcFails("tests/test_greet.py:9: boom\n"))
	a.toQC()
	a.qc().refused(t, "the repair cap (0) is exceeded; run paused for a human — the failing output is static-bad-failed-1.txt")
	if a.phase() != "paused" || a.gtLastEscalation()["kind"] != "repair-cap" {
		t.Fatalf("phase %s, escalation %v", a.phase(), a.record()["escalations"])
	}
	a.resume("--answer", "try again", "--repair-cap", "1").ok(t)
	if a.phase() != "tdd" || a.step() != "analyzer" || a.tddRecord()["mode"] != "tier-fix" {
		t.Errorf("phase %s step %s mode %v, want tdd analyzer tier-fix", a.phase(), a.step(), a.tddRecord()["mode"])
	}
}

func TestQCIsRefusedOutsideItsPhaseWhateverThePhase(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.qc().refused(t, "qc requires phase 'qc', run is 'ready'")
	a.analyze().ok(t)
	a.qc().refused(t, "qc requires phase 'qc', run is 'tdd'")
	a.pause("lunch").ok(t)
	a.qc().refused(t, "qc requires phase 'qc', run is 'paused'")
	a.resume().ok(t)
	a.stop("abandoned").ok(t)
	a.qc().refused(t, "qc requires phase 'qc', run is 'stopped'")
	if len(a.ranArgv()) != 0 {
		t.Errorf("a refused qc ran %v", a.ranArgv())
	}
}

func TestQCIsRefusedAtTheReviewStepAndAfterItPassed(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	ran := len(a.ranArgv())
	a.qc().refused(t, "QC is at its review step on "+a.candidate()[:12]+": the reviewers act next (reviewer-bugs: review)")
	a.review("reviewer-bugs", "approve").ok(t)
	a.qc().refused(t, "the reviewers act next (reviewer-quality: review)")
	a.review("reviewer-quality", "approve").ok(t)
	a.qc().refused(t, "QC already passed on the candidate "+a.candidate()[:12]+"; run check")
	if a.phase() != "qc" || a.qcStep() != "passed" || len(a.ranArgv()) != ran {
		t.Errorf("a refused qc changed the run: phase %s, step %s, ran %v", a.phase(), a.qcStep(), a.ranArgv())
	}
}

func TestQCNextStepFollowsTheQCStep(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	next := func() string { return model.NextStep(a.record()) }
	steps := []string{next()}
	a.qc().ok(t)
	steps = append(steps, next())
	a.qc().ok(t)
	steps = append(steps, next())
	a.verifierCall("pass").ok(t)
	steps = append(steps, next())
	a.review("reviewer-bugs", "approve").ok(t)
	steps = append(steps, next())
	a.review("reviewer-quality", "approve").ok(t)
	steps = append(steps, next())
	want := "qc,qc,verifier: verify,reviewer-bugs: review,reviewer-quality: review,check"
	if got := strings.Join(steps, ","); got != want {
		t.Errorf("next steps\n got %s\nwant %s", got, want)
	}
}

func TestQCWholeWayStaticVerificationBothReviewsCheckLocalVerified(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(map[string]any{"static": []any{cmdStatic("lint", "true"), cmdStatic("vet", "true")}}))
	e := a.pdWithE2E()
	e.out = passing()
	a.runFn = exits(0)
	a.toQC()
	candidate := a.candidate()
	if a.record()["phase"] != "qc" || a.qcStep() != "static" {
		t.Fatalf("phase %s, step %s", a.phase(), a.qcStep())
	}
	out := a.qc().ok(t).out
	if !strings.Contains(out, "static lint: passed") || !strings.Contains(out, "static vet: passed") ||
		!strings.Contains(out, "static: every check passed on "+candidate[:12]+"; verification next") || a.qcStep() != "verification" {
		t.Errorf("static step: %q, step %s", out, a.qcStep())
	}
	if out := a.qc().ok(t).out; !strings.Contains(out, "verification: passed on "+candidate[:12]) || a.qcStep() != "verifier" {
		t.Errorf("verification step: %q, step %s", out, a.qcStep())
	}
	a.check().refused(t, "QC is at 'verifier'")
	a.verifierCall("pass").ok(t)
	a.check().refused(t, "QC is at 'review'")
	a.review("reviewer-quality", "approve").ok(t)
	if a.qcStep() != "review" {
		t.Errorf("one approval left the step at %s, want review", a.qcStep())
	}
	a.check().refused(t, "QC is at 'review'")
	a.review("reviewer-bugs", "approve").ok(t)
	if a.phase() != "qc" || a.qcStep() != "passed" {
		t.Fatalf("phase %s, step %s, want qc passed", a.phase(), a.qcStep())
	}
	a.check().ok(t)
	if a.phase() != "local-verified" {
		t.Fatalf("phase %s", a.phase())
	}
	var got []string
	for _, ty := range a.eventTypes() {
		switch ty {
		case "static-passed", "static-cleared", "verification-passed", "reviewed":
			got = append(got, ty)
		}
	}
	if want := "static-passed,static-passed,static-cleared,verification-passed,reviewed,reviewed"; strings.Join(got, ",") != want {
		t.Errorf("QC events %v, want %s", got, want)
	}
	manifest := a.gtEvidence("manifest.txt")
	for _, part := range []string{"QC on " + candidate[:12], "static lint: passed", "static vet: passed", "verification: passed", "review reviewer-bugs: approve", "review reviewer-quality: approve"} {
		if !strings.Contains(manifest, part) {
			t.Errorf("the manifest lacks %q:\n%s", part, manifest)
		}
	}
	if out := a.t12(a.base("verify")...).ok(t).out; strings.Contains(out, "FAIL") {
		t.Errorf("verify:\n%s", out)
	}
}

func TestQCAChangesRequestedReviewAtTheReviewStepSendsTheRunToTheAnalyzer(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.review("reviewer-bugs", "approve").ok(t)
	a.review("reviewer-quality", "changes-requested").ok(t)
	findings := model.Obj(a.tddRecord()["findings"])
	if a.phase() != "tdd" || a.step() != "analyzer" || a.tddRecord()["mode"] != "review-fix" || findings["source"] != "review" {
		t.Errorf("phase %s step %s mode %v findings %v", a.phase(), a.step(), a.tddRecord()["mode"], findings)
	}
	if a.budget("repairs_used") != 1 {
		t.Errorf("repairs used %d, want 1", a.budget("repairs_used"))
	}
}
