package unit

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The verifier is the QC step after the e2e tier: it drives the running project by the project's verify
// skill and ends with `verification_done`. These tests play it by hand through `act`, the way the runner does.

// toVerifier runs the QC steps that come before the verifier.
func (a *actEnv) toVerifier() {
	a.t.Helper()
	a.toQC()
	for i := 0; i < 10 && a.qcStep() != "verifier"; i++ {
		a.qc().ok(a.t)
	}
	if a.phase() != "qc" || a.qcStep() != "verifier" {
		a.t.Fatalf("phase %s, QC step %s, want qc, verifier", a.phase(), a.qcStep())
	}
}

func (a *actEnv) qcVerifier() map[string]any {
	return model.Obj(model.Obj(a.record()["qc"])["verifier"])
}

// skillPatch is a diff that adds one file at path.
func skillPatch(path string) string {
	return "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\n--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+a selector that moved\n"
}

func TestVfAPassingVerifierMovesQCToReviewAndKeepsWhatItDrove(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	a.verifierCall("pass").ok(t)
	if a.qcStep() != "review" || a.phase() != "qc" {
		t.Fatalf("phase %s, QC step %s, want qc, review", a.phase(), a.qcStep())
	}
	v := a.qcVerifier()
	features := model.List(v["features"])
	if v["status"] != "passed" || v["outcome"] != "pass" || v["commit"] != a.candidate() || len(features) != 1 || model.Obj(features[0])["name"] != "smoke" {
		t.Errorf("verifier record %v", v)
	}
	if got := model.Obj(a.lastEvent("verifier-passed")["detail"]); got["commit"] != a.candidate()[:12] || got["outcome"] != "pass" {
		t.Errorf("verifier-passed detail %v", got)
	}
	if next := model.NextStep(a.record()); next != "reviewer-bugs: review" {
		t.Errorf("next step %q, want the first reviewer", next)
	}
}

func TestVfAFailingVerifierSendsTheRunToGreenWithItsSummaryAsTheFailure(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	a.verifierCall("fail").ok(t)
	record := a.tddRecord()
	if a.phase() != "tdd" || record["step"] != "green" || record["mode"] != "repair" || a.budget("repairs_used") != 1 {
		t.Fatalf("phase %s, step %v, mode %v, repairs %d: a failed verifier is one repair for green", a.phase(), record["step"], record["mode"], a.budget("repairs_used"))
	}
	if findings := model.Obj(record["findings"]); findings["source"] != "verification" {
		t.Errorf("findings %v, want source verification", findings)
	}
	text := a.pdEvidence("verifier-failed-1.txt")
	if !strings.Contains(text, "drove the smoke feature") || !strings.Contains(text, "feature smoke: fail") {
		t.Errorf("verifier-failed-1.txt:\n%s", text)
	}
	_, ctx := a.context("green")
	failure := strings.Join(model.StringList(ctx["findings"]), "\n")
	if !strings.Contains(failure, "drove the smoke feature") {
		t.Errorf("green's findings %q do not carry the verifier's summary", failure)
	}
	if v := a.qcVerifier(); v["status"] != "failed" {
		t.Errorf("verifier record %v", v)
	}
}

func TestVfABlockedVerifierPausesTheRunForAHumanAndResumesAtTheVerifier(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	a.verifierCall("blocked").ok(t)
	if a.phase() != "paused" || a.record()["prior_phase"] != "qc" {
		t.Fatalf("phase %s, prior %v, want paused from qc", a.phase(), a.record()["prior_phase"])
	}
	escalations := model.List(a.record()["escalations"])
	pending := model.Obj(escalations[len(escalations)-1])
	if pending["kind"] != "verification-blocked" || !strings.Contains(model.Str(pending["question"]), "drove the smoke feature") || pending["answer"] != nil {
		t.Errorf("escalation %v", pending)
	}
	if a.budget("repairs_used") != 0 {
		t.Errorf("a blocked verifier counted a repair")
	}
	a.resume("--answer", "the service is up now").ok(t)
	if a.phase() != "qc" || a.qcStep() != "verifier" {
		t.Fatalf("after the answer: phase %s, QC step %s, want qc, verifier", a.phase(), a.qcStep())
	}
	a.verifierCall("pass").ok(t)
	if a.qcStep() != "review" {
		t.Errorf("QC step %s, want review", a.qcStep())
	}
}

func TestVfAVerifierCallBeforeItsStepIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	a.verifierCall("pass").refused(t, "requires the QC step 'verifier', QC is at 'static'")
	if a.qcVerifier() != nil {
		t.Errorf("a refused call left a verifier record")
	}
}

func TestVfAPassingVerifierMustListWhatItDroveAndNoFailure(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	none := a.call("verifier", "verification_done", map[string]any{"outcome": "pass", "features": []any{},
		"formal": map[string]any{"ran": false, "result": "none"}, "summary": "looked fine"}, new(string))
	none.refused(t, "at least the smoke feature")
	mixed := a.call("verifier", "verification_done", map[string]any{"outcome": "pass",
		"features": []any{map[string]any{"name": "smoke", "result": "pass", "evidence": "ok"}, map[string]any{"name": "export", "result": "fail", "evidence": "empty file"}},
		"formal":   map[string]any{"ran": false, "result": "none"}, "summary": "mostly fine"}, new(string))
	mixed.refused(t, "cannot list feature export as fail")
	if a.qcStep() != "verifier" {
		t.Errorf("QC step %s after two refused passes, want verifier", a.qcStep())
	}
}

func TestVfAVerifierCallThatLeavesOutAFieldIsRefusedByTheToolSchema(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	a.call("verifier", "verification_done", map[string]any{"outcome": "pass", "summary": "x"}, new(string)).
		refused(t, "missing arg 'features'")
	a.call("verifier", "verification_done", map[string]any{"outcome": "maybe", "features": []any{},
		"formal": map[string]any{"ran": false, "result": "none"}, "summary": "x"}, new(string)).
		refused(t, "outcome must be one of ['pass', 'fail', 'blocked']")
}

func TestVfTheVerifiersFixToTheSkillIsKeptAsEvidenceAndNeverEntersTheCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	candidate := a.candidate()
	patch := skillPatch(".claude/skills/verify/features/export.md")
	a.verifierCall("pass", patch).ok(t)
	patches := model.List(a.record()["skill_patches"])
	if len(patches) != 1 || model.Obj(patches[0])["commit"] != candidate {
		t.Fatalf("skill_patches %v", patches)
	}
	data, err := evidence.Read(a.h, actTaskID, model.Obj(model.Obj(patches[0])["patch"]))
	if err != nil || string(data) != patch {
		t.Errorf("stored patch %q (%v), want %q", data, err, patch)
	}
	if a.candidate() != candidate || a.phase() != "qc" {
		t.Errorf("candidate %s phase %s: the skill fix must not move the candidate", a.candidate(), a.phase())
	}
	if head, _ := a.w.Head(); head != candidate {
		t.Errorf("the worktree head moved to %s", head)
	}
	a.t12(a.base("verify")...).ok(t)
}

func TestVfAPatchOutsideTheSkillFoldersIsRefused(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	a.verifierCall("pass", skillPatch("app.py")).refused(t, "changes app.py outside the skill folders")
	a.verifierCall("pass", skillPatch(".claude/skills/verify-evil/SKILL.md")).refused(t, "outside the skill folders")
	quoted := "diff --git \"a/\\303\\251.go\" \"b/\\303\\251.go\"\nnew file mode 100644\n--- /dev/null\n+++ \"b/\\303\\251.go\"\n@@ -0,0 +1 @@\n+x\n"
	a.verifierCall("pass", quoted).refused(t, "changes é.go outside the skill folders")
	if a.qcStep() != "verifier" || len(model.List(a.record()["skill_patches"])) != 0 {
		t.Errorf("a refused patch changed the run: step %s, patches %v", a.qcStep(), a.record()["skill_patches"])
	}
}

func TestVfCheckRefusesACandidateWhoseVerifierNeverPassed(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toApproved()
	a.rvEdit(func(run model.Run) { delete(model.Obj(run["qc"]), "verifier") })
	a.check().refused(t, "check requires a passing verifier run on the candidate")
	if a.phase() != "qc" {
		t.Errorf("phase %s", a.phase())
	}
}

func TestVfTheVerifierContextNamesTheChangedFilesAndTheSkills(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	prompt, ctx := a.context("verifier")
	if !strings.Contains(prompt, "verification_done") {
		t.Errorf("the verifier's prompt does not name its tool: %.200s", prompt)
	}
	if ctx["verify_skill"] != ".claude/skills/verify" || ctx["formal_skill"] != "none" || ctx["candidate"] != a.candidate() {
		t.Errorf("verify_skill %v, formal_skill %v, candidate %v", ctx["verify_skill"], ctx["formal_skill"], ctx["candidate"])
	}
	if folders := model.StringList(ctx["skill_folders"]); len(folders) != 1 || folders[0] != ".claude/skills/verify" {
		t.Errorf("skill_folders %v", folders)
	}
	changed := strings.Join(model.StringList(ctx["changed_files"]), ",")
	if !strings.Contains(changed, "app.py") {
		t.Errorf("changed_files %q must list the files the candidate's diff changes", changed)
	}
	if names := toolNames(ctx); strings.Join(names, ",") != "verification_done,escalate" {
		t.Errorf("tools %v", names)
	}
}

func TestVfTheReviewersSeeWhatTheVerifierFound(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	_, ctx := a.context("reviewer-bugs")
	verifier := model.Obj(ctx["verifier"])
	if verifier["outcome"] != "pass" || len(model.List(verifier["features"])) != 1 || !strings.Contains(model.Str(verifier["summary"]), "smoke") {
		t.Errorf("reviewer context verifier = %v", ctx["verifier"])
	}
}

func TestVfTheBoardListsEachReviewStillToTakeAsAStepOfItsOwn(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerifier()
	board := func() []any {
		var rows []map[string]any
		if err := json.Unmarshal([]byte(a.t12("board", "--home", a.home, "--json").ok(t).out), &rows); err != nil || len(rows) != 1 {
			t.Fatalf("board rows %v, %v", rows, err)
		}
		list, _ := rows[0]["parallel"].([]any)
		return list
	}
	if got := board(); got != nil {
		t.Errorf("parallel %v at the verifier step, want none", got)
	}
	a.verifierCall("pass").ok(t)
	if got := board(); !reflect.DeepEqual(got, []any{"reviewer-bugs: review", "reviewer-quality: review"}) {
		t.Errorf("parallel %v, want both reviews", got)
	}
	a.review("reviewer-quality", "approve").ok(t)
	if got := board(); !reflect.DeepEqual(got, []any{"reviewer-bugs: review"}) {
		t.Errorf("parallel %v after one approval, want the other review", got)
	}
	a.review("reviewer-bugs", "approve").ok(t)
	if got := board(); got != nil {
		t.Errorf("parallel %v after both approvals, want none", got)
	}
}
