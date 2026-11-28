package unit

import (
	"crypto/sha1"
	"fmt"
	"maps"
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

// world is an in-memory worktree: commits are snapshots of the file tree, HEAD is one of them,
// and `files` is what is on disk. It implements tdd.Repo, so the TDD engine runs against it with
// no git and no process.
type world struct {
	mu      sync.Mutex
	commits map[string]map[string]string
	head    string
	files   map[string]string
	branch  string
	base    string
	n       int
	// applyErr makes the next ApplyPatch fail with it.
	applyErr string
}

var _ tdd.Repo = (*world)(nil)

func copyFiles(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	maps.Copy(out, in)
	return out
}

// newWorld is a repo with one commit holding files.
func newWorld(files map[string]string) *world {
	w := &world{commits: map[string]map[string]string{}, files: copyFiles(files), branch: "task/demo-1"}
	w.head = w.snapshot()
	w.base = w.head
	return w
}

func (w *world) snapshot() string {
	w.n++
	id := fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprint("commit", w.n))))
	w.commits[id] = copyFiles(w.files)
	return id
}

func (w *world) IsRepo() bool                      { return true }
func (w *world) CurrentBranch() (string, error)    { return w.branch, nil }
func (w *world) Head() (string, error)             { return w.head, nil }
func (w *world) FileExists(path string) bool       { _, ok := w.files[path]; return ok }
func (w *world) ExistsAt(commit, path string) bool { _, ok := w.commits[commit][path]; return ok }

func (w *world) IsClean() (bool, error) {
	paths, _ := w.DirtyPaths()
	return len(paths) == 0, nil
}

func (w *world) DirtyPaths() ([]string, error) {
	return differing(w.commits[w.head], w.files), nil
}

func differing(a, b map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for p, v := range a {
		if bv, ok := b[p]; !ok || bv != v {
			seen[p] = true
			out = append(out, p)
		}
	}
	for p := range b {
		if _, ok := a[p]; !ok && !seen[p] {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// CommitAll commits every change on disk; it does not move HEAD.
func (w *world) CommitAll(string) (string, error) { return w.snapshot(), nil }

func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// newLines are the lines of b that a does not have.
func newLines(a, b string) int {
	have := map[string]int{}
	for _, l := range lines(a) {
		have[l]++
	}
	n := 0
	for _, l := range lines(b) {
		if have[l] > 0 {
			have[l]--
		} else {
			n++
		}
	}
	return n
}

func (w *world) DiffNumstat(a, b string) ([]gitio.FileLines, error) {
	var out []gitio.FileLines
	for _, p := range differing(w.commits[a], w.commits[b]) {
		out = append(out, gitio.FileLines{Path: p, Added: newLines(w.commits[a][p], w.commits[b][p])})
	}
	return out, nil
}

func (w *world) ChangedLines(a, b string, keep func(string) bool) (int, error) {
	total := 0
	for _, p := range differing(w.commits[a], w.commits[b]) {
		if keep(p) {
			total += newLines(w.commits[a][p], w.commits[b][p]) + newLines(w.commits[b][p], w.commits[a][p])
		}
	}
	return total, nil
}

func blob(text string) string { return fmt.Sprintf("%x", sha1.Sum([]byte("blob "+text))) }

func (w *world) BlobMap(commit string, keep func(string) bool) (map[string]string, error) {
	out := map[string]string{}
	for p, text := range w.commits[commit] {
		if keep(p) {
			out[p] = blob(text)
		}
	}
	return out, nil
}

func (w *world) MoveBranchTo(commit string) error { w.head = commit; return nil }

func (w *world) ResetHard(commit string) error {
	w.head = commit
	w.files = copyFiles(w.commits[commit])
	return nil
}

func (w *world) ChangedPaths(a, b string) ([]string, error) {
	return differing(w.commits[a], w.commits[b]), nil
}

func (w *world) MergeBase(string, string) (string, error) { return w.base, nil }

// Merge is not part of the serial world; the lane worlds (tests/unit/lanes) implement it.
func (w *world) Merge(string, string) (string, []string, error) {
	return "", nil, fmt.Errorf("this world does not merge")
}

func (w *world) DiffStat(a, b string, paths []string) (string, error) {
	var out strings.Builder
	for _, p := range differing(w.commits[a], w.commits[b]) {
		if len(paths) == 0 || contains(paths, p) {
			fmt.Fprintf(&out, " %s | %d\n", p, newLines(w.commits[a][p], w.commits[b][p]))
		}
	}
	return out.String(), nil
}

func (w *world) TrackedFiles() ([]string, error) {
	var out []string
	for p := range w.commits[w.head] {
		out = append(out, p)
	}
	slices.Sort(out)
	return out, nil
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

// A patch in the fake world is a list of file writes: `=== path` and then the whole new content
// up to the next `=== ` line; `=== path` with the content `<deleted>` removes the file.
const deleted = "<deleted>"

func patchOf(files map[string]string) string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	var out strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&out, "=== %s\n%s", p, files[p])
		if !strings.HasSuffix(files[p], "\n") {
			out.WriteString("\n")
		}
	}
	return out.String()
}

func (w *world) ApplyPatch(patch string) error {
	if w.applyErr != "" {
		return fmt.Errorf("patch does not apply: %s", w.applyErr)
	}
	if !strings.HasPrefix(patch, "=== ") {
		return fmt.Errorf("patch does not apply: not a patch")
	}
	for _, chunk := range strings.Split(patch, "=== ")[1:] {
		path, content, _ := strings.Cut(chunk, "\n")
		if strings.TrimSuffix(content, "\n") == deleted {
			delete(w.files, path)
		} else {
			w.files[path] = content
		}
	}
	return nil
}

// write puts a file on disk, as a role editing the worktree does.
func (w *world) write(path, text string) { w.files[path] = text }

// hostRun is one run the fake host was asked for.
type hostRun struct {
	Commit, Tier, Name string
	Argv               []string
	Lint               bool
}

type hostSave struct {
	Event  string
	Detail map[string]any
	Step   string
}

// testsFn decides what a run of the tests over the files of a commit looks like.
type testsFn func(files map[string]string, tier string, argv []string) tdd.Outcome

// fakeEngineHost is the engine's Host over a world: tests are a function of the files at the
// commit, saves are recorded with the tdd step at that moment.
type fakeEngineHost struct {
	mu    sync.Mutex
	w     *world
	run   model.Run
	tests testsFn
	lint  testsFn
	runs  []hostRun
	saves []hostSave
}

var _ tdd.Host = (*fakeEngineHost)(nil)

func passing() tdd.Outcome { return tdd.Outcome{} }

func failing(output string) tdd.Outcome { return tdd.Outcome{ExitCode: 1, Output: output} }

func (h *fakeEngineHost) outcome(commit, name string, argv []string, tier string, lint bool) tdd.Outcome {
	fn := h.tests
	if lint {
		fn = h.lint
	}
	out := passing()
	if fn != nil {
		out = fn(h.w.commits[commit], tier, argv)
	}
	out.Ref = map[string]any{"name": name, "observation": map[string]any{"exit_code": out.ExitCode, "timed_out": out.TimedOut}}
	return out
}

func (h *fakeEngineHost) RunTier(commit, tier string, argv []string, name string) (tdd.Outcome, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.runs = append(h.runs, hostRun{Commit: commit, Tier: tier, Name: name, Argv: argv})
	return h.outcome(commit, name, argv, tier, false), nil
}

func (h *fakeEngineHost) RunLint(commit string, argv []string, name string) (tdd.Outcome, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.runs = append(h.runs, hostRun{Commit: commit, Name: name, Argv: argv, Lint: true})
	return h.outcome(commit, name, argv, "", true), nil
}

func (h *fakeEngineHost) Save(event string, detail map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	step := ""
	if rec := model.Obj(h.run["tdd"]); rec != nil {
		step = model.Str(rec["step"])
	}
	h.saves = append(h.saves, hostSave{event, detail, step})
	return nil
}

func (h *fakeEngineHost) events() []string {
	var out []string
	for _, s := range h.saves {
		out = append(out, s.Event)
	}
	return out
}

// engineRun is a run record at the `ready` phase with a tdd record, built the way prepare builds it.
// tiers is the JSON of the tiers object; over sets keys of the merged task (profile values included).
func engineRun(t *testing.T, w *world, tiers string, over map[string]any) model.Run {
	t.Helper()
	var tierMap any
	if err := store.Decode([]byte(tiers), &tierMap); err != nil {
		t.Fatal(err)
	}
	task := map[string]any{
		"tiers": tierMap, "lint_command": nil, "assertion_pattern": "AssertionError", "failure_count_pattern": nil,
		"red_stub_max_lines": 10, "refactor_skip_max_lines": 0,
	}
	maps.Copy(task, over)
	prof := profile.Profile{BuildTimeoutS: 300, QCTimeoutS: 1800, TestReport: "text"}
	if r, ok := over["test_report"].(string); ok {
		prof.TestReport = r
	}
	if r, ok := over["not_red_pattern"].(string); ok {
		prof.NotRedPattern = r
	}
	record, err := model.NewTDD(prof, task, w.base, 3)
	if err != nil {
		t.Fatal(err)
	}
	return model.Run{
		"task_id": "demo-1", "phase": "ready", "worktree": "/wt", "base_commit": w.base, "trunk_commit": w.base,
		"protected_paths": []any{}, "security_review_paths": []any{}, "acceptance_criteria": []any{"adds", "adds negatives"},
		"static": []any{}, "reviews": []any{}, "candidate": nil, "escalations": []any{}, "touches": nil,
		"budgets": map[string]any{"attempt_limit": 3, "cycle_limit": 50, "ops_used": 0, "op_limit": 300,
			"repairs_used": 0, "repair_cap": 3, "time_limit_s": 3600, "started_at": model.NowS()},
		"tdd": record,
	}
}

// engine is a TDD engine over a world, with a fake host.
func engineOver(w *world, run model.Run, tests testsFn) (tdd.Engine, *fakeEngineHost) {
	host := &fakeEngineHost{w: w, run: run, tests: tests}
	return tdd.Engine{Run: run, Host: host, Repo: w}, host
}
