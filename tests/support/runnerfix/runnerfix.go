// Package runnerfix is the harness of the omp runner's end-to-end tests: a toy Go project repo, a
// state home, a queue folder with one task file, a folder of hard links to the built programs
// (the runner finds t12, t12-queue and t12-adapter beside its own executable), and the logs the
// fake omp and the fake model write. Drive runs the built t12-runner against them.
//
// The project is the module `toy`: Greet is wrong ("Hello!") and the fake model's roles make it
// right. The unit tier is `go test` with go-json reports; the task is demo-1.
package runnerfix

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/gocacheseed"
	"github.com/huyle-gradion/turbo-12f/tests/support/verifyskill"
)

// TimedLock, when set, is the timed-run lock file of every fixture: tests that run at the same time
// then take turns for the tier runs the core times, as they would on one machine.
var TimedLock string

// TaskID is the id of the task of every fixture.
const TaskID = "demo-1"

// Programs are what Build compiles: the factory's own and the test fakes.
var Programs = []string{
	"cmd/t12", "cmd/t12-queue", "cmd/t12-adapter", "cmd/t12-runner",
	"tests/support/bin/fakeomp", "tests/support/bin/fakemodel", "tests/support/bin/lanemodel",
	"tests/support/bin/fakeadapter", "tests/support/bin/fakegit",
}

// Build compiles every program into dir, each named after its folder.
func Build(dir string) error {
	args := []string{"build", "-o", dir}
	for _, p := range Programs {
		args = append(args, "github.com/huyle-gradion/turbo-12f/"+p)
	}
	if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("go build: %v\n%s", err, out)
	}
	return nil
}

// T is the part of testing.T the fixture needs.
type T interface {
	Helper()
	Fatalf(format string, args ...any)
}

// Options shape a fixture.
type Options struct {
	// Files are committed on main besides the module and the profile.
	Files map[string]string
	// Profile is merged over the profile; Task over the task.
	Profile, Task map[string]any
	// Tier is the argv of the unit tier; nil is `go test -count=1 ./...`.
	Tier []string
	// Adapter is a program linked as t12-adapter instead of the built one.
	Adapter string
	// Remote gives the project an origin that does not exist.
	Remote bool
	// ToolDirs are folders the cage may read besides the Go toolchain.
	ToolDirs []string
	// Home is the state home; its database is what the built programs use (recordtest.Env).
	Home record.Home
}

// Fixture is one project repo with its state home and logs, in Root.
type Fixture struct {
	t                              T
	Root, Repo, Home, Queue, Bin   string
	H                              record.Home
	Notes, ModelLog, OmpLog, State string
	TimedLock, Snapshots           string
	// Last is what the last Drive printed.
	Last     Result
	bins     string
	task     map[string]any
	toolDirs []string
}

// goTest is the default unit tier. The test binary is linked without symbol tables and DWARF (a
// fixture links a dozen of them, and the linker is the largest part of a run), and with -trimpath,
// which takes the checkout's path out of the compile cache key: the checkouts of one task hold the
// same sources, and the cache then compiles them once.
var goTest = []string{"go", "test", "-count=1", "-trimpath", "-ldflags=-s -w", "./..."}

// Greeter is the project: Greet is wrong until a green fixes it.
const Greeter = "package toy\n\nfunc Greet(name string) string {\n\treturn \"Hello!\"\n}\n"

// Warm is a test file the base commit already has, so the unit tier has a test package at prepare.
const Warm = "package toy\n\nimport \"testing\"\n\nfunc TestWarm(t *testing.T) {}\n"

func git(t T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("%v", err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatalf("%v", err)
	}
}

// WriteFile writes a file under dir, making its folders.
func WriteFile(t T, dir, rel, text string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, rel), text, 0o644)
}

func goRoot(t T) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func argv(words []string) []any {
	out := make([]any, len(words))
	for i, w := range words {
		out[i] = w
	}
	return out
}

// New makes the repo (profile and files committed on main), the folder of linked programs and the
// queue with demo-1.json, then runs `t12 init`. root must exist and be empty; bins is the folder
// Build filled.
func New(t T, root, bins string, o Options) *Fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("%v", err)
	}
	join := func(p ...string) string { return filepath.Join(append([]string{root}, p...)...) }
	f := &Fixture{t: t, Root: root, Repo: join("project"), Home: o.Home.Dir, H: o.Home, Queue: join("queue"), Bin: join("bin"),
		Notes: join("notes.log"), ModelLog: join("model.log"), OmpLog: join("omp.log"), State: join("fake-state"),
		TimedLock: join("timed.lock"), Snapshots: join("snapshots"), bins: bins,
		toolDirs: append([]string{goRoot(t)}, o.ToolDirs...)}
	if TimedLock != "" {
		f.TimedLock = TimedLock
	}
	for _, dir := range []string{f.Queue, f.State, f.Snapshots, f.Bin} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("%v", err)
		}
	}
	for _, name := range []string{"t12", "t12-queue", "t12-adapter", "t12-runner"} {
		from := filepath.Join(bins, name)
		if name == "t12-adapter" && o.Adapter != "" {
			from = o.Adapter
		}
		if err := os.Link(from, filepath.Join(f.Bin, name)); err != nil {
			t.Fatalf("%v", err)
		}
	}
	git(t, root, "init", "-q", "-b", "main", f.Repo)
	files := map[string]string{"go.mod": "module toy\n\ngo 1.27\n", "greet.go": Greeter, "warm_test.go": Warm}
	maps.Copy(files, o.Files)
	for rel, text := range files {
		WriteFile(t, f.Repo, rel, text)
	}
	tier := o.Tier
	if tier == nil {
		tier = goTest
	}
	prof := map[string]any{"version": 3, "protected_paths": []any{".t12"},
		"tiers":             map[string]any{"unit": map[string]any{"command": argv(tier), "globs": []any{"**/*_test.go"}}},
		"test_report":       "go-json",
		"assertion_pattern": `^\s+\S+_test\.go:\d+: `, "not_red_pattern": `\[build failed\]|^panic:`}
	maps.Copy(prof, o.Profile)
	data, _ := json.Marshal(prof)
	WriteFile(t, f.Repo, ".t12/project.json", string(data))
	WriteFile(t, f.Repo, verifyskill.Path, verifyskill.Text)
	git(t, f.Repo, "add", "-A")
	git(t, f.Repo, "commit", "-qm", "base")
	if o.Remote {
		git(t, f.Repo, "remote", "add", "origin", join("no-such-remote.git"))
	}
	f.task = map[string]any{"id": TaskID, "title": "greet by name", "base": "main",
		"acceptance_criteria": []any{`Greet("Ana") returns "Hello, Ana!"`},
		"time_limit_s":        600, "op_limit": 80, "repair_cap": 2, "refactor_skip_max_lines": 0,
		"static": []any{map[string]any{"name": "unit", "command": argv(goTest)}}}
	maps.Copy(f.task, o.Task)
	f.WriteTask(TaskID, nil)
	if res := f.run(f.exe("t12"), "init", "--repo", f.Repo, "--home", f.Home); res.Code != 0 {
		t.Fatalf("t12 init exited %d:\n%s", res.Code, res.Stdout+res.Stderr)
	}
	if _, ok := files["go.mod"]; ok {
		gocacheseed.Seed(t, f.Home, TaskID)
	}
	return f
}

// With is the fixture reporting to another test.
func (f *Fixture) With(t T) *Fixture {
	c := *f
	c.t = t
	return &c
}

func (f *Fixture) exe(name string) string { return filepath.Join(f.Bin, name) }

// TaskPath is the queue file of a task.
func (f *Fixture) TaskPath(id string) string { return filepath.Join(f.Queue, id+".json") }

// WriteTask writes the task under another id, after change edited a copy of it.
func (f *Fixture) WriteTask(id string, change func(task map[string]any)) {
	f.t.Helper()
	task := map[string]any{}
	maps.Copy(task, f.task)
	task["id"] = id
	if change != nil {
		change(task)
	}
	data, _ := json.Marshal(task)
	WriteFile(f.t, f.Queue, id+".json", string(data))
}

// Result is the outcome of one command.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// Out is both streams.
func (r Result) Out() string { return r.Stdout + r.Stderr }

// Env is the environment of the programs: the machine's without FACTORYBENCH_* or forge tokens, this
// fixture's timed-run lock and the folders the cage may read, then set.
func (f *Fixture) Env(set map[string]string) []string {
	skip := func(name string) bool {
		return strings.HasPrefix(name, "FACTORYBENCH_") || slices.Contains([]string{"GITHUB_TOKEN", "GITLAB_TOKEN", "BITBUCKET_TOKEN"}, name)
	}
	var env []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !skip(name) {
			env = append(env, kv)
		}
	}
	env = append(env, recordtest.Env(f.H)...)
	env = append(env, "T12_TIMED_LOCK="+f.TimedLock, "T12_TOOLCHAIN_DIRS="+strings.Join(f.toolDirs, string(os.PathListSeparator)))
	for k, v := range set {
		env = append(env, k+"="+v)
	}
	return env
}

func (f *Fixture) command(env map[string]string, program string, args ...string) *exec.Cmd {
	cmd := exec.Command(program, args...)
	cmd.Env = f.Env(env)
	return cmd
}

func finish(t T, cmd *exec.Cmd) Result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	res := Result{}
	if err := cmd.Run(); err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("%s: %v", cmd.Path, err)
		}
		res.Code = exit.ExitCode()
	}
	res.Stdout, res.Stderr = stdout.String(), stderr.String()
	return res
}

func (f *Fixture) run(program string, args ...string) Result {
	f.t.Helper()
	return finish(f.t, f.command(nil, program, args...))
}

// T12 runs the t12 beside the runner.
func (f *Fixture) T12(args ...string) Result {
	f.t.Helper()
	return f.run(f.exe("t12"), args...)
}

// Prepare runs `t12 prepare` on a task of the queue.
func (f *Fixture) Prepare(id string) Result {
	f.t.Helper()
	return f.T12("prepare", "--home", f.Home, "--task", f.TaskPath(id))
}

// Drive is one run of t12-runner.
type Drive struct {
	// Mode is FAKE_MODE (the fake model's), OmpMode FAKE_OMP_MODE (the fake omp's).
	Mode, OmpMode string
	// Args are runner flags after the usual ones.
	Args []string
	// OmpCmd replaces the fake omp as --omp-cmd.
	OmpCmd string
	// Delegate is the program the fake omp asks for its calls: fakemodel unless set.
	Delegate string
	// NoQueue leaves out --queue and --max: the tasks are prepared already.
	NoQueue bool
	// Env is set on the runner, over everything else.
	Env map[string]string
	// Exit is the exit code the runner must end with; Drive fails the test otherwise.
	Exit int
}

// Drive runs the runner to the end, fails the test unless it exits with d.Exit, and returns what it
// printed (kept in Last too).
func (f *Fixture) Drive(d Drive) Result {
	f.t.Helper()
	omp := d.OmpCmd
	if omp == "" {
		omp = filepath.Join(f.bins, "fakeomp")
	}
	delegate := d.Delegate
	if delegate == "" {
		delegate = filepath.Join(f.bins, "fakemodel")
	}
	notify := fmt.Sprintf("sh -c 'printf \"%%s\\n\" \"$0\" >> %s'", f.Notes)
	args := []string{"--home", f.Home, "--omp-cmd", omp, "--notify-cmd", notify}
	if !d.NoQueue {
		args = append(args, "--queue", f.Queue, "--max", "1")
	}
	env := map[string]string{"FAKE_MODE": d.Mode, "FAKE_LOG": f.ModelLog, "FAKE_STATE": f.State,
		"FAKE_OMP_MODE": d.OmpMode, "FAKE_OMP_LOG": f.OmpLog, "FAKE_OMP_DELEGATE": delegate,
		"FAKE_OMP_SNAPSHOT": f.Snapshots, "FAKE_OMP_STATE": f.State}
	maps.Copy(env, d.Env)
	f.Last = finish(f.t, f.command(env, f.exe("t12-runner"), append(args, d.Args...)...))
	if f.Last.Code != d.Exit {
		f.t.Fatalf("t12-runner exited %d, want %d:\n%s", f.Last.Code, d.Exit, f.Last.Out())
	}
	return f.Last
}

// Run is the run record of a task.
func (f *Fixture) Run(id string) model.Run {
	f.t.Helper()
	run, err := model.LoadRun(f.H, id)
	if err != nil {
		f.t.Fatalf("%v", err)
	}
	return run
}

// Events are the events of a task's log.
func (f *Fixture) Events(id string) []model.Event {
	f.t.Helper()
	events, err := model.ReadEvents(f.H, id)
	if err != nil {
		f.t.Fatalf("%v", err)
	}
	return events
}

// EventTypes are the types of a task's events, in order.
func (f *Fixture) EventTypes(id string) []string {
	var types []string
	for _, e := range f.Events(id) {
		types = append(types, model.Str(e["type"]))
	}
	return types
}

// Lines are the lines of a file; none when it does not exist.
func Lines(t T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("%v", err)
	}
	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return lines
}

// NoteLines are the messages the notify command received.
func (f *Fixture) NoteLines() []string {
	f.t.Helper()
	return Lines(f.t, f.Notes)
}

// Call is one record of the fake model's log.
type Call struct {
	Role            string         `json:"role"`
	Session         string         `json:"session"`
	Cwd             string         `json:"cwd"`
	Retry           bool           `json:"retry"`
	Error           string         `json:"error"`
	Files           []string       `json:"files"`
	Guard           map[string]any `json:"guard"`
	PromptNamesTest bool           `json:"prompt_names_test"`
	Mode            string         `json:"mode"`
	// Keys are the keys of the context the prompt carried.
	Keys []string `json:"keys"`
	// Start and End are when the model started and when it logged, in seconds since the epoch.
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Calls are the fake model's calls, in order.
func (f *Fixture) Calls() []Call {
	f.t.Helper()
	var calls []Call
	for _, line := range Lines(f.t, f.ModelLog) {
		var c Call
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			f.t.Fatalf("model log: %v", err)
		}
		calls = append(calls, c)
	}
	return calls
}

// Roles are the roles of the calls.
func (f *Fixture) Roles() []string {
	var roles []string
	for _, c := range f.Calls() {
		roles = append(roles, c.Role)
	}
	return roles
}

// RoleCalls are the calls of one role.
func (f *Fixture) RoleCalls(role string) []Call {
	var calls []Call
	for _, c := range f.Calls() {
		if c.Role == role {
			calls = append(calls, c)
		}
	}
	return calls
}

// Session is one omp the runner started: its argv and the frames it received.
type Session struct {
	Argv   []string
	Frames []map[string]any
	// Start is when the fake omp started, in seconds since the epoch.
	Start float64
	// Role and ID are the role and session the runner started it for (T12_ROLE, T12_SESSION).
	Role, ID string
}

// Flag is the value after a flag in the argv.
func (s Session) Flag(name string) (string, bool) {
	i := slices.Index(s.Argv, name)
	if i < 0 || i+1 >= len(s.Argv) {
		return "", false
	}
	return s.Argv[i+1], true
}

// ToolErrors are the texts of the host tool results that were errors.
func (s Session) ToolErrors() []string {
	var texts []string
	for _, frame := range s.Frames {
		if frame["type"] != "host_tool_result" || frame["isError"] != true {
			continue
		}
		result, _ := frame["result"].(map[string]any)
		content, _ := result["content"].([]any)
		if len(content) > 0 {
			first, _ := content[0].(map[string]any)
			text, _ := first["text"].(string)
			texts = append(texts, text)
		}
	}
	return texts
}

// Results are the host_tool_result frames the session received.
func (s Session) Results() []map[string]any {
	var results []map[string]any
	for _, frame := range s.Frames {
		if frame["type"] == "host_tool_result" {
			results = append(results, frame)
		}
	}
	return results
}

// Sessions are the omp sessions the runner started, in order.
func (f *Fixture) Sessions() []Session {
	f.t.Helper()
	var sessions []Session
	var pids []int
	for _, line := range Lines(f.t, f.OmpLog) {
		var rec struct {
			Argv    []string       `json:"argv"`
			Ts      float64        `json:"ts"`
			Pid     int            `json:"pid"`
			Role    string         `json:"role"`
			Session string         `json:"session"`
			Frame   map[string]any `json:"frame"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			f.t.Fatalf("omp log: %v", err)
		}
		if rec.Argv != nil {
			sessions = append(sessions, Session{Argv: rec.Argv, Start: rec.Ts, Role: rec.Role, ID: rec.Session})
			pids = append(pids, rec.Pid)
			continue
		}
		// sessions that run at the same time interleave: a frame belongs to the omp with its pid
		i := slices.Index(pids, rec.Pid)
		if i < 0 {
			f.t.Fatalf("omp log: a frame from pid %d, which never logged its start", rec.Pid)
		}
		sessions[i].Frames = append(sessions[i].Frames, rec.Frame)
	}
	return sessions
}

// Metas are the first line of each worker transcript, the meta line, in event order.
func (f *Fixture) Metas(id string) []map[string]any {
	f.t.Helper()
	var metas []map[string]any
	for _, e := range f.Events(id) {
		if !strings.HasPrefix(model.Str(e["type"]), "worker-output") {
			continue
		}
		path := model.Str(model.Obj(model.Obj(e["detail"])["raw"])["path"])
		text, err := evidence.Read(f.H, id, model.Obj(model.Obj(e["detail"])["raw"]))
		if err != nil {
			f.t.Fatalf("%v", err)
		}
		line, err := bufio.NewReader(strings.NewReader(string(text))).ReadBytes('\n')
		if err != nil {
			f.t.Fatalf("transcript %s: %v", path, err)
		}
		var meta map[string]any
		if err := json.Unmarshal(line, &meta); err != nil {
			f.t.Fatalf("transcript %s: %v", path, err)
		}
		metas = append(metas, meta)
	}
	return metas
}

// Snapshot is the content of the file that a flag named when the omp session started, and whether
// the fake omp copied one: session is the model log's session id.
func (f *Fixture) Snapshot(session, flag string) (string, bool) {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.Snapshots, session+"."+strings.TrimLeft(flag, "-")))
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		f.t.Fatalf("%v", err)
	}
	return string(data), true
}

// Shared runs one fixture for the tests that only read its outcome: the first caller builds it, the
// others wait and get the same value or the same failure.
type Shared struct {
	once sync.Once
	f    *Fixture
	err  string
}

type failure struct{}

type recorder struct{ msg *string }

func (recorder) Helper() {}
func (r recorder) Fatalf(format string, args ...any) {
	*r.msg = fmt.Sprintf(format, args...)
	panic(failure{})
}

// Get builds the fixture once with build, which gets a T that records its first failure.
func (s *Shared) Get(t T, build func(T) *Fixture) *Fixture {
	t.Helper()
	s.once.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(failure); !ok {
					panic(r)
				}
			}
		}()
		s.f = build(recorder{&s.err})
	})
	if s.err != "" {
		t.Fatalf("the shared run failed: %s", s.err)
	}
	return s.f.With(t)
}
