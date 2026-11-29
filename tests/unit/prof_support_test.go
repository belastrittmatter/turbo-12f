package unit

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// ---- globs ----

var profGlobTable = []struct {
	glob, path string
	want       bool
}{
	{"tests/**", "tests/test_a.py", true},
	{"tests/**", "tests/sub/test_a.py", true},
	{"tests/**", "tests", false},
	{"tests/**", "src/tests/test_a.py", false},
	{"tests/**", "tests_extra/a.py", false},
	{"**/*.test.ts", "a.test.ts", true},
	{"**/*.test.ts", "web/src/a.test.ts", true},
	{"**/*.test.ts", "a.test.tsx", false},
	{"**/tests/**", "tests/a.py", true},
	{"**/tests/**", "pkg/tests/a/b.py", true},
	{"**/tests/**", "pkg/mytests/a.py", false},
	{"*.py", "a.py", true},
	{"*.py", "pkg/a.py", true},
	{"*.py", "a.pyc", false},
	{"test_?.py", "test_a.py", true},
	{"test_?.py", "test_ab.py", false},
	{"test_[ab].py", "test_a.py", true},
	{"test_[ab].py", "test_c.py", false},
	{"test_[!ab].py", "test_c.py", true},
	{"test_[!ab].py", "test_a.py", false},
	{"a.b+c", "a.b+c", true},
	{"a.b+c", "aXb+c", false},
	{"[", "[", true},
	{"conf(1).ini", "conf(1).ini", true},
	{"docs/**/index.md", "docs/index.md", true},
	{"docs/**/index.md", "docs/a/index.md", true},
	{"src/*/x.py", "src/a/b/x.py", true},
}

func TestProfGlobTable(t *testing.T) {
	t.Parallel()
	for _, c := range profGlobTable {
		if got := globs.Match(c.path, []string{c.glob}); got != c.want {
			t.Errorf("Match(%q, [%q]) = %v, want %v", c.path, c.glob, got, c.want)
		}
	}
}

func TestProfAnyGlobMatches(t *testing.T) {
	t.Parallel()
	if !globs.Match("spec/a.rb", []string{"tests/**", "spec/**"}) {
		t.Error("the second glob must match")
	}
	if globs.Match("lib/a.rb", []string{"tests/**", "spec/**"}) {
		t.Error("neither glob matches lib/a.rb")
	}
}

func TestProfNoGlobsMatchNothing(t *testing.T) {
	t.Parallel()
	if globs.Match("tests/a.py", nil) || globs.Match("tests/a.py", []string{}) {
		t.Error("an empty glob list matches nothing")
	}
}

func TestProfTheRegexIsCompiledAndAnchored(t *testing.T) {
	t.Parallel()
	re, err := globs.Regex("tests/**")
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString("tests/a.py") || re.MatchString("x/tests/a.py") {
		t.Error("the pattern must match the whole path and nothing else")
	}
	exact, err := globs.Regex("a.py")
	if err != nil || exact.MatchString("a.py\n") || exact.MatchString("xa.py") || exact.MatchString("a.pyc") {
		t.Errorf("a literal glob matches only itself: %v", err)
	}
}

func TestProfAGlobThatCannotCompileIsAnErrorAndMatchesNothing(t *testing.T) {
	t.Parallel()
	if _, err := globs.Regex("[z-a]"); err == nil {
		t.Error("a reversed class range must not compile")
	}
	if globs.Match("z", []string{"[z-a]"}) || !globs.Match("a.py", []string{"[z-a]", "*.py"}) {
		t.Error("a broken glob matches nothing and does not stop the next glob")
	}
}

func TestProfAStarAndAQuestionMarkMatchANewlineInAPath(t *testing.T) {
	t.Parallel()
	if !globs.Match("tests/a\nb.py", []string{"tests/*.py"}) || !globs.Match("tests/a\nb.py", []string{"tests/a?b.py"}) {
		t.Error("a path with a newline is still a path the glob covers")
	}
}

// ---- limits ----

// profLimitsHome is a home whose limits document holds content: JSON text when it is a string, else its encoding.
func profLimitsHome(t *testing.T, content any) record.Home {
	t.Helper()
	home := recordtest.New(t)
	switch c := content.(type) {
	case string:
		content = json.RawMessage(c)
	case nil:
		return home
	}
	if _, err := home.DB.PutDoc(context.Background(), limits.Kind, limits.Key, content, db.Any); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestProfNoLimitsFileIsNone(t *testing.T) {
	t.Parallel()
	if c, err := limits.Load(recordtest.New(t)); c != nil || err != nil {
		t.Errorf("Load = %v, %v; want nil, nil", c, err)
	}
}

func TestProfPartialLimitsFillFromTheBuiltins(t *testing.T) {
	t.Parallel()
	c, err := limits.Load(profLimitsHome(t, map[string]any{"op_limit": 40}))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"time_limit_s": 3600, "op_limit": 40, "repair_cap": 3, "cycle_limit": 50, "attempt_limit": 3}
	if !reflect.DeepEqual(c.Values, want) {
		t.Errorf("Values = %v, want %v", c.Values, want)
	}
	if c.MaxLanes != nil {
		t.Errorf("MaxLanes = %d, want none", *c.MaxLanes)
	}
}

func TestProfALimitsFileFromBeforeTheTddBudgetsStillLoads(t *testing.T) {
	t.Parallel()
	c, err := limits.Load(profLimitsHome(t, map[string]any{"time_limit_s": 900, "op_limit": 40, "repair_cap": 2}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Values["cycle_limit"] != 50 || c.Values["attempt_limit"] != 3 || c.Values["time_limit_s"] != 900 || c.Values["repair_cap"] != 2 {
		t.Errorf("Values = %v", c.Values)
	}
}

func TestProfALimitsFileKeepsACalibratedMaxLanes(t *testing.T) {
	t.Parallel()
	c, err := limits.Load(profLimitsHome(t, map[string]any{"max_lanes": 2, "op_limit": 40}))
	if err != nil || c.MaxLanes == nil || *c.MaxLanes != 2 {
		t.Fatalf("Load = %v, %v; want max_lanes 2", c, err)
	}
	if _, ok := c.Values["max_lanes"]; ok {
		t.Error("max_lanes is not a run budget; it must not appear among the budget values")
	}
}

func TestProfTheLimitsMustBePositiveIntegers(t *testing.T) {
	t.Parallel()
	for _, bad := range []map[string]any{
		{"cycle_limit": 0}, {"attempt_limit": -1}, {"cycle_limit": "many"}, {"op_limit": 0}, {"time_limit_s": -5},
		{"repair_cap": nil}, {"op_limit": true}, {"op_limit": 1.5}, {"max_lanes": 0}, {"max_lanes": []any{2}},
	} {
		if c, err := limits.Load(profLimitsHome(t, bad)); err == nil {
			t.Errorf("Load(%v) = %v; want it refused", bad, c)
		}
	}
	if _, err := limits.Load(profLimitsHome(t, map[string]any{"cycle_limit": 0})); err == nil || !strings.Contains(err.Error(), `"cycle_limit" must be > 0`) {
		t.Errorf("the error names the key: %v", err)
	}
	if _, err := limits.Load(profLimitsHome(t, map[string]any{"cycle_limit": "many"})); err == nil || !strings.Contains(err.Error(), `"cycle_limit" is not an integer`) {
		t.Errorf("the error names the key: %v", err)
	}
}

func TestProfAMalformedLimitsFileFailsClosed(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"[]", "3", `"x"`, `{"op_limit": 0}`} {
		if c, err := limits.Load(profLimitsHome(t, text)); err == nil {
			t.Errorf("Load(%q) = %v; a limits file that cannot be trusted must fail, not fall back", text, c)
		}
	}
	if _, err := limits.Load(profLimitsHome(t, "[]")); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Errorf("the error says the document is unreadable: %v", err)
	}
}

func TestProfTheBuiltinLimitsAreTheDocumentedDefaults(t *testing.T) {
	t.Parallel()
	want := map[string]int{"time_limit_s": 3600, "op_limit": 300, "repair_cap": 3, "cycle_limit": 50, "attempt_limit": 3}
	if !reflect.DeepEqual(limits.Builtin, want) {
		t.Errorf("Builtin = %v", limits.Builtin)
	}
	if len(limits.Keys) != len(want) {
		t.Errorf("Keys = %v", limits.Keys)
	}
	for _, key := range limits.Keys {
		if _, ok := want[key]; !ok {
			t.Errorf("key %q has no built-in", key)
		}
	}
}

// ---- evidence.WriteObservation ----

func TestProfAnObservationIsStoredAsReadableTextWithItsNumbersInTheRef(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	obs := runner.Observation{Argv: []string{"go", "test", "./..."}, ExitCode: 1, TimedOut: false, DurationS: 0.25,
		Stdout: "out\n", Stderr: "err\n", Sandbox: "landlock"}
	ref, err := evidence.WriteObservation(home, "demo-1", "unit-1.txt", obs, []string{".venv", "node_modules"})
	if err != nil {
		t.Fatal(err)
	}
	text, err := evidence.Read(home, "demo-1", ref)
	if err != nil {
		t.Fatal(err)
	}
	want := "$ go test ./...\nexit=1 timed_out=False duration_s=0.25 sandbox=landlock deps=.venv,node_modules\n" +
		"--- stdout ---\nout\n--- stderr ---\nerr\n"
	if string(text) != want {
		t.Errorf("evidence text = %q\nwant %q", text, want)
	}
	if err := evidence.VerifyRef(home, "demo-1", ref); err != nil {
		t.Errorf("the ref must verify: %v", err)
	}
	if ref["name"] != "unit-1.txt" || ref["provenance"] != evidence.Provenance || ref["bytes"] != len(want) || ref["sha256"] != store.SHA256([]byte(want)) {
		t.Errorf("ref = %v", ref)
	}
	summary, ok := ref["observation"].(map[string]any)
	if !ok {
		t.Fatalf("ref has no observation summary: %v", ref)
	}
	wantSummary := map[string]any{"argv": []string{"go", "test", "./..."}, "exit_code": 1, "timed_out": false,
		"duration_s": 0.25, "sandbox": "landlock", "deps": []string{".venv", "node_modules"}}
	if !reflect.DeepEqual(summary, wantSummary) {
		t.Errorf("summary = %v\nwant %v", summary, wantSummary)
	}
}

func TestProfAnObservationNamesATimeoutAndTheToolchain(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	obs := runner.Observation{Argv: []string{"sleep", "9"}, ExitCode: -9, TimedOut: true, DurationS: 0.5, Sandbox: "none",
		ToolchainDirs: []string{"/usr/local/go", "/opt/node"}}
	ref, err := evidence.WriteObservation(home, "demo-1", "slow.txt", obs, nil)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := evidence.Read(home, "demo-1", ref)
	want := "$ sleep 9\nexit=-9 timed_out=True duration_s=0.5 sandbox=none deps= toolchain=/usr/local/go,/opt/node\n" +
		"--- stdout ---\n--- stderr ---\n"
	if string(text) != want {
		t.Errorf("evidence text = %q\nwant %q", text, want)
	}
	summary := ref["observation"].(map[string]any)
	if !reflect.DeepEqual(summary["toolchain_dirs"], []string{"/usr/local/go", "/opt/node"}) || summary["timed_out"] != true || summary["exit_code"] != -9 {
		t.Errorf("summary = %v", summary)
	}
	if deps, ok := summary["deps"].([]string); !ok || deps == nil || len(deps) != 0 {
		t.Errorf("deps = %#v, want an empty list (not null) when there are none", summary["deps"])
	}
	plain, err := evidence.WriteObservation(home, "demo-1", "plain.txt", runner.Observation{Argv: []string{"true"}, Sandbox: "none"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := plain["observation"].(map[string]any)["toolchain_dirs"]; ok {
		t.Error("no toolchain, no toolchain_dirs key")
	}
	body, _ := evidence.Read(home, "demo-1", plain)
	if strings.Contains(string(body), "toolchain=") {
		t.Errorf("no toolchain, no toolchain= in the text: %q", body)
	}
}
