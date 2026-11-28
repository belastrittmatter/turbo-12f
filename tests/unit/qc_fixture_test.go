package unit

import (
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// The qc, review and check commands over the greet() task of act_fixture_test.go: a fake git, an
// in-memory worktree and fake runs. A static check runs through Deps.Run (a.runFn answers it); the
// verification step runs the e2e tier through the tier runner (a.ts.tests answers by tier). The
// default task has no e2e tier, so its verification is skipped.

// staticTask is a task whose static checks are the given ones.
func staticTask(checks ...any) actSetup {
	return actSetup{task: map[string]any{"static": checks}}
}

func cmdStatic(name string, argv ...any) map[string]any {
	return map[string]any{"name": name, "command": argv}
}

// toQC runs the loop through final: phase qc, the candidate pinned, the static step next.
func (a *actEnv) toQC() {
	a.t.Helper()
	a.toFinal()
	a.tddStep().ok(a.t)
	if a.phase() != "qc" || a.qcStep() != "static" {
		a.t.Fatalf("after tdd-step the phase is %s, QC step %s, want qc, static", a.phase(), a.qcStep())
	}
}

func (a *actEnv) qcStep() string { return model.QCStepOf(a.record()) }

func (a *actEnv) qc() res { return a.t12(a.base("qc")...) }

// verifierCall is the verifier's `verification_done` tool call with the given outcome. A pass lists the
// smoke feature that passed; the skill-folder patch is empty unless a test gives one.
func (a *actEnv) verifierCall(outcome string, patch ...string) res {
	result := map[string]string{"pass": "pass", "fail": "fail", "blocked": "blocked"}[outcome]
	diff := ""
	if len(patch) > 0 {
		diff = patch[0]
	}
	return a.call("verifier", "verification_done", map[string]any{"outcome": outcome,
		"features": []any{map[string]any{"name": "smoke", "result": result, "evidence": "ran the app and saw the greeting"}},
		"formal":   map[string]any{"ran": false, "result": "the product has no formal skill"}, "summary": "drove the smoke feature"}, &diff)
}

// qcUntilReview runs the QC steps before review: the deterministic ones through `qc`, the verifier's
// through a passing `verification_done`.
func (a *actEnv) qcUntilReview() {
	a.t.Helper()
	for i := 0; i < 10 && a.qcStep() != "review"; i++ {
		if a.qcStep() == "verifier" {
			a.verifierCall("pass").ok(a.t)
			continue
		}
		a.qc().ok(a.t)
	}
}

// toReview runs the QC steps before review (all must pass) so the run waits for the reviewers.
func (a *actEnv) toReview() {
	a.t.Helper()
	a.toQC()
	a.qcUntilReview()
	if a.phase() != "qc" || a.qcStep() != "review" {
		a.t.Fatalf("after static, verification and the verifier the phase is %s, QC step %s, want qc, review", a.phase(), a.qcStep())
	}
}

// review records a review of the role (the session is the role's own) with a one-line report.
func (a *actEnv) review(role, verdict string) res {
	return a.reviewWith(role, verdict, "reviewed the candidate\n")
}

func (a *actEnv) reviewWith(role, verdict, report string) res {
	return a.t12(a.base("review", "--role", role, "--session", "sess-"+role, "--verdict", verdict,
		"--report", a.actFile(report, ".md"))...)
}

// approveAll records an approval from each required review role.
func (a *actEnv) approveAll() {
	a.t.Helper()
	for _, role := range model.StringList(a.record()["required_reviews"]) {
		a.review(role, "approve").ok(a.t)
	}
}

// toApproved runs the QC steps and approves with every required reviewer: QC passed, check next.
func (a *actEnv) toApproved() {
	a.t.Helper()
	a.toReview()
	a.approveAll()
	if a.phase() != "qc" || a.qcStep() != "passed" {
		a.t.Fatalf("after the approving reviews the phase is %s, QC step %s, want qc, passed", a.phase(), a.qcStep())
	}
}

func (a *actEnv) check() res { return a.t12(a.base("check")...) }

// toVerified runs the whole way to local-verified.
func (a *actEnv) toVerified() {
	a.t.Helper()
	a.toApproved()
	a.check().ok(a.t)
	if a.phase() != "local-verified" {
		a.t.Fatalf("after check the phase is %s, want local-verified", a.phase())
	}
}

func (a *actEnv) budget(key string) int { return model.Int(model.Obj(a.record()["budgets"])[key]) }

// staticRecord is the QC record's entry of the static check.
func (a *actEnv) staticRecord(name string) map[string]any {
	a.t.Helper()
	for _, g := range model.List(model.Obj(a.record()["qc"])["static"]) {
		if model.Obj(g)["name"] == name {
			return model.Obj(g)
		}
	}
	a.t.Fatalf("no static check %q", name)
	return nil
}

// ranArgv are the argvs Deps.Run was asked for, in order.
func (a *actEnv) ranArgv() []string {
	a.lintMu.Lock()
	defer a.lintMu.Unlock()
	var out []string
	for _, s := range a.lints {
		out = append(out, strings.Join(s.Argv, " "))
	}
	return out
}

func exits(code int) func(runner.Spec) runner.Observation {
	return func(runner.Spec) runner.Observation { return runner.Observation{ExitCode: code} }
}
