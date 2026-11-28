package lanes

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// sleepingTest is the red test of module `name` that sleeps `seconds` first, only when module
// `when` already returns one (when is "" for always), then fails at its assertion on the line the
// second result names.
func sleepingTest(name, when string, seconds int) (text string, line int) {
	guard := "true"
	if when != "" {
		guard = fmt.Sprintf("F%s() == 1", when)
	}
	text = fmt.Sprintf("package toy\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestF%[1]s(t *testing.T) {\n\tif %[2]s {\n\t\ttime.Sleep(%[3]d * time.Second)\n\t}\n\tgot := F%[1]s()\n\tif got != 1 {\n\t\tt.Errorf(\"F%[1]s() = %%d, want 1\", got)\n\t}\n}\n", name, guard, seconds)
	for i, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "t.Errorf") {
			line = i + 1
		}
	}
	return text, line
}

func pairItems() []map[string]any {
	first := unitItem("U1", 0)
	first["criteria"] = []any{0, 2}
	return []map[string]any{first, unitItem("U2", 1)}
}

func pairUnits() []any { return []any{unitSpec("U1", "A"), unitSpec("U2", "B")} }

// A lane's red is refused red-slow once its new tests use more of the unit tier's time than the
// lane's share; the share a merged lane did not use goes back to the lanes still to merge.
func TestALaneOverItsTimeShareIsRefusedRedSlowAndAMergeReturnsTheRest(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	must(t, f.analyzeUnits(units(), unitItem("U1", 0), unitItem("U2", 1), unitItem("U3", 2)))
	share := model.Float(model.Obj(f.lane("U1")["budget"])["time_s"])
	if share <= 1 || share >= 4 {
		t.Fatalf("a lane of three gets %.2fs of the room under 10s; the test needs between 1 and 4", share)
	}
	base := model.Float(model.Obj(f.lane("U1")["budget"])["time_base_s"])
	sleep := int(math.Ceil(share+base)) + 1
	text, line := sleepingTest("A", "", sleep)
	toyrepo.WriteFile(t, f.laneWT("U1"), "a_test.go", text)
	args := toyrepo.RedArgs("U1-T1", "a_test.go", "TestFA", line)
	res := f.act("U1", "red", "red_test_ready", args, nil)
	if res.Code == 0 || !strings.Contains(res.Out(), "share") {
		t.Fatalf("a red that sleeps %ds against a %.2fs share was not refused:\n%s", sleep, share, res.Out())
	}
	if got := model.Str(model.Obj(f.lane("U1")["last_error"])["check"]); got != "red-slow" {
		t.Errorf("last_error %q, want red-slow", got)
	}
	if got := model.Int(model.Obj(f.lane("U1")["attempts"])["red"]); got != 1 {
		t.Errorf("attempts.red %d, want 1", got)
	}
	// the same lane with a fast test is accepted, and the others never noticed
	f.finish("U1", "A")
	before := model.Float(model.Obj(f.lane("U2")["budget"])["time_s"])
	f.finish("U2", "B")
	must(t, f.integrate("U1"))
	after := model.Float(model.Obj(f.lane("U2")["budget"])["time_s"])
	if after <= before {
		t.Errorf("U2's time share %.2fs after U1 merged, was %.2fs: the unused share must come back", after, before)
	}
}

// A merge that pushes the unit tier past 10 s is one repair: the run goes to the analyzer in
// tier-fix mode with the measured time; the analyzer may only name tests this run created, red
// edits them, and the loop goes on to its final.
func TestAMergeThatOverflowsTheUnitTierGoesToTierFixAndSpendsOneRepair(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	must(t, f.analyzeUnits(pairUnits(), pairItems()...))
	// each test is quick on its own lane and sleeps 6 s once the other module is merged: together 12 s
	textA, lineA := sleepingTest("A", "B", 6)
	toyrepo.WriteFile(t, f.laneWT("U1"), "a_test.go", textA)
	must(t, f.act("U1", "red", "red_test_ready", toyrepo.RedArgs("U1-T1", "a_test.go", "TestFA", lineA), nil))
	must(t, f.green("U1", makeGreen("A")))
	must(t, f.noCheat("U1"))
	textB, lineB := sleepingTest("B", "A", 6)
	toyrepo.WriteFile(t, f.laneWT("U2"), "b_test.go", textB)
	must(t, f.act("U2", "red", "red_test_ready", toyrepo.RedArgs("U2-T1", "b_test.go", "TestFB", lineB), nil))
	must(t, f.green("U2", makeGreen("B")))
	must(t, f.noCheat("U2"))
	must(t, f.integrate("U1"))
	res := must(t, f.integrate("U2"))
	if !strings.Contains(res.Stdout, "tier-fix") {
		t.Errorf("integrate said:\n%s", res.Stdout)
	}
	run := f.Run()
	tdd := model.Obj(run["tdd"])
	if tdd["step"] != "analyzer" || tdd["mode"] != "tier-fix" {
		t.Fatalf("tdd step %v mode %v, want analyzer in tier-fix mode", tdd["step"], tdd["mode"])
	}
	if got := model.Int(model.Obj(run["budgets"])["repairs_used"]); got != 1 {
		t.Errorf("repairs_used %d, want 1", got)
	}
	var report map[string]any
	data, err := os.ReadFile(filepath.Join(f.Home, "evidence", f.ID, "tier-overflow-2.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := jsonDecode(data, &report); err != nil {
		t.Fatal(err)
	}
	if model.Float(report["measured_s"]) < 9 {
		t.Errorf("the report names %v seconds", report["measured_s"])
	}

	// the analyzer is told it is a repair, what was measured and which tests it may name
	ctxOut := must(t, f.T12(append([]string{"context"}, append(f.Flags(), "--role", "analyzer", "--phase", "tdd")...)...)).Stdout
	_, jsonText, _ := strings.Cut(ctxOut, "--- context (JSON) ---\n")
	var analyzerContext map[string]any
	if err := jsonDecode([]byte(jsonText), &analyzerContext); err != nil {
		t.Fatalf("context is not JSON: %v\n%s", err, ctxOut)
	}
	if analyzerContext["mode"] != "tier-fix" || len(model.List(analyzerContext["created_tests"])) != 2 ||
		!strings.Contains(fmt.Sprint(analyzerContext["findings"]), "measured_s") {
		t.Errorf("analyzer context in tier-fix: mode %v, created_tests %v, findings %.200v", analyzerContext["mode"],
			analyzerContext["created_tests"], analyzerContext["findings"])
	}

	// the analyzer may only name tests this run created
	list := toyrepo.ListReady(map[string]any{"text": "speed up", "kind": "behavior", "source": "main.go", "needed": "", "criteria": []any{}, "tier": "unit"})
	if res := f.Call("analyzer", "test_list_ready", list); res.Code == 0 || f.LastError() != "tier-fix-scope" {
		t.Fatalf("an item that names no created test was accepted (%q):\n%s", f.LastError(), res.Out())
	}
	list = toyrepo.ListReady(map[string]any{"text": "stop the sleeps", "kind": "behavior", "source": "a_test.go and b_test.go sleep", "needed": "", "criteria": []any{}, "tier": "unit"})
	must(t, f.Call("analyzer", "test_list_ready", list))

	// red edits the tests it created: no failing test, the proof is the unit tier inside its limit
	fastA, _ := sleepingTest("A", "B", 0)
	fastB, _ := sleepingTest("B", "A", 0)
	f.Write("a_test.go", fastA)
	f.Write("b_test.go", fastB)
	res = must(t, f.Call("red", "red_test_ready", toyrepo.RedArgs("T3", "a_test.go", "TestFA", 1)))
	if got := f.TDD()["step"]; got != "final" {
		t.Fatalf("after the repair the loop is at %v, want final:\n%s", got, res.Out())
	}
	must(t, f.T12(append([]string{"tdd-step"}, f.Flags()...)...))
	if got := f.Run()["phase"]; got != "qc" {
		t.Errorf("phase %v, want qc", got)
	}
	verified := must(t, f.T12(append([]string{"verify"}, f.Flags()...)...))
	if strings.Contains(verified.Stdout, "FAIL") {
		t.Errorf("verify:\n%s", verified.Stdout)
	}
}
