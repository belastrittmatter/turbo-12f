package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// qcToy is a Go module with one test per tier. Add is wrong; Greet is right.
func qcToy(e2eAssertion string) map[string]string {
	return map[string]string{
		"go.mod":   "module toy\n\ngo 1.27\n",
		"add.go":   "package toy\n\n// Add returns the sum of a and b.\nfunc Add(a, b int) int {\n\treturn a - b\n}\n",
		"greet.go": "package toy\n\n// Greet greets.\nfunc Greet() string {\n\treturn \"hello\"\n}\n",
		"e2e/e2e_test.go": "package e2e\n\nimport (\n\t\"testing\"\n\n\t\"toy\"\n)\n\n" +
			"func TestE2E(t *testing.T) {\n" + e2eAssertion + "}\n",
	}
}

const (
	e2eAddAssertion   = "\tif toy.Add(1, 1) != 2 {\n\t\tt.Fatal(\"Add(1, 1) is not 2\")\n\t}\n"
	e2eNeverAssertion = "\tif toy.Greet() != \"goodbye\" {\n\t\tt.Fatal(\"Greet is not goodbye\")\n\t}\n"
)

// qcRepo is a toy repo with a unit and an e2e tier and one static check, a build.
func qcRepo(t *testing.T, e2eAssertion string) *toyrepo.Repo {
	t.Helper()
	return flowRepo(t, toyrepo.Options{
		Files: qcToy(e2eAssertion),
		Tiers: map[string]any{
			"unit": toyrepo.Tier([]string{"add_test.go"}, "go", "test", "-count=1", "."),
			"e2e":  toyrepo.Tier([]string{"e2e/**"}, "go", "test", "-count=1", "./e2e/..."),
		},
		Profile: map[string]any{"test_report": "go-json", "assertion_pattern": `^\s+\S+_test\.go:\d+: `,
			"not_red_pattern": `\[build failed\]|^panic:`, "test_build_command": []any{"go", "vet", "./..."}},
		Task: map[string]any{"static": []any{
			map[string]any{"name": "build", "command": []any{"go", "build", "./..."}}}},
	})
}

// toQC takes the toy run through the TDD loop to phase qc with the fixed Add as its candidate.
func toQC(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	toRed(t, r)
	r.Write("add_test.go", addTest)
	mustAct(t, r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", addTestLine)))
	green := r.Diff(map[string]*string{"add.go": new(addFixed)})
	mustAct(t, r.CallPatch("green", "green_ready", map[string]any{"summary": "add instead of subtract"}, green))
	refactored := strings.Replace(addFixed, "// Add returns the sum of a and b.", "// Add returns a plus b.", 1)
	mustAct(t, r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "reword the comment", "changed": true},
		r.Diff(map[string]*string{"add.go": new(refactored)})))
	mustAct(t, r.Call("red", "no_cheat_left", map[string]any{"reason": "the one criterion list is covered"}))
	r.Must(append([]string{"tdd-step"}, r.Flags()...)...)
	if phase, step := r.Status()["phase"], model.QCStepOf(r.Run()); phase != "qc" || step != "static" {
		t.Fatalf("after tdd-step the phase is %v, QC step %s, want qc, static", phase, step)
	}
}

// review writes the report file and records the role's verdict.
func review(t *testing.T, r *toyrepo.Repo, role, verdict string) toyrepo.Result {
	t.Helper()
	path := filepath.Join(t.TempDir(), "review.md")
	if err := os.WriteFile(path, []byte("reviewed the candidate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return r.T12(append([]string{"review"}, append(r.Flags(), "--role", role, "--session", role+"-session",
		"--verdict", verdict, "--report", path)...)...)
}

// reviewAll records an approval from both review roles.
func reviewAll(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	for _, role := range []string{"reviewer-bugs", "reviewer-quality"} {
		if res := review(t, r, role, "approve"); res.Code != 0 {
			t.Fatalf("%s review: exit %d\n%s", role, res.Code, res.Out())
		}
	}
}

// toVerification runs the static step of a run at phase qc.
func toVerification(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	res := r.Must(append([]string{"qc"}, r.Flags()...)...)
	if !strings.Contains(res.Stdout, "static build: passed") {
		t.Fatalf("qc said %q", res.Stdout)
	}
	if step := model.QCStepOf(r.Run()); step != "verification" {
		t.Fatalf("after the static step QC is at %s", step)
	}
}

// THE ACCEPTANCE: a toy task goes from prepare through red, green, refactor and final, QC (the
// static checks, then the e2e tier as the verification), both reviews, check to local-verified and
// a delivery of a fake report; verify passes.
func TestAToyTaskGoesThroughQCAndCheckToDeliveryAndVerifies(t *testing.T) {
	t.Parallel()
	r := qcRepo(t, e2eAddAssertion)
	toQC(t, r)

	// check, review and deliver refuse before their turn
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"check"}, "check requires every QC step passed on the candidate"},
		{[]string{"review", "--role", "reviewer-bugs", "--session", "s", "--verdict", "approve", "--report", "r.md"}, "review requires the QC step 'review'"},
	} {
		if res := r.T12(append(append([]string{c.args[0]}, r.Flags()...), c.args[1:]...)...); res.Code != 1 || !strings.Contains(res.Stderr, c.want) {
			t.Errorf("%s at the static step: exit %d, %q", c.args[0], res.Code, res.Stderr)
		}
	}
	report := filepath.Join(t.TempDir(), "report.json")
	candidate := model.Str(model.Obj(r.Run()["candidate"])["commit"])
	if err := os.WriteFile(report, []byte(`{"adapter": "github", "outcome": "confirmed", "head": "`+candidate+`", "ref": "pr-7"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver := append([]string{"deliver"}, append(r.Flags(), "--adapter", "github", "--report", report)...)
	if res := r.T12(deliver...); res.Code != 1 || !strings.Contains(res.Stderr, "deliver requires phase 'local-verified'") {
		t.Errorf("deliver before check: exit %d, %q", res.Code, res.Stderr)
	}

	// static: the build, in a fresh checkout of the candidate
	res := r.Must(append([]string{"qc"}, r.Flags()...)...)
	if !strings.Contains(res.Stdout, "static build: passed") || !strings.Contains(res.Stdout, "static: every check passed on "+candidate[:12]+"; verification next") {
		t.Errorf("the static step said %q", res.Stdout)
	}
	// verification: the e2e tier on the candidate
	res = r.Must(append([]string{"qc"}, r.Flags()...)...)
	if !strings.Contains(res.Stdout, "verification: passed on "+candidate[:12]) {
		t.Errorf("the verification step said %q", res.Stdout)
	}
	if out := r.Evidence("verification-output.txt"); !strings.Contains(out, "go test -count=1 ./e2e/...") {
		t.Errorf("verification evidence:\n%s", out)
	}
	if res := r.T12(append([]string{"qc"}, r.Flags()...)...); res.Code != 1 || !strings.Contains(res.Stderr, "QC is at its verifier step") {
		t.Errorf("qc at the verifier step: exit %d, %q", res.Code, res.Stderr)
	}
	// the verifier drives the product and passes; only then do the reviews open
	if res := review(t, r, "reviewer-bugs", "approve"); res.Code != 1 || !strings.Contains(res.Stderr, "review requires the QC step 'review'") {
		t.Errorf("a review at the verifier step: exit %d, %q", res.Code, res.Stderr)
	}
	mustAct(t, r.Verify("pass"))
	if res := r.T12(append([]string{"qc"}, r.Flags()...)...); res.Code != 1 || !strings.Contains(res.Stderr, "QC is at its review step") {
		t.Errorf("qc at the review step: exit %d, %q", res.Code, res.Stderr)
	}

	// both reviews approve, then check certifies
	reviewAll(t, r)
	if phase, step := r.Status()["phase"], model.QCStepOf(r.Run()); phase != "qc" || step != "passed" {
		t.Fatalf("after both reviews the phase is %v, QC step %s", phase, step)
	}
	res = r.Must(append([]string{"check"}, r.Flags()...)...)
	if !strings.Contains(res.Stdout, "local-verified: task="+toyrepo.TaskID) {
		t.Errorf("check said %q", res.Stdout)
	}
	if phase := r.Status()["phase"]; phase != "local-verified" {
		t.Fatalf("after check the phase is %v", phase)
	}

	// deliver records the fake report
	res = r.Must(deliver...)
	if !strings.Contains(res.Stdout, "deliver: github confirmed ref=pr-7") {
		t.Errorf("deliver said %q", res.Stdout)
	}

	out := r.Must(append([]string{"verify"}, r.Flags()...)...).Stdout
	for _, want := range []string{"PASS event-chain", "PASS evidence-refs", "PASS exit-codes", "PASS worktree", "PASS manifest"} {
		if !strings.Contains(out, want) {
			t.Errorf("verify lacks %q:\n%s", want, out)
		}
	}
	events := strings.Join(r.Events(), " ")
	for _, want := range []string{"static-passed", "static-cleared", "verification-passed", "verifier-passed", "reviewed", "verified", "delivered"} {
		if !strings.Contains(events, want) {
			t.Errorf("events %q lack %s", events, want)
		}
	}
}

// A failing verification sends the run back to green in repair mode and spends one repair; nothing
// is delivered while QC has not passed.
func TestAFailingVerificationSendsTheRunBackToGreenAndSpendsARepair(t *testing.T) {
	t.Parallel()
	r := qcRepo(t, e2eNeverAssertion)
	toQC(t, r)
	toVerification(t, r)
	before := model.Int(model.Obj(r.Run()["budgets"])["repairs_used"])
	res := r.T12(append([]string{"qc"}, r.Flags()...)...)
	if res.Code != 1 || !strings.Contains(res.Stderr, "verification failed") || !strings.Contains(res.Stderr, "back to tdd at green") {
		t.Fatalf("qc: exit %d\n%s", res.Code, res.Out())
	}
	run := r.Run()
	loop := model.Obj(run["tdd"])
	if run["phase"] != "tdd" || loop["step"] != "green" || loop["mode"] != "repair" ||
		model.Int(model.Obj(run["budgets"])["repairs_used"]) != before+1 {
		t.Errorf("after the failed verification: phase %v, step %v, mode %v, repairs %v", run["phase"], loop["step"], loop["mode"], model.Obj(run["budgets"])["repairs_used"])
	}
	if out := r.Evidence("verification-failed-1.txt"); !strings.Contains(out, "Greet is not goodbye") {
		t.Errorf("the failed verification evidence:\n%s", out)
	}
	if events := strings.Join(r.Events(), " "); !strings.Contains(events, "verification-failed") || !strings.Contains(events, "tdd-repair") {
		t.Errorf("events %q lack verification-failed or tdd-repair", events)
	}
	report := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(report, []byte(`{"adapter": "github", "outcome": "confirmed", "head": "`+model.Str(model.Obj(run["candidate"])["commit"])+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver := r.T12(append([]string{"deliver"}, append(r.Flags(), "--adapter", "github", "--report", report)...)...)
	if deliver.Code != 1 || !strings.Contains(deliver.Stderr, "deliver requires phase 'local-verified'") {
		t.Errorf("deliver after a failed verification: exit %d, %q", deliver.Code, deliver.Stderr)
	}
	if out := r.Must(append([]string{"verify"}, r.Flags()...)...).Stdout; !strings.Contains(out, "PASS evidence-refs") {
		t.Errorf("verify:\n%s", out)
	}
}
