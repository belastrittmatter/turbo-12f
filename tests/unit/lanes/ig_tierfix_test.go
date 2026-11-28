package lanes

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanesim"
)

// The unit tier repair (plan change 2): the analyzer in tier-fix mode, red that edits the tests
// this run created, and the way out.

// igTierFixSim is the pair of units where the merge of U2 (after U1) left the unit tier slow: the
// run is at the analyzer in tier-fix mode, it resumes at `final`, and the tests this run created
// are tests/test_a.py and tests/test_b.py. The unit tier is fast again from here on; sw is the
// switch for a test that wants a slow snapshot.
func igTierFixSim(t *testing.T, mutate ...func(*lanesim.Options)) (*lanesim.Sim, *igSwitch) {
	t.Helper()
	sw := &igSwitch{output: igSlowOutput}
	sim := igOverflowSim(t, sw, mutate...)
	igIntegrate(t, sim, "U1")
	msg, err := igSlowMerge(sim, sw, "U2")
	igMust(t, msg, err)
	igEq(t, "mode", sim.TDD()["mode"], tdd.TierFixMode)
	return sim, sw
}

// igFixItem is a list item of the unit tier repair that names source.
func igFixItem(source string) map[string]any {
	return map[string]any{"text": "speed up a created test", "kind": "behavior", "tier": "unit", "source": source,
		"needed": "the unit tier is over its limit", "criteria": []any{}}
}

func igFixList(sim *lanesim.Sim, units []any, items ...any) (string, error) {
	return sim.Engine("").Analyze(map[string]any{"units": units, "items": items, "gaps": []any{}, "directives": []any{}})
}

// igFixReady is the sim with an accepted list of one item; it returns the item's id.
func igFixReady(t *testing.T, sim *lanesim.Sim, items ...any) string {
	t.Helper()
	if items == nil {
		items = []any{igFixItem("tests/test_b.py takes 7.8s")}
	}
	msg, err := igFixList(sim, nil, items...)
	igMust(t, msg, err)
	return igLastItem(sim)
}

func igLastItem(sim *lanesim.Sim) string {
	items := model.List(sim.TDD()["items"])
	return str(model.Obj(items[len(items)-1])["id"])
}

func igFixRed(sim *lanesim.Sim, itemID, testFile string, add ...any) (string, error) {
	if add == nil {
		add = []any{}
	}
	return sim.Engine("").Red(map[string]any{"item_id": itemID, "test_file": testFile, "test_name": "test_b",
		"last_assertion_line": 0, "defeats": "a slow test", "add_items": add})
}

func TestTheAnalyzerInTierFixRefusesWhatIsNotAnEditOfCreatedTests(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, check, message string
		units                []any
		items                []any
	}{
		{"units", "tier-fix-units", "does not fan out", []any{unitSpec("U8", "a")}, []any{igFixItem("tests/test_b.py")}},
		{"an empty list", "test-list", "items is empty", nil, nil},
		{"a source that is a criterion", "tier-fix-scope", "item 1 must name in its source a test file this run created", nil,
			[]any{igFixItem("criterion 2")}},
		{"a source that is a test of the base", "tier-fix-scope", "(created: tests/test_a.py, tests/test_b.py)", nil,
			[]any{igFixItem("tests/test_old.py is slow")}},
		{"a second item with a foreign source", "tier-fix-scope", "item 2 must name", nil,
			[]any{igFixItem("tests/test_a.py"), igFixItem("tests/test_old.py")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sim, _ := igTierFixSim(t)
			before := len(model.List(sim.TDD()["items"]))
			_, err := igFixList(sim, tc.units, tc.items...)
			igRefused(t, err, "refusing analyzer", tc.message)
			record := sim.TDD()
			igEq(t, "check", igCheck(record), tc.check)
			igEq(t, "attempts", model.Obj(record["attempts"])["analyzer"], 1)
			igEq(t, "step", record["step"], "analyzer")
			igEq(t, "mode", record["mode"], tdd.TierFixMode)
			igEq(t, "items", len(model.List(record["items"])), before)
			igEq(t, "refusal event", sim.Detail("tdd-list-failed")["check"], tc.check)
		})
	}
}

func TestTheAnalyzerInTierFixAcceptsItemsThatNameACreatedTest(t *testing.T) {
	t.Parallel()
	sim, _ := igTierFixSim(t)
	// the unit tier takes 12 s now: a list of unit items would be refused for the time they add
	if problem := tdd.SuiteBudgetProblem(tdd.SuiteSeconds(sim.Run), 1); problem == "" {
		t.Fatal("the unit tier is not over its limit")
	}
	msg, err := igFixList(sim, nil, igFixItem("tests/test_b.py takes 7.8s"), igFixItem("also tests/test_a.py"))
	igMust(t, msg, err)
	if !strings.Contains(msg, "test list ready: 2 items") {
		t.Fatalf("message %q", msg)
	}
	record := sim.TDD()
	igEq(t, "step", record["step"], "red")
	igEq(t, "mode", record["mode"], tdd.TierFixMode)
	igEq(t, "resume step", record["resume_step"], "final")
	var todo []string
	for _, i := range model.List(record["items"]) {
		if item := model.Obj(i); item["status"] == "todo" {
			todo = append(todo, str(item["id"]))
		}
	}
	igEq(t, "unchecked items", todo, "[T3 T4]")
	igEq(t, "list event mode", sim.Detail("tdd-list")["mode"], tdd.TierFixMode)
	igEq(t, "phase", sim.Run["phase"], "tdd")
}

// speedUp, remove and move are the edits a unit tier repair may make.
func igSpeedUp(sim *lanesim.Sim) {
	sim.Main.Write("tests/test_b.py", moduleTest("b")+"# a faster test\n")
}
func igRemove(sim *lanesim.Sim) { sim.Main.Remove("tests/test_b.py") }
func igMove(sim *lanesim.Sim) {
	sim.Main.Remove("tests/test_b.py")
	sim.Main.Write("tests/test_b_fast.py", moduleTest("b"))
}

func TestRedInTierFixAcceptsAnEditOfACreatedTestThatKeepsTheUnitTierFast(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		edit    func(*lanesim.Sim)
		created string
		locked  []string
	}{
		{"a test sped up", igSpeedUp, "[tests/test_a.py tests/test_b.py]",
			[]string{"tests/__init__.py", "tests/test_a.py", "tests/test_b.py", "tests/test_old.py"}},
		{"a test deleted", igRemove, "[tests/test_a.py]",
			[]string{"tests/__init__.py", "tests/test_a.py", "tests/test_old.py"}},
		{"a test moved", igMove, "[tests/test_a.py tests/test_b_fast.py]",
			[]string{"tests/__init__.py", "tests/test_a.py", "tests/test_b_fast.py", "tests/test_old.py"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sim, _ := igTierFixSim(t)
			id := igFixReady(t, sim)
			record := sim.TDD()
			cycle, ops := model.Int(record["cycle"]), model.Int(model.Obj(sim.Run["budgets"])["ops_used"])
			tc.edit(sim)

			msg, err := igFixRed(sim, id, "tests/test_b.py")
			igMust(t, msg, err)
			snapshot := igHead(sim)
			if !strings.Contains(msg, "tier-fix verified for "+id) || !strings.Contains(msg, "next step final") {
				t.Fatalf("message %q", msg)
			}
			igEq(t, "snapshot", record["last_good_commit"], snapshot)
			igEq(t, "red commit", record["red_commit"], snapshot)
			igEq(t, "step", record["step"], "final")
			igEq(t, "mode", record["mode"], "initial")
			igEq(t, "resume step", record["resume_step"], nil)
			igEq(t, "resume mode", record["resume_mode"], nil)
			igEq(t, "phase", sim.Run["phase"], "tdd")
			igEq(t, "created tests", record["created_tests"], tc.created)
			var locked []string
			for p := range model.Obj(record["locked"]) {
				locked = append(locked, p)
			}
			igEq(t, "locked tests", sortedCopy(locked), tc.locked)
			for p, blob := range model.Obj(record["locked"]) {
				if blob != lanesim.Blob(sim.Main.FilesAt(snapshot)[p]) {
					t.Fatalf("%s is locked as %v, not as the snapshot has it", p, blob)
				}
			}
			igEq(t, "cycle", record["cycle"], cycle+1)
			igEq(t, "operations", model.Obj(sim.Run["budgets"])["ops_used"], ops+1)
			igEq(t, "green attempts", model.Obj(record["attempts"])["red"], 0)
			igEq(t, "last error", record["last_error"], nil)

			history := model.List(record["history"])
			entry := model.Obj(history[len(history)-1])
			igEq(t, "history kind", entry["kind"], "tier-fix")
			igEq(t, "history item", entry["item_id"], id)
			igEq(t, "history open", entry["open"], false)
			igEq(t, "history proof", entry["tier_fix"] != nil, true)
			igEq(t, "history commit", model.Obj(entry["commits"])["red"], snapshot)
			igEq(t, "history red", entry["red"], nil)
			var done string
			for _, i := range model.List(record["items"]) {
				if item := model.Obj(i); item["id"] == id {
					done = str(item["status"]) + " " + str(item["test_file"])
				}
			}
			igEq(t, "item", done, "done tests/test_b.py")
			detail := sim.Detail("tdd-tier-fix")
			igEq(t, "event commit", detail["commit"], snapshot)
			igEq(t, "event item", detail["item"], id)
			igEq(t, "event next", detail["next"], "final")
			last := sim.Runs[len(sim.Runs)-1]
			igEq(t, "unit tier run", last.Tier+" "+last.Commit, "unit "+snapshot)
		})
	}
}

func sortedCopy(in []string) []string {
	out := append([]string{}, in...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func TestRedInTierFixRefusesAnEditThatIsNotAnEditOfCreatedTests(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, check, message string
		edit                 func(*lanesim.Sim, *igSwitch)
		item                 string // "" for the item the list made
		add                  []any
	}{
		{"a production file changed", "tier-fix-scope", "changes outside them: a.py", func(s *lanesim.Sim, _ *igSwitch) {
			igSpeedUp(s)
			s.Main.Write("a.py", moduleSource("a", 5))
		}, "", nil},
		{"a test of the base edited", "red-existing-test", "read-only to it: tests/test_old.py", func(s *lanesim.Sim, _ *igSwitch) {
			igSpeedUp(s)
			s.Main.Write("tests/test_old.py", "import unittest\n")
		}, "", nil},
		{"nothing changed", "red-test-file", "no test file this run created changed", func(*lanesim.Sim, *igSwitch) {}, "", nil},
		{"a new test file alone", "red-test-file", "no test file this run created changed", func(s *lanesim.Sim, _ *igSwitch) {
			s.Main.Write("tests/test_extra.py", moduleTest("b"))
		}, "", nil},
		{"items added", "red-item", "adds no items", func(s *lanesim.Sim, _ *igSwitch) { igSpeedUp(s) }, "", []any{igFixItem("tests/test_b.py")}},
		{"an item that is not unchecked", "red-item", "is not an unchecked item (unchecked: ", func(s *lanesim.Sim, _ *igSwitch) { igSpeedUp(s) }, "U1-T1", nil},
		{"a slow snapshot", "red-slow", "ran past its limit of 10s", func(s *lanesim.Sim, sw *igSwitch) {
			igSpeedUp(s)
			sw.on = true
		}, "", nil},
		{"a failing snapshot", "tests", "tests failed on the snapshot", func(s *lanesim.Sim, _ *igSwitch) {
			s.Main.Write("tests/test_b.py", moduleTest("b")+"# BROKEN\n")
		}, "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sim, sw := igTierFixSim(t)
			id := igFixReady(t, sim)
			record := sim.TDD()
			head, cycle := igHead(sim), record["cycle"]
			tc.edit(sim, sw)
			if tc.item != "" {
				id = tc.item
			}
			_, err := igFixRed(sim, id, "tests/test_b.py", tc.add...)
			igRefused(t, err, "refusing red", tc.message)
			igEq(t, "check", igCheck(record), tc.check)
			igEq(t, "red attempts", model.Obj(record["attempts"])["red"], 1)
			igEq(t, "step", record["step"], "red")
			igEq(t, "mode", record["mode"], tdd.TierFixMode)
			igEq(t, "resume step", record["resume_step"], "final")
			igEq(t, "integration branch head", igHead(sim), head)
			igEq(t, "last good commit", record["last_good_commit"], head)
			igEq(t, "cycle", record["cycle"], cycle)
			igEq(t, "refusal event", sim.Detail("red-failed")["check"], tc.check)
			for _, i := range model.List(record["items"]) {
				if item := model.Obj(i); item["id"] == igLastItem(sim) && item["status"] != "todo" {
					t.Fatalf("item %v is %v after a refusal", item["id"], item["status"])
				}
			}
		})
	}
}

func TestRedInTierFixRunsTheTierOfTheItemToo(t *testing.T) {
	t.Parallel()
	tiers := `{"unit": {"command": ["test"], "globs": ["tests/**"]}, "e2e": {"command": ["itest"], "globs": ["itests/**"]}}`
	move := func(sim *lanesim.Sim, text string) {
		sim.Main.Remove("tests/test_b.py")
		sim.Main.Write("itests/test_b.py", text)
	}
	item := igFixItem("tests/test_b.py needs a process")
	item["tier"] = "e2e"

	t.Run("accepted when both tiers pass", func(t *testing.T) {
		t.Parallel()
		sim, _ := igTierFixSim(t, func(o *lanesim.Options) { o.Tiers = tiers })
		id := igFixReady(t, sim, item)
		move(sim, moduleTest("b"))
		msg, err := igFixRed(sim, id, "itests/test_b.py")
		igMust(t, msg, err)
		snapshot := igHead(sim)
		var ran []string
		for _, r := range sim.Runs {
			if r.Commit == snapshot {
				ran = append(ran, r.Tier)
			}
		}
		igEq(t, "tiers run on the snapshot", ran, "[unit e2e]")
		igEq(t, "created tests", sim.TDD()["created_tests"], "[itests/test_b.py tests/test_a.py]")
		igEq(t, "step", sim.TDD()["step"], "final")
	})
	t.Run("refused when its own tier fails", func(t *testing.T) {
		t.Parallel()
		sim, _ := igTierFixSim(t, func(o *lanesim.Options) { o.Tiers = tiers })
		id := igFixReady(t, sim, item)
		move(sim, moduleTest("b")+"# INT_BROKEN\n")
		_, err := igFixRed(sim, id, "itests/test_b.py")
		igRefused(t, err, "refusing red", "tests failed on the snapshot")
		igEq(t, "check", igCheck(sim.TDD()), "tests")
		igEq(t, "step", sim.TDD()["step"], "red")
		igEq(t, "mode", sim.TDD()["mode"], tdd.TierFixMode)
		last := sim.Runs[len(sim.Runs)-1]
		igEq(t, "the last run was of the item's tier", last.Tier, "e2e")
	})
}

func TestTheRepairLeavesTierFixOnlyWhenNoItemIsLeft(t *testing.T) {
	t.Parallel()
	sim, _ := igTierFixSim(t)
	second := igFixReady(t, sim, igFixItem("tests/test_b.py"), igFixItem("tests/test_a.py"))
	first := "T3"
	igSpeedUp(sim)
	msg, err := igFixRed(sim, first, "tests/test_b.py")
	igMust(t, msg, err)
	record := sim.TDD()
	igEq(t, "step", record["step"], "red")
	igEq(t, "mode", record["mode"], tdd.TierFixMode)
	igEq(t, "resume step", record["resume_step"], "final")
	igEq(t, "event next", sim.Detail("tdd-tier-fix")["next"], "red")
	if !strings.Contains(msg, "next step red") {
		t.Fatalf("message %q", msg)
	}

	sim.Main.Write("tests/test_a.py", moduleTest("a")+"# a faster test\n")
	msg, err = igFixRed(sim, second, "tests/test_a.py")
	igMust(t, msg, err)
	igEq(t, "step", record["step"], "final")
	igEq(t, "mode", record["mode"], "initial")
	igEq(t, "resume step", record["resume_step"], nil)
	igEq(t, "tier fixes in the history", len(igKinds(record, "tier-fix")), 2)
	msg, err = igFinal(sim)
	igMust(t, msg, err)
	igEq(t, "phase", sim.Run["phase"], "qc")
}

func igKinds(record map[string]any, kind string) []any {
	var out []any
	for _, h := range model.List(record["history"]) {
		if model.Obj(h)["kind"] == kind {
			out = append(out, h)
		}
	}
	return out
}

func TestTheRunGoesBackToMergingOnceTheUnitTierIsFast(t *testing.T) {
	t.Parallel()
	sw := &igSwitch{output: igSlowOutput}
	sim := igOverflowSim(t, sw)
	msg, err := igSlowMerge(sim, sw, "U1")
	igMust(t, msg, err)
	igEq(t, "resume step", sim.TDD()["resume_step"], "lanes")
	_, err = integrate(sim, "U2")
	igRefused(t, err, "the unit tier repair comes first")

	id := igFixReady(t, sim, igFixItem("tests/test_a.py takes 7.8s"))
	sim.Main.Write("tests/test_a.py", moduleTest("a")+"# a faster test\n")
	msg, err = igFixRed(sim, id, "tests/test_a.py")
	igMust(t, msg, err)
	igEq(t, "step", sim.TDD()["step"], "lanes")
	igEq(t, "mode", sim.TDD()["mode"], "initial")

	igIntegrate(t, sim, "U2")
	igEq(t, "lane table", igRows(sim), "U1:merged U2:merged")
	igEq(t, "step", sim.TDD()["step"], "final")
	igEq(t, "a test of the repair is in the merge", strings.Contains(sim.Main.Read("tests/test_a.py"), "a faster test"), true)
}

func TestNoCheatLeftInTierFixGoesToTheStepTheRunResumesAt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, resume, source string
		prepare              func(t *testing.T) (*lanesim.Sim, *igSwitch)
	}{
		{"final", "final", "tests/test_b.py", func(t *testing.T) (*lanesim.Sim, *igSwitch) { return igTierFixSim(t) }},
		{"lanes", "lanes", "tests/test_a.py", func(t *testing.T) (*lanesim.Sim, *igSwitch) {
			sw := &igSwitch{output: igSlowOutput}
			sim := igOverflowSim(t, sw)
			msg, err := igSlowMerge(sim, sw, "U1")
			igMust(t, msg, err)
			return sim, sw
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sim, _ := tc.prepare(t)
			sim.TDD()["mode"] = tdd.TierFixMode
			sim.TDD()["resume_mode"] = "review-fix"
			id := igFixReady(t, sim, igFixItem(tc.source))
			_, err := sim.Engine("").NoCheatLeft(map[string]any{"reason": "nothing left"})
			igRefused(t, err, "unchecked items remain ("+id+")")
			igEq(t, "step", sim.TDD()["step"], "red")
			igEq(t, "mode", sim.TDD()["mode"], tdd.TierFixMode)

			// the last item is checked off some other way: no cheat is left
			for _, i := range model.List(sim.TDD()["items"]) {
				if item := model.Obj(i); item["id"] == id {
					item["status"] = "done"
				}
			}
			msg, err := sim.Engine("").NoCheatLeft(map[string]any{"reason": "nothing left"})
			igMust(t, msg, err)
			igEq(t, "step", sim.TDD()["step"], tc.resume)
			igEq(t, "mode", sim.TDD()["mode"], "review-fix")
			igEq(t, "resume step", sim.TDD()["resume_step"], nil)
			igEq(t, "resume mode", sim.TDD()["resume_mode"], nil)
			igEq(t, "no cheat", sim.TDD()["no_cheat"], true)
		})
	}
}
