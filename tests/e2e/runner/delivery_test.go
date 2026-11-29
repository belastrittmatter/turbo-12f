package runner

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

// forge is a fixture that delivers: the project has an origin that does not exist, the profile says
// `delivery: gitlab`, `t12-adapter` is the fake adapter and `git` on PATH is the fake git, which
// records pushes and runs the real git for everything else.
type forge struct {
	*runnerfix.Fixture
	fakebin, pushLog, adapterLog string
}

func newForge(t *testing.T, delivers bool) forge {
	t.Helper()
	slot(t)
	root := t.TempDir()
	o := runnerfix.Options{Home: recordtest.New(t), Remote: true, Adapter: filepath.Join(bins, "fakeadapter")}
	if delivers {
		o.Profile = map[string]any{"delivery": map[string]any{"adapter": "gitlab"}}
	}
	f := runnerfix.New(t, root, bins, o)
	fakebin := filepath.Join(f.Root, "fakebin")
	if err := os.Mkdir(fakebin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(bins, "fakegit"), filepath.Join(fakebin, "git")); err != nil {
		t.Fatal(err)
	}
	return forge{f, fakebin, filepath.Join(f.Root, "push.log"), filepath.Join(f.Root, "adapter.log")}
}

// prepare prepares the tasks, each of them a copy of demo-1 under its own id.
func (g forge) prepare(t *testing.T, ids ...string) {
	t.Helper()
	for _, id := range ids {
		g.WriteTask(id, nil)
		if res := g.Prepare(id); res.Code != 0 {
			t.Fatalf("prepare %s exited %d:\n%s", id, res.Code, res.Out())
		}
	}
}

// drive runs the runner over the prepared tasks with the given forge tokens set.
func (g forge) drive(t *testing.T, tokens []string, env map[string]string) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]string{"PATH": g.fakebin + string(os.PathListSeparator) + os.Getenv("PATH"), "REAL_GIT": real,
		"FAKE_PUSH_LOG": g.pushLog, "FAKE_ADAPTER_LOG": g.adapterLog}
	for _, name := range tokens {
		set[name] = "not-a-real-token"
	}
	maps.Copy(set, env)
	res := g.Drive(runnerfix.Drive{NoQueue: true, Env: set})
	return res.Stdout + res.Stderr
}

type push struct {
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd"`
}

type adapterCall struct {
	Adapter         string   `json:"adapter"`
	Argv            []string `json:"argv"`
	TaskID          string   `json:"task_id"`
	BranchWasPushed bool     `json:"branch_was_pushed"`
}

func jsonl[T any](t *testing.T, path string) []T {
	t.Helper()
	var out []T
	for _, line := range runnerfix.Lines(t, path) {
		var v T
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		out = append(out, v)
	}
	return out
}

func (g forge) pushes(t *testing.T) []push { return jsonl[push](t, g.pushLog) }

func (g forge) calls(t *testing.T) []adapterCall { return jsonl[adapterCall](t, g.adapterLog) }

// outcomes are the outcomes of a run's recorded deliveries.
func outcomes(run model.Run) []string {
	var out []string
	for _, d := range model.List(run["deliveries"]) {
		out = append(out, model.Str(model.Obj(d)["outcome"]))
	}
	return out
}

func TestALocalVerifiedRunIsPushedDeliveredRecordedAndLinkedOnce(t *testing.T) {
	t.Parallel()
	g := newForge(t, true)
	g.prepare(t, "demo-1")
	out := g.drive(t, []string{"GITLAB_TOKEN"}, nil)
	run := g.Run("demo-1")
	if run["phase"] != "local-verified" {
		t.Fatalf("phase = %v\n%s", run["phase"], out)
	}
	pushes, calls := g.pushes(t), g.calls(t)
	if len(pushes) != 1 || !slices.Contains(pushes[0].Argv, run["branch"].(string)) {
		t.Errorf("pushes = %+v, want one that names the branch %v", pushes, run["branch"])
	}
	if len(calls) != 1 || calls[0].Adapter != "gitlab" || calls[0].Argv[0] != "create-mr" || calls[0].TaskID != "demo-1" {
		t.Fatalf("adapter calls = %+v, want one create-mr for demo-1", calls)
	}
	if !calls[0].BranchWasPushed {
		t.Errorf("the adapter ran before the push")
	}
	deliveries := model.List(run["deliveries"])
	if len(deliveries) != 1 || model.Obj(deliveries[0])["adapter"] != "gitlab" || model.Obj(deliveries[0])["outcome"] != "confirmed" {
		t.Fatalf("deliveries = %v, want one confirmed gitlab", deliveries)
	}
	if head, candidate := model.Obj(deliveries[0])["head"], model.Obj(run["candidate"])["commit"]; head != candidate {
		t.Errorf("the delivery is pinned to %v, want the candidate %v", head, candidate)
	}
	if want := "https://gitlab.example.invalid/demo-1/pull/1"; !strings.Contains(out, want) {
		t.Errorf("stdout lacks %q:\n%s", want, out)
	}
	g.drive(t, []string{"GITLAB_TOKEN"}, nil)
	if n := len(g.pushes(t)); n != 1 {
		t.Errorf("%d pushes after a second runner, want 1", n)
	}
	if n := len(g.calls(t)); n != 1 {
		t.Errorf("%d adapter calls after a second runner, want 1", n)
	}
	if n := len(g.Run("demo-1")["deliveries"].([]any)); n != 1 {
		t.Errorf("%d recorded deliveries after a second runner, want 1", n)
	}
	for _, c := range g.calls(t) {
		if !strings.HasPrefix(c.Argv[0], "create-") {
			t.Errorf("the runner called the adapter with %v: it only opens change requests", c.Argv)
		}
	}
}

func TestWithoutADeliveryKeyTheRunStopsAtLocalVerified(t *testing.T) {
	t.Parallel()
	g := newForge(t, false)
	g.prepare(t, "demo-1")
	out := g.drive(t, []string{"GITLAB_TOKEN"}, nil)
	run := g.Run("demo-1")
	if run["phase"] != "local-verified" {
		t.Fatalf("phase = %v\n%s", run["phase"], out)
	}
	if !strings.Contains(out, "ready to deliver by hand") {
		t.Errorf("stdout lacks 'ready to deliver by hand':\n%s", out)
	}
	if pushes, calls := g.pushes(t), g.calls(t); len(pushes) != 0 || len(calls) != 0 {
		t.Errorf("pushes %+v and adapter calls %+v, want none", pushes, calls)
	}
	if n := len(model.List(run["deliveries"])); n != 0 {
		t.Errorf("%d deliveries recorded, want none", n)
	}
}

func TestAFailedStepStopsThatRunPrintsTheRetryAndGoesOn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		mode      string
		fragments []string
	}{
		{"push", []string{"push", "task/demo-1"}},
		{"adapter", []string{"gitlab", "create-mr"}},
		{"deliver", []string{"deliver", "--task-id demo-1"}},
	} {
		t.Run(c.mode, func(t *testing.T) {
			t.Parallel()
			g := newForge(t, true)
			g.prepare(t, "demo-1", "demo-2")
			out := g.drive(t, []string{"GITLAB_TOKEN"}, map[string]string{"FAKE_FAIL": c.mode})
			first, second := g.Run("demo-1"), g.Run("demo-2")
			if first["phase"] != "local-verified" {
				t.Errorf("demo-1 phase = %v, want local-verified", first["phase"])
			}
			if slices.Contains(outcomes(first), "confirmed") {
				t.Errorf("demo-1 was delivered although its %s step failed: %v", c.mode, outcomes(first))
			}
			if got := outcomes(second); !slices.Equal(got, []string{"confirmed"}) {
				t.Errorf("demo-2 deliveries = %v, want [confirmed]: a failed run must not stop the next one\n%s", got, out)
			}
			retry := false
			for line := range strings.SplitSeq(out, "\n") {
				if strings.Contains(line, "demo-1") && !slices.ContainsFunc(c.fragments, func(f string) bool { return !strings.Contains(line, f) }) {
					retry = true
				}
			}
			if !retry {
				t.Errorf("no line names demo-1 and %v:\n%s", c.fragments, out)
			}
		})
	}
}

func TestAnUncertainDeliveryIsNotifiedAndNeverRepeated(t *testing.T) {
	t.Parallel()
	g := newForge(t, true)
	g.prepare(t, "demo-1")
	g.drive(t, []string{"GITLAB_TOKEN"}, map[string]string{"FAKE_OUTCOME": "uncertain"})
	if got := outcomes(g.Run("demo-1")); !slices.Equal(got, []string{"uncertain"}) {
		t.Fatalf("deliveries = %v, want [uncertain]", got)
	}
	var notes []string
	for _, n := range g.NoteLines() {
		if strings.Contains(n, "demo-1") && strings.Contains(n, "uncertain") {
			notes = append(notes, n)
		}
	}
	if len(notes) == 0 || !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "--resolves") }) {
		t.Errorf("notes %q: want one that names demo-1, says uncertain and names --resolves", g.NoteLines())
	}
	g.drive(t, []string{"GITLAB_TOKEN"}, map[string]string{"FAKE_OUTCOME": "confirmed"})
	if n := len(g.pushes(t)); n != 1 {
		t.Errorf("%d pushes, want 1", n)
	}
	if n := len(g.calls(t)); n != 1 {
		t.Errorf("%d adapter calls, want 1", n)
	}
	if got := outcomes(g.Run("demo-1")); !slices.Equal(got, []string{"uncertain"}) {
		t.Errorf("deliveries = %v, want [uncertain] still", got)
	}
}

func TestWithoutTheForgeTokenTheRunnerDoesNotDeliverAndNamesIt(t *testing.T) {
	t.Parallel()
	g := newForge(t, true)
	g.prepare(t, "demo-1")
	out := g.drive(t, nil, nil)
	run := g.Run("demo-1")
	if run["phase"] != "local-verified" {
		t.Fatalf("phase = %v\n%s", run["phase"], out)
	}
	if !strings.Contains(out, "GITLAB_TOKEN") {
		t.Errorf("stdout does not name GITLAB_TOKEN:\n%s", out)
	}
	if pushes, calls := g.pushes(t), g.calls(t); len(pushes) != 0 || len(calls) != 0 {
		t.Errorf("pushes %+v and adapter calls %+v, want none", pushes, calls)
	}
	if n := len(model.List(run["deliveries"])); n != 0 {
		t.Errorf("%d deliveries recorded, want none", n)
	}
}
