package mutate_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	gapprofile "github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const gapProfTiers = `"tiers": {"unit": {"command": ["go", "test"], "globs": ["tests/unit/**"]}}`

// gapProfRepeat is how often an order-only check reruns: with a random map order
// a missing sort passes one run with probability 1/n, so 40 runs make it certain.
const gapProfRepeat = 40

// gapProfDoc is a version-2 profile document with the given members.
func gapProfDoc(members ...string) string {
	return "{" + strings.Join(append([]string{`"version": 3`}, members...), ",") + "}"
}

func gapProfParse(t *testing.T, doc string) gapprofile.Profile {
	t.Helper()
	p, err := gapprofile.Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse(%s): %v", doc, err)
	}
	return p
}

// gapProfRefused is the message Parse refuses doc with; no refusal fails the test.
func gapProfRefused(t *testing.T, doc string) string {
	t.Helper()
	p, err := gapprofile.Parse([]byte(doc))
	if err == nil {
		t.Fatalf("Parse(%s) accepted it as %+v", doc, p)
	}
	return err.Error()
}

func gapProfExpectRefusal(t *testing.T, doc, want string) {
	t.Helper()
	if got := gapProfRefused(t, doc); got != want {
		t.Errorf("Parse(%s)\n got %q\nwant %q", doc, got, want)
	}
}

func gapProfTask(t *testing.T, text string) map[string]any {
	t.Helper()
	var task map[string]any
	if err := store.Decode([]byte(text), &task); err != nil {
		t.Fatalf("task %s: %v", text, err)
	}
	return task
}

func TestProfileAcceptsTheSmallestTimeoutsAndRefusesZero(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(`"build_timeout_s": 1`, `"qc_timeout_s": 1`))
	if p.BuildTimeoutS != 1 || p.QCTimeoutS != 1 {
		t.Errorf("timeouts = %d, %d; want 1, 1", p.BuildTimeoutS, p.QCTimeoutS)
	}
	const want = ".t12/project.json: build_timeout_s and qc_timeout_s must be > 0"
	gapProfExpectRefusal(t, gapProfDoc(`"build_timeout_s": 0`), want)
	gapProfExpectRefusal(t, gapProfDoc(`"qc_timeout_s": 0`), want)
	gapProfExpectRefusal(t, gapProfDoc(`"qc_timeout_s": -1`), want)
}

func TestProfileAcceptsZeroStubLinesButNotNegative(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(`"red_stub_max_lines": 0`))
	if p.RedStubMaxLines != 0 {
		t.Errorf("red_stub_max_lines = %d, want 0", p.RedStubMaxLines)
	}
	gapProfExpectRefusal(t, gapProfDoc(`"red_stub_max_lines": -1`),
		".t12/project.json: red_stub_max_lines must be >= 0")
}

func TestProfileAcceptsABudgetOfOneAndRefusesZero(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"cycle_limit", "attempt_limit"} {
		p := gapProfParse(t, gapProfDoc(fmt.Sprintf("%q: 1", key)))
		if p.Budgets[key] != 1 {
			t.Errorf("%s = %d, want 1", key, p.Budgets[key])
		}
		gapProfExpectRefusal(t, gapProfDoc(fmt.Sprintf("%q: 0", key)),
			fmt.Sprintf(".t12/project.json: %s must be > 0", key))
	}
}

func TestProfileAcceptsOneLaneAndRefusesZero(t *testing.T) {
	t.Parallel()
	if p := gapProfParse(t, gapProfDoc(`"max_lanes": 1`)); p.MaxLanes != 1 {
		t.Errorf("max_lanes = %d, want 1", p.MaxLanes)
	}
	gapProfExpectRefusal(t, gapProfDoc(`"max_lanes": 0`), ".t12/project.json: max_lanes must be > 0")
}

func TestProfileNamesTheFirstBadTierInSortedOrder(t *testing.T) {
	t.Parallel()
	tier := `{"command": ["x"], "globs": ["a"]}`
	doc := gapProfDoc(`"tiers": {"unit": ` + tier + `, "ff": ` + tier + `, "ee": ` + tier +
		`, "dd": ` + tier + `, "cc": ` + tier + `, "bb": ` + tier + `, "aa": ` + tier + `}`)
	for range gapProfRepeat {
		gapProfExpectRefusal(t, doc, `.t12/project.json: tiers are [unit e2e], not "aa"`)
	}
}

func TestProfileRefusesTheRetiredTierKeys(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"select_command", "map_command"} {
		gapProfExpectRefusal(t, gapProfDoc(`"tiers": {"unit": {"command": ["x"], "globs": ["a"], "`+key+`": ["tia"]}}`),
			".t12/project.json: tiers must be an object of tiers, each with a command and globs")
	}
}

func TestProfileRefusesANullRoleEvenWhenItIsBuiltIn(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"custom", "reviewer-bugs"} {
		gapProfExpectRefusal(t, gapProfDoc(fmt.Sprintf(`"roles": {%q: null}`, name)),
			fmt.Sprintf(`.t12/project.json: role %q must be an object of kind, prompt and skills`, name))
	}
}

func TestParseKeepsStaticNumbersAsWritten(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(`"static": [{"name": "g", "timeout": 12345678901234567890}]`))
	got := p.Static[0]["timeout"]
	n, ok := got.(json.Number)
	if !ok || n.String() != "12345678901234567890" {
		t.Errorf("static timeout is %T %v, want json.Number 12345678901234567890", got, got)
	}
}

func TestApplyKeepsTheProfilesStaticNumbersAsWritten(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(gapProfTiers, `"static": [{"name": "g", "timeout": 12345678901234567890}]`))
	merged, err := gapprofile.Apply(p, gapProfTask(t, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	got := merged["static"].([]any)[0].(map[string]any)["timeout"]
	if n, ok := got.(json.Number); !ok || n.String() != "12345678901234567890" {
		t.Errorf("merged static timeout is %T %v, want json.Number 12345678901234567890", got, got)
	}
}

func TestApplyDefaultsLintAndFailureCountPatternToNull(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(gapProfTiers))
	merged, err := gapprofile.Apply(p, gapProfTask(t, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"lint_command", "failure_count_pattern"} {
		if v, ok := merged[key]; !ok || v != nil {
			t.Errorf("merged[%q] = %v, present %v; want a present null", key, v, ok)
		}
	}
}

func TestApplyListsClashingStaticNamesSorted(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(gapProfTiers, `"static": [{"name": "a"}, {"name": "m"}, {"name": "z"}]`))
	task := gapProfTask(t, `{"static": [{"name": "z"}, {"name": "m"}, {"name": "a"}]}`)
	_, err := gapprofile.Apply(p, task)
	if want := "task static checks ['a', 'm', 'z'] clash with the project profile's static checks"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestApplyNamesTheFirstProtectedRootInSortedOrder(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(gapProfTiers, `"verify_deps": ["d"]`,
		`"protected_paths": ["d/e", "d/d", "d/c", "d/b", "d/a"]`))
	task := gapProfTask(t, `{"verify_deps": ["d"]}`)
	for range gapProfRepeat {
		_, err := gapprofile.Apply(p, task)
		if want := "verify_deps entry 'd' overlaps protected path 'd'"; err == nil || err.Error() != want {
			t.Fatalf("err = %v, want %q", err, want)
		}
	}
}

func TestApplyAcceptsANullListOrStringWhereThatIsAllowedAndNowhereElse(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(gapProfTiers))
	merged, err := gapprofile.Apply(p, gapProfTask(t, `{"lint_command": null, "failure_count_pattern": null}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"lint_command", "failure_count_pattern"} {
		if v, ok := merged[key]; !ok || v != nil {
			t.Errorf("merged[%q] = %v, present %v; want a present null", key, v, ok)
		}
	}
	for task, want := range map[string]string{
		`{"sandbox_adapter": null}`:    "task: sandbox_adapter must be a str",
		`{"sandbox_image": null}`:      "task: sandbox_image must be a str",
		`{"static": null}`:             "task: static must be a list",
		`{"required_reviews": null}`:   "task: required_reviews must be a list",
		`{"lint_command": "make"}`:     "task: lint_command must be a list or null",
		`{"lint_command": []}`:         "task: lint_command must be a non-empty argv of non-empty strings",
		`{"failure_count_pattern": 5}`: "task: failure_count_pattern must be a str or null",
	} {
		_, err := gapprofile.Apply(p, gapProfTask(t, task))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Apply(%s) = %v, want an error containing %q", task, err, want)
		}
	}
}

func TestReprPrintsBooleansAsPythonDid(t *testing.T) {
	t.Parallel()
	for in, want := range map[bool]string{true: "True", false: "False"} {
		if got := gapprofile.Repr(in); got != want {
			t.Errorf("Repr(%v) = %q, want %q", in, got, want)
		}
	}
	if got := gapprofile.Repr([]any{true, false, nil, "s"}); got != "[True, False, None, 's']" {
		t.Errorf("Repr(list) = %q", got)
	}
}

func TestApplyRefusesTiersThatCannotBeEncodedAsJSON(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc())
	merged, err := gapprofile.Apply(p, map[string]any{"tiers": make(chan int)})
	if err == nil {
		t.Errorf("Apply merged a channel as the task's tiers: %v", merged)
	}
}

func TestProfileNamesTheFirstBadRoleInSortedOrder(t *testing.T) {
	t.Parallel()
	doc := `{"version": 3, "roles": {"zeta": {"kind": "nope"}, "mid": {"kind": "nope"}, "alpha": {"kind": "nope"}}}`
	for i := range 40 {
		_, err := gapprofile.Parse([]byte(doc))
		if err == nil || !strings.Contains(err.Error(), `role "alpha"`) {
			t.Fatalf("round %d: got %v, want the error of role alpha", i, err)
		}
	}
}
