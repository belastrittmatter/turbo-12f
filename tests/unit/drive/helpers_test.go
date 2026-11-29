package drive_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

const bin = "/install/bin"

type obj = map[string]any

// lockedBuf is a writer steps and the loop may both print to.
type lockedBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fakeCmd answers every command through handle and remembers what it was asked.
type fakeCmd struct {
	mu     sync.Mutex
	calls  []cmdCall
	handle func(argv []string, dir string) (drive.Result, error)
}

type cmdCall struct {
	Argv []string
	Dir  string
}

func (f *fakeCmd) Run(argv []string, dir string, _ time.Duration) (drive.Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, cmdCall{append([]string{}, argv...), dir})
	runaway := len(f.calls) > 2000
	f.mu.Unlock()
	if runaway {
		panic("the runner kept running commands: a loop that never ends")
	}
	return f.handle(argv, dir)
}

// of is the arguments of every call of the program, in order.
func (f *fakeCmd) of(program string) [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]string
	for _, c := range f.calls {
		if c.Argv[0] == program {
			out = append(out, c.Argv[1:])
		}
	}
	return out
}

// fakeTrees is a Worktrees that only remembers.
type fakeTrees struct {
	mu                   sync.Mutex
	blind, exports, gone []string
	hidden               [][]string
	blindErr, exportErr  error
	removeErr            error
	patch                string
	active               atomic.Int32
	overlapped           atomic.Bool
}

// visit notes whether two worktree operations run at once: git races in one repository when
// worktrees are added and pruned together, so the runner must serialise them.
func (f *fakeTrees) visit() {
	if f.active.Add(1) > 1 {
		f.overlapped.Store(true)
	}
	for range 300 {
		runtime.Gosched()
	}
	f.active.Add(-1)
}

func (f *fakeTrees) Blind(worktree, dest string, hidden []string) (string, error) {
	f.visit()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blind = append(f.blind, worktree+" -> "+dest)
	f.hidden = append(f.hidden, hidden)
	if f.blindErr != nil {
		return "", f.blindErr
	}
	return "basecommit", nil
}

func (f *fakeTrees) Export(dest, base string, hidden []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exports = append(f.exports, dest+" "+base+" "+strings.Join(hidden, ","))
	return f.patch, f.exportErr
}

func (f *fakeTrees) ExportFolders(dest, base string, folders []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exports = append(f.exports, dest+" "+base+" in "+strings.Join(folders, ","))
	return f.patch, f.exportErr
}

func (f *fakeTrees) Remove(dest string) error {
	f.visit()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gone = append(f.gone, dest)
	return f.removeErr
}

// rig is a Driver wired to fakes: no process, no git, no clock.
type rig struct {
	t        *testing.T
	home     string // the scratch root of h
	h        record.Home
	worktree string
	d        *drive.Driver
	cmd      *fakeCmd
	trees    *fakeTrees
	out, err *lockedBuf
	env      map[string]string

	// ctx is the context JSON `t12 context` prints; act answers `t12 act`.
	ctx map[string]any
	act func(args []string) drive.Result
	// session answers an omp session; the specs it was given are kept.
	session func(spec omprpc.Spec) omprpc.Outcome
	mu      sync.Mutex
	specs   []omprpc.Spec
	slept   []time.Duration
	offset  time.Duration
	ids     int
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir := t.TempDir()
	h := recordtest.New(t)
	r := &rig{t: t, h: h, home: h.Dir, worktree: filepath.Join(dir, "worktree"),
		trees: &fakeTrees{}, out: &lockedBuf{}, err: &lockedBuf{}, env: map[string]string{}}
	if err := os.MkdirAll(r.worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	r.ctx = obj{"worktree": r.worktree}
	r.act = func([]string) drive.Result { return drive.Result{Stdout: "accepted\n"} }
	r.session = func(omprpc.Spec) omprpc.Outcome {
		return omprpc.Outcome{Status: omprpc.StatusNoCall, Detail: "no call"}
	}
	r.cmd = &fakeCmd{handle: r.defaultHandle}
	omp := drive.OmpConfig{Cmd: []string{"omp"}, Profile: "t12-worker", SkillsCache: filepath.Join(r.home, "skills")}
	r.d = drive.New(r.h, omp, bin, filepath.Join(dir, "scratch"))
	if err := os.MkdirAll(r.d.Scratch, 0o755); err != nil {
		t.Fatal(err)
	}
	r.d.Guard, r.d.Prompt = "/scratch/guard.ts", "/scratch/omp-worker.md"
	r.d.Cmd, r.d.Worktrees, r.d.Stdout, r.d.Stderr = r.cmd, r.trees, r.out, r.err
	r.d.Getenv = func(k string) string { return r.env[k] }
	r.d.Environ = []string{"PATH=/usr/bin", "T12_ROLE=inherited"}
	r.d.Sleep = func(d time.Duration) { r.slept, r.offset = append(r.slept, d), r.offset+d }
	r.d.Now = func() time.Time { return time.Unix(0, 0).Add(r.offset) }
	r.d.NewSessionID = func() string {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.ids++
		return fmt.Sprintf("%016x", r.ids)
	}
	r.d.Session = func(spec omprpc.Spec) omprpc.Outcome {
		r.mu.Lock()
		r.specs = append(r.specs, spec)
		r.mu.Unlock()
		return r.session(spec)
	}
	return r
}

func (r *rig) defaultHandle(argv []string, _ string) (drive.Result, error) {
	if argv[0] != filepath.Join(bin, "t12") {
		return drive.Result{}, fmt.Errorf("unexpected program %v", argv)
	}
	switch argv[1] {
	case "context":
		text, _ := json.MarshalIndent(r.ctx, "", "  ")
		return drive.Result{Stdout: "the prompt\n" + drive.ContextMarker + "\n" + string(text) + "\n"}, nil
	case "tool-schema":
		return drive.Result{Stdout: `[{"name":"tool"}]`}, nil
	case "act":
		return r.act(argv[2:]), nil
	}
	return drive.Result{Stdout: "ok\n"}, nil
}

// writeRun stores a run record with the usual fields; extra replaces or adds keys.
func (r *rig) writeRun(task string, extra obj) {
	r.t.Helper()
	run := obj{"task_id": task, "run_id": "RID", "repo": "/repo", "phase": "tdd", "worktree": r.worktree,
		"branch": "task/" + task, "budgets": obj{"op_limit": 10, "ops_used": 0}}
	for k, v := range extra {
		run[k] = v
	}
	if err := model.SaveRun(r.h, run); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) readRun(task string) obj {
	r.t.Helper()
	stored, err := model.ReadRun(r.h, task)
	if err != nil {
		r.t.Fatal(err)
	}
	data, err := json.Marshal(stored)
	if err != nil {
		r.t.Fatal(err)
	}
	var run obj
	if err := json.Unmarshal(data, &run); err != nil {
		r.t.Fatal(err)
	}
	return run
}

func (r *rig) onlySpec() omprpc.Spec {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.specs) != 1 {
		r.t.Fatalf("%d omp sessions started, want 1", len(r.specs))
	}
	return r.specs[0]
}

func envOf(spec omprpc.Spec) map[string]string {
	out := map[string]string{}
	for _, kv := range spec.Env {
		k, v, _ := strings.Cut(kv, "=")
		out[k] = v
	}
	return out
}

// flagValue is the argument after name in an omp argv; ok is false if name is absent.
func flagValue(argv []string, name string) (string, bool) {
	for i, a := range argv {
		if a == name && i+1 < len(argv) {
			return argv[i+1], true
		}
	}
	return "", false
}

func has(argv []string, name string) bool {
	for _, a := range argv {
		if a == name {
			return true
		}
	}
	return false
}

// row is a run row with time left.
func row(nxt string) drive.Row {
	return drive.Row{TaskID: "demo-1", Phase: "tdd", Next: nxt, TimeLeftS: new(100.0)}
}
