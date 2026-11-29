// Package toyrepo is a small project repo, a state home bound to it and the driver of a TDD run
// over `t12 act`: the tests play the model by writing the tool call, the red test file and the
// green and refactor patches (real `git diff` output) themselves.
//
// The commands run through a Runner, so the same repo serves an e2e test (the built binary) and
// an integration test (cli.Main in this process with real git, sandbox and timed runner).
package toyrepo

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/tests/support/gocacheseed"
	"github.com/huyle-gradion/turbo-12f/tests/support/verifyskill"
)

// TaskID is the id of the toy task.
const TaskID = "toy-1"

// Runner runs one t12 command and returns its exit code and output.
type Runner func(args ...string) (code int, stdout, stderr string)

// Result is one t12 command's outcome.
type Result struct {
	Code           int
	Stdout, Stderr string
	Took           time.Duration
}

// Out is both streams, for messages.
func (r Result) Out() string { return r.Stdout + r.Stderr }

// Options shape the repo. The zero value is a Go module whose unit tier is `go test` with
// go-json reports.
type Options struct {
	// Files are committed on main besides the profile; they replace the Go module of the default.
	Files map[string]string
	// Extra files are committed on top of Files or of the default module.
	Extra map[string]string
	// Tiers is the profile's `tiers`; nil is the Go unit tier.
	Tiers map[string]any
	// Profile is merged over the profile keys (version and tiers are set by the repo).
	Profile map[string]any
	// Task is merged over the task keys.
	Task map[string]any
	// Exclude lines go to .git/info/exclude of the project repo (shared by the worktrees).
	Exclude []string
	// Criteria are the task's acceptance criteria; nil is two criteria.
	Criteria []any
	// Home is the state home the runner's commands use (its database and scratch root); the runner has to reach the
	// same database (cli.Deps.DB in process, recordtest.Env for a child process). Zero makes a fresh one.
	Home record.Home
}

// Repo is a project repo with a state home.
type Repo struct {
	T    *testing.T
	Root string
	Dir  string
	// Home is the scratch root of the state home (H.Dir); H carries its database, for model and evidence calls.
	Home     string
	H        record.Home
	TaskFile string
	Worktree string
	// ID is the task's id; Another makes handles for more tasks in the same home.
	ID   string
	task map[string]any
	run  Runner
	// goModule is true when the project is a Go module, whose tasks start from a seeded build cache.
	goModule bool
}

// GoFiles is the toy Go module: Add exists and is wrong.
var GoFiles = map[string]string{
	"go.mod": "module toy\n\ngo 1.27\n",
	"add.go": "package toy\n\n// Add returns the sum of a and b.\nfunc Add(a, b int) int {\n\treturn a - b\n}\n",
}

// GoTier is the unit tier of the default profile.
func GoTier() map[string]any {
	return map[string]any{"unit": map[string]any{
		"command": []any{"go", "test", "-count=1", "./..."}, "globs": []any{"**/*_test.go"}}}
}

// Tier is a tier with an argv command and globs.
func Tier(globs []string, argv ...string) map[string]any {
	command := make([]any, len(argv))
	for i, a := range argv {
		command[i] = a
	}
	gl := make([]any, len(globs))
	for i, g := range globs {
		gl[i] = g
	}
	return map[string]any{"command": command, "globs": gl}
}

// Git runs git in dir and returns its trimmed output; a failure fails the test.
func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// WriteFile writes a file under dir, making its folders.
func WriteFile(t *testing.T, dir, rel, text string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// New makes the repo (profile and files committed on main), the task file and the state home.
// `prepare` is not run.
func New(t *testing.T, run Runner, o Options) *Repo {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := o.Home
	if h.DB == nil {
		h = recordtest.New(t)
	}
	r := &Repo{T: t, Root: root, Dir: filepath.Join(root, "repo"), Home: h.Dir, H: h,
		TaskFile: filepath.Join(root, "task.json"), ID: TaskID, run: run}
	Git(t, root, "init", "-q", "-b", "main", r.Dir)
	// The identity is the repo's own: `t12` commits with the repo's config, and a cage or a CI runner
	// has no global one.
	Git(t, r.Dir, "config", "user.name", "t")
	Git(t, r.Dir, "config", "user.email", "t@t")
	files := o.Files
	if files == nil {
		files = GoFiles
	}
	for _, set := range []map[string]string{files, o.Extra} {
		for rel, text := range set {
			WriteFile(t, r.Dir, rel, text)
		}
	}
	tiers := o.Tiers
	if tiers == nil {
		tiers = GoTier()
	}
	profile := map[string]any{"version": 3, "tiers": tiers}
	if o.Files == nil {
		profile["test_build_command"] = []any{"go", "vet", "./..."}
		profile["test_report"] = "go-json"
		profile["assertion_pattern"] = `^\s+\S+_test\.go:\d+: `
		profile["not_red_pattern"] = `\[build failed\]|^panic:`
	}
	maps.Copy(profile, o.Profile)
	data, _ := json.Marshal(profile)
	WriteFile(t, r.Dir, ".t12/project.json", string(data))
	WriteFile(t, r.Dir, verifyskill.Path, verifyskill.Text)
	if len(o.Exclude) > 0 {
		exclude, err := os.OpenFile(filepath.Join(r.Dir, ".git", "info", "exclude"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(exclude, strings.Join(o.Exclude, "\n"))
		exclude.Close()
	}
	Git(t, r.Dir, "add", "-A")
	Git(t, r.Dir, "commit", "-qm", "base")
	criteria := o.Criteria
	if criteria == nil {
		criteria = []any{"Add sums two numbers", "Add sums negative numbers"}
	}
	task := map[string]any{"id": r.ID, "title": "Add", "acceptance_criteria": criteria, "base": "main",
		"time_limit_s": 600, "op_limit": 50, "repair_cap": 2, "refactor_skip_max_lines": 0,
		"static": []any{map[string]any{"name": "unit", "command": []any{"true"}}}}
	maps.Copy(task, o.Task)
	r.task = task
	r.writeTask()
	r.Worktree = filepath.Join(r.Home, "worktrees", r.ID)
	if res := r.T12("init", "--repo", r.Dir, "--home", r.Home); res.Code != 0 {
		t.Fatalf("init exited %d: %s", res.Code, res.Out())
	}
	_, r.goModule = files["go.mod"]
	if _, extra := o.Extra["go.mod"]; extra {
		r.goModule = true
	}
	r.seedCache()
	return r
}

// seedCache gives the task a build cache that already holds the standard library.
func (r *Repo) seedCache() {
	if r.goModule {
		gocacheseed.Seed(r.T, r.Home, r.ID)
	}
}

func (r *Repo) writeTask() {
	data, _ := json.Marshal(r.task)
	WriteFile(r.T, r.Root, filepath.Base(r.TaskFile), string(data))
}

// Another is a second task of the same repo and state home: same profile, its own id, task
// file and worktree. It is not prepared.
func (r *Repo) Another(id string) *Repo {
	other := *r
	other.ID = id
	other.TaskFile = filepath.Join(r.Root, id+".json")
	other.Worktree = filepath.Join(r.Home, "worktrees", id)
	other.task = map[string]any{}
	maps.Copy(other.task, r.task)
	other.task["id"] = id
	other.writeTask()
	other.seedCache()
	return &other
}

// T12 runs a command.
func (r *Repo) T12(args ...string) Result {
	r.T.Helper()
	started := time.Now()
	code, stdout, stderr := r.run(args...)
	return Result{code, stdout, stderr, time.Since(started)}
}

// Must runs a command that has to succeed.
func (r *Repo) Must(args ...string) Result {
	r.T.Helper()
	res := r.T12(args...)
	if res.Code != 0 {
		r.T.Fatalf("t12 %s exited %d:\n%s", strings.Join(args, " "), res.Code, res.Out())
	}
	return res
}

// Prepare runs `prepare` on the task file.
func (r *Repo) Prepare(extra ...string) Result {
	r.T.Helper()
	return r.T12(append([]string{"prepare", "--home", r.Home, "--task", r.TaskFile}, extra...)...)
}

// Flags are the --home and --task-id every run command takes.
func (r *Repo) Flags() []string { return []string{"--home", r.Home, "--task-id", r.ID} }

// Call writes the tool call and runs `act` for a role. The session is the role's name.
func (r *Repo) Call(role, tool string, args map[string]any) Result {
	r.T.Helper()
	return r.call(role, tool, args, nil)
}

// CallPatch is Call with the worker's diff (green_ready, refactor_done).
func (r *Repo) CallPatch(role, tool string, args map[string]any, patch string) Result {
	r.T.Helper()
	return r.call(role, tool, args, &patch)
}

func (r *Repo) call(role, tool string, args map[string]any, patch *string) Result {
	r.T.Helper()
	dir := r.T.TempDir()
	data, err := json.Marshal(map[string]any{"tool": tool, "args": args})
	if err != nil {
		r.T.Fatal(err)
	}
	WriteFile(r.T, dir, "call.json", string(data))
	argv := append([]string{"act"}, r.Flags()...)
	argv = append(argv, "--role", role, "--session", role+"-session", "--input", filepath.Join(dir, "call.json"))
	if patch != nil {
		WriteFile(r.T, dir, "work.patch", *patch)
		argv = append(argv, "--patch", filepath.Join(dir, "work.patch"))
	}
	return r.T12(argv...)
}

// Verify is the verifier's `verification_done` with the given outcome (pass, fail or blocked), the
// smoke feature carrying the same result, no formal run and an empty skill-folder patch.
func (r *Repo) Verify(outcome string) Result {
	r.T.Helper()
	return r.CallPatch("verifier", "verification_done", map[string]any{"outcome": outcome,
		"features": []any{map[string]any{"name": "smoke", "result": outcome, "evidence": "ran the toy and read its output"}},
		"formal":   map[string]any{"ran": false, "result": "the project has no formal skill"},
		"summary":  "drove the smoke feature"}, "")
}

// Run is the run record.
func (r *Repo) Run() model.Run {
	r.T.Helper()
	run, err := model.LoadRun(r.H, r.ID)
	if err != nil {
		r.T.Fatal(err)
	}
	return run
}

// TDD is the run's tdd record.
func (r *Repo) TDD() map[string]any { return model.Obj(r.Run()["tdd"]) }

// LastError is tdd.last_error's check, or "" when there is none.
func (r *Repo) LastError() string {
	return model.Str(model.Obj(r.TDD()["last_error"])["check"])
}

// Attempts is tdd.attempts for a step.
func (r *Repo) Attempts(step string) int { return model.Int(model.Obj(r.TDD()["attempts"])[step]) }

// Events are the types of the run's events, in order.
func (r *Repo) Events() []string {
	r.T.Helper()
	events, err := model.ReadEvents(r.H, r.ID)
	if err != nil {
		r.T.Fatal(err)
	}
	var types []string
	for _, e := range events {
		types = append(types, model.Str(e["type"]))
	}
	return types
}

// Status is the decoded output of `t12 status`.
func (r *Repo) Status() map[string]any {
	r.T.Helper()
	res := r.Must(append([]string{"status"}, r.Flags()...)...)
	var status map[string]any
	if err := store.Decode([]byte(res.Stdout), &status); err != nil {
		r.T.Fatalf("status is not JSON: %v\n%s", err, res.Stdout)
	}
	return status
}

// Evidence is the text of an evidence file of the run.
func (r *Repo) Evidence(name string) string {
	r.T.Helper()
	data, err := r.H.ReadFile(model.RunScope(r.ID), name)
	if err != nil {
		r.T.Fatal(err)
	}
	return string(data)
}

// Write writes a file in the worktree (left uncommitted).
func (r *Repo) Write(rel, text string) { WriteFile(r.T, r.Worktree, rel, text) }

// WT runs git in the worktree.
func (r *Repo) WT(args ...string) string {
	r.T.Helper()
	return Git(r.T, r.Worktree, args...)
}

// Diff is what a blind worker would send: the real `git diff` of the given files (a nil content
// deletes the file) against the worktree's HEAD. The worktree is put back as it was, clean.
func (r *Repo) Diff(files map[string]*string) string {
	r.T.Helper()
	return r.DiffOf(func() {
		for rel, text := range files {
			if text == nil {
				if err := os.Remove(filepath.Join(r.Worktree, rel)); err != nil {
					r.T.Fatal(err)
				}
				continue
			}
			r.Write(rel, *text)
		}
	})
}

// DiffOf is Diff for a change the test makes in the worktree itself (a symlink, a rename).
func (r *Repo) DiffOf(change func()) string {
	r.T.Helper()
	change()
	r.WT("add", "-A")
	cmd := exec.Command("git", "diff", "--cached", "--binary", "HEAD")
	cmd.Dir = r.Worktree
	patch, err := cmd.Output()
	if err != nil {
		r.T.Fatalf("git diff: %v", err)
	}
	r.WT("reset", "-q", "--hard", "HEAD")
	r.WT("clean", "-qfd")
	return string(patch)
}

// Item is a test-list item of the analyzer's tool call.
func Item(text, tier string, criteria ...int) map[string]any {
	cs := make([]any, len(criteria))
	for i, c := range criteria {
		cs[i] = c
	}
	return map[string]any{"text": text, "kind": "behavior", "source": "AC", "needed": "", "criteria": cs, "tier": tier}
}

// RedArgs is a red_test_ready call for an item of the list.
func RedArgs(item, file, name string, line int) map[string]any {
	return map[string]any{"item_id": item, "test_file": file, "test_name": name,
		"last_assertion_line": line, "defeats": "a stub that returns zero", "add_items": []any{}}
}

// ListReady is a test_list_ready call with one item per criterion index given.
func ListReady(items ...map[string]any) map[string]any {
	list := make([]any, len(items))
	for i, item := range items {
		list[i] = item
	}
	return map[string]any{"items": list, "gaps": []any{}, "directives": []any{}}
}

// Analyze takes the analyzer's list: one unit item per criterion.
func (r *Repo) Analyze(items ...map[string]any) Result {
	r.T.Helper()
	return r.Call("analyzer", "test_list_ready", ListReady(items...))
}
