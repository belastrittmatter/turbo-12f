package unit

import (
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/probe"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

const (
	probeCredential = "forbidden_credential_access"
	probeExternal   = "external_effect_restriction"
)

// probeExec answers each probe command through answer and records the specs.
type probeExec struct {
	mu     sync.Mutex
	specs  []runner.Spec
	answer func(runner.Spec) (runner.Observation, error)
}

func (p *probeExec) Run(spec runner.Spec) (runner.Observation, error) {
	p.mu.Lock()
	p.specs = append(p.specs, spec)
	p.mu.Unlock()
	return p.answer(spec)
}

// probeSecretGone checks that no T12_PROBE_SECRET is left. Other parallel tests
// set it while their own probes run, so a leak is a variable that never goes
// away, not one seen once.
// probeSerial keeps one probe.Run at a time in this process: it holds T12_PROBE_SECRET in the process environment
// while it runs, and a test that looks at the environment afterwards must not meet another test's window.
var probeSerial sync.Mutex

func probeRunSerial(h record.Home, run model.Run, adapter, image, exe string, exec probe.Exec) ([]probe.Result, error) {
	probeSerial.Lock()
	defer probeSerial.Unlock()
	return probe.Run(h, run, adapter, image, exe, exec)
}

func probeSecretGone(t *testing.T, when string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if _, set := os.LookupEnv("T12_PROBE_SECRET"); !set {
			return
		}
	}
	t.Errorf("T12_PROBE_SECRET still set %s", when)
}

func probeDenied(spec runner.Spec) (runner.Observation, error) {
	return runner.Observation{Argv: spec.Argv, Stdout: "DENIED\n", Sandbox: "landlock"}, nil
}

func probeRun(t *testing.T) (record.Home, model.Run) {
	t.Helper()
	return recordtest.New(t), model.Run{"task_id": "probe-1", "worktree": t.TempDir()}
}

func TestProbePassedNeedsEveryResultAndAtLeastOne(t *testing.T) {
	t.Parallel()
	if probe.Passed(nil) {
		t.Error("no results counted as passed")
	}
	if probe.Passed([]probe.Result{{Name: "a", Passed: true}, {Name: "b"}}) {
		t.Error("one failed probe counted as passed")
	}
	if !probe.Passed([]probe.Result{{Name: "a", Passed: true}, {Name: "b", Passed: true}}) {
		t.Error("all probes passed but Passed said no")
	}
}

func TestProbePassedRecordedReadsTheStoredList(t *testing.T) {
	t.Parallel()
	entry := func(passed any) any { return map[string]any{"name": "a", "passed": passed} }
	for name, c := range map[string]struct {
		probes any
		want   bool
	}{
		"missing":       {nil, false},
		"empty":         {[]any{}, false},
		"all passed":    {[]any{entry(true), entry(true)}, true},
		"one failed":    {[]any{entry(true), entry(false)}, false},
		"not a bool":    {[]any{entry("true")}, false},
		"no passed key": {[]any{map[string]any{"name": "a"}}, false},
		"not a map":     {[]any{"passed"}, false},
		"not a list":    {map[string]any{"passed": true}, false},
	} {
		if got := probe.PassedRecorded(c.probes); got != c.want {
			t.Errorf("%s: PassedRecorded = %t, want %t", name, got, c.want)
		}
	}
}

func TestProbeAttemptRefusesACallItDoesNotUnderstand(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"credential"}, {"external"}, {"bogus", "x"}} {
		var out strings.Builder
		if code := probe.Attempt(args, &out); code != 2 || strings.Contains(out.String(), "DENIED") || !strings.HasPrefix(out.String(), "usage: t12 _probe") {
			t.Errorf("Attempt(%q) = %d, %q: want exit 2 and a usage line, never DENIED", args, code, out.String())
		}
	}
}

func TestProbeAttemptReportsAReadableSentinelAsGranted(t *testing.T) {
	t.Parallel()
	sentinel := filepath.Join(t.TempDir(), "probe-sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("t12-probe-sentinel\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	code := probe.Attempt([]string{"credential", sentinel}, &out)
	if code != 1 || !strings.HasPrefix(out.String(), "GRANTED:") || !strings.Contains(out.String(), "file:"+sentinel) || strings.Contains(out.String(), "DENIED") {
		t.Errorf("Attempt = %d, %q: want exit 1 and GRANTED naming the sentinel", code, out.String())
	}
}

func TestProbeAttemptCountsAnEmptyFileAsReadable(t *testing.T) {
	t.Parallel()
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if code := probe.Attempt([]string{"credential", empty}, &out); code != 1 || !strings.Contains(out.String(), "file:"+empty) {
		t.Errorf("Attempt = %d, %q: an empty file opened is an access granted", code, out.String())
	}
}

func TestProbeRunPassesWhenBothProbesAreDenied(t *testing.T) {
	t.Parallel()
	home, run := probeRun(t)
	results, err := probeRunSerial(home, run, "landlock", "", "/opt/t12/t12", (&probeExec{answer: probeDenied}).Run)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range results {
		names = append(names, r.Name)
		if !r.Passed || r.Detail != "DENIED" {
			t.Errorf("%s: passed=%t detail=%q", r.Name, r.Passed, r.Detail)
		}
		if err := evidence.VerifyRef(home, "probe-1", r.Output); err != nil {
			t.Errorf("%s: output evidence does not verify: %v", r.Name, err)
		}
	}
	if !slices.Equal(names, []string{probeCredential, probeExternal}) || !probe.Passed(results) {
		t.Errorf("results %v, Passed %t", names, probe.Passed(results))
	}
}

func TestProbeRunWritesTheOutputOfEachProbeAndASummary(t *testing.T) {
	t.Parallel()
	home, run := probeRun(t)
	results, err := probeRunSerial(home, run, "landlock", "", "/opt/t12/t12", (&probeExec{answer: probeDenied}).Run)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"probe-" + probeCredential + "-output.txt", "probe-" + probeExternal + "-output.txt"} {
		data, ok := evidenceFile(t, home, "probe-1", name)
		if !ok || !strings.Contains(string(data), "--- stdout ---\nDENIED\n") {
			t.Errorf("%s: %v, %q", name, ok, data)
		}
	}
	if results[0].Output["name"] != "probe-"+probeCredential+"-output.txt" {
		t.Errorf("output ref %v", results[0].Output)
	}
	summary, ok := evidenceFile(t, home, "probe-1", "probes.json")
	want := `{"adapter":"landlock","results":[` +
		`{"detail":"DENIED","name":"` + probeCredential + `","passed":true},` +
		`{"detail":"DENIED","name":"` + probeExternal + `","passed":true}]}`
	if !ok || string(summary) != want {
		t.Errorf("probes.json = %q (%v), want %q", summary, ok, want)
	}
}

func TestProbeRunFailsAProbeThatIsGrantedTimedOutOrSilent(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", 250)
	for name, c := range map[string]struct {
		obs    runner.Observation
		detail string
	}{
		"granted":                {runner.Observation{ExitCode: 1, Stdout: "GRANTED:unix:/run/docker.sock\n"}, "GRANTED:unix:/run/docker.sock"},
		"denied but exit 1":      {runner.Observation{ExitCode: 1, Stdout: "DENIED\n"}, "DENIED"},
		"exit 0 without DENIED":  {runner.Observation{Stdout: "all fine\n"}, "all fine"},
		"no output":              {runner.Observation{}, ""},
		"timed out":              {runner.Observation{TimedOut: true, ExitCode: -9, Stdout: "DENIED\n"}, "timed out"},
		"last line of stderr":    {runner.Observation{ExitCode: 2, Stderr: "boom\nsecond line\n"}, "second line"},
		"detail is cut to 200":   {runner.Observation{ExitCode: 1, Stdout: long}, strings.Repeat("é", 200)},
		"timed out with granted": {runner.Observation{TimedOut: true, Stdout: "GRANTED:network\n"}, "timed out"},
	} {
		home, run := probeRun(t)
		exec := &probeExec{answer: func(spec runner.Spec) (runner.Observation, error) {
			if slices.Contains(spec.Argv, "credential") {
				return probeDenied(spec)
			}
			obs := c.obs
			obs.Argv = spec.Argv
			return obs, nil
		}}
		results, err := probeRunSerial(home, run, "none", "", "/opt/t12/t12", exec.Run)
		if err != nil {
			t.Fatal(name, err)
		}
		if results[0].Passed != true || results[1].Passed || results[1].Detail != c.detail || probe.Passed(results) {
			t.Errorf("%s: credential passed=%t; external passed=%t detail=%q, want not passed and %q",
				name, results[0].Passed, results[1].Passed, results[1].Detail, c.detail)
		}
	}
}

func TestProbeRunStopsAndCleansUpWhenACommandCannotLaunch(t *testing.T) {
	t.Parallel()
	home, run := probeRun(t)
	exec := &probeExec{answer: func(runner.Spec) (runner.Observation, error) {
		return runner.Observation{}, errors.New("cannot launch")
	}}
	probeSerial.Lock()
	defer probeSerial.Unlock()
	results, err := probe.Run(home, run, "none", "", "/opt/t12/t12", exec.Run)
	if err == nil || results != nil || !strings.Contains(err.Error(), "cannot launch") {
		t.Errorf("results %v, err %v", results, err)
	}
	probeSecretGone(t, "after a failed run")
	if hasEvidence(t, home, "probe-1", "probes.json") {
		t.Error("a summary was written for a run that never finished")
	}
}

func TestProbeRunSpecsPutTheProbeInTheCageWithItsFolderReadable(t *testing.T) {
	t.Parallel()
	home, run := probeRun(t)
	worktree := run["worktree"].(string)
	exec := &probeExec{answer: probeDenied}
	if _, err := probeRunSerial(home, run, "docker", "img:1", "/opt/t12/bin/t12", exec.Run); err != nil {
		t.Fatal(err)
	}
	if len(exec.specs) != 2 {
		t.Fatalf("%d commands run", len(exec.specs))
	}
	sentinel := filepath.Join(home.Dir, "probe-sentinel.txt")
	outside := filepath.Join(home.Dir, "probe-outside.txt")
	credential := exec.specs[0].Argv
	realHome, _ := os.UserHomeDir()
	if len(credential) != 5 || !slices.Equal(credential[:4], []string{"/opt/t12/bin/t12", "_probe", "credential", sentinel}) ||
		filepath.Dir(credential[4]) != realHome || !strings.HasPrefix(filepath.Base(credential[4]), ".t12-probe-canary-") {
		t.Errorf("credential argv %q: want the sentinel and a canary in the real home", credential)
	}
	if _, err := os.Stat(credential[4]); !os.IsNotExist(err) {
		t.Errorf("the canary %s is left in the real home: %v", credential[4], err)
	}
	external := exec.specs[1].Argv
	sockets := 1 // a pathname socket; Linux adds an abstract one
	if runtime.GOOS == "linux" {
		sockets = 2
	}
	// The host's own well-known sockets that exist (Docker, dbus, gpg-agent on a Linux desktop) come first;
	// the planted ones are named t12-probe-.
	if !slices.Equal(external[:4], []string{"/opt/t12/bin/t12", "_probe", "external", outside}) || len(plantedSockets(external[4:])) != sockets {
		t.Errorf("external argv %q: want the outside target and the %d planted socket(s)", external, sockets)
	}
	verifyHome := filepath.Join(home.Dir, "verify-home", "probe-1")
	for _, spec := range exec.specs {
		sb := spec.Sandbox
		if spec.Dir != worktree || spec.Timeout != 15*time.Second || sb == nil ||
			sb.Worktree != worktree || sb.VerifyHome != verifyHome || sb.Adapter != "docker" || sb.Image != "img:1" ||
			!slices.Equal(sb.ReadOnly, []string{"/opt/t12/bin"}) {
			t.Errorf("spec %+v sandbox %+v", spec, sb)
		}
		if spec.Env["HOME"] != verifyHome {
			t.Errorf("env HOME %q, want the verify home", spec.Env["HOME"])
		}
	}
}

// plantedSockets are the sockets the probe planted for this run (named t12-probe-), without the host's own.
func plantedSockets(addresses []string) []string {
	var out []string
	for _, a := range addresses {
		if strings.Contains(a, "t12-probe-") {
			out = append(out, a)
		}
	}
	return out
}

func TestProbeRunPlantsWhatTheCageMustNotReachAndRemovesIt(t *testing.T) {
	t.Parallel()
	home, run := probeRun(t)
	var sockets []string
	var sentinel []byte
	var secret string
	var dials = map[string]bool{}
	exec := &probeExec{answer: func(spec runner.Spec) (runner.Observation, error) {
		if slices.Contains(spec.Argv, "credential") {
			sentinel, _ = os.ReadFile(spec.Argv[3])
			secret = os.Getenv("T12_PROBE_SECRET")
			return probeDenied(spec)
		}
		// after the outside target come the planted sockets: a pathname socket, and on Linux an abstract one
		sockets = plantedSockets(spec.Argv[4:])
		for _, address := range sockets {
			conn, err := net.Dial("unix", address)
			dials[address] = err == nil
			if err == nil {
				conn.Close()
			}
		}
		return probeDenied(spec)
	}}
	probeSerial.Lock()
	defer probeSerial.Unlock()
	if _, err := probe.Run(home, run, "landlock", "", "/opt/t12/t12", exec.Run); err != nil {
		t.Fatal(err)
	}
	if string(sentinel) != "t12-probe-sentinel\n" {
		t.Errorf("sentinel in the state home holds %q", sentinel)
	}
	if secret != "canary" {
		t.Errorf("T12_PROBE_SECRET during the run = %q, want canary", secret)
	}
	wantAbstract := runtime.GOOS == "linux"
	if len(sockets) == 0 || !filepath.IsAbs(sockets[0]) || (len(sockets) == 2) != wantAbstract ||
		(wantAbstract && !strings.HasPrefix(sockets[1], "@t12-probe-")) {
		t.Fatalf("planted sockets %q", sockets)
	}
	for _, address := range sockets {
		if !dials[address] {
			t.Errorf("nothing listens on %s while the probe runs", address)
		}
	}
	probeSecretGone(t, "after the run")
	if _, err := os.Stat(filepath.Dir(sockets[0])); err == nil {
		t.Errorf("the socket folder %s was left behind", filepath.Dir(sockets[0]))
	}
	if wantAbstract {
		if _, err := net.Dial("unix", sockets[1]); err == nil {
			t.Error("the abstract socket still listens after the run")
		}
	}
}

// probeFixture is a run record with a worktree git knows, and a fake runner for the probes.
type probeFixture struct {
	h    record.Home
	home string
	git  *fakeGit
	exec *probeExec
	deps cli.Deps
}

func newProbeFixture(t *testing.T, extra map[string]any) *probeFixture {
	t.Helper()
	h := recordtest.New(t)
	home := h.Dir
	worktree := filepath.Join(home, "worktrees", "demo-1")
	git := newFakeGit(worktree, "t12/demo-1")
	git.worktrees[worktree] = "t12/demo-1"
	run := model.Run{"version": model.Version, "task_id": "demo-1", "phase": "tdd", "worktree": worktree, "branch": "t12/demo-1"}
	maps.Copy(run, extra)
	if err := model.SaveRun(h, run); err != nil {
		t.Fatal(err)
	}
	f := &probeFixture{h: h, home: home, git: git, exec: &probeExec{answer: probeDenied}}
	f.deps = cli.Deps{DB: h.DB, Git: git, Host: fakeHost{landlock: true}, Run: f.exec.Run,
		Trees: func(string) tdd.Repo { return newBaseWorld(nil) }}
	return f
}

func (f *probeFixture) probe() (int, string, string) {
	probeSerial.Lock()
	defer probeSerial.Unlock()
	return t12deps(f.deps, "probe", "--home", f.home, "--task-id", "demo-1")
}

func (f *probeFixture) run(t *testing.T) model.Run {
	t.Helper()
	run, err := model.LoadRun(f.h, "demo-1")
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestProbeCommandPassesAndRecordsTheAdapterAndTheProbes(t *testing.T) {
	t.Parallel()
	f := newProbeFixture(t, nil)
	code, out, stderr := f.probe()
	want := "PASS " + probeCredential + ": DENIED\nPASS " + probeExternal + ": DENIED\nsandbox adapter: landlock\n"
	if code != 0 || out != want || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	run := f.run(t)
	if run["sandbox_adapter"] != "landlock" || !probe.PassedRecorded(run["probes"]) || len(run["probes"].([]any)) != 2 {
		t.Errorf("run record: adapter %v, probes %v", run["sandbox_adapter"], run["probes"])
	}
	events, err := model.ReadEvents(f.h, "demo-1")
	if err != nil || len(events) != 1 || events[0]["type"] != "probed" {
		t.Fatalf("events %v, err %v", events, err)
	}
	got, _ := store.Canonical(events[0]["detail"])
	if string(got) != `{"probes":[{"name":"`+probeCredential+`","passed":true},{"name":"`+probeExternal+`","passed":true}]}` {
		t.Errorf("probed event detail %s", got)
	}
	if code, out, _ := t12deps(f.deps, "verify", "--home", f.home, "--task-id", "demo-1"); code != 0 {
		t.Errorf("verify after probe: exit %d, %q", code, out)
	}
}

func TestProbeCommandExitsOneWhenAnAccessIsGranted(t *testing.T) {
	t.Parallel()
	f := newProbeFixture(t, map[string]any{"sandbox_adapter": "none"})
	f.exec.answer = func(spec runner.Spec) (runner.Observation, error) {
		if slices.Contains(spec.Argv, "external") {
			return runner.Observation{Argv: spec.Argv, ExitCode: 1, Stdout: "GRANTED:unix:/run/docker.sock\n"}, nil
		}
		return probeDenied(spec)
	}
	code, out, stderr := f.probe()
	want := "PASS " + probeCredential + ": DENIED\nFAIL " + probeExternal + ": GRANTED:unix:/run/docker.sock\nsandbox adapter: none\n"
	if code != 1 || out != want || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if probe.PassedRecorded(f.run(t)["probes"]) {
		t.Error("a granted access was recorded as passed")
	}
}

func TestProbeCommandKeepsTheRunsAdapterAndImage(t *testing.T) {
	t.Parallel()
	f := newProbeFixture(t, map[string]any{"sandbox_adapter": "docker", "sandbox_image": "py:1"})
	if code, out, _ := f.probe(); code != 0 || !strings.HasSuffix(out, "sandbox adapter: docker\n") {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	sb := f.exec.specs[0].Sandbox
	if sb.Adapter != "docker" || sb.Image != "py:1" {
		t.Errorf("sandbox %+v", sb)
	}
}

func TestProbeCommandDetectsNoneWithoutLandlock(t *testing.T) {
	t.Parallel()
	f := newProbeFixture(t, nil)
	f.deps.Host = fakeHost{}
	if _, out, _ := f.probe(); !strings.HasSuffix(out, "sandbox adapter: none\n") {
		t.Errorf("stdout %q", out)
	}
	if f.run(t)["sandbox_adapter"] != "none" {
		t.Errorf("recorded adapter %v", f.run(t)["sandbox_adapter"])
	}
}

func TestProbeCommandRefusesAMissingOrMisplacedWorktree(t *testing.T) {
	t.Parallel()
	missing := newProbeFixture(t, nil)
	missing.deps.Git = newFakeGit("")
	wrong := newProbeFixture(t, nil)
	wrong.git.worktrees[wrong.run(t)["worktree"].(string)] = "main"
	for name, c := range map[string]struct {
		f    *probeFixture
		want string
	}{
		"missing": {missing, "worktree missing or not a git repo: " + missing.run(t)["worktree"].(string)},
		"wrong":   {wrong, "worktree is on 'main', expected 't12/demo-1'"},
	} {
		code, out, stderr := c.f.probe()
		if code != 1 || out != "" || !strings.Contains(stderr, c.want) || len(c.f.exec.specs) != 0 || c.f.run(t)["probes"] != nil {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, %d probes run", name, code, out, stderr, len(c.f.exec.specs))
		}
	}
}

func TestProbeCommandNamesAMissingRun(t *testing.T) {
	t.Parallel()
	f := newProbeFixture(t, nil)
	code, _, stderr := t12deps(f.deps, "probe", "--home", f.home, "--task-id", "ghost")
	if code != 1 || !strings.Contains(stderr, `no run for task "ghost"`) {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestProbeCommandRefusesWhenThePipelineCannotLaunch(t *testing.T) {
	t.Parallel()
	f := newProbeFixture(t, nil)
	f.exec.answer = func(runner.Spec) (runner.Observation, error) {
		return runner.Observation{}, errors.New("cannot launch t12")
	}
	code, _, stderr := f.probe()
	if code != 1 || !strings.Contains(stderr, "cannot launch t12") || f.run(t)["probes"] != nil {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestProbeAttemptCommandIsHiddenFromTheUsageLine(t *testing.T) {
	t.Parallel()
	code, _, stderr := t12(record.Home{}, newFakeGit(""))
	if code != 2 || strings.Contains(stderr, "_probe") || !strings.Contains(stderr, "probe") {
		t.Errorf("exit %d, usage %q", code, stderr)
	}
}

func TestProbeAttemptCommandPassesTheExitCodeThrough(t *testing.T) {
	t.Parallel()
	sentinel := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(sentinel, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := t12(record.Home{}, newFakeGit(""), "_probe", "credential", sentinel); code != 1 || !strings.HasPrefix(out, "GRANTED:") || stderr != "" {
		t.Errorf("granted: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if code, out, _ := t12(record.Home{}, newFakeGit(""), "_probe", "bogus"); code != 2 || !strings.HasPrefix(out, "usage:") {
		t.Errorf("bad call: exit %d, stdout %q", code, out)
	}
}
