package unit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// The QC phase (step 6): the static checks, then the e2e tier (the verification step) run on the
// candidate, then the reviewers; every step must pass on the candidate before check.

// pdE2ESetup is the greet() task with an e2e tier next to the unit tier.
func pdE2ESetup(task map[string]any) actSetup {
	return actSetup{task: task, profile: map[string]any{
		"qc_timeout_s":       900,
		"test_build_command": []any{"go", "vet", "./..."},
		"tiers": map[string]any{
			"unit": map[string]any{"command": actTestCommand, "globs": []any{"tests/**"}},
			"e2e":  map[string]any{"command": []any{"go", "test", "-count=1", "./e2e/..."}, "globs": []any{"e2e/**"}},
		}}}
}

// pdE2E is what the fake e2e run answers; the other tiers keep answering as unittest would.
type pdE2E struct{ out tdd.Outcome }

func (a *actEnv) pdWithE2E() *pdE2E {
	e := &pdE2E{}
	a.ts.tests = func(files map[string]string, tier string, argv []string) tdd.Outcome {
		if tier == "e2e" {
			return e.out
		}
		return pyTests(files, tier, argv)
	}
	return e
}

func (a *actEnv) pdEvidence(name string) string {
	a.t.Helper()
	data, err := os.ReadFile(filepath.Join(a.home, "evidence", actTaskID, name))
	if err != nil {
		a.t.Fatal(err)
	}
	return string(data)
}

func (a *actEnv) pdQCRecord() map[string]any { return model.Obj(a.record()["qc"]) }

func (a *actEnv) pdVerification() map[string]any { return model.Obj(a.pdQCRecord()["verification"]) }

// pdToVerification runs the static step, so the verification step is next.
func (a *actEnv) pdToVerification() {
	a.t.Helper()
	a.toQC()
	a.qc().ok(a.t)
	if a.qcStep() != "verification" {
		a.t.Fatalf("after the static step the QC step is %s, want verification", a.qcStep())
	}
}

// pdEdit changes the saved record and re-saves it with a fresh event, so the event chain still verifies.
func (a *actEnv) pdEdit(change func(run model.Run)) {
	a.t.Helper()
	run := a.record()
	change(run)
	a.save(run, "pd-edit", nil)
}

func TestPdQCRefusesOutsideItsPhase(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(cmdStatic("lint", "true")))
	a.runFn = exits(0)
	a.qc().refused(t, "qc requires phase 'qc', run is 'ready'")
	a.toQC()
	a.qcUntilReview()
	a.approveAll()
	a.check().ok(t)
	a.qc().refused(t, "qc requires phase 'qc', run is 'local-verified'")
	if a.phase() != "local-verified" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdQCRefusesAnExhaustedBudget(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	a.pdEdit(func(run model.Run) { model.Obj(run["budgets"])["ops_used"] = model.Obj(run["budgets"])["op_limit"] })
	a.qc().refused(t, "operation budget exhausted")
	if a.qcStep() != "static" || len(a.ranArgv()) != 0 || len(a.ts.ran("e2e")) != 0 {
		t.Errorf("QC ran with no operations left: step %s, ran %v", a.qcStep(), a.ranArgv())
	}
	a.pdEdit(func(run model.Run) {
		b := model.Obj(run["budgets"])
		b["ops_used"], b["repairs_used"] = 0, model.Int(b["repair_cap"])+1
	})
	a.qc().refused(t, "repair cap exceeded")
}

func TestPdQCRefusesWhenTheProbesHaveNotPassed(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	a.pdEdit(func(run model.Run) { run["require_probes"] = true })
	a.qc().refused(t, "safety probes have not passed")
	if a.qcStep() != "static" || len(a.ranArgv()) != 0 {
		t.Errorf("QC ran without the probes: step %s, ran %v", a.qcStep(), a.ranArgv())
	}
}

func TestPdQCRefusesADirtyOrMovedCandidateTree(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	candidate := a.candidate()
	a.w.write("app.py", actApp2+"# edited after review\n")
	a.qc().refused(t, "refusing qc: worktree has uncommitted changes")
	a.w.head = a.w.snapshot()
	a.qc().refused(t, "refusing qc: HEAD moved since the final step")
	if a.qcStep() != "static" || a.phase() != "qc" || a.candidate() != candidate || len(a.ranArgv()) != 0 {
		t.Errorf("a refused qc changed the run: step %s, phase %s", a.qcStep(), a.phase())
	}
}

func TestPdVerificationWithoutAnE2ETierIsSkippedAndCountsForCheckAndDeliver(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.pdToVerification()
	out := a.qc().ok(t).out
	candidate := a.candidate()
	if want := "verification: skipped on " + candidate[:12] + " — the profile has no e2e tier; the verifier next\n"; out != want {
		t.Errorf("qc said %q, want %q", out, want)
	}
	if v := a.pdVerification(); v["status"] != "skipped" || v["reason"] != "the profile has no e2e tier" || a.pdQCRecord()["commit"] != candidate {
		t.Errorf("qc record %v", a.pdQCRecord())
	}
	if a.qcStep() != "verifier" {
		t.Errorf("QC step %s, want verifier", a.qcStep())
	}
	if len(a.ts.ran("e2e")) != 0 {
		t.Error("a skipped verification ran a tier")
	}
	if !contains(a.eventTypes(), "verification-skipped") || contains(a.eventTypes(), "verification-passed") {
		t.Errorf("events %v", a.eventTypes())
	}
	a.qc().refused(t, "QC is at its verifier step")
	a.verifierCall("pass").ok(t)
	a.qc().refused(t, "QC is at its review step")
	a.approveAll()
	a.qc().refused(t, "QC already passed on the candidate")
	a.check().ok(t)
	if a.phase() != "local-verified" {
		t.Fatalf("phase %s", a.phase())
	}
	a.t12(a.base("deliver", "--adapter", "github", "--report", a.pdReport("confirmed", a.candidate(), "github", ""))...).ok(t)
}

func TestPdVerificationPassRecordsTheResultTheEvidenceAndTheEvent(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	e := a.pdWithE2E()
	e.out = tdd.Outcome{Output: "ok  \ttoy/e2e\t3.1s\n", DurationS: 3.1}
	a.pdToVerification()
	ops := a.opsUsed()
	out := a.qc().ok(t).out
	candidate := a.candidate()
	if want := "verification: passed on " + candidate[:12] + " in 3.1s; the verifier next\n"; out != want {
		t.Errorf("qc said %q, want %q", out, want)
	}
	v := a.pdVerification()
	if v["status"] != "passed" || a.pdQCRecord()["commit"] != candidate || v["at"] == nil || a.qcStep() != "verifier" {
		t.Errorf("qc record %v", a.pdQCRecord())
	}
	ref := model.Obj(v["observation"])
	if ref["name"] != "verification-output.txt" {
		t.Errorf("observation %v", ref)
	}
	text := a.pdEvidence("verification-output.txt")
	if !strings.Contains(text, "$ go test -count=1 ./e2e/...") || !strings.Contains(text, "exit=0") || !strings.Contains(text, "ok  \ttoy/e2e") {
		t.Errorf("verification-output.txt:\n%s", text)
	}
	if got := model.Obj(a.lastEvent("verification-passed")["detail"]); got["commit"] != candidate[:12] {
		t.Errorf("verification-passed detail %v", got)
	}
	if a.opsUsed() != ops+1 {
		t.Errorf("ops %d, want %d: the verification counts as one operation", a.opsUsed(), ops+1)
	}
	if a.phase() != "qc" || a.budget("repairs_used") != 0 {
		t.Errorf("phase %s, repairs %d", a.phase(), a.budget("repairs_used"))
	}
	a.qc().refused(t, "QC is at its verifier step")
}

func TestPdQCRunsTheE2ETierOnTheCandidateWithTheQCTimeoutAfterTheTestBuild(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	a.pdWithE2E()
	a.toQC()
	a.qc().ok(t)
	if got := len(a.ts.ran("e2e")); got != 0 {
		t.Fatalf("%d e2e runs before the verification step: the loop and the static checks never run the e2e tier", got)
	}
	a.qc().ok(t)
	runs := a.ts.ran("e2e")
	if len(runs) != 1 {
		t.Fatalf("%d e2e runs", len(runs))
	}
	spec := runs[0].Spec
	if spec.Tier != "e2e" || strings.Join(spec.Command, " ") != "go test -count=1 ./e2e/..." {
		t.Errorf("tier %q command %v", spec.Tier, spec.Command)
	}
	if spec.Timeout != 900*time.Second {
		t.Errorf("timeout %v, want the qc_timeout_s of 900 s", spec.Timeout)
	}
	if strings.Join(spec.BuildCommand, " ") != "go vet ./..." {
		t.Errorf("build command %v: the verification builds the tests first", spec.BuildCommand)
	}
	if runs[0].Commit != a.candidate() {
		t.Errorf("verification ran on %s, the candidate is %s", runs[0].Commit, a.candidate())
	}
	a.verifierCall("pass").ok(t)
	a.approveAll()
	a.check().ok(t)
	if len(a.ts.ran("e2e")) != 1 {
		t.Error("check started an e2e run")
	}
}

func TestPdVerificationFailureSendsTheRunBackToGreenInRepairMode(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	e := a.pdWithE2E()
	e.out = failing("--- FAIL: TestGreetEndToEnd\n    e2e_test.go:9: greet is not goodbye\n")
	a.pdToVerification()
	candidate := a.candidate()
	ops := a.opsUsed()
	a.qc().refused(t, "verification failed (exit=1); back to tdd at green, repairs used 1/3")
	if a.phase() != "tdd" || a.step() != "green" || model.Str(a.tddRecord()["mode"]) != "repair" {
		t.Errorf("phase %s, step %s, mode %v", a.phase(), a.step(), a.tddRecord()["mode"])
	}
	if a.budget("repairs_used") != 1 || a.opsUsed() != ops+1 {
		t.Errorf("repairs %d, ops %d (was %d)", a.budget("repairs_used"), a.opsUsed(), ops)
	}
	if text := a.pdEvidence("verification-failed-1.txt"); !strings.Contains(text, "greet is not goodbye") || !strings.Contains(text, "exit=1") {
		t.Errorf("verification-failed-1.txt:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(a.home, "evidence", actTaskID, "verification-output.txt")); err == nil {
		t.Error("a failed verification wrote verification-output.txt")
	}
	if v := a.pdVerification(); v["status"] != "failed" || model.Obj(v["observation"])["name"] != "verification-failed-1.txt" {
		t.Errorf("verification %v", v)
	}
	findings := model.Obj(a.tddRecord()["findings"])
	if findings["source"] != "verification" || model.Obj(findings["report"])["name"] != "verification-failed-1.txt" {
		t.Errorf("findings %v", findings)
	}
	if got := model.Obj(a.lastEvent("verification-failed")["detail"]); model.Int(got["exit_code"]) != 1 || !strings.Contains(model.Str(got["output"]), "greet is not goodbye") {
		t.Errorf("verification-failed detail %v", got)
	}
	if got := model.Obj(a.lastEvent("tdd-repair")["detail"]); got["source"] != "verification" || got["step"] != "green" || got["mode"] != "repair" {
		t.Errorf("tdd-repair detail %v", got)
	}
	a.t12(a.base("deliver", "--adapter", "github", "--report", a.pdReport("confirmed", candidate, "github", ""))...).
		refused(t, "deliver requires phase 'local-verified'")
	a.check().refused(t, "check requires phase 'qc'")
}

func TestPdANewCandidateAfterTheRepairResetsQCAndTheStaticChecks(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(map[string]any{"static": []any{cmdStatic("lint", "true")}}))
	e := a.pdWithE2E()
	a.runFn = exits(0)
	e.out = failing("e2e failed\n")
	a.pdToVerification()
	first := a.candidate()
	if g := a.staticRecord("lint"); g["status"] != "passed" || g["commit"] != first {
		t.Fatalf("static check %v", g)
	}
	a.qc().refused(t, "verification failed")
	a.green(map[string]string{"app.py": actApp2 + "# repaired\n"}).ok(t)
	a.refactor(nil).ok(t)
	a.tddStep().ok(t)
	if a.candidate() == first {
		t.Fatal("the repair kept the old candidate")
	}
	if a.phase() != "qc" || a.qcStep() != "static" || a.pdQCRecord()["commit"] != a.candidate() || a.pdQCRecord()["verification"] != nil {
		t.Errorf("phase %s, qc %v", a.phase(), a.pdQCRecord())
	}
	if g := a.staticRecord("lint"); g["status"] != "pending" || g["observation"] != nil || g["commit"] != nil {
		t.Errorf("the static check kept its result: %v", g)
	}
	a.qc().ok(t)
	e.out = passing()
	a.qc().ok(t)
	if v := a.pdVerification(); v["status"] != "passed" || a.pdQCRecord()["commit"] != a.candidate() || a.qcStep() != "verifier" {
		t.Errorf("qc record %v", a.pdQCRecord())
	}
	runs := a.ts.ran("e2e")
	if len(runs) != 2 || runs[1].Commit != a.candidate() || runs[0].Commit != first {
		t.Errorf("e2e runs %v", runs)
	}
	if got := strings.Join(a.ranArgv(), "|"); got != "true|true" {
		t.Errorf("the static check ran %q, want once per candidate", got)
	}
	a.verifierCall("pass").ok(t)
	a.approveAll()
	a.check().ok(t)
}

func TestPdVerificationFailurePastTheRepairCapPausesForAHuman(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(map[string]any{"repair_cap": 0}))
	e := a.pdWithE2E()
	e.out = failing("e2e failed\n")
	a.pdToVerification()
	a.qc().refused(t, "verification failed (exit=1) and the repair cap (0) is exceeded; run paused for a human — the failing output is verification-failed-1.txt")
	if a.phase() != "paused" || a.budget("repairs_used") != 1 {
		t.Fatalf("phase %s, repairs %d", a.phase(), a.budget("repairs_used"))
	}
	q := pdOpenQuestion(a.record())
	if q == nil || q["kind"] != "repair-cap" || !strings.Contains(model.Str(q["question"]), "verification-failed-1.txt") {
		t.Errorf("open question %v", q)
	}
	if !contains(a.eventTypes(), "repair-cap") || contains(a.eventTypes(), "tdd-repair") {
		t.Errorf("events %v", a.eventTypes())
	}
	a.qc().refused(t, "qc requires phase 'qc', run is 'paused'")
	a.resume("--answer", "try again").refused(t, "--repair-cap")
	a.resume("--answer", "try again", "--repair-cap", "1").ok(t)
	if a.phase() != "tdd" || a.step() != "green" {
		t.Errorf("phase %s, step %s", a.phase(), a.step())
	}
}

func TestPdAKilledE2ERunIsAVerificationFailureThatNamesTheTimeout(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	e := a.pdWithE2E()
	e.out = tdd.Outcome{ExitCode: 0, TimedOut: true, Output: "partial output\n", DurationS: 900}
	a.pdToVerification()
	a.qc().refused(t, "verification failed (exit=0, killed at the QC timeout of 900s); back to tdd at green, repairs used 1/3")
	if a.phase() != "tdd" || a.pdVerification()["status"] != "failed" {
		t.Errorf("phase %s, qc %v", a.phase(), a.pdQCRecord())
	}
	if text := a.pdEvidence("verification-failed-1.txt"); !strings.Contains(text, "timed_out=True") || !strings.Contains(text, "partial output") {
		t.Errorf("verification-failed-1.txt:\n%s", text)
	}
}

func TestPdAFailedTestBuildIsAVerificationFailureThatSaysSo(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	a.pdWithE2E()
	a.pdToVerification()
	a.ts.buildExit = 2
	a.qc().refused(t, "verification failed (exit=2, the test build failed); back to tdd at green, repairs used 1/3")
	if a.phase() != "tdd" || a.pdVerification()["status"] != "failed" || a.budget("repairs_used") != 1 {
		t.Errorf("phase %s, qc %v, repairs %d", a.phase(), a.pdQCRecord(), a.budget("repairs_used"))
	}
	runs := a.ts.ran("e2e")
	if len(runs) != 1 || len(runs[0].Spec.BuildCommand) == 0 {
		t.Fatalf("e2e runs %v", runs)
	}
	if text := a.pdEvidence("verification-failed-1-build.txt"); !strings.Contains(text, "$ go vet ./...") || !strings.Contains(text, "exit=2") {
		t.Errorf("verification-failed-1-build.txt:\n%s", text)
	}
	if report := model.Obj(model.Obj(a.tddRecord()["findings"])["report"]); report["name"] != "verification-failed-1-build.txt" {
		t.Errorf("findings report %v", report)
	}
}

func TestPdCheckNeedsEveryQCStepPassedOnTheCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	a.pdWithE2E()
	a.toQC()
	a.check().refused(t, "check requires every QC step passed on the candidate; QC is at 'static'")
	a.qc().ok(t)
	a.check().refused(t, "QC is at 'verification'")
	a.qc().ok(t)
	a.check().refused(t, "QC is at 'verifier'")
	a.verifierCall("pass").ok(t)
	a.check().refused(t, "QC is at 'review'")
	a.approveAll()
	// the result is for another commit
	a.pdEdit(func(run model.Run) { model.Obj(run["qc"])["commit"] = strings.Repeat("b", 40) })
	a.check().refused(t, "check requires every QC step passed on the candidate "+a.candidate()[:12])
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdAPauseInPhaseQCResumesToQC(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	a.pdWithE2E()
	a.toQC()
	a.pause("lunch").ok(t)
	if a.phase() != "paused" || a.record()["prior_phase"] != "qc" {
		t.Fatalf("phase %s, prior %v", a.phase(), a.record()["prior_phase"])
	}
	a.qc().refused(t, "qc requires phase 'qc', run is 'paused'")
	a.resume().ok(t)
	if a.phase() != "qc" {
		t.Fatalf("phase %s", a.phase())
	}
	a.qcUntilReview()
	a.approveAll()
	a.check().ok(t)
	if a.phase() != "local-verified" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdResumeFromPhaseQCRefusesAMovedHead(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	a.pdWithE2E()
	a.toQC()
	a.pause("lunch").ok(t)
	a.pdMoveHead(map[string]string{"app.py": actApp2 + "# drift\n"})
	a.resume().refused(t, "HEAD moved while paused")
	if a.phase() != "paused" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdAQCStepThatPassedKeepsItsResultAcrossAPause(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	a.pdWithE2E()
	a.pdToVerification()
	a.qc().ok(t)
	a.verifierCall("pass").ok(t)
	a.pause("lunch").ok(t)
	a.resume().ok(t)
	if a.phase() != "qc" || a.qcStep() != "review" || a.pdVerification()["status"] != "passed" {
		t.Errorf("phase %s, qc %v", a.phase(), a.pdQCRecord())
	}
	if g := a.staticRecord("unit"); g["status"] != "passed" {
		t.Errorf("static check %v", g)
	}
	a.approveAll()
	a.check().ok(t)
}

func TestPdEscalatingInPhaseQCWaitsForTheAnswerThenReturnsToQC(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	a.pdWithE2E()
	a.toQC()
	a.escalate("is the e2e flaky?").ok(t)
	a.resume().refused(t, "is the e2e flaky?")
	a.resume("--answer", "no").ok(t)
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestPdStopInPhaseQC(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(nil))
	a.pdWithE2E()
	a.toQC()
	a.stop("abandoned").ok(t)
	if a.phase() != "stopped" {
		t.Fatalf("phase %s", a.phase())
	}
	a.qc().refused(t, "qc requires phase 'qc', run is 'stopped'")
	a.check().refused(t, "check requires phase 'qc'")
	if len(a.ts.ran("e2e")) != 0 {
		t.Error("a stopped run ran the e2e tier")
	}
}

// The whole state machine, command by command: the phase and QC step after each.
func TestPdTheFlowPhaseAfterEachCommand(t *testing.T) {
	t.Parallel()
	a := newAct(t, pdE2ESetup(map[string]any{"static": []any{cmdStatic("lint", "true")}}))
	a.pdWithE2E()
	a.runFn = exits(0)
	var got []string
	step := func(name string, r res) {
		t.Helper()
		r.ok(t)
		state := a.phase()
		if step := a.qcStep(); state == "qc" && step != "" {
			state += ":" + step
		}
		got = append(got, name+"="+state)
	}
	got = append(got, "prepare="+a.phase())
	step("analyzer", a.analyze())
	step("red", a.redOK())
	step("green", a.greenOK())
	step("refactor", a.refactor(nil))
	step("no_cheat_left", a.noCheat())
	step("tdd-step", a.tddStep())
	step("qc-static", a.qc())
	step("qc-verification", a.qc())
	step("verifier", a.verifierCall("pass"))
	roles := model.StringList(a.record()["required_reviews"])
	for _, role := range roles {
		step(role, a.review(role, "approve"))
	}
	step("check", a.check())
	want := "prepare=ready analyzer=tdd red=tdd green=tdd refactor=tdd no_cheat_left=tdd tdd-step=qc:static " +
		"qc-static=qc:verification qc-verification=qc:verifier verifier=qc:review reviewer-bugs=qc:review reviewer-quality=qc:passed check=local-verified"
	if strings.Join(got, " ") != want {
		t.Errorf("phases\n got %s\nwant %s", strings.Join(got, " "), want)
	}
}
