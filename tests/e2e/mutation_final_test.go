package e2e

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

const gradeStub = "package toy\n\n// Grade says whether a score passes.\nfunc Grade(score int) string {\n\treturn \"fail\"\n}\n"

const gradeImpl = "package toy\n\n// Grade says whether a score passes.\nfunc Grade(score int) string {\n\tif score >= 50 {\n\t\treturn \"pass\"\n\t}\n\treturn \"fail\"\n}\n"

// gradeWeakTest fails against the stub at its one assertion, and so passes the red check; it never
// tries the boundary, so a Grade that fails 50 still passes it.
const gradeWeakTest = `package toy

import "testing"

func TestGradePassesAGoodScore(t *testing.T) {
	if got := Grade(80); got != "pass" {
		t.Errorf("Grade(80) = %q, want pass", got)
	}
}
`

// gradeBoundaryTest is the test that kills the survivor: the boundary.
const gradeBoundaryTest = `package toy

import "testing"

func TestGradePassesTheBoundaryScore(t *testing.T) {
	if got := Grade(50); got != "pass" {
		t.Errorf("Grade(50) = %q, want pass", got)
	}
}
`

// A red test that passes against a weak check lets a mutant of the candidate survive: the mutation
// check inside final finds it and sends the run back to red with the mutant in red's context. Red
// writes the test that kills it (it must fail with the mutant in and pass without it), the final
// step runs again and pins a new candidate, and the check passes on it with every mutant killed.
func TestAMutantTheRedTestMissesSendsTheRunBackToRedAndTheKillingTestClearsTheCheck(t *testing.T) {
	r := flowRepo(t, toyrepo.Options{Extra: map[string]string{"grade.go": gradeStub, "warm_test.go": warmTest}})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	mustAct(t, r.Analyze(toyrepo.Item("Grade passes a good score", "unit", 0, 1)))

	r.Write("grade_test.go", gradeWeakTest)
	mustAct(t, r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "grade_test.go", "TestGradePassesAGoodScore", lineOf(t, gradeWeakTest, "t.Errorf"))))
	green := r.Diff(map[string]*string{"grade.go": new(gradeImpl)})
	mustAct(t, r.CallPatch("green", "green_ready", map[string]any{"summary": "pass from 50 up"}, green))
	mustAct(t, r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "nothing to tidy", "changed": false}, ""))
	mustAct(t, r.Call("red", "no_cheat_left", map[string]any{"reason": "the one item is covered"}))

	// final: the unit tier passes, then the mutation check finds a survivor
	res := r.T12(append([]string{"tdd-step"}, r.Flags()...)...)
	t.Logf("final, first tip (a mutant survived): %s", res.Took)
	if res.Code != 1 || !strings.Contains(res.Stderr, "a mutant survived (grade.go:5 in Grade: operator ge-to-gt") ||
		!strings.Contains(res.Stderr, "back to tdd at red, repairs used 1/2") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	run := r.Run()
	record := r.TDD()
	if run["phase"] != "tdd" || record["step"] != "red" || record["mode"] != "mutant" || run["candidate"] != nil {
		t.Fatalf("phase %v, step %v, mode %v, candidate %v: want tdd, red, mutant, none", run["phase"], record["step"], record["mode"], run["candidate"])
	}
	if text := r.Evidence("mutation-survived-1.txt"); !strings.Contains(text, "survived") || !strings.Contains(text, "ge-to-gt") {
		t.Errorf("the survivor's evidence:\n%s", text)
	}

	// red's context names the mutant
	context := r.Must(append([]string{"context", "--role", "red", "--phase", "tdd"}, r.Flags()...)...)
	for _, want := range []string{`"mode": "mutant"`, "grade.go:5 in Grade: operator ge-to-gt", "if score >= 50 {", "if score > 50 {"} {
		if !strings.Contains(context.Stdout, want) {
			t.Errorf("red's context lacks %q:\n%s", want, context.Stdout)
		}
	}

	// a test that does not tell the mutant from the code is refused; the one that does is taken
	r.Write("grade_again_test.go", strings.ReplaceAll(gradeWeakTest, "TestGradePassesAGoodScore", "TestGradePassesAnotherGoodScore"))
	args := toyrepo.RedArgs("new", "grade_again_test.go", "TestGradePassesAnotherGoodScore", lineOf(t, gradeWeakTest, "t.Errorf"))
	args["add_items"] = []any{toyrepo.Item("Grade passes another good score", "unit", 0)}
	if res := r.Call("red", "red_test_ready", args); res.Code != 1 || !strings.Contains(res.Stderr, "does not kill it") {
		t.Fatalf("a test the mutant passes was not refused: exit %d\n%s", res.Code, res.Out())
	}
	r.WT("clean", "-fdq")
	r.Write("grade_boundary_test.go", gradeBoundaryTest)
	args = toyrepo.RedArgs("new", "grade_boundary_test.go", "TestGradePassesTheBoundaryScore", lineOf(t, gradeBoundaryTest, "t.Errorf"))
	args["add_items"] = []any{toyrepo.Item("Grade passes the boundary score", "unit", 0)}
	if res := r.Call("red", "red_test_ready", args); res.Code != 0 || !strings.Contains(res.Stdout, "mutant killed") {
		t.Fatalf("the killing test was not taken: exit %d\n%s", res.Code, res.Out())
	}
	if r.TDD()["step"] != "final" || r.TDD()["mode"] != "initial" {
		t.Fatalf("step %v mode %v, want final, initial", r.TDD()["step"], r.TDD()["mode"])
	}

	// final again: every mutant is killed and the candidate is pinned
	res = r.T12(append([]string{"tdd-step"}, r.Flags()...)...)
	t.Logf("final, second tip (2 mutants killed): %s", res.Took)
	if res.Code != 0 || !strings.Contains(res.Stdout, "killed 2 of 2 mutants (100%)") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	run = r.Run()
	mutation := model.Obj(model.Obj(model.Obj(run["tdd"])["final"])["mutation"])
	if run["phase"] != "qc" || mutation["outcome"] != "all-killed" || model.Int(mutation["killed"]) != 2 {
		t.Errorf("phase %v, mutation %v", run["phase"], mutation)
	}
	events := strings.Join(r.Events(), " ")
	for _, want := range []string{"mutation-survived", "tdd-repair", "tdd-final"} {
		if !strings.Contains(events, want) {
			t.Errorf("no %s event in %s", want, events)
		}
	}
	if repairs := model.Int(model.Obj(run["budgets"])["repairs_used"]); repairs != 1 {
		t.Errorf("repairs used %d, want 1", repairs)
	}
}

// gradeClamped caps a score at 100. The mutant `score >= 100` sets score to 100 only when it is
// 100 already, so no input tells it from the original: an equivalent mutant.
const gradeClamped = "package toy\n\n// Grade says whether a score passes.\nfunc Grade(score int) string {\n\tif score > 100 {\n\t\tscore = 100\n\t}\n" +
	"\tif score >= 50 {\n\t\treturn \"pass\"\n\t}\n\treturn \"fail\"\n}\n"

// gradeFullTest kills every mutant of gradeClamped but the equivalent one. It fails against the stub at
// two assertions and the last of them is Grade(80).
const gradeFullTest = `package toy

import "testing"

func TestGrade(t *testing.T) {
	if got := Grade(10); got != "fail" {
		t.Errorf("Grade(10) = %q, want fail", got)
	}
	if got := Grade(50); got != "pass" {
		t.Errorf("Grade(50) = %q, want pass", got)
	}
	if got := Grade(80); got != "pass" {
		t.Errorf("Grade(80) = %q, want pass", got)
	}
}
`

// A mutant no test can kill because no input tells it from the code: red answers it with
// mutant_equivalent instead of a test. The claim is recorded with its reason, the next mutation check
// skips the mutant and counts it apart from the killed, and the candidate is pinned.
func TestAnEquivalentMutantRedClaimsIsSkippedByTheNextMutationCheckAndTheCandidateIsPinned(t *testing.T) {
	r := flowRepo(t, toyrepo.Options{Extra: map[string]string{"grade.go": gradeStub, "warm_test.go": warmTest}})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	mustAct(t, r.Analyze(toyrepo.Item("Grade passes from 50 up", "unit", 0, 1)))
	r.Write("grade_test.go", gradeFullTest)
	mustAct(t, r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "grade_test.go", "TestGrade", lineOf(t, gradeFullTest, `t.Errorf("Grade(80)`))))
	green := r.Diff(map[string]*string{"grade.go": new(gradeClamped)})
	mustAct(t, r.CallPatch("green", "green_ready", map[string]any{"summary": "clamp, then pass from 50"}, green))
	mustAct(t, r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "nothing to tidy", "changed": false}, ""))
	mustAct(t, r.Call("red", "no_cheat_left", map[string]any{"reason": "the one item is covered"}))

	res := r.T12(append([]string{"tdd-step"}, r.Flags()...)...)
	if res.Code != 1 || !strings.Contains(res.Stderr, "a mutant survived (grade.go:5 in Grade: operator gt-to-ge") ||
		!strings.Contains(res.Stderr, "back to tdd at red, repairs used 1/2") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if r.TDD()["step"] != "red" || r.TDD()["mode"] != "mutant" {
		t.Fatalf("step %v mode %v, want red, mutant", r.TDD()["step"], r.TDD()["mode"])
	}

	// a claim with no reason is rejected; one that says why is taken
	if res := r.Call("red", "mutant_equivalent", map[string]any{"reason": " "}); res.Code != 1 || !strings.Contains(res.Stderr, "reason must be a non-empty string") {
		t.Fatalf("a claim with no reason: exit %d\n%s", res.Code, res.Out())
	}
	reason := "score is clamped to 100 on that line, so `>= 100` assigns 100 to 100: no input differs"
	if res := r.Call("red", "mutant_equivalent", map[string]any{"reason": reason}); res.Code != 0 || !strings.Contains(res.Stdout, "claimed equivalent (1 of 3 claims)") {
		t.Fatalf("the claim was not taken: exit %d\n%s", res.Code, res.Out())
	}
	if r.TDD()["step"] != "final" || r.TDD()["mode"] != "initial" || r.TDD()["mutant"] != nil {
		t.Fatalf("step %v mode %v mutant %v, want final, initial, none", r.TDD()["step"], r.TDD()["mode"], r.TDD()["mutant"])
	}

	res = r.T12(append([]string{"tdd-step"}, r.Flags()...)...)
	if res.Code != 0 || !strings.Contains(res.Stdout, "1 claimed equivalent") || !strings.Contains(res.Stdout, "killed 3 of 3 mutants (100%)") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	run := r.Run()
	record := model.Obj(run["tdd"])
	mutation := model.Obj(model.Obj(record["final"])["mutation"])
	if run["phase"] != "qc" || mutation["outcome"] != "all-killed" || model.Int(mutation["killed"]) != 3 || model.Int(mutation["equivalent"]) != 1 {
		t.Errorf("phase %v, mutation %v", run["phase"], mutation)
	}
	claims := model.List(record["mutation_equivalent"])
	if len(claims) != 1 || model.Obj(claims[0])["reason"] != reason || model.Obj(claims[0])["role"] != "red" {
		t.Errorf("claims %v", claims)
	}
	if repairs := model.Int(model.Obj(run["budgets"])["repairs_used"]); repairs != 0 {
		t.Errorf("repairs used %d, want 0", repairs)
	}
	if events := strings.Join(r.Events(), " "); !strings.Contains(events, "mutant-equivalent") {
		t.Errorf("no mutant-equivalent event in %s", events)
	}
	if text := r.Evidence("mutation-output.txt"); !strings.Contains(text, "claimed equivalent 1") {
		t.Errorf("the mutation evidence:\n%s", text)
	}
	if res := r.T12(append([]string{"verify"}, r.Flags()...)...); res.Code != 0 {
		t.Errorf("verify exited %d:\n%s", res.Code, res.Out())
	}
}
