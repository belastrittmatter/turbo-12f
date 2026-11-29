package unit

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cage"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// cageGit is a git that answers from a script and records what it was asked.
type cageGit struct {
	mu        sync.Mutex
	commonDir string
	answers   map[string]string // first git argument -> stdout
	failures  map[string]error
	calls     [][]string
}

func (g *cageGit) CommonDir(string) (string, error) { return g.commonDir, nil }

func (g *cageGit) InWorktree(_, gitDir string, args ...string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, append([]string{gitDir}, args...))
	if err := g.failures[args[0]]; err != nil {
		return "", err
	}
	return g.answers[args[0]], nil
}

func (g *cageGit) asked() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for _, c := range g.calls {
		out = append(out, strings.Join(c[1:], " "))
	}
	return out
}

// cageLauncher records the plan it is asked to run and returns a fixed code.
type cageLauncher struct {
	mu    sync.Mutex
	plans []cage.Plan
	code  int
	err   error
	seen  func(cage.Plan) // looks at the plan while its temp dir still exists
}

func (l *cageLauncher) Launch(p cage.Plan) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.plans = append(l.plans, p)
	if l.seen != nil {
		l.seen(p)
	}
	return l.code, l.err
}

// cageWorld is a state home with a prepared run, a shared git dir and a worktree,
// all plain folders; git is a fake.
type cageWorld struct {
	t                                  *testing.T
	root, repo, home, gitDir, worktree string
	h                                  record.Home
	git                                *cageGit
	launcher                           *cageLauncher
}

func cageEnv(environ []string) map[string]string {
	out := map[string]string{}
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		out[k] = v
	}
	return out
}

func newCageWorld(t *testing.T) *cageWorld {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h, err := record.Open(dbtest.New(t), filepath.Join(root, "state"))
	if err != nil {
		t.Fatal(err)
	}
	w := &cageWorld{t: t, root: root, repo: filepath.Join(root, "project"), home: h.Dir, h: h}
	w.gitDir = filepath.Join(w.repo, ".git")
	w.worktree = filepath.Join(w.home, "worktrees", "demo-1")
	for _, dir := range []string{w.gitDir, w.worktree} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.h.SaveConfig(map[string]any{"repo": w.repo}); err != nil {
		t.Fatal(err)
	}
	w.setWorktree(w.worktree)
	w.git = &cageGit{commonDir: w.gitDir, answers: map[string]string{}, failures: map[string]error{}}
	w.launcher = &cageLauncher{}
	return w
}

func (w *cageWorld) setWorktree(path string) {
	w.t.Helper()
	run := model.Run{"version": model.Version, "task_id": "demo-1", "phase": "tdd", "worktree": path, "branch": "t12/demo-1"}
	if err := model.SaveRun(w.h, run); err != nil {
		w.t.Fatal(err)
	}
}

func (w *cageWorld) deps() cage.Deps {
	return cage.Deps{Git: w.git, Launcher: w.launcher, ABI: sandbox.MinCageABI, DB: w.h.DB, Exe: "/usr/bin/t12-cage", Environ: []string{"PATH=/usr/bin", "TMPDIR=/elsewhere"}}
}

func (w *cageWorld) request(argv ...string) cage.Request {
	return cage.Request{Home: w.h, TaskID: "demo-1", Argv: append([]string{"true"}, argv...)}
}

func (w *cageWorld) mkdir(rel ...string) string {
	w.t.Helper()
	path := filepath.Join(append([]string{w.root}, rel...)...)
	if err := os.MkdirAll(path, 0o755); err != nil {
		w.t.Fatal(err)
	}
	return path
}

func TestCageRefusesToStartWithoutAnApplicableCage(t *testing.T) {
	t.Parallel()
	for _, abi := range []int{0, 4, sandbox.MinCageABI - 1} {
		w := newCageWorld(t)
		d := w.deps()
		d.ABI = abi
		code, err := cage.Run(w.request(), d)
		if err == nil || !strings.Contains(err.Error(), "refusing to start: no cage can be applied on this host") {
			t.Errorf("ABI %d: code %d, err %v", abi, code, err)
		}
		if len(w.launcher.plans) != 0 {
			t.Errorf("ABI %d: the command was launched without a cage", abi)
		}
	}
	w := newCageWorld(t)
	if _, err := cage.Run(w.request(), w.deps()); err != nil || len(w.launcher.plans) != 1 {
		t.Errorf("ABI %d: %v, launched %d times", sandbox.MinCageABI, err, len(w.launcher.plans))
	}
}

func TestCageCommandLineRefusesWithoutACageAndNeverLaunches(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	d := w.deps()
	d.ABI = 0
	var stderr bytes.Buffer
	code := cage.Main([]string{"--home", w.home, "--task-id", "demo-1", "--", "true"}, &bytes.Buffer{}, &stderr, d)
	if code != 1 || !strings.Contains(stderr.String(), "t12-cage: refusing to start: no cage can be applied") || len(w.launcher.plans) != 0 {
		t.Errorf("exit %d, stderr %q, launched %d", code, stderr.String(), len(w.launcher.plans))
	}
}

func TestCageRefusesAWorktreeThatOverlapsTheSharedGitDir(t *testing.T) {
	t.Parallel()
	for name, where := range map[string][]string{
		"inside the git dir":   {"project", ".git", "worktrees", "x"},
		"the git dir itself":   {"project", ".git"},
		"holding the git dir":  {"project"},
		"holding the whole fs": {},
	} {
		w := newCageWorld(t)
		w.setWorktree(w.mkdir(where...))
		_, err := cage.Run(w.request(), w.deps())
		if err == nil || !strings.Contains(err.Error(), "overlaps the shared git dir") {
			t.Errorf("worktree %s: %v", name, err)
		}
		if len(w.launcher.plans) != 0 {
			t.Errorf("worktree %s: launched", name)
		}
	}
}

func TestCageRefusesWritablePathsThatOverlapWhatItProtects(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		path      []string
		protected string
	}{
		"the git dir":             {[]string{"project", ".git"}, "git"},
		"inside the git dir":      {[]string{"project", ".git", "hooks"}, "git"},
		"a parent of the git dir": {[]string{"project"}, "git"},
		"the state home":          {[]string{"state"}, "home"},
		"inside the state home":   {[]string{"state", "verify-home"}, "home"},
		"a parent of the home":    {[]string{}, "either"},
	}
	for name, c := range cases {
		w := newCageWorld(t)
		req := w.request()
		req.Write = []string{w.mkdir(c.path...)}
		_, err := cage.Run(req, w.deps())
		if err == nil || !strings.Contains(err.Error(), "overlaps") || !strings.Contains(err.Error(), "which the cage protects") {
			t.Errorf("--write %s: %v", name, err)
		}
		if len(w.launcher.plans) != 0 {
			t.Errorf("--write %s: launched", name)
		}
	}
}

func TestCageRefusesAWritablePathThroughASymlinkToWhatItProtects(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	link := filepath.Join(w.root, "link")
	if err := os.Symlink(w.gitDir, link); err != nil {
		t.Fatal(err)
	}
	req := w.request()
	req.Write = []string{link}
	if _, err := cage.Run(req, w.deps()); err == nil || !strings.Contains(err.Error(), "overlaps") {
		t.Errorf("--write through a symlink to the git dir: %v", err)
	}
	if len(w.launcher.plans) != 0 {
		t.Error("launched")
	}
}

func TestCageRefusesAWritablePathThatDoesNotExist(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	req := w.request()
	req.Write = []string{filepath.Join(w.root, "missing")}
	if _, err := cage.Run(req, w.deps()); err == nil || !strings.Contains(err.Error(), "writable path does not exist") {
		t.Errorf("err %v", err)
	}
}

func TestCageWritesTheWorktreeAndTmpAndReadsTheGitDir(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	extraW, extraR := w.mkdir("scratch"), w.mkdir("tools")
	req := w.request("a", "b")
	req.Write, req.Read = []string{extraW}, []string{extraR}
	var tmp, realTmp string
	w.launcher.seen = func(p cage.Plan) {
		tmp = cageEnv(p.Env)["TMPDIR"]
		realTmp, _ = filepath.EvalSymlinks(tmp) // the policy names real paths; /var is a symlink on macOS
	}
	if _, err := cage.Run(req, w.deps()); err != nil {
		t.Fatal(err)
	}
	p := w.launcher.plans[0]
	if !slices.Equal(p.Argv, []string{"true", "a", "b"}) || p.Dir != w.worktree {
		t.Errorf("argv %v in %s", p.Argv, p.Dir)
	}
	if want := []string{w.worktree, realTmp, extraW}; !slices.Equal(p.Policy.Writable, want) {
		t.Errorf("writable %v, want %v", p.Policy.Writable, want)
	}
	if want := []string{w.gitDir, extraR}; !slices.Equal(p.Policy.ReadOnly, want) {
		t.Errorf("read-only %v, want %v", p.Policy.ReadOnly, want)
	}
	if p.Policy.Network {
		t.Error("TCP allowed without --network")
	}
	if !strings.Contains(filepath.Base(tmp), "t12-cage-") {
		t.Errorf("the temp dir %q is not a private t12-cage dir", tmp)
	}
	if _, err := os.Stat(tmp); err == nil {
		t.Errorf("the temp dir %s outlived the run", tmp)
	}
}

func TestCageNetworkFlagAllowsTCP(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	req := w.request()
	req.Network = true
	if _, err := cage.Run(req, w.deps()); err != nil || !w.launcher.plans[0].Policy.Network {
		t.Errorf("--network: %v, plan %+v", err, w.launcher.plans)
	}
}

func TestCageEnvironmentIsPrivateTmpAndXDGAndNoGlobalGitConfig(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	var tmp string
	var got map[string]string
	w.launcher.seen = func(p cage.Plan) {
		got = cageEnv(p.Env)
		tmp = got["TMPDIR"]
		for _, key := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"} {
			if info, err := os.Stat(got[key]); err != nil || !info.IsDir() {
				t.Errorf("%s=%q is not a folder", key, got[key])
			}
			if filepath.Dir(got[key]) != tmp {
				t.Errorf("%s=%q is not inside the private temp dir %s", key, got[key], tmp)
			}
		}
	}
	if _, err := cage.Run(w.request(), w.deps()); err != nil {
		t.Fatal(err)
	}
	if got["GIT_CONFIG_GLOBAL"] != "/dev/null" || got["PATH"] != "/usr/bin" || tmp == "" || tmp == "/elsewhere" {
		t.Errorf("env %v", got)
	}
}

func TestCageRefusesATool12CageThatLivesInsideTheStateHome(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := cage.CheckInstall(filepath.Join(home, "bin", "t12-cage"), home); err == nil || !strings.Contains(err.Error(), "runs from inside the state home") {
		t.Errorf("inside the home: %v", err)
	}
	// A sibling that merely shares the home's name as a prefix is outside it.
	if err := cage.CheckInstall(home+"-bin/t12-cage", home); err != nil {
		t.Errorf("sibling folder: %v", err)
	}
	if err := cage.CheckInstall("/usr/bin/t12-cage", home); err != nil {
		t.Errorf("installed: %v", err)
	}
}

func TestCageCommandLineRefusesAnInstallInsideTheStateHomeForRunAndCommit(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	d := w.deps()
	d.Exe = filepath.Join(w.home, "bin", "t12-cage")
	for _, args := range [][]string{
		{"--home", w.home, "--task-id", "demo-1", "--", "true"},
		{"commit", "--home", w.home, "--task-id", "demo-1", "--message", "m"},
	} {
		var stderr bytes.Buffer
		code := cage.Main(args, &bytes.Buffer{}, &stderr, d)
		if code != 1 || !strings.Contains(stderr.String(), "runs from inside the state home") {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr.String())
		}
	}
	if len(w.launcher.plans) != 0 || len(w.git.calls) != 0 {
		t.Error("something ran from a cage the builder supplied")
	}
}

func TestCageRefusesAStateHomeThatWasNeverInitialised(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	req := w.request()
	req.Home = recordtest.New(t)
	if _, err := cage.Run(req, w.deps()); err == nil || !strings.Contains(err.Error(), "no turbo-12f state home") {
		t.Errorf("err %v", err)
	}
}

func TestCageLauncherFailureIsReported(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	w.launcher.err = errors.New("refusing to start: boom")
	var stderr bytes.Buffer
	code := cage.Main([]string{"--home", w.home, "--task-id", "demo-1", "--", "true"}, &bytes.Buffer{}, &stderr, w.deps())
	if code != 1 || stderr.String() != "t12-cage: refusing to start: boom\n" {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}
