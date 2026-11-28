package runner

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

func retries(calls []runnerfix.Call) []bool {
	var out []bool
	for _, c := range calls {
		out = append(out, c.Retry)
	}
	return out
}

func sameSession(calls []runnerfix.Call) bool {
	for _, c := range calls {
		if c.Session != calls[0].Session {
			return false
		}
	}
	return true
}

func wantPhase(t *testing.T, f *runnerfix.Fixture, want string) {
	t.Helper()
	if phase := f.Run("demo-1")["phase"]; phase != want {
		t.Fatalf("phase = %v, want %s\n%s", phase, want, f.Last.Out())
	}
}

func workerEvents(f *runnerfix.Fixture) []string {
	var types []string
	for _, e := range f.EventTypes("demo-1") {
		if strings.HasPrefix(e, "worker-output") {
			types = append(types, e)
		}
	}
	return types
}

func TestAGreenThatTouchesAHiddenPathIsRefusedInItsSession(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Mode: "green-touches-tests"})
	wantPhase(t, f, "local-verified")
	green := f.RoleCalls("green")
	if !slices.Equal(retries(green), []bool{false, true}) || !sameSession(green) {
		t.Fatalf("green calls = %+v, want a first call and a retry in one session", green)
	}
	if !strings.Contains(green[1].Error, "extra_test.go") || !strings.Contains(green[1].Error, "hidden") {
		t.Errorf("the refusal the model saw: %q, want it to name extra_test.go and say hidden", green[1].Error)
	}
	if errs := f.Sessions()[2].ToolErrors(); len(errs) != 1 {
		t.Errorf("the green session got %d tool errors, want 1: %q", len(errs), errs)
	}
	if slices.Contains(f.EventTypes("demo-1"), "tdd-green-failed") {
		t.Errorf("the refused call cost a green attempt")
	}
	if _, err := os.Stat(filepath.Join(f.Run("demo-1")["worktree"].(string), "extra_test.go")); err == nil {
		t.Errorf("the hidden path reached the run's worktree")
	}
}

func TestAGreenTheCoreRefusesSeesNoTestNameWhenItRetries(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Mode: "green-wrong"})
	wantPhase(t, f, "local-verified")
	if !slices.Contains(f.EventTypes("demo-1"), "tdd-green-failed") {
		t.Errorf("events %v: no tdd-green-failed", f.EventTypes("demo-1"))
	}
	green := f.RoleCalls("green")
	if !slices.Equal(retries(green), []bool{false, true}) || !sameSession(green) {
		t.Fatalf("green calls = %+v, want a first call and a retry in one session", green)
	}
	for _, leak := range []string{"greet_test", "TestGreet", "_test.go"} {
		if strings.Contains(green[1].Error, leak) {
			t.Errorf("the refusal shown to the blind green names %q:\n%s", leak, green[1].Error)
		}
	}
}

func TestARedTautologyIsRefusedAndFixedInItsSession(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Mode: "red-tautology"})
	wantPhase(t, f, "local-verified")
	red := f.RoleCalls("red")
	if !slices.Equal(retries(red), []bool{false, true, false}) || red[0].Session != red[1].Session {
		t.Errorf("red calls = %+v, want a refused first call and a retry in one session, then the no-cheat red", red)
	}
	if !slices.Contains(f.EventTypes("demo-1"), "red-failed") {
		t.Errorf("events %v: no red-failed", f.EventTypes("demo-1"))
	}
}

func TestAChangesRequestedReviewGoesBackToTheAnalyzerAndThenApproves(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Mode: "review-changes"})
	wantPhase(t, f, "local-verified")
	run := f.Run("demo-1")
	if used := model.Int(model.Obj(run["budgets"])["repairs_used"]); used != 1 {
		t.Errorf("repairs_used = %d, want 1", used)
	}
	want := []string{"analyzer", "red", "green", "refactor", "red", "verifier", "reviewer-bugs", "reviewer-quality",
		"analyzer", "refactor", "red", "verifier", "reviewer-bugs", "reviewer-quality"}
	if got := reviewersTogether(freshRoles(f)); !slices.Equal(got, want) {
		t.Errorf("roles = %v, want %v", got, want)
	}
	if analyzers := f.RoleCalls("analyzer"); len(analyzers) != 2 || analyzers[1].Mode != "review-fix" {
		t.Errorf("analyzer calls = %+v, want the second in review-fix mode", analyzers)
	}
	sessions := map[string]bool{}
	for _, c := range f.RoleCalls("reviewer-bugs") {
		sessions[c.Session] = true
	}
	if len(sessions) != 2 {
		t.Errorf("%d reviewer sessions, want 2", len(sessions))
	}
	if !slices.Contains(f.EventTypes("demo-1"), "tdd-repair") {
		t.Errorf("events %v: no tdd-repair", f.EventTypes("demo-1"))
	}
	text, err := os.ReadFile(filepath.Join(run["worktree"].(string), "greet.go"))
	if err != nil || !strings.Contains(string(text), "// Greet") {
		t.Errorf("greet.go after the repair (%v):\n%s", err, text)
	}
}

func TestAWorkerThatNeverCallsAToolHitsTheTurnCapAndTheRunDoesNotMove(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{OmpMode: "loop"})
	if !strings.Contains(f.Last.Stdout, "analyzer turn-cap") {
		t.Errorf("stdout lacks 'analyzer turn-cap':\n%s", f.Last.Stdout)
	}
	if phase := f.Run("demo-1")["phase"]; phase == "local-verified" {
		t.Errorf("the run moved on to local-verified")
	}
	if events := workerEvents(f); len(events) != 0 {
		t.Errorf("worker events %v, want none", events)
	}
	if n := len(f.Sessions()); n != 1 {
		t.Errorf("%d sessions, want 1", n)
	}
	if !strings.Contains(strings.Join(f.NoteLines(), "\n"), "did not move the run") {
		t.Errorf("notes %q do not say the step did not move the run", f.NoteLines())
	}
}

func TestAStepTheFactoryCannotCompleteIsNotRetriedInTheSameInvocation(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{OmpMode: "never"})
	if !strings.Contains(f.Last.Stdout, "analyzer no-call") {
		t.Errorf("stdout lacks 'analyzer no-call':\n%s", f.Last.Stdout)
	}
	if n := len(f.Sessions()); n != 1 {
		t.Errorf("%d sessions, want 1", n)
	}
	if !strings.Contains(strings.Join(f.NoteLines(), "\n"), "did not move the run") {
		t.Errorf("notes %q do not say the step did not move the run", f.NoteLines())
	}
}

func TestARateLimitedSessionUsesNoAttemptAndRunsAgainAfterABackoff(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{OmpMode: "rate-limit", Args: []string{"--backoff-base", "0.5"},
		Env: map[string]string{"FAKE_OMP_RATE_LIMITS": "1"}})
	wantPhase(t, f, "local-verified")
	out := f.Last.Stdout
	for _, want := range []string{"demo-1: analyzer: analyze -> analyzer rate-limited:", "demo-1: rate limited; trying again in 0.5s"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "did not move the run") {
		t.Errorf("a rate limit was reported as a step that did not move the run:\n%s", out)
	}
	if got := reviewersTogether(f.Roles()); !slices.Equal(got, tddRoles) {
		t.Errorf("roles = %v, want %v", got, tddRoles)
	}
	if n := len(f.Sessions()); n != len(tddRoles)+1 {
		t.Errorf("%d sessions, want %d: the rate-limited one and one for each role", n, len(tddRoles)+1)
	}
	if slices.Contains(f.EventTypes("demo-1"), "worker-output-rejected") {
		t.Errorf("a rate limit was recorded as a rejected output")
	}
	if notes := f.NoteLines(); !slices.Equal(notes, []string{"waiting demo-1: human: merge"}) {
		t.Errorf("notes = %q", notes)
	}
	sessions := f.Sessions()
	if gap := sessions[1].Start - sessions[0].Start; gap < 0.45 {
		t.Errorf("the rate-limited step started again %.2fs after it was refused, want the backoff of 0.5s", gap)
	}
}

func TestAPromptThatEndsOnAProviderErrorIsRequeuedToo(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{OmpMode: "rate-limit", Args: []string{"--backoff-base", "0.05"},
		Env: map[string]string{"FAKE_OMP_RATE_LIMITS": "1", "FAKE_OMP_RATE_STYLE": "stop",
			"FAKE_OMP_RATE_ERROR": `529 {"type":"overloaded_error"}`}})
	wantPhase(t, f, "local-verified")
	if !strings.Contains(f.Last.Stdout, "analyzer rate-limited: 529") {
		t.Errorf("stdout lacks 'analyzer rate-limited: 529':\n%s", f.Last.Stdout)
	}
}

func TestAStepTheProviderKeepsRefusingIsGivenUpOnAfterTheRetryCap(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{OmpMode: "rate-limit", Args: []string{"--backoff-base", "0.01", "--backoff-max", "0.02"}})
	if n, want := len(f.Sessions()), drive.MaxConsecutiveRateLimitRetries+1; n != want {
		t.Errorf("%d sessions, want %d", n, want)
	}
	if calls := f.Calls(); len(calls) != 0 {
		t.Errorf("the model was called: %+v", calls)
	}
	if phase := f.Run("demo-1")["phase"]; phase == "local-verified" {
		t.Errorf("the run moved on")
	}
	want := "rate limited 7 times"
	if !strings.Contains(strings.Join(f.NoteLines(), "\n"), want) {
		t.Errorf("notes %q lack %q", f.NoteLines(), want)
	}
}

func TestARestartedRunnerCarriesOnFromTheRunRecord(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{OmpMode: "loop"})
	if phase := f.Run("demo-1")["phase"]; phase == "local-verified" {
		t.Fatalf("the looping omp got the run to local-verified")
	}
	if err := os.WriteFile(f.Notes, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.Drive(runnerfix.Drive{})
	wantPhase(t, f, "local-verified")
	if notes := f.NoteLines(); !slices.Equal(notes, []string{"waiting demo-1: human: merge"}) {
		t.Errorf("notes = %q", notes)
	}
}

// supersedeHook is what the fake omp runs just before its first call: it stops the run and prepares
// it again with --supersede, then copies the new run's record and events to snap.
func supersedeHook(t *testing.T, f *runnerfix.Fixture, snap string) string {
	t.Helper()
	script := filepath.Join(f.Root, "supersede.sh")
	runnerfix.WriteFile(t, f.Root, "supersede.sh", "set -e\n"+
		f.Bin+"/t12 stop --home "+f.Home+" --task-id demo-1 --reason x\n"+
		f.Bin+"/t12 prepare --home "+f.Home+" --task "+f.TaskPath("demo-1")+" --supersede\n"+
		"mkdir "+snap+"\n"+
		"cp "+f.Home+"/runs/demo-1.json "+f.Home+"/runs/demo-1.events.jsonl "+snap+"/\n")
	return "sh " + script
}

func TestASupersededRunsInFlightOutputIsRefusedAndLoggedOnTheOldRun(t *testing.T) {
	t.Parallel()
	f := fixture(t, runnerfix.Options{})
	snap := filepath.Join(f.Root, "snap")
	f.Drive(runnerfix.Drive{OmpMode: "supersede", Env: map[string]string{"FAKE_OMP_BEFORE_CALL": supersedeHook(t, f, snap)}})
	out := f.Last.Stdout
	if !strings.Contains(out, "superseded") {
		t.Errorf("stdout does not say the run was superseded:\n%s", out)
	}
	if n := len(f.Sessions()); n != 1 {
		t.Errorf("%d sessions, want 1", n)
	}
	var before map[string]any
	if err := store.LoadJSON(filepath.Join(snap, "demo-1.json"), &before); err != nil {
		t.Fatal(err)
	}
	now := f.Run("demo-1")
	for _, key := range []string{"phase", "escalations", "budgets", "tdd"} {
		if !reflect.DeepEqual(now[key], before[key]) {
			t.Errorf("%s changed after the refused call: %v, was %v", key, now[key], before[key])
		}
	}
	if now["phase"] != "ready" {
		t.Errorf("phase = %v, want ready", now["phase"])
	}
	runs := filepath.Join(f.Home, "runs")
	if got, was := runnerfix.Lines(t, filepath.Join(runs, "demo-1.events.jsonl")), runnerfix.Lines(t, filepath.Join(snap, "demo-1.events.jsonl")); !slices.Equal(got, was) {
		t.Errorf("the refused call wrote to the new run's events")
	}
	archives, _ := filepath.Glob(filepath.Join(runs, "demo-1.superseded-*.events.jsonl"))
	if len(archives) != 1 {
		t.Fatalf("archived logs: %v, want one", archives)
	}
	events, err := model.ReadEvents(archives[0], "demo-1")
	if err != nil || len(events) == 0 {
		t.Fatalf("archived events: %v (%d)", err, len(events))
	}
	rejected := 0
	for _, e := range events {
		if e["type"] == "worker-output-rejected" {
			rejected++
		}
	}
	if rejected != 1 {
		t.Errorf("the old run has %d rejected outputs, want 1: the session must end at the first refusal, "+
			"not go back to the model", rejected)
	}
	last := events[len(events)-1]
	if last["type"] != "worker-output-rejected" {
		t.Errorf("the old run's last event is %v, want worker-output-rejected", last["type"])
	}
	oldID := model.Str(model.Obj(last["detail"])["run_id"])
	if oldID == "" || oldID == model.Str(now["run_id"]) {
		t.Errorf("the rejected event names run %q; the new run is %q", oldID, now["run_id"])
	}
	if !strings.Contains(out, oldID) {
		t.Errorf("stdout does not name the old run %s:\n%s", oldID, out)
	}
	prev := model.GenesisPrev("demo-1")
	for i, e := range events {
		content := map[string]any{}
		for k, v := range e {
			if k != "hash" {
				content[k] = v
			}
		}
		canonical, err := store.Canonical(content)
		if err != nil {
			t.Fatal(err)
		}
		if model.Int(e["seq"]) != i+1 || e["prev"] != prev || e["hash"] != store.SHA256(canonical) {
			t.Fatalf("archived event %d breaks the chain: %v", i+1, e)
		}
		prev = e["hash"].(string)
	}
}

func TestARunNobodySupersededTakesItsWorkersCallsWithItsRunID(t *testing.T) {
	t.Parallel()
	f := theDefaultRun(t)
	wantPhase(t, f, "local-verified")
	events := workerEvents(f)
	if len(events) == 0 || events[0] != "worker-output" {
		t.Errorf("worker events %v, want the first to be worker-output", events)
	}
}
