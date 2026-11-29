package contextcreator_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/ccfake"
)

// git runs git in dir with the test's own identity and returns its trimmed output; a failure fails the test.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const profileJSON = `{"version": 3, "name": "toy", "projects": {"chatbridge": {"paths": ["chatbridge/**"]}, "factory": {"paths": ["factory/**"]}}}`

// repo is a project repo whose main carries .t12/project.json with the project chatbridge. Home is the scratch
// folder of the state home (the conversations themselves are in the test database).
type repo struct {
	t    *testing.T
	Dir  string
	Home string
}

// newRepo makes the repo; files (path to text) are committed on main with the profile.
func newRepo(t *testing.T, home string, files map[string]string) *repo {
	t.Helper()
	root := t.TempDir()
	r := &repo{t: t, Dir: filepath.Join(root, "repo"), Home: home}
	git(t, root, "init", "-q", "-b", "main", r.Dir)
	git(t, r.Dir, "config", "user.name", "Opener")
	git(t, r.Dir, "config", "user.email", "opener@example.com")
	write(t, r.Dir, ".t12/project.json", profileJSON)
	write(t, r.Dir, "chatbridge/README.md", "chatbridge\n")
	for p, text := range files {
		write(t, r.Dir, p, text)
	}
	git(t, r.Dir, "add", ".")
	git(t, r.Dir, "commit", "-qm", "base")
	return r
}

func (r *repo) git(args ...string) string { return git(r.t, r.Dir, args...) }

// session records what the fake omp was asked and answers through inner.
type session struct {
	mu    sync.Mutex
	specs []omprpc.Spec
	inner func(omprpc.Spec) omprpc.Outcome
}

func (s *session) run(spec omprpc.Spec) omprpc.Outcome {
	s.mu.Lock()
	s.specs = append(s.specs, spec)
	s.mu.Unlock()
	return s.inner(spec)
}

// of is the specs whose system prompt file name ends with suffix (-turn, -builder, -comparison).
func (s *session) of(suffix string) []omprpc.Spec {
	var out []omprpc.Spec
	for _, spec := range s.specs {
		if strings.Contains(strings.Join(spec.Argv, " "), suffix+".system.md") {
			out = append(out, spec)
		}
	}
	return out
}

// rig is an engine with a recording fake model, its output and the repo.
type rig struct {
	t     *testing.T
	H     record.Home
	Repo  *repo
	Out   *bytes.Buffer
	Err   *bytes.Buffer
	S     *session
	Opts  contextcreator.Options
	Env   contextcreator.Env
	Clock time.Time
	// clockMu guards Clock: the builders of gate 4 read the time side by side.
	clockMu sync.Mutex
}

type rigOptions struct {
	files map[string]string
	model ccfake.Options
	// decide replaces the fake model's decisions.
	decide func(prompt, toolError string) ccfake.Step
	opts   func(*contextcreator.Options)
}

func newRig(t *testing.T, ro rigOptions) *rig {
	t.Helper()
	h := recordtest.New(t)
	r := newRepo(t, h.Dir, ro.files)
	g := &rig{t: t, H: h, Repo: r, Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, Clock: time.Date(2026, 11, 20, 10, 30, 0, 0, time.UTC)}
	model := ro.model
	if model.Cost == 0 {
		model.Cost = 0.0125
	}
	inner := ccfake.Default(model)
	if ro.decide != nil {
		inner = ccfake.Session(ro.decide, model)
	}
	g.S = &session{inner: inner}
	g.Opts = contextcreator.Options{Home: h.Dir, DB: h.DB, MaxTurns: 30, Builders: 2}
	if ro.opts != nil {
		ro.opts(&g.Opts)
	}
	g.Env = contextcreator.Env{Stdout: g.Out, Stderr: g.Err, Environ: append(os.Environ(), "USER=someone"), Session: g.S.run,
		Now: func() time.Time {
			g.clockMu.Lock()
			defer g.clockMu.Unlock()
			g.Clock = g.Clock.Add(time.Second)
			return g.Clock
		}}
	return g
}

func (g *rig) engine() *contextcreator.Engine { return contextcreator.NewEngine(g.Opts, g.Env) }

// start opens a conversation about the chat picker and returns its id.
func (g *rig) start(files ...string) string {
	g.t.Helper()
	id, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Project: "chatbridge",
		Request: "Reps want to untick chats", Files: files})
	if err != nil {
		g.t.Fatalf("start: %v\n%s", err, g.Out)
	}
	return id
}

func (g *rig) reply(id, text string) {
	g.t.Helper()
	if err := g.engine().Reply(id, text); err != nil {
		g.t.Fatalf("reply: %v\n%s", err, g.Out)
	}
}

// store is the conversations of the rig's state home.
func (g *rig) store() contextcreator.Store { return contextcreator.Store{DB: g.H.DB, Home: g.H.Dir} }

// useDB points the t12-cc commands run in this process (Main opens the database from the environment) at the
// rig's schema. A test that calls it cannot run in parallel.
func (g *rig) useDB() {
	g.t.Helper()
	for _, kv := range recordtest.Env(g.H) {
		k, v, _ := strings.Cut(kv, "=")
		g.t.Setenv(k, v)
	}
}

// state reads the state of a conversation.
func (g *rig) state(id string) contextcreator.State {
	g.t.Helper()
	st, err := g.store().Load(id)
	if err != nil {
		g.t.Fatal(err)
	}
	return *st
}

// toReady walks the fake conversation to the end: capture, mirror, ask, confirm, then the hand-over.
func (g *rig) toReady(id string) {
	g.t.Helper()
	for _, answer := range []string{"yes, tell me more", "right", "yes, drop them", "yes, hand it over"} {
		g.reply(id, answer)
	}
}

type (
	omprpcSpec    = omprpc.Spec
	omprpcOutcome = omprpc.Outcome
)

func startArgs(g *rig) contextcreator.StartArgs {
	return contextcreator.StartArgs{Repo: g.Repo.Dir, Project: "chatbridge", Request: "Reps want to untick chats"}
}

// conversations are the ids of the conversations in the state home.
func (g *rig) conversations() []string {
	g.t.Helper()
	states, errs := g.store().List()
	if len(errs) > 0 {
		g.t.Fatal(errs)
	}
	var ids []string
	for _, st := range states {
		ids = append(ids, st.ID)
	}
	return ids
}

// withoutPath is a folder (as the turn tool's files) without one file.
func withoutPath(files []any, path string) []any {
	var out []any
	for _, f := range files {
		if f.(map[string]any)["path"] != path {
			out = append(out, f)
		}
	}
	return out
}
