package unit

import (
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// Support for the serial TDD engine tests (prefix eng). The Python tests ran real git and real
// `python3 -m unittest`; here the tests are a function of the files at the commit: a tiny
// interpreter that knows `add(a, b)` in app.py and the few assertion shapes the tests use.

const (
	engApp     = "def add(a, b):\n    return 0\n"
	engOldTest = "import unittest\n\n\nclass Old(unittest.TestCase):\n" +
		"    def test_old(self):\n        self.assertTrue(True)\n"
	engAddTest = "import unittest\n\nfrom app import add\n\n\nclass AddTest(unittest.TestCase):\n" +
		"    def test_add(self):\n        self.assertEqual(add(1, 2), 3)\n"
	engUnitTiers = `{"unit":{"command":["python3","-m","unittest","discover","-s","tests","-t",".","-q"],"globs":["tests/**"]}}`
)

var (
	engClassRe   = regexp.MustCompile(`^class (\w+)`)
	engDefRe     = regexp.MustCompile(`^\s+def (test_\w+)\(self\)`)
	engAddAssert = regexp.MustCompile(`assertEqual\(add\((-?\d+), (-?\d+)\), (-?\d+)\)`)
	engEqAssert  = regexp.MustCompile(`assertEqual\((-?\d+), (-?\d+)\)`)
)

// engAdd is add(a, b) as app.py defines it: `return a + b`, `return a - b` or `return <number>`.
func engAdd(app string, a, b int) int {
	for line := range strings.SplitSeq(app, "\n") {
		body, ok := strings.CutPrefix(line, "    return ")
		if !ok {
			continue
		}
		switch body {
		case "a + b":
			return a + b
		case "a - b":
			return a - b
		}
		if n, err := strconv.Atoi(body); err == nil {
			return n
		}
	}
	return 0
}

// engPython runs every tests/**/test_*.py under prefix as `python3 -m unittest` would report it.
func engPython(prefix string) func(files map[string]string) tdd.Outcome {
	return func(files map[string]string) tdd.Outcome {
		paths := make([]string, 0, len(files))
		for p := range files {
			paths = append(paths, p)
		}
		slices.Sort(paths)
		var blocks []string
		ran, failures, errors := 0, 0, 0
		for _, path := range paths {
			base := path[strings.LastIndex(path, "/")+1:]
			if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, ".py") || !strings.HasPrefix(base, "test_") {
				continue
			}
			module := strings.ReplaceAll(strings.TrimSuffix(path, ".py"), "/", ".")
			class, test := "", ""
			for n, line := range strings.Split(files[path], "\n") {
				if m := engClassRe.FindStringSubmatch(line); m != nil {
					class = m[1]
				}
				if m := engDefRe.FindStringSubmatch(line); m != nil {
					test = m[1]
					ran++
				}
				kind, message := "", ""
				trimmed := strings.TrimSpace(line)
				switch m := engAddAssert.FindStringSubmatch(line); {
				case m != nil:
					a, _ := strconv.Atoi(m[1])
					b, _ := strconv.Atoi(m[2])
					want, _ := strconv.Atoi(m[3])
					if got := engAdd(files["app.py"], a, b); got != want {
						kind, message = "FAIL", fmt.Sprintf("AssertionError: %d != %d", got, want)
					}
				case engEqAssert.MatchString(line):
					m := engEqAssert.FindStringSubmatch(line)
					if m[1] != m[2] {
						kind, message = "FAIL", fmt.Sprintf("AssertionError: %s != %s", m[1], m[2])
					}
				case strings.HasPrefix(trimmed, "raise ValueError("):
					kind, message = "ERROR", "ValueError: x"
				case trimmed == "self.fail()":
					kind, message = "FAIL", "AssertionError: None"
				}
				if kind == "" {
					continue
				}
				if kind == "FAIL" {
					failures++
				} else {
					errors++
				}
				blocks = append(blocks, fmt.Sprintf("%s: %s (%s.%s.%s)\n%s\nTraceback (most recent call last):\n"+
					"  File \"/w/%s\", line %d, in %s\n    %s\n%s\n", kind, test, module, class, test,
					strings.Repeat("-", 70), path, n+1, test, trimmed, message))
			}
		}
		if failures+errors == 0 {
			return passing()
		}
		var counts []string
		if failures > 0 {
			counts = append(counts, fmt.Sprintf("failures=%d", failures))
		}
		if errors > 0 {
			counts = append(counts, fmt.Sprintf("errors=%d", errors))
		}
		out := strings.Join(blocks, "\n") + fmt.Sprintf("\nRan %d tests in 0.001s\nFAILED (%s)\n", ran, strings.Join(counts, ", "))
		return failing(out)
	}
}

// engByTier runs the Python test files of each tier's directory under that tier's command.
func engByTier(dirs map[string]string) testsFn {
	runs := map[string]func(map[string]string) tdd.Outcome{}
	for tier, dir := range dirs {
		runs[tier] = engPython(dir)
	}
	return func(files map[string]string, tier string, argv []string) tdd.Outcome {
		if run, ok := runs[tier]; ok {
			return run(files)
		}
		return passing()
	}
}

// engCase is a serial engine over a world, set up the way the Python EngineCase was.
type engCase struct {
	t    *testing.T
	w    *world
	run  model.Run
	tdd  map[string]any
	eng  tdd.Engine
	host *fakeEngineHost
	// failTests makes every tier run fail, as the Python `force_exit` did.
	failTests bool
	// override, when set and true for a tier, replaces what that tier's run observes.
	override func(tier string) (tdd.Outcome, bool)
}

// engOpts changes the default case: files, tiers, the merged task keys, the test runner.
type engOpts struct {
	files map[string]string
	tiers string
	over  map[string]any
	tests testsFn
	lint  testsFn
}

func newEng(t *testing.T, opts engOpts) *engCase {
	t.Helper()
	if opts.files == nil {
		opts.files = map[string]string{"app.py": engApp, "tests/__init__.py": "", "tests/test_old.py": engOldTest}
	}
	if opts.tiers == "" {
		opts.tiers = engUnitTiers
	}
	over := map[string]any{"failure_count_pattern": `FAILED \(failures=(\d+)\)`}
	maps.Copy(over, opts.over)
	w := newWorld(opts.files)
	run := engineRun(t, w, opts.tiers, over)
	c := &engCase{t: t, w: w, run: run, tdd: model.Obj(run["tdd"])}
	tests := opts.tests
	if tests == nil {
		python := engPython("tests/")
		tests = func(files map[string]string, tier string, argv []string) tdd.Outcome { return python(files) }
	}
	c.eng, c.host = engineOver(w, run, func(files map[string]string, tier string, argv []string) tdd.Outcome {
		if c.override != nil {
			if out, ok := c.override(tier); ok {
				return out
			}
		}
		if c.failTests {
			return failing("forced failure\n")
		}
		return tests(files, tier, argv)
	})
	c.host.lint = opts.lint
	return c
}

func engItem(text string, criteria ...int) map[string]any {
	cs := make([]any, len(criteria))
	for i, c := range criteria {
		cs[i] = c
	}
	return map[string]any{"text": text, "kind": "behavior", "tier": "unit", "source": "criterion", "needed": "add()", "criteria": cs}
}

func engItemIn(tier, text string, criteria ...int) map[string]any {
	item := engItem(text, criteria...)
	item["tier"] = tier
	return item
}

func engList(items ...map[string]any) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

func (c *engCase) analyzeArgs(items ...map[string]any) map[string]any {
	if len(items) == 0 {
		items = []map[string]any{engItem("adds two numbers", 0, 1)}
	}
	return map[string]any{"items": engList(items...), "gaps": []any{}, "directives": []any{}}
}

func (c *engCase) analyze(items ...map[string]any) (string, error) {
	return c.eng.Analyze(c.analyzeArgs(items...))
}

func (c *engCase) mustAnalyze(items ...map[string]any) {
	c.t.Helper()
	if _, err := c.analyze(items...); err != nil {
		c.t.Fatalf("analyze: %v", err)
	}
}

func (c *engCase) redArgs(itemID string, extra map[string]any) map[string]any {
	args := map[string]any{"item_id": itemID, "test_file": "tests/test_add.py", "test_name": "test_add",
		"last_assertion_line": 8, "defeats": "return 0", "add_items": []any{}}
	maps.Copy(args, extra)
	return args
}

// red writes tests/test_add.py (text) as the red role would and calls red on T1.
func (c *engCase) red(text string, extra map[string]any) (string, error) {
	c.w.write("tests/test_add.py", text)
	return c.eng.Red(c.redArgs("T1", extra))
}

func (c *engCase) mustRed(text string, extra map[string]any) {
	c.t.Helper()
	if _, err := c.red(text, extra); err != nil {
		c.t.Fatalf("red: %v", err)
	}
}

func (c *engCase) toGreen() {
	c.t.Helper()
	c.mustAnalyze()
	c.mustRed(engAddTest, nil)
}

func engAppWith(body string) string { return "def add(a, b):\n    return " + body + "\n" }

func (c *engCase) greenPatch(body string) string {
	return patchOf(map[string]string{"app.py": engAppWith(body)})
}

func (c *engCase) mustGreen(body string) string {
	c.t.Helper()
	msg, err := c.eng.Green(c.greenPatch(body))
	if err != nil {
		c.t.Fatalf("green: %v", err)
	}
	return msg
}

func (c *engCase) toRefactor() {
	c.t.Helper()
	c.toGreen()
	c.mustGreen("a + b")
}

// wantRefused checks err is a refusal of the engine and last_error names the check.
func (c *engCase) wantRefused(err error, check string) {
	c.t.Helper()
	if err == nil {
		c.t.Fatalf("no refusal, want check %s (step %v)", check, c.tdd["step"])
	}
	if !strings.HasPrefix(err.Error(), "refusing ") {
		c.t.Fatalf("error %q is not a refusal", err)
	}
	if got := model.Str(model.Obj(c.tdd["last_error"])["check"]); got != check {
		c.t.Fatalf("last_error.check = %q, want %q (error: %v)", got, check, err)
	}
}

func (c *engCase) attempts(step string) int { return model.Int(model.Obj(c.tdd["attempts"])[step]) }

func (c *engCase) head() string {
	c.t.Helper()
	head, _ := c.w.Head()
	return head
}

func (c *engCase) clean() bool {
	clean, _ := c.w.IsClean()
	return clean
}

func (c *engCase) step() string { return model.Str(c.tdd["step"]) }

func (c *engCase) item(i int) map[string]any { return model.Obj(model.List(c.tdd["items"])[i]) }

func (c *engCase) lastEscalation() map[string]any {
	list := model.List(c.run["escalations"])
	if len(list) == 0 {
		c.t.Fatal("the run has no escalation")
	}
	return model.Obj(list[len(list)-1])
}

func (c *engCase) lastRun() hostRun { return c.host.runs[len(c.host.runs)-1] }

// tierArgv is the command of a tier as the tdd record holds it.
func (c *engCase) tierArgv(tier string) []string {
	return model.StringList(model.Obj(model.Obj(c.tdd["tiers"])[tier])["command"])
}

func (c *engCase) tail() string {
	return strings.Join(model.StringList(model.Obj(c.tdd["last_error"])["tail"]), "\n")
}

func (c *engCase) message() string { return model.Str(model.Obj(c.tdd["last_error"])["message"]) }

func engHasEvent(events []string, name string) bool {
	return slices.Contains(events, name)
}

func engEqual(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

func engContains(t *testing.T, what, text, part string) {
	t.Helper()
	if !strings.Contains(text, part) {
		t.Errorf("%s = %q, want it to contain %q", what, text, part)
	}
}

func engNotContains(t *testing.T, what, text, part string) {
	t.Helper()
	if strings.Contains(text, part) {
		t.Errorf("%s = %q, want it not to contain %q", what, text, part)
	}
}
