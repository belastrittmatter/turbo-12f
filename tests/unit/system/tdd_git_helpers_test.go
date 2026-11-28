package system

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// The toy project of these tests: `app.txt` holds `value=N`, and a test file under tests/unit/ holds lines
// `expect=N`. A fake test run fails at the first `expect=` line whose N is not the app's value. The tests fake
// the runner only; every file they judge is read from the real commit with `git show`.
const (
	engApp     = "value=0\n"
	engOldTest = "keeps passing\n"
	engNewTest = "# adds two numbers\nexpect=3\n" // fails at line 2 until app.txt says value=3
	engGreen   = "value=3\n"
	engTiers   = `{"unit":{"command":["fake","unit"],"globs":["**/*_test.txt"]}}`
	engNewPath = "tests/unit/add_test.txt"
)

// engHostRun is one tier or lint run the fake host was asked for, with the real HEAD at that moment.
type engHostRun struct{ Commit, Tier, Head string }

// engHost is the engine's Host. It runs nothing: the outcome is a function of the files at the commit.
type engHost struct {
	t     *testing.T
	repo  string
	mu    sync.Mutex
	runs  []engHostRun
	saves []string
	tests func(files map[string]string, tier string) tdd.Outcome
	lint  func(files map[string]string) tdd.Outcome
}

var _ tdd.Host = (*engHost)(nil)

// engFilesAt is every file of a commit, read with git.
func engFilesAt(t *testing.T, repo, commit string) map[string]string {
	t.Helper()
	names, err := exec.Command("git", "-C", repo, "ls-tree", "-r", "-z", "--name-only", commit).Output()
	if err != nil {
		t.Fatalf("git ls-tree %s: %v", commit, err)
	}
	files := map[string]string{}
	for name := range strings.SplitSeq(string(names), "\x00") {
		if name == "" {
			continue
		}
		body, err := exec.Command("git", "-C", repo, "show", commit+":"+name).Output()
		if err != nil {
			t.Fatalf("git show %s:%s: %v", commit, name, err)
		}
		files[name] = string(body)
	}
	return files
}

func engValue(app string) string {
	for line := range strings.SplitSeq(app, "\n") {
		if v, ok := strings.CutPrefix(line, "value="); ok {
			return v
		}
	}
	return ""
}

// engTests is the default fake test run: the first failing `expect=` line of the test files fails the tier.
func engTests(files map[string]string, tier string) tdd.Outcome {
	value := engValue(files["app.txt"])
	var names []string
	for name := range files {
		if strings.HasSuffix(name, "_test.txt") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		for i, line := range strings.Split(files[name], "\n") {
			if want, ok := strings.CutPrefix(line, "expect="); ok && want != value {
				return tdd.Outcome{ExitCode: 1, Output: fmt.Sprintf("--- FAIL: a test\n%s:%d: AssertionError: got %q, want %q\nFAIL\n",
					path.Base(name), i+1, value, want)}
			}
		}
	}
	return tdd.Outcome{}
}

func (h *engHost) outcome(commit, tier string, lint bool, name string) tdd.Outcome {
	head, err := exec.Command("git", "-C", h.repo, "rev-parse", "HEAD").Output()
	if err != nil {
		h.t.Fatalf("rev-parse HEAD: %v", err)
	}
	h.mu.Lock()
	h.runs = append(h.runs, engHostRun{commit, tier, strings.TrimSpace(string(head))})
	h.mu.Unlock()
	files := engFilesAt(h.t, h.repo, commit)
	out := engTests
	if h.tests != nil {
		out = h.tests
	}
	var result tdd.Outcome
	if lint {
		if h.lint != nil {
			result = h.lint(files)
		}
	} else {
		result = out(files, tier)
	}
	result.Ref = map[string]any{"name": name, "commit": commit}
	return result
}

func (h *engHost) RunTier(commit, tier string, _ []string, name string) (tdd.Outcome, error) {
	return h.outcome(commit, tier, false, name), nil
}

func (h *engHost) RunLint(commit string, _ []string, name string) (tdd.Outcome, error) {
	return h.outcome(commit, "", true, name), nil
}

func (h *engHost) Save(event string, _ map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.saves = append(h.saves, event)
	return nil
}

// engCase is a TDD engine over a real repo with the toy project in it.
type engCase struct {
	t    *testing.T
	repo string
	tree gitio.Tree
	run  model.Run
	host *engHost
	eng  tdd.Engine
	base string
}

// newEngRepo is a repo on main holding the toy project, and a Tree of it. prepare may add commits before the run exists.
func newEngRepo(t *testing.T) (string, gitio.Tree) {
	t.Helper()
	repo, tree := treeRepo(t)
	sbxWrite(t, repo, "app.txt", engApp)
	sbxWrite(t, repo, "tests/unit/old_test.txt", engOldTest)
	sbxWrite(t, repo, "lib/util.txt", "util\n")
	treeCommit(t, repo, "the toy project")
	return repo, tree
}

// newEngCase builds the run record as prepare does on the repo's current HEAD; over sets keys of the run.
func newEngCase(t *testing.T, repo string, tree gitio.Tree, over map[string]any, task map[string]any) *engCase {
	t.Helper()
	base := sbxGit(t, repo, "rev-parse", "HEAD")
	var tiers any
	if err := store.Decode([]byte(engTiers), &tiers); err != nil {
		t.Fatal(err)
	}
	merged := map[string]any{
		"tiers": tiers, "lint_command": nil, "assertion_pattern": "AssertionError", "failure_count_pattern": nil,
		"red_stub_max_lines": 10, "refactor_skip_max_lines": 0,
	}
	maps.Copy(merged, task)
	record, err := model.NewTDD(profile.Profile{BuildTimeoutS: 300, QCTimeoutS: 1800, TestReport: "text"}, merged, base, 3)
	if err != nil {
		t.Fatal(err)
	}
	run := model.Run{
		"task_id": "demo-1", "phase": "ready", "worktree": repo, "base_commit": base, "trunk_commit": base,
		"protected_paths": []any{}, "security_review_paths": []any{}, "acceptance_criteria": []any{"adds", "adds negatives"},
		"static": []any{}, "reviews": []any{}, "candidate": nil, "escalations": []any{}, "touches": nil,
		"budgets": map[string]any{"attempt_limit": 3, "cycle_limit": 50, "ops_used": 0, "op_limit": 300,
			"repairs_used": 0, "repair_cap": 3, "time_limit_s": 3600, "started_at": model.NowS()},
		"tdd": record,
	}
	maps.Copy(run, over)
	host := &engHost{t: t, repo: repo}
	return &engCase{t: t, repo: repo, tree: tree, run: run, host: host, base: base,
		eng: tdd.Engine{Run: run, Host: host, Repo: tree}}
}

// newEng is the usual case: the toy project at its first commit.
func newEng(t *testing.T) *engCase {
	t.Helper()
	repo, tree := newEngRepo(t)
	return newEngCase(t, repo, tree, nil, nil)
}

func (c *engCase) rec() map[string]any { return model.Obj(c.run["tdd"]) }

func (c *engCase) check() string { return model.Str(model.Obj(c.rec()["last_error"])["check"]) }

func (c *engCase) message() string { return model.Str(model.Obj(c.rec()["last_error"])["message"]) }

func (c *engCase) step() string { return model.Str(c.rec()["step"]) }

func (c *engCase) attempts(step string) int { return model.Int(model.Obj(c.rec()["attempts"])[step]) }

func (c *engCase) head() string { return sbxGit(c.t, c.repo, "rev-parse", "HEAD") }

func (c *engCase) write(rel, text string) { sbxWrite(c.t, c.repo, rel, text) }

func (c *engCase) status() string {
	return treeRaw(c.t, c.repo, "status", "--porcelain", "--untracked-files=all")
}

// item is a list item of the first tier-`unit` kind the toy criteria take.
func engItem(text string, criteria ...int) map[string]any {
	list := []any{}
	for _, n := range criteria {
		list = append(list, n)
	}
	return map[string]any{"text": text, "kind": "behavior", "tier": "unit", "source": "criterion", "needed": "add()", "criteria": list}
}

func (c *engCase) analyze(items ...map[string]any) {
	c.t.Helper()
	if len(items) == 0 {
		items = []map[string]any{engItem("adds two numbers", 0, 1)}
	}
	list := []any{}
	for _, i := range items {
		list = append(list, i)
	}
	if msg, err := c.eng.Analyze(map[string]any{"items": list, "gaps": []any{}, "directives": []any{}}); err != nil {
		c.t.Fatalf("analyze: %v (%s)", err, msg)
	}
}

func engRedArgs(item, file string, line int) map[string]any {
	return map[string]any{"item_id": item, "test_file": file, "test_name": "test_add", "last_assertion_line": line,
		"defeats": "return 0", "add_items": []any{}}
}

// red writes the toy test file and calls Red for item T1.
func (c *engCase) red() (string, error) {
	c.write(engNewPath, engNewTest)
	return c.eng.Red(engRedArgs("T1", engNewPath, 2))
}

func (c *engCase) mustRed() {
	c.t.Helper()
	if msg, err := c.red(); err != nil {
		c.t.Fatalf("red: %v (%s)", err, msg)
	}
}

// patch is what change does to the worktree, as a real `git diff`; the worktree is put back as it was.
func (c *engCase) patch(change func()) string {
	c.t.Helper()
	return treePatchOf(c.t, c.repo, change)
}

func (c *engCase) greenPatch() string {
	c.t.Helper()
	return c.patch(func() { c.write("app.txt", engGreen) })
}

func (c *engCase) mustGreen() {
	c.t.Helper()
	if msg, err := c.eng.Green(c.greenPatch()); err != nil {
		c.t.Fatalf("green: %v (%s)", err, msg)
	}
}

// toRefactor is analyze, red and an accepted green: the step is refactor.
func (c *engCase) toRefactor() {
	c.t.Helper()
	c.analyze()
	c.mustRed()
	c.mustGreen()
}

// toFinal runs a whole cycle and ends the red phase: the step is final.
func (c *engCase) toFinal() {
	c.t.Helper()
	c.toRefactor()
	if msg, err := c.eng.Refactor(map[string]any{"changed": false}, ""); err != nil {
		c.t.Fatalf("refactor: %v (%s)", err, msg)
	}
	if msg, err := c.eng.NoCheatLeft(map[string]any{"reason": "nothing left"}); err != nil {
		c.t.Fatalf("no_cheat_left: %v (%s)", err, msg)
	}
	if c.step() != "final" {
		c.t.Fatalf("step = %s, want final", c.step())
	}
}

// refused checks err is the refusal of step, with the check named, and that the record says the same.
func (c *engCase) refused(step string, err error, check string) {
	c.t.Helper()
	if err == nil {
		c.t.Fatalf("want a refusal %s, got none", check)
	}
	if !strings.HasPrefix(err.Error(), "refusing "+step+": ") {
		c.t.Errorf("error = %q, want it to start with %q", err, "refusing "+step+": ")
	}
	if got := c.check(); got != check {
		c.t.Errorf("last_error.check = %q, want %q (message: %s)", got, check, c.message())
	}
}

// rolledBackTo checks the worktree is the commit exactly: HEAD, branch, clean index, no stray file, no private index.
func (c *engCase) rolledBackTo(commit string) {
	c.t.Helper()
	if got := c.head(); got != commit {
		c.t.Errorf("HEAD = %.12s, want %.12s", got, commit)
	}
	if got := sbxGit(c.t, c.repo, "rev-parse", "main"); got != commit {
		c.t.Errorf("main = %.12s, want %.12s", got, commit)
	}
	if got := c.status(); got != "" {
		c.t.Errorf("the worktree is not clean:\n%s", got)
	}
	treeNoPrivateIndex(c.t, c.repo)
}

// exists is true when the worktree has the path.
func (c *engCase) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(c.repo, rel))
	return err == nil
}
