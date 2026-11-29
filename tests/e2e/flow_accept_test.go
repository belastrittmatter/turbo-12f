package e2e

import (
	"context"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// THE STEP-4 ACCEPTANCE: a toy Go task goes analyzer, red, green, refactor, final through real
// `t12 act` calls (the test plays the model: tool-call JSON, a test file, two real `git diff`
// patches), runs the real `go test` in the sandbox, ends in phase qc with the worktree's HEAD as
// its candidate, and verify passes.
func TestAToyGoTaskGoesFromAnalyzerThroughRedGreenRefactorToFinalAndVerifies(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	if status := r.Status(); status["phase"] != "tdd" || model.Obj(status["tdd"])["step"] != "red" {
		t.Fatalf("after the analyzer: phase %v, tdd %v", status["phase"], status["tdd"])
	}

	// red: a new test file, failing at its assertion, proven on a commit of exactly that snapshot
	r.Write("add_test.go", addTest)
	res := mustAct(t, r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", addTestLine)))
	if !strings.Contains(res.Stdout, "red verified for T1") {
		t.Errorf("red said %q", res.Stdout)
	}
	redCommit := model.Str(r.TDD()["red_commit"])
	if head := r.WT("rev-parse", "HEAD"); head != redCommit || r.WT("status", "--porcelain") != "" {
		t.Errorf("after red: HEAD %s, red_commit %s, status %q", head, redCommit, r.WT("status", "--porcelain"))
	}

	// green: a real diff of the production change
	green := r.Diff(map[string]*string{"add.go": new(addFixed)})
	res = mustAct(t, r.CallPatch("green", "green_ready", map[string]any{"summary": "add instead of subtract"}, green))
	if !strings.Contains(res.Stdout, "green accepted") || r.Status()["tdd"].(map[string]any)["step"] != "refactor" {
		t.Errorf("green said %q", res.Stdout)
	}

	// refactor: a real diff that keeps the tests green
	refactored := strings.Replace(addFixed, "// Add returns the sum of a and b.", "// Add returns a plus b.", 1)
	refactor := r.Diff(map[string]*string{"add.go": new(refactored)})
	res = mustAct(t, r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "reword the comment", "changed": true}, refactor))
	if !strings.Contains(res.Stdout, "refactor accepted") {
		t.Errorf("refactor said %q", res.Stdout)
	}

	mustAct(t, r.Call("red", "no_cheat_left", map[string]any{"reason": "the one criterion list is covered"}))
	if step := r.Status()["tdd"].(map[string]any)["step"]; step != "final" {
		t.Fatalf("after no_cheat_left the step is %v", step)
	}
	res = r.Must(append([]string{"tdd-step"}, r.Flags()...)...)
	if !strings.Contains(res.Stdout, "final: candidate") {
		t.Errorf("tdd-step said %q", res.Stdout)
	}

	// the run is at QC with the worktree's tip as the candidate
	status := r.Status()
	tip := r.WT("rev-parse", "HEAD")
	if status["phase"] != "qc" || status["candidate"] != tip {
		t.Errorf("phase %v, candidate %v, worktree HEAD %s", status["phase"], status["candidate"], tip)
	}
	loop := model.Obj(status["tdd"])
	if loop["step"] != "done" || model.Int(loop["items_done"]) != 1 || model.Int(loop["items_total"]) != 1 ||
		model.Int(loop["cycle"]) != 1 || model.Str(loop["last_good_commit"]) != tip {
		t.Errorf("status tdd = %v", loop)
	}
	if r.WT("status", "--porcelain") != "" {
		t.Error("the worktree is not clean at the end")
	}

	// the evidence: the red run is `go test -json`, and every run was in the sandbox
	redOut := r.Evidence("tdd-001-red.txt")
	if !strings.Contains(redOut, "$ go test -json ") || !strings.Contains(redOut, `"Action":"fail"`) {
		t.Errorf("red evidence is not go test -json output:\n%s", redOut)
	}
	if !strings.Contains(redOut, "add_test.go:8") || !strings.Contains(redOut, "TestAddSumsTwoNumbers") {
		t.Errorf("red evidence lacks the failing assertion:\n%s", redOut)
	}
	want := "sandbox=none"
	if sandbox.LandlockAvailable() {
		want = "sandbox=landlock"
	}
	for _, name := range []string{"tdd-001-red.txt", "tdd-001-red-build.txt", "tdd-002-green-tests.txt", "tdd-003-refactor-tests.txt", "tdd-004-final-tests.txt"} {
		if text := r.Evidence(name); !strings.Contains(text, want) {
			t.Errorf("%s did not run with %s:\n%s", name, want, text)
		}
	}
	if build := r.Evidence("tdd-001-red-build.txt"); !strings.Contains(build, "go vet") || !strings.Contains(build, "exit=0") {
		t.Errorf("the build observation:\n%s", build)
	}
	for pattern, count := range map[string]int{"worker-output-*.json": 5, "worker-patch-*.patch": 2} {
		res, err := r.H.DB.Query(context.Background(), `SELECT path FROM files WHERE scope = $1 AND path LIKE $2`,
			model.RunScope(toyrepo.TaskID), strings.ReplaceAll(pattern, "*", "%"))
		if err != nil {
			t.Fatal(err)
		}
		if found, err := db.Collect(res, func(row db.Row) (string, error) {
			var p string
			return p, row.Scan(&p)
		}); err != nil || len(found) != count {
			t.Errorf("%s: %d files (%v), want %d", pattern, len(found), err, count)
		}
	}

	// verify: the event chain and every evidence ref hold
	out := r.Must(append([]string{"verify"}, r.Flags()...)...).Stdout
	for _, want := range []string{"PASS event-chain", "PASS evidence-refs"} {
		if !strings.Contains(out, want) {
			t.Errorf("verify lacks %q:\n%s", want, out)
		}
	}
	events := strings.Join(r.Events(), " ")
	for _, want := range []string{"prepared", "tdd-list", "tdd-red", "tdd-green", "tdd-refactor", "tdd-no-cheat", "tdd-final"} {
		if !strings.Contains(events, want) {
			t.Errorf("events %q lack %s", events, want)
		}
	}
}
