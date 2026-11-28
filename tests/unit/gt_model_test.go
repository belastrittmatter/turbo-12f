package unit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The pure rules of QC: where a repair puts the tdd loop, which static check is next, the QC
// record of a candidate, and the keys a static check may have.

// gtModelRun is a run record in the phase with a finished tdd loop and a QC record on commit c whose
// static checks have the statuses given.
func gtModelRun(t *testing.T, phase string, statuses ...string) model.Run {
	t.Helper()
	run := engineRun(t, newWorld(map[string]string{"app.py": ""}), `{"unit": {"command": ["true"], "globs": ["tests/**"]}}`, nil)
	run["phase"] = phase
	model.Obj(run["tdd"])["step"] = "done"
	model.Obj(run["tdd"])["attempts"] = map[string]any{"analyzer": 0, "red": 0, "green": 2, "refactor": 0}
	var checks []any
	for i, status := range statuses {
		checks = append(checks, map[string]any{"name": string(rune('a' + i)), "command": []any{"true"}, "status": status})
	}
	run["qc"] = map[string]any{"commit": "c", "step": "static", "static": checks, "verification": nil}
	return run
}

func gtSnapshot(t *testing.T, run model.Run) string {
	t.Helper()
	data, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func gtRef(name string) map[string]any { return map[string]any{"name": name, "sha256": "x"} }

// ---- RepairOrPause ----

func TestGtARepairSourceSendsTheLoopToItsStepInItsMode(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ phase, source, step, mode string }{
		{"qc", model.RepairFromStatic, "green", "repair"},
		{"qc", model.RepairFromStaticTest, "analyzer", "tier-fix"},
		{"qc", model.RepairFromVerification, "green", "repair"},
		{"qc", model.RepairFromReview, "analyzer", "review-fix"},
		{"tdd", model.RepairFromTierOverflow, "analyzer", "tier-fix"},
		{"tdd", model.RepairFromMutation, "red", "mutant"},
	} {
		run := gtModelRun(t, c.phase)
		ref := gtRef("report-1.txt")
		phase, err := model.RepairOrPause(run, c.source, ref)
		if err != nil || phase != "tdd" || run["phase"] != "tdd" {
			t.Errorf("%s: RepairOrPause = %q, %v; want tdd", c.source, phase, err)
			continue
		}
		loop := model.Obj(run["tdd"])
		if model.Int(model.Obj(run["budgets"])["repairs_used"]) != 1 {
			t.Errorf("%s: repairs %v", c.source, model.Obj(run["budgets"])["repairs_used"])
		}
		if loop["step"] != c.step || loop["mode"] != c.mode {
			t.Errorf("%s: step %v mode %v, want %s %s", c.source, loop["step"], loop["mode"], c.step, c.mode)
		}
		findings := model.Obj(loop["findings"])
		if findings["source"] != c.source || model.Obj(findings["report"])["name"] != "report-1.txt" || len(findings) != 2 {
			t.Errorf("%s: findings %v", c.source, findings)
		}
		for step, n := range model.Obj(loop["attempts"]) {
			if model.Int(n) != 0 {
				t.Errorf("%s: attempts[%s] = %v, a repair starts with fresh attempts", c.source, step, n)
			}
		}
	}
}

func TestGtTheLastRepairUnderTheCapStillRepairs(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"static", "static-test", "verification", "review", "mutation"} {
		run := gtModelRun(t, "qc")
		b := model.Obj(run["budgets"])
		b["repairs_used"] = model.Int(b["repair_cap"]) - 1
		phase, err := model.RepairOrPause(run, source, gtRef("r"))
		if err != nil || phase != "tdd" || len(model.List(run["escalations"])) != 0 {
			t.Errorf("%s: phase %q (%v) escalations %v", source, phase, err, run["escalations"])
		}
		if model.Int(b["repairs_used"]) != model.Int(b["repair_cap"]) {
			t.Errorf("%s: repairs used %v, want the cap %v", source, b["repairs_used"], b["repair_cap"])
		}
	}
}

func TestGtPastTheCapTheRunPausesWithAnEscalationNotStopped(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ source, step string }{
		{"static", "green"}, {"static-test", "analyzer"}, {"verification", "green"}, {"review", "analyzer"}, {"mutation", "red"},
	} {
		run := gtModelRun(t, "qc")
		b := model.Obj(run["budgets"])
		b["repairs_used"] = b["repair_cap"]
		phase, err := model.RepairOrPause(run, c.source, gtRef("r.txt"))
		if err != nil || phase != "paused" || run["phase"] != "paused" {
			t.Errorf("%s: phase %q (%v), run phase %v", c.source, phase, err, run["phase"])
			continue
		}
		if run["prior_phase"] != "tdd" {
			t.Errorf("%s: prior_phase %v, want tdd", c.source, run["prior_phase"])
		}
		if _, stopped := run["stop_reason"]; stopped {
			t.Errorf("%s: a repair cap is not a stop", c.source)
		}
		escalations := model.List(run["escalations"])
		if len(escalations) != 1 {
			t.Errorf("%s: escalations %v", c.source, escalations)
			continue
		}
		e := model.Obj(escalations[0])
		if e["kind"] != "repair-cap" || !strings.Contains(model.Str(e["question"]), "r.txt") || e["answer"] != nil {
			t.Errorf("%s: escalation %v", c.source, e)
		}
		if open := model.OpenEscalation(run); open == nil || open["kind"] != "repair-cap" {
			t.Errorf("%s: open escalation %v", c.source, open)
		}
		loop := model.Obj(run["tdd"])
		if model.Obj(loop["findings"])["source"] != c.source || loop["step"] != c.step {
			t.Errorf("%s: findings %v step %v: a resume goes into step %s", c.source, loop["findings"], loop["step"], c.step)
		}
	}
}

func TestGtAnUnknownRepairSourceIsRefusedAndChangesNothing(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"lint", "", "gate", "qc", "Static", "tdd"} {
		run := gtModelRun(t, "qc")
		before := gtSnapshot(t, run)
		phase, err := model.RepairOrPause(run, source, gtRef("r"))
		if err == nil || phase != "" {
			t.Errorf("source %q: phase %q, %v; want a refusal", source, phase, err)
			continue
		}
		for _, name := range []string{"'static'", "'static-test'", "'verification'", "'review'", "'mutation'"} {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("source %q: the refusal %q does not list %s", source, err, name)
			}
		}
		if gtSnapshot(t, run) != before {
			t.Errorf("source %q: the refused call changed the run", source)
		}
	}
}

// ---- the static ladder ----

func TestGtTheNextStaticCheckIsTheFirstThatHasNotPassed(t *testing.T) {
	t.Parallel()
	run := gtModelRun(t, "qc", "pending", "pending", "pending")
	next := func() string {
		entry := model.NextStatic(run)
		if entry == nil {
			return "none"
		}
		return model.Str(entry["name"])
	}
	set := func(i int, status string) {
		model.Obj(model.List(model.Obj(run["qc"])["static"])[i])["status"] = status
	}
	if got := next(); got != "a" {
		t.Fatalf("next check %s, want a", got)
	}
	set(0, "passed")
	if got := next(); got != "b" {
		t.Errorf("after a passed: %s, want b", got)
	}
	set(1, "failed")
	if got := next(); got != "b" {
		t.Errorf("a failed check still blocks: next %s, want b", got)
	}
	set(1, "passed")
	set(0, "pending")
	if got := next(); got != "a" {
		t.Errorf("an earlier pending one comes first: next %s, want a", got)
	}
	set(0, "passed")
	set(2, "passed")
	if got := next(); got != "none" {
		t.Errorf("all passed: next %s, want none", got)
	}
}

func TestGtARunWithoutStaticChecksHasNoneLeft(t *testing.T) {
	t.Parallel()
	run := gtModelRun(t, "qc")
	if model.NextStatic(run) != nil {
		t.Errorf("no checks: next %v", model.NextStatic(run))
	}
}

func TestGtANewQCRecordHasEveryStaticCheckPendingAndNothingOfAnEarlierCandidate(t *testing.T) {
	t.Parallel()
	run := gtModelRun(t, "qc")
	run["static"] = []any{
		map[string]any{"name": "lint", "command": []any{"golint"}},
		map[string]any{"name": "build", "command": []any{"go", "build"}},
	}
	qc := model.NewQC(run, "abc")
	if qc["commit"] != "abc" || qc["step"] != model.QCStatic || qc["verification"] != nil {
		t.Errorf("qc %v", qc)
	}
	checks := model.List(qc["static"])
	if len(checks) != 2 {
		t.Fatalf("static %v", checks)
	}
	for i, name := range []string{"lint", "build"} {
		entry := model.Obj(checks[i])
		if entry["name"] != name || entry["status"] != "pending" || entry["commit"] != nil || entry["observation"] != nil {
			t.Errorf("entry %d: %v", i, entry)
		}
	}
	if got := strings.Join(model.StringList(model.Obj(checks[1])["command"]), " "); got != "go build" {
		t.Errorf("command %q", got)
	}
}

func TestGtANewQCRecordWithoutStaticChecksStartsAtVerification(t *testing.T) {
	t.Parallel()
	run := gtModelRun(t, "qc")
	run["static"] = []any{}
	if qc := model.NewQC(run, "abc"); qc["step"] != model.QCVerification {
		t.Errorf("step %v, want verification", qc["step"])
	}
}

func TestGtQCPassedNeedsThePassedStepOnTheCandidateCommit(t *testing.T) {
	t.Parallel()
	const c = "0123456789abcdef0123456789abcdef01234567"
	run := model.Run{"candidate": map[string]any{"commit": c}}
	for _, tc := range []struct {
		name string
		qc   any
		want bool
	}{
		{"passed on the candidate", map[string]any{"commit": c, "step": "passed"}, true},
		{"passed on another commit", map[string]any{"commit": "x", "step": "passed"}, false},
		{"still at review", map[string]any{"commit": c, "step": "review"}, false},
		{"still at static", map[string]any{"commit": c, "step": "static"}, false},
		{"no QC record", nil, false},
	} {
		run["qc"] = tc.qc
		if got := model.QCPassed(run); got != tc.want {
			t.Errorf("%s: QCPassed = %v, want %v", tc.name, got, tc.want)
		}
	}
	if model.QCStepOf(model.Run{}) != "" {
		t.Error("a run without a QC record has no QC step")
	}
}

// ---- static check keys ----

func gtCheckStatic(t *testing.T, text string) error {
	t.Helper()
	var entry map[string]any
	if err := json.Unmarshal([]byte(text), &entry); err != nil {
		t.Fatal(err)
	}
	return model.CheckStatic(entry)
}

func TestGtAStaticCheckIsANameAndAnArgv(t *testing.T) {
	t.Parallel()
	if err := gtCheckStatic(t, `{"name": "lint", "command": ["golangci-lint", "run"]}`); err != nil {
		t.Errorf("CheckStatic = %v", err)
	}
}

func TestGtAStaticCheckWithoutARealArgvIsRefusedNamingTheCheck(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		`{"name": "lint"}`,
		`{"name": "lint", "command": []}`,
		`{"name": "lint", "command": "make lint"}`,
		`{"name": "lint", "command": ["make", 1]}`,
	} {
		err := gtCheckStatic(t, text)
		if err == nil || !strings.Contains(err.Error(), "static check 'lint' must have a non-empty argv command") {
			t.Errorf("CheckStatic(%s) = %v", text, err)
		}
	}
}

func TestGtAStaticCheckWithASandboxBypassFlagIsRefused(t *testing.T) {
	t.Parallel()
	err := gtCheckStatic(t, `{"name": "u", "command": ["x", "--no-sandbox"]}`)
	if err == nil || !strings.Contains(err.Error(), "--no-sandbox") {
		t.Errorf("a command with a bypass flag: %v", err)
	}
}

func TestGtAStaticCheckTakesOnlyNameAndCommand(t *testing.T) {
	t.Parallel()
	for key, value := range map[string]string{
		"reruns": "1", "advisory": "true", "when": `{"files": ["src/**"]}`, "tier": `"unit"`, "base_check": "true", "order": "1",
	} {
		err := gtCheckStatic(t, `{"name": "lint", "command": ["true"], "`+key+`": `+value+`}`)
		if err == nil || !strings.Contains(err.Error(), "static check 'lint': unknown keys ['"+key+"']") {
			t.Errorf("key %s: CheckStatic = %v", key, err)
		}
	}
}
