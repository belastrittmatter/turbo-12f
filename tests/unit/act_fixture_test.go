package unit

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// The greet() task of the Python CliCase, run through `cli.Main` over fakes: a fake git (prepare),
// an in-memory worktree (`world`), and a tier runner that answers from the files of the commit
// it was asked to run, the way a Python unittest run would.

const (
	actApp1     = "def greet(name=\"world\"):\n    return \"Hello!\"\n"
	actApp2     = "def greet(name=\"world\"):\n    return f\"Hello, {name}!\"\n"
	actAppWrong = "def greet(name=\"world\"):\n    return f\"Hello {name}\"\n"
	actTestFile = "import unittest\nfrom app import greet\n\n" +
		"class TestGreet(unittest.TestCase):\n" +
		"    def test_named(self):\n" +
		"        self.assertEqual(greet(\"Ana\"), \"Hello, Ana!\")\n\n" +
		"    def test_default(self):\n" +
		"        self.assertEqual(greet(), \"Hello, world!\")\n\n" +
		"if __name__ == \"__main__\":\n    unittest.main()\n"
	actLastLine   = 9
	actTestPath   = "tests/test_greet.py"
	actNeeded     = "a constant greeting"
	actSummary    = "greet formats the name"
	actCriteria0  = "greet('Ana') returns 'Hello, Ana!'"
	actCriteria1  = "greet() with no argument returns 'Hello, world!'"
	actTaskID     = "demo-1"
	actSuiteDelay = 0.37
)

var actTestCommand = []any{"python3", "-m", "unittest", "discover", "-s", "tests", "-q"}

// actItem is the analyzer's default list item, which covers both criteria.
func actItem() map[string]any {
	return map[string]any{"text": "greet returns a greeting for a name and for no name", "kind": "behavior",
		"tier": "unit", "source": actCriteria0, "needed": actNeeded, "criteria": []any{0, 1}}
}

// actGit is the fake git that remembers which commit the last detached checkout was made of, so
// the tier runner can answer from that commit's files.
type actGit struct {
	*fakeGit
	lastMu sync.Mutex
	last   string
	// tracked are paths every checkout holds, as files the commit tracks.
	tracked []string
}

func (g *actGit) DetachedCheckout(repo, path, commit string) (func(), error) {
	g.lastMu.Lock()
	g.last = commit
	g.lastMu.Unlock()
	remove, err := g.fakeGit.DetachedCheckout(repo, path, commit)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return nil, err
	}
	for _, rel := range g.tracked {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(path, rel)), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(path, rel), []byte("tracked\n"), 0o644); err != nil {
			return nil, err
		}
	}
	return func() {
		remove()
		os.RemoveAll(path)
	}, nil
}

func (g *actGit) lastCommit() string {
	g.lastMu.Lock()
	defer g.lastMu.Unlock()
	return g.last
}

// actTierRun is one tier run the fake runner was asked for.
type actTierRun struct {
	Spec   runner.TierSpec
	Commit string
}

// actTiers runs a tier as a function of the files of the commit under test.
type actTiers struct {
	mu        sync.Mutex
	git       *actGit
	w         *world
	tests     testsFn
	seconds   map[string]float64 // duration by tier, when the outcome sets none
	buildExit int
	runs      []actTierRun
}

func (f *actTiers) RunTier(spec runner.TierSpec) (runner.TierResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	commit := f.git.lastCommit()
	f.runs = append(f.runs, actTierRun{spec, commit})
	var result runner.TierResult
	if len(spec.BuildCommand) > 0 {
		result.Build = &runner.Observation{Argv: spec.BuildCommand, ExitCode: f.buildExit, Stdout: "build output\n", Sandbox: "none"}
		if result.BuildFailed() {
			return result, nil
		}
	}
	out := passing()
	if f.tests != nil {
		out = f.tests(f.w.commits[commit], spec.Tier, spec.Command)
	}
	seconds := out.DurationS
	if seconds == 0 {
		seconds = f.seconds[spec.Tier]
	}
	result.Test = runner.Observation{Argv: spec.Command, ExitCode: out.ExitCode, Stdout: out.Output,
		DurationS: seconds, TimedOut: out.TimedOut, Sandbox: "none"}
	return result, nil
}

func (f *actTiers) ran(tier string) []actTierRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []actTierRun
	for _, r := range f.runs {
		if r.Spec.Tier == tier {
			out = append(out, r)
		}
	}
	return out
}

// actSetup is what a test changes about the default greet() task.
type actSetup struct {
	profile map[string]any
	task    map[string]any
	files   map[string]string
	// gitFiles are files of the product repo's trunk (project prompts and skills), at every commit.
	gitFiles map[string]string
	factory  fs.FS
}

type actEnv struct {
	*prepEnv
	w        *world
	ag       *actGit
	ts       *actTiers
	factory  fs.FS
	lintExit int
	lints    []runner.Spec
	// runFn, when set, answers every command run through Deps.Run (lint, a static check).
	runFn    func(runner.Spec) runner.Observation
	lintMu   sync.Mutex
	n        int
	worktree string
}

// newAct prepares demo-1 on the fake repo and puts the in-memory worktree under it.
func newAct(t *testing.T, s actSetup) *actEnv {
	t.Helper()
	p := newPrep(t)
	over := map[string]any{"tiers": map[string]any{"unit": map[string]any{
		"command": actTestCommand, "globs": []any{"tests/**"}}}}
	maps.Copy(over, s.profile)
	p.setProfile(over)
	p.setTask(map[string]any{"acceptance_criteria": []any{actCriteria0, actCriteria1}, "refactor_skip_max_lines": 0})
	p.setTask(s.task)
	maps.Copy(p.git.files, s.gitFiles)
	p.mustPrepare()
	files := s.files
	if files == nil {
		files = map[string]string{"app.py": actApp1, "tests/__init__.py": ""}
	}
	w := newWorld(files)
	base := strings.Repeat("a", 40)
	w.commits[base] = w.commits[w.head]
	delete(w.commits, w.head)
	w.head, w.base = base, base
	a := &actEnv{prepEnv: p, w: w, factory: s.factory}
	a.ag = &actGit{fakeGit: p.git}
	a.ts = &actTiers{git: a.ag, w: w, tests: pyTests, seconds: map[string]float64{"unit": 0.1, "e2e": 0.5}}
	a.worktree = filepath.Join(p.home, "worktrees", actTaskID)
	p.git.addRepo(a.worktree, "task/"+actTaskID)
	return a
}

func (a *actEnv) live() cli.Deps {
	return cli.Deps{Git: a.ag, Host: a.host, Tiers: a.ts, Factory: a.factory,
		Trees: func(string) tdd.Repo { return a.w },
		Run: func(spec runner.Spec) (runner.Observation, error) {
			a.lintMu.Lock()
			defer a.lintMu.Unlock()
			a.lints = append(a.lints, spec)
			if a.runFn != nil {
				obs := a.runFn(spec)
				obs.Argv, obs.Sandbox = spec.Argv, "none"
				return obs, nil
			}
			return runner.Observation{Argv: spec.Argv, ExitCode: a.lintExit, Stdout: "lint output\n", Sandbox: "none"}, nil
		}}
}

// res is what one t12 command returned.
type res struct {
	code     int
	out, err string
}

func (a *actEnv) t12(args ...string) res {
	code, out, errOut := t12deps(a.live(), args...)
	return res{code, out, errOut}
}

func (a *actEnv) base(cmd string, extra ...string) []string {
	return append([]string{cmd, "--home", a.home, "--task-id", actTaskID}, extra...)
}

// actCall is one `act`: the role, its session, the output text and the flags beyond them.
type actCall struct {
	role, session string
	output        string
	patch         *string
	extra         []string
}

func (a *actEnv) actFile(content string, suffix string) string {
	a.n++
	path := filepath.Join(filepath.Dir(a.taskPath), fmt.Sprintf("act-%d%s", a.n, suffix))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		a.t.Fatal(err)
	}
	return path
}

func (a *actEnv) act(c actCall) res {
	args := a.base("act", "--role", c.role, "--session", c.session, "--input", a.actFile(c.output, ".json"))
	if c.patch != nil {
		args = append(args, "--patch", a.actFile(*c.patch, ".patch"))
	}
	return a.t12(append(args, c.extra...)...)
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// call is a tool call of a role, made in the role's own session.
func (a *actEnv) call(role, tool string, args map[string]any, patch *string) res {
	return a.act(actCall{role: role, session: "sess-" + role, output: toJSON(a.t, map[string]any{"tool": tool, "args": args}), patch: patch})
}

func (r res) ok(t *testing.T) res {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("exit %d, want 0: stdout %q stderr %q", r.code, r.out, r.err)
	}
	return r
}

// refused wants exit 1 with the text on stderr.
func (r res) refused(t *testing.T, want string) res {
	t.Helper()
	if r.code != 1 || !strings.Contains(r.err, want) {
		t.Fatalf("exit %d (stdout %q), stderr %q; want exit 1 naming %q", r.code, r.out, r.err, want)
	}
	return r
}

func (a *actEnv) analyze(items ...map[string]any) res {
	if items == nil {
		items = []map[string]any{actItem()}
	}
	list := make([]any, len(items))
	for i, item := range items {
		list[i] = item
	}
	return a.call("analyzer", "test_list_ready", map[string]any{"items": list, "gaps": []any{}, "directives": []any{}}, nil)
}

// red writes the test file into the worktree, as the red role does, and calls red_test_ready for T1.
func (a *actEnv) red(testFile, text string, line int) res {
	a.w.write(testFile, text)
	return a.call("red", "red_test_ready", map[string]any{"item_id": "T1", "test_file": testFile, "test_name": "test_default",
		"last_assertion_line": line, "defeats": actNeeded, "add_items": []any{}}, nil)
}

func (a *actEnv) redOK() res { return a.red(actTestPath, actTestFile, actLastLine) }

func (a *actEnv) green(files map[string]string) res {
	return a.call("green", "green_ready", map[string]any{"summary": actSummary}, new(patchOf(files)))
}

func (a *actEnv) greenOK() res { return a.green(map[string]string{"app.py": actApp2}) }

func (a *actEnv) refactor(files map[string]string) res {
	patch := ""
	if files != nil {
		patch = patchOf(files)
	}
	return a.call("refactor", "refactor_done", map[string]any{"summary": "nothing to tidy", "changed": files != nil}, &patch)
}

func (a *actEnv) noCheat() res {
	return a.call("red", "no_cheat_left", map[string]any{"reason": "every case is covered"}, nil)
}

func (a *actEnv) tddStep() res { return a.t12(a.base("tdd-step")...) }

// toFinal runs the loop through analyzer, red, green, refactor and no_cheat_left: the run waits for tdd-step.
func (a *actEnv) toFinal() {
	a.t.Helper()
	a.analyze().ok(a.t)
	a.redOK().ok(a.t)
	a.greenOK().ok(a.t)
	a.refactor(nil).ok(a.t)
	a.noCheat().ok(a.t)
}

func (a *actEnv) record() model.Run { return a.run(actTaskID) }

func (a *actEnv) tddRecord() map[string]any { return model.Obj(a.record()["tdd"]) }

func (a *actEnv) step() string { return model.Str(a.tddRecord()["step"]) }

func (a *actEnv) phase() string { return model.Str(a.record()["phase"]) }

func (a *actEnv) lastCheck() string {
	return model.Str(model.Obj(a.tddRecord()["last_error"])["check"])
}

func (a *actEnv) opsUsed() int { return model.Int(model.Obj(a.record()["budgets"])["ops_used"]) }

func (a *actEnv) events() []model.Event {
	a.t.Helper()
	events, err := model.ReadEvents(model.EventsPath(a.home, actTaskID), actTaskID)
	if err != nil {
		a.t.Fatal(err)
	}
	return events
}

func (a *actEnv) eventTypes() []string {
	var out []string
	for _, e := range a.events() {
		out = append(out, model.Str(e["type"]))
	}
	return out
}

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}

// lastEvent is the latest event of a type; the test fails when there is none.
func (a *actEnv) lastEvent(kind string) model.Event {
	a.t.Helper()
	events := a.events()
	for _, event := range slices.Backward(events) {
		if event["type"] == kind {
			return event
		}
	}
	a.t.Fatalf("no %s event in %v", kind, a.eventTypes())
	return nil
}

const contextMarker = "--- context (JSON) ---\n"

// context runs `t12 context` and returns the prompt part and the decoded JSON part.
func (a *actEnv) context(role string) (string, map[string]any) {
	a.t.Helper()
	r := a.t12(a.base("context", "--role", role, "--phase", "review")...).ok(a.t)
	prompt, data, found := strings.Cut(r.out, contextMarker)
	if !found {
		a.t.Fatalf("no %q in the output: %q", contextMarker, r.out)
	}
	var context map[string]any
	if err := json.Unmarshal([]byte(data), &context); err != nil {
		a.t.Fatalf("context JSON: %v\n%s", err, data)
	}
	return prompt, context
}

func toolNames(context map[string]any) []string {
	var names []string
	for _, tool := range context["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	return names
}

// ---- the fake Python test run ----

var (
	assertEqual = regexp.MustCompile(`self\.assertEqual\(greet\((?:"([^"]*)")?\), "([^"]*)"\)`)
	raiseLine   = regexp.MustCompile(`^\s+raise (\w+)\((.*)\)\s*$`)
	defLine     = regexp.MustCompile(`^\s*def (\w+)\(self\)`)
)

// greetOf is what the app.py of the world answers for greet(name), by which version it is.
func greetOf(app string, name string, given bool) string {
	if !given {
		name = "world"
	}
	switch {
	case strings.Contains(app, `f"Hello, {name}!"`):
		return "Hello, " + name + "!"
	case strings.Contains(app, `f"Hello {name}"`):
		return "Hello " + name
	}
	return "Hello!"
}

// pyTests is a unittest run over the files of a commit: each test file is read line by line, an
// assertEqual on greet is judged against app.py, a raise in setUp or a call to a missing function
// is an error, and every failure is printed the way unittest does.
func pyTests(files map[string]string, _ string, _ []string) tdd.Outcome {
	var paths []string
	for p := range files {
		if strings.HasPrefix(p, "tests/") && strings.HasSuffix(p, ".py") {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	var out strings.Builder
	problems := 0
	for _, p := range paths {
		current := "test"
		inSetUp := false
		for number, line := range strings.Split(files[p], "\n") {
			number++
			if m := defLine.FindStringSubmatch(line); m != nil {
				current = m[1]
			}
			inSetUp = strings.Contains(line, "def setUp") || (inSetUp && !strings.Contains(line, "def test"))
			switch {
			case inSetUp && raiseLine.MatchString(line):
				m := raiseLine.FindStringSubmatch(line)
				problems++
				fmt.Fprintf(&out, "ERROR: setUp (%s)\nTraceback (most recent call last):\n  File \"%s\", line %d, in setUp\n    %s\n%s: %s\n\n",
					p, p, number, strings.TrimSpace(line), m[1], m[2])
			case strings.Contains(line, "app.does_not_exist_yet()"):
				problems++
				fmt.Fprintf(&out, "ERROR: %s (%s)\nTraceback (most recent call last):\n  File \"%s\", line %d, in %s\n    %s\n"+
					"AttributeError: module 'app' has no attribute 'does_not_exist_yet'\n\n", current, p, p, number, current, strings.TrimSpace(line))
			case assertEqual.MatchString(line):
				m := assertEqual.FindStringSubmatch(line)
				got := greetOf(files["app.py"], m[1], m[1] != "")
				if got != m[2] {
					problems++
					fmt.Fprintf(&out, "FAIL: %s (%s)\nTraceback (most recent call last):\n  File \"%s\", line %d, in %s\n    %s\n"+
						"AssertionError: '%s' != '%s'\n\n", current, p, p, number, current, strings.TrimSpace(line), got, m[2])
				}
			}
		}
	}
	if problems == 0 {
		return passing()
	}
	return failing(fmt.Sprintf("%s----------------------------------------------------------------------\nFAILED (failures=%d)\n", out.String(), problems))
}

// tryRunLock takes the run's lock without waiting and gives it back: an error says someone holds it.
func tryRunLock(home string) error {
	f, err := os.OpenFile(model.LockPath(home, actTaskID), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
