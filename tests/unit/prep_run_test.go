package unit

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestPrepareSavesAReadyVersionSevenRunWithItsEvent(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	out := e.mustPrepare()
	run := e.run("demo-1")
	worktree := filepath.Join(e.home, "worktrees", "demo-1")
	if fmt.Sprint(run["version"]) != "8" || run["phase"] != "ready" || run["branch"] != "task/demo-1" || run["worktree"] != worktree {
		t.Errorf("version %v phase %v branch %v worktree %v", run["version"], run["phase"], run["branch"], run["worktree"])
	}
	if run["base_commit"] != strings.Repeat("a", 40) || run["trunk"] != "main" || run["supersedes"] != nil {
		t.Errorf("base %v trunk %v supersedes %v", run["base_commit"], run["trunk"], run["supersedes"])
	}
	if want := fmt.Sprintf("ready: task=demo-1 worktree=%s branch=task/demo-1\n", worktree); out != want {
		t.Errorf("stdout %q, want %q", out, want)
	}
	if e.git.worktrees[worktree] != "task/demo-1" {
		t.Errorf("worktrees: %v", e.git.worktrees)
	}
	events, err := model.ReadEvents(e.h, "demo-1")
	if err != nil || len(events) != 1 || events[0]["type"] != "prepared" || prepGet(events[0], "detail", "branch") != "task/demo-1" {
		t.Errorf("events %v, %v", events, err)
	}
	if code, out, stderr := t12deps(e.deps(), "verify", "--home", e.home, "--task-id", "demo-1"); code != 0 || out != verifyAllPass {
		t.Errorf("verify: exit %d %q %s", code, out, stderr)
	}
	if code, out, _ := t12deps(e.deps(), "status", "--home", e.home, "--task-id", "demo-1"); code != 0 || !strings.Contains(out, `"phase": "ready"`) {
		t.Errorf("status: %d %s", code, out)
	}
}

func TestPrepareRecordsTheSandboxAdapterTheHostResolved(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		host      fakeHost
		task      map[string]any
		adapter   any
		image     any
		wantError string
	}{
		{"landlock host", fakeHost{landlock: true}, nil, "landlock", nil, ""},
		{"host without landlock", fakeHost{}, nil, "none", nil, ""},
		{"docker the task asks for", fakeHost{landlock: true, docker: true, images: map[string]bool{"golang:1.27": true}},
			map[string]any{"sandbox_adapter": "docker"}, "docker", "golang:1.27", ""},
		{"environment asks for docker", fakeHost{landlock: true, env: map[string]string{"T12_SANDBOX_ADAPTER": "docker"}}, nil, nil, nil, "Docker is unavailable"},
		{"environment asks for landlock on a host without it", fakeHost{env: map[string]string{"T12_SANDBOX_ADAPTER": "landlock"}}, nil, nil, nil, "this kernel cannot do it"},
		{"the task overrides the environment", fakeHost{landlock: true, env: map[string]string{"T12_SANDBOX_ADAPTER": "docker"}},
			map[string]any{"sandbox_adapter": "landlock"}, "landlock", nil, ""},
		{"environment image", fakeHost{docker: true, env: map[string]string{"T12_SANDBOX_ADAPTER": "docker", "T12_SANDBOX_IMAGE": "img:1"}, images: map[string]bool{"img:1": true}},
			nil, "docker", "img:1", ""},
		{"unknown adapter", fakeHost{landlock: true}, map[string]any{"sandbox_adapter": "chroot"}, nil, nil, "unknown sandbox_adapter"},
	}
	for _, c := range cases {
		e := newPrep(t)
		e.host = c.host
		e.setTask(c.task)
		if c.wantError != "" {
			e.refuses(c.wantError)
			e.untouched("demo-1")
			continue
		}
		e.mustPrepare()
		run := e.run("demo-1")
		if run["sandbox_adapter"] != c.adapter || run["sandbox_image"] != c.image {
			t.Errorf("%s: adapter %v image %v, want %v %v", c.name, run["sandbox_adapter"], run["sandbox_image"], c.adapter, c.image)
		}
		if spec := e.tiers.runs[0]; spec.Sandbox.Adapter != c.adapter || spec.Sandbox.Image != fmt.Sprint(orEmpty(c.image)) {
			t.Errorf("%s: the tiers ran under adapter %q image %q", c.name, spec.Sandbox.Adapter, spec.Sandbox.Image)
		}
	}
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

func TestPrepareNamesAStateHomeThatWasNeverInitialised(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	never := recordtest.New(t)
	other := never.Dir
	if err := os.WriteFile(e.taskPath, []byte(prepJSON(t, e.task)), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := e.deps()
	deps.DB = never.DB
	code, _, stderr := t12deps(deps, "prepare", "--home", other, "--task", e.taskPath)
	if code != 1 || !strings.Contains(stderr, "no turbo-12f state home at "+other+"; run `init` first") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if ok, err := model.RunExists(never, "demo-1"); err != nil || ok {
		t.Errorf("prepare saved a run in a home that was never initialised: %v, %v", ok, err)
	}
	if len(e.git.worktrees) != 0 || len(e.tiers.runs) != 0 {
		t.Error("git or the tiers were used")
	}
}

func TestPrepareNamesATaskFileItCannotRead(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	for name, content := range map[string]*string{"missing": nil, "not json": new("{"), "not an object": new("[1]")} {
		path := filepath.Join(t.TempDir(), "task.json")
		if content != nil {
			if err := os.WriteFile(path, []byte(*content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		code, _, stderr := t12deps(e.deps(), "prepare", "--home", e.home, "--task", path)
		if code != 1 || !strings.Contains(stderr, "task file "+path+":") {
			t.Errorf("%s: exit %d, stderr %q", name, code, stderr)
		}
	}
	e.untouched("demo-1")
}

func TestPrepareRefusesATaskWithABadIdBeforeTouchingGit(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setTask(map[string]any{"id": "../escape"})
	e.refuses("task id must match")
	if len(e.git.worktrees) != 0 || len(e.tiers.runs) != 0 {
		t.Error("git or the tiers were used")
	}
}

func TestPrepareRefusesATaskWithoutStaticChecksOrCriteria(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setTask(map[string]any{"static": nil})
	e.refuses("task must declare at least one static check")
	e.untouched("demo-1")
	e = newPrep(t)
	e.setTask(map[string]any{"acceptance_criteria": []any{}})
	e.refuses("task must declare at least one acceptance criterion")
	e.untouched("demo-1")
}

func TestPrepareUsageErrorsExitTwoAndRefusalsExitOne(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	for _, args := range [][]string{
		{"prepare"},
		{"prepare", "--home", e.home},
		{"prepare", "--task", e.taskPath},
		{"prepare", "--home", e.home, "--task", e.taskPath, "--nonsense"},
	} {
		if code, _, stderr := t12deps(e.deps(), args...); code != 2 || !strings.Contains(stderr, "usage: t12 prepare --home DIR --task FILE [--supersede [--carry]]") {
			t.Errorf("t12 %q exited %d, stderr %q; want 2 and the usage line", args, code, stderr)
		}
	}
	if code, _, _ := e.prepare("--carry"); code != 1 {
		t.Errorf("--carry alone exited %d, want 1 (a refusal, not a usage error)", code)
	}
	e.git.dirty = true
	if code, _, _ := e.prepare(); code != 1 {
		t.Errorf("a dirty repo exited %d, want 1", code)
	}
}

func prepDropTrunk(t *testing.T, home record.Home) {
	t.Helper()
	config, bound, err := home.Config()
	if err != nil || !bound {
		t.Fatalf("config %v, bound %v, %v", config, bound, err)
	}
	delete(config, "trunk")
	if err := home.SaveConfig(config); err != nil {
		t.Fatal(err)
	}
}

func TestAStateHomeFromBeforeTrunksAdoptsOneAndPreparesOnMain(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepDropTrunk(t, e.h)
	e.mustPrepare()
	if e.run("demo-1")["trunk"] != "main" {
		t.Errorf("trunk = %v, want main for a home that names none", e.run("demo-1")["trunk"])
	}
	repo, home := filepath.Join(t.TempDir(), "repo"), recordtest.New(t)
	git := newFakeGit(repo, "master")
	if code, _, stderr := t12(home, git, "init", "--repo", repo, "--home", home.Dir, "--trunk", "master"); code != 0 {
		t.Fatalf("init: %s", stderr)
	}
	prepDropTrunk(t, home)
	if code, _, stderr := t12(home, git, "init", "--repo", repo, "--home", home.Dir, "--trunk", "master"); code != 0 {
		t.Fatalf("init again: %s", stderr)
	}
	if config, _, err := home.Config(); err != nil || config["trunk"] != "master" {
		t.Errorf("config = %v, %v", config, err)
	}
}

// An intake task names no base: it forks from the trunk the state home follows, not from a
// branch called main (Asana tasks on a go-rewrite trunk were prepared on main before).
func TestATaskWithoutABaseForksFromTheHomesTrunk(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git = newFakeGit(e.repo, "go-rewrite")
	e.git.files[profile.Path] = prepJSON(t, e.profile)
	e.h = recordtest.New(t)
	e.home = e.h.Dir
	if code, _, stderr := t12deps(e.deps(), "init", "--repo", e.repo, "--home", e.home, "--trunk", "go-rewrite"); code != 0 {
		t.Fatalf("init: %s", stderr)
	}
	e.setTask(map[string]any{"base": nil})
	e.mustPrepare()
	if run := e.run("demo-1"); run["base"] != "go-rewrite" || run["trunk"] != "go-rewrite" {
		t.Errorf("base %v trunk %v, want go-rewrite for both", run["base"], run["trunk"])
	}
}
