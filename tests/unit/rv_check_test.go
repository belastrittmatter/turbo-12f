package unit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// check certifies local-verified from the record and the evidence alone, and only in phase qc
// with QC passed on the candidate. manifest writes what was certified.

// rvE2E is a profile with an e2e tier, so QC runs a real tier run instead of being skipped.
var rvE2E = actSetup{profile: map[string]any{"tiers": map[string]any{
	"unit": map[string]any{"command": actTestCommand, "globs": []any{"tests/**"}},
	"e2e":  map[string]any{"command": []any{"python3", "-m", "unittest", "discover", "-s", "e2e", "-q"}, "globs": []any{"e2e/**"}}}}}

func (a *actEnv) rvManifestText() string {
	a.t.Helper()
	return a.gtEvidence("manifest.txt")
}

func TestRvHappyPathToLocalVerified(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	if a.tddRecord()["step"] != "done" {
		t.Errorf("tdd step %v", a.tddRecord()["step"])
	}
	text := a.rvManifestText()
	for _, want := range []string{"local-verified", "tdd: 1 cycles, 1/1 items done", "lint command: not configured",
		"final run: tests exit=0", "QC on " + a.candidate()[:12] + ": step passed", "static unit: passed exit=0",
		"verification: skipped", "review reviewer-bugs: approve", "review reviewer-quality: approve"} {
		if !strings.Contains(text, want) {
			t.Errorf("the manifest lacks %q:\n%s", want, text)
		}
	}
	verified := model.Obj(a.lastEvent("verified")["detail"])
	if verified["manifest_sha256"] != model.Obj(a.record()["manifest"])["sha256"] {
		t.Errorf("verified event %v, manifest ref %v", verified, a.record()["manifest"])
	}
	a.t12(a.base("stop", "--reason", "too late")...).refused(t, "local-verified")
	if a.phase() != "local-verified" {
		t.Errorf("phase %s after the refused stop", a.phase())
	}
}

func TestRvCheckNeedsEveryQCStepPassedOnTheCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	a.check().refused(t, "check requires every QC step passed on the candidate; QC is at 'static'")
	a.qc().ok(t)
	a.check().refused(t, "QC is at 'verification'")
	a.qc().ok(t)
	a.check().refused(t, "QC is at 'verifier'")
	a.verifierCall("pass").ok(t)
	a.check().refused(t, "QC is at 'review'")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
	a.approveAll()
	a.rvEdit(func(run model.Run) { model.Obj(run["qc"])["commit"] = strings.Repeat("0", 40) })
	a.check().refused(t, "check requires every QC step passed on the candidate "+a.candidate()[:12])
}

func TestRvCheckRefusesAVerificationThatFailedOrWasSwapped(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvE2E)
	a.toApproved()
	if v := model.Obj(model.Obj(a.record()["qc"])["verification"]); v["status"] != "passed" || len(a.ts.ran("e2e")) != 1 {
		t.Fatalf("verification %v, e2e runs %d", v, len(a.ts.ran("e2e")))
	}
	a.rvEdit(func(run model.Run) {
		verification := model.Obj(model.Obj(run["qc"])["verification"])
		model.Obj(model.Obj(verification["observation"])["observation"])["exit_code"] = 1
	})
	a.check().refused(t, "the verification observation failed or timed out, yet verification is marked passed")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestRvCheckRefusesQCEvidenceThatWasEdited(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvE2E)
	a.toApproved()
	verification := model.Obj(model.Obj(a.record()["qc"])["verification"])
	rvAppend(t, a.h, actTaskID, model.Obj(verification["observation"]), "tampered\n")
	a.check().refused(t, "evidence changed: verification-output.txt")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestRvCheckRefusesStaticEvidenceThatWasEdited(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	rvAppend(t, a.h, actTaskID, model.Obj(a.staticRecord("unit")["observation"]), "tampered\n")
	a.check().refused(t, "evidence changed: static-unit-output.txt")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

// rvAppend appends text to the stored evidence the ref names, so its hash no longer matches the ref.
func rvAppend(t *testing.T, h record.Home, task string, ref map[string]any, text string) {
	t.Helper()
	rvAppendNamed(t, h, task, model.Str(ref["name"]), text)
}

func rvAppendNamed(t *testing.T, h record.Home, task, name, text string) {
	t.Helper()
	data, ok := evidenceFile(t, h, task, name)
	if !ok {
		t.Fatalf("no evidence %s of %s", name, task)
	}
	if _, err := h.WriteFile(model.RunScope(task), name, append(data, text...)); err != nil {
		t.Fatal(err)
	}
}

func TestRvTamperedEvidenceBlocksCheck(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	history := model.List(a.tddRecord()["history"])
	rvAppend(t, a.h, actTaskID, model.Obj(model.Obj(history[0])["red"]), "tampered\n")
	a.check().refused(t, "evidence changed")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestRvCheckRefusesATamperedRunRecord(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	run := a.record()
	run["title"] = "tampered title"
	if err := model.SaveRun(a.h, run); err != nil {
		t.Fatal(err)
	}
	a.check().refused(t, "event log failed verification")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestRvCheckRefusesAStaticCheckWhoseObservationFailed(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	a.rvEdit(func(run model.Run) {
		model.Obj(model.Obj(model.Obj(model.List(model.Obj(run["qc"])["static"])[0])["observation"])["observation"])["exit_code"] = 1
	})
	a.check().refused(t, "static check 'unit' is marked passed but its observation failed or timed out")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestRvCheckRefusesAStaticCheckBoundToAnotherCommit(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	a.rvEdit(func(run model.Run) {
		model.Obj(model.List(model.Obj(run["qc"])["static"])[0])["commit"] = strings.Repeat("0", 40)
	})
	a.check().refused(t, "static check 'unit' was not run on the candidate")
}

func TestRvCheckRefusesAStaticCheckThatHasNotPassed(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	a.rvEdit(func(run model.Run) { model.Obj(model.List(model.Obj(run["qc"])["static"])[0])["status"] = "pending" })
	a.check().refused(t, "static check 'unit' has not passed on this candidate")
}

func TestRvCheckRefusesALockedTestThatChanged(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	a.w.commits[a.candidate()][actTestPath] = actTestFile + "# loosened\n"
	a.w.files[actTestPath] = actTestFile + "# loosened\n"
	a.check().refused(t, "test files changed since the red commit: "+actTestPath)
}

func TestRvCheckRefusesADirtyWorktreeAndAMovedHead(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	a.w.write("scratch.txt", "dirty\n")
	a.check().refused(t, "refusing check: worktree has uncommitted changes")
	delete(a.w.files, "scratch.txt")
	moved := a.w.head
	other := strings.Repeat("b", 40)
	a.w.commits[other] = copyFiles(a.w.files)
	a.w.head = other
	a.check().refused(t, "refusing check: HEAD moved since the final step")
	a.w.head = moved
	a.check().ok(t)
}

// A run in QC step passed got there by approvals; a record edited since must not be certified on them.
func TestRvCheckRefusesAQCRunWhoseApprovalWasEditedAway(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	a.rvEdit(func(run model.Run) { model.Obj(model.List(run["reviews"])[0])["verdict"] = "changes-requested" })
	a.check().refused(t, "check blocked: the latest reviewer-bugs review on "+a.candidate()[:12]+" is 'changes-requested'")
	a.rvEdit(func(run model.Run) {
		review := model.Obj(model.List(run["reviews"])[0])
		review["verdict"], review["voided"] = "approve", true
	})
	a.check().refused(t, "requires an approving reviewer-bugs review")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestRvCheckLeavesTheRunInQCWhenAnyRefusalComesBeforeIt(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	a.rvEdit(func(run model.Run) { model.Obj(run["budgets"])["op_limit"] = 1 })
	a.check().refused(t, "budget")
	if a.phase() != "qc" || count(a.eventTypes(), "verified") != 0 {
		t.Errorf("phase %s, events %v", a.phase(), a.eventTypes())
	}
}

func TestRvMeasurementsAreRecordedAtCheck(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{task: map[string]any{"op_limit": 50}})
	a.toApproved()
	if a.record()["measurements"] != nil {
		t.Fatalf("measurements before check: %v", a.record()["measurements"])
	}
	a.rvEdit(func(run model.Run) { model.Obj(run["budgets"])["started_at"] = float64(time.Now().Unix() - 5) })
	a.check().ok(t)
	m := model.Obj(a.record()["measurements"])
	if m == nil {
		t.Fatal("no measurements recorded")
	}
	if wall := model.Float(m["wall_used_s"]); wall < 5 {
		t.Errorf("wall_used_s %v, want at least the 5 s the run was backdated", m["wall_used_s"])
	}
	if model.Int(m["ops_used"]) != a.budget("ops_used") || model.Int(m["repairs_used"]) != 0 || model.Int(m["static"]) != 1 || model.Int(m["cycles"]) != 1 {
		t.Errorf("measurements %v, ops used %d", m, a.budget("ops_used"))
	}
	if model.Int(m["lint_runs"]) != 0 || m["finished_at"] == nil {
		t.Errorf("measurements %v", m)
	}
	if a.record()["budget_source"] != "task" {
		t.Errorf("budget_source %v", a.record()["budget_source"])
	}
}

func TestRvLintRunsAfterEachStepAndIsCertified(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: map[string]any{"lint_command": []any{"python3", "-c", "pass"}}})
	a.toVerified()
	record := a.tddRecord()
	entry := model.Obj(model.List(record["history"])[0])
	if entry["green_lint"] == nil || model.Obj(record["final"])["lint"] == nil {
		t.Errorf("green lint %v, final lint %v", entry["green_lint"], model.Obj(record["final"])["lint"])
	}
	text := a.rvManifestText()
	if !strings.Contains(text, "lint command: python3 -c pass") || !strings.Contains(text, "final lint: exit=0") {
		t.Errorf("manifest:\n%s", text)
	}
	a.t12(a.base("verify")...).ok(t)
}

func TestRvACheckOfARunWithoutLintEvidenceIsRefusedWhenLintIsConfigured(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: map[string]any{"lint_command": []any{"python3", "-c", "pass"}}})
	a.toApproved()
	a.rvEdit(func(run model.Run) { model.Obj(model.Obj(run["tdd"])["final"])["lint"] = nil })
	a.check().refused(t, "lint is configured but the final run has no lint evidence")
}

func TestRvManifestIsWrittenInQCAndLocalVerifiedAndRefusedBefore(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toFinal()
	a.t12(a.base("manifest")...).refused(t, "manifest requires phase 'qc' or 'local-verified', run is 'tdd'")
	a.tddStep().ok(t)
	for _, phase := range []string{"qc", "local-verified"} {
		if phase == "local-verified" {
			a.rvRunQC()
			a.approveAll()
			a.check().ok(t)
		}
		r := a.t12(a.base("manifest")...).ok(t)
		if !strings.HasPrefix(r.out, "manifest written: sha256=") || !strings.Contains(a.rvManifestText(), "phase: "+phase) {
			t.Errorf("phase %s: out %q, manifest:\n%s", phase, r.out, a.rvManifestText())
		}
		if got := model.Obj(a.lastEvent("manifest")["detail"])["sha256"]; got == nil {
			t.Errorf("phase %s: manifest event %v", phase, a.lastEvent("manifest"))
		}
	}
}

func TestRvManifestOutWritesOutsideTheStateHome(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	out := filepath.Join(t.TempDir(), "manifest.txt")
	a.t12(a.base("manifest", "--out", out)...).ok(t)
	data, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(data), "phase: qc") {
		t.Fatalf("manifest at %s: %q, %v", out, data, err)
	}
	if detail := model.Obj(a.lastEvent("manifest")["detail"]); detail["out"] != out {
		t.Errorf("manifest event %v", detail)
	}
	if a.gtHasEvidence("manifest.txt") {
		t.Error("--out also wrote into the state home")
	}
}

func TestRvTheManifestOfAVerifiedRunNamesTheVerificationEvidence(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvE2E)
	a.toVerified()
	verification := model.Obj(model.Obj(a.record()["qc"])["verification"])
	want := "verification: passed exit=0 sha256=" + model.Str(model.Obj(verification["observation"])["sha256"])[:16]
	if text := a.rvManifestText(); !strings.Contains(text, want) {
		t.Errorf("the manifest lacks %q:\n%s", want, text)
	}
}

func TestRvAFailedVerificationSendsTheRunBackToGreenAndCheckNeverRuns(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvE2E)
	a.toQC()
	a.qc().ok(t)
	a.ts.tests = func(files map[string]string, tier string, argv []string) tdd.Outcome {
		if tier == "e2e" {
			return failing("e2e: the page is blank\n")
		}
		return pyTests(files, tier, argv)
	}
	a.qc().refused(t, "verification failed (exit=1); back to tdd at green, repairs used 1/")
	if a.phase() != "tdd" || a.step() != "green" {
		t.Errorf("phase %s, step %s, qc %v", a.phase(), a.step(), a.record()["qc"])
	}
	a.check().refused(t, "check requires phase 'qc', run is 'tdd'")
}
