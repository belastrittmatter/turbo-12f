package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

// The unit tier of the lane tests is `go test` with a test-binary wrapper that keeps the tests of
// lane U1 running for 2.5 s, longer than the 2 s a command waits for a lock another command holds.
// Tests of the run's own worktree and of U2 are not slowed.
const slowU1 = "#!/bin/sh\ncase \"$PWD\" in *@U1*) sleep 2.5;; esac\nexec \"$@\"\n"

// laneFile is the file of one unit: F<name> returns zero until its lane makes it return one.
func laneFile(name string) string {
	return "package toy\n\nfunc F" + name + "() int {\n\treturn 0\n}\n"
}

// laneRecord is one record of the lane model's log.
type laneRecord struct {
	Role      string   `json:"role"`
	Unit      string   `json:"unit"`
	Start     float64  `json:"start"`
	End       float64  `json:"end"`
	Cwd       string   `json:"cwd"`
	SeesOther bool     `json:"sees_other"`
	_         struct{} `json:"-"`
}

func overlap(a, b laneRecord) bool { return a.Start < b.End && b.Start < a.End }

// laneFixture is a project with two modules, a task with two criteria that max_lanes 2 splits into
// units U1 (a.go) and U2 (b.go), and the lane model as the fake omp's delegate.
type laneFixture struct {
	*runnerfix.Fixture
	log string
}

func newLaneFixture(t runnerfix.T, root string, h record.Home) laneFixture {
	t.Helper()
	hooks := filepath.Join(root, "hooks")
	runnerfix.WriteFile(t, hooks, "slow-u1.sh", slowU1)
	if err := os.Chmod(filepath.Join(hooks, "slow-u1.sh"), 0o755); err != nil {
		t.Fatalf("%v", err)
	}
	f := runnerfix.New(t, root, bins, runnerfix.Options{
		Home:  h,
		Files: map[string]string{"a.go": laneFile("a"), "b.go": laneFile("b")},
		Tier:  []string{"go", "test", "-count=1", "-exec", filepath.Join(hooks, "slow-u1.sh"), "./..."}, ToolDirs: []string{hooks},
		Task: map[string]any{"title": "two modules", "acceptance_criteria": []any{"Fa returns 1", "Fb returns 1"},
			"touches": []any{"a.go", "b.go", "a_test.go", "b_test.go"}, "op_limit": 200, "attempt_limit": 20, "max_lanes": 2}})
	return laneFixture{f, filepath.Join(root, "lanes.log")}
}

func (l laneFixture) drive(t runnerfix.T, env map[string]string, ompMode string) {
	t.Helper()
	if env == nil {
		env = map[string]string{}
	}
	env["FAKE_LANE_LOG"] = l.log
	l.Drive(runnerfix.Drive{OmpMode: ompMode, Delegate: filepath.Join(bins, "lanemodel"),
		Args: []string{"--backoff-base", "0.1", "--backoff-max", "0.2"}, Env: env})
}

// modelLog is the lane model's records, of one unit when unit is not empty.
func (l laneFixture) modelLog(t runnerfix.T, unit string) []laneRecord {
	t.Helper()
	var records []laneRecord
	for _, line := range runnerfix.Lines(t, l.log) {
		var r laneRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("lane log: %v", err)
		}
		if unit == "" || r.Unit == unit {
			records = append(records, r)
		}
	}
	return records
}

func (l laneFixture) lane(t runnerfix.T, unit string) map[string]any {
	t.Helper()
	lane, err := model.LoadLane(l.H, "demo-1", unit)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return lane
}

var lanesRun runnerfix.Shared

// theLanesRun is one drive of the two-lane task; the tests that read how it went share it.
func theLanesRun(t *testing.T) laneFixture {
	t.Helper()
	var l laneFixture
	sh := sharedHomeOf(t, &lanesRun)
	f := lanesRun.Get(t, func(rt runnerfix.T) *runnerfix.Fixture {
		slot(t)
		l = newLaneFixture(rt, sh.root, sh.h)
		l.drive(rt, nil, "")
		return l.Fixture
	})
	return laneFixture{f, filepath.Join(f.Root, "lanes.log")}
}

func TestTwoLanesStepAtTheSameTimeAndStayOutOfEachOthersWorktree(t *testing.T) {
	t.Parallel()
	l := theLanesRun(t)
	for _, unit := range []string{"U1", "U2"} {
		lane := l.lane(t, unit)
		var statuses []string
		for _, item := range model.List(lane["items"]) {
			statuses = append(statuses, model.Str(model.Obj(item)["status"]))
		}
		if lane["step"] != "final" || !slices.Equal(statuses, []string{"done"}) {
			t.Errorf("%s: step %v, items %v, want final and [done]\n%s", unit, lane["step"], statuses, l.Last.Out())
		}
	}
	reds := map[string]laneRecord{}
	for _, unit := range []string{"U1", "U2"} {
		records := l.modelLog(t, unit)
		if len(records) == 0 {
			t.Fatalf("the model never ran for %s", unit)
		}
		reds[unit] = records[0]
	}
	if reds["U1"].Role != "red" || reds["U2"].Role != "red" || !overlap(reds["U1"], reds["U2"]) {
		t.Errorf("the first sessions of the lanes are %+v, want two reds that overlap in time", reds)
	}
	for _, r := range l.modelLog(t, "U1") {
		checkLaneSession(t, l, r)
	}
	for _, r := range l.modelLog(t, "U2") {
		checkLaneSession(t, l, r)
	}
	files := map[string][]string{}
	for _, row := range model.List(l.Run("demo-1")["lanes"]) {
		lane := model.Obj(row)
		out, err := gitOutput(l.Repo, "diff", "--name-only", model.Str(lane["fork_commit"]), model.Str(lane["tip"]))
		if err != nil {
			t.Fatalf("git diff: %v\n%s", err, out)
		}
		names := strings.Fields(out)
		slices.Sort(names)
		files[model.Str(lane["unit"])] = names
	}
	if !slices.Equal(files["U1"], []string{"a.go", "a_test.go"}) || !slices.Equal(files["U2"], []string{"b.go", "b_test.go"}) {
		t.Errorf("files each lane changed: %v, want a.go and a_test.go for U1, b.go and b_test.go for U2", files)
	}
}

func checkLaneSession(t *testing.T, l laneFixture, r laneRecord) {
	t.Helper()
	if r.SeesOther {
		t.Errorf("%s session of %s saw the other lane's work: %+v", r.Role, r.Unit, r)
	}
	if r.Role == "red" {
		want, _ := filepath.EvalSymlinks(filepath.Join(l.Home, "worktrees", "demo-1@"+r.Unit))
		if got, _ := filepath.EvalSymlinks(r.Cwd); got != want {
			t.Errorf("red of %s ran in %s, want its lane worktree %s", r.Unit, r.Cwd, want)
		}
	} else if !strings.HasPrefix(filepath.Base(r.Cwd), "blind-") {
		t.Errorf("%s of %s ran in %s, want a blind worktree", r.Role, r.Unit, r.Cwd)
	}
}

func TestLaneStepsAreLoggedByUnitAndASiblingWhoseTestsOutlastTheLockWaitDoesNotMakeActsBusy(t *testing.T) {
	t.Parallel()
	l := theLanesRun(t)
	out := l.Last.Stdout
	for _, want := range []string{"demo-1: analyzer: analyze ->", "demo-1@U1: red: red ->", "demo-1@U2: green: green ->"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"lanes: in flight ->", "busy"} {
		if strings.Contains(out, not) {
			t.Errorf("stdout has %q:\n%s", not, out)
		}
	}
	if slices.Contains(l.EventTypes("demo-1"), "worker-output-rejected") {
		t.Errorf("a call was rejected: a lane's act did not get through")
	}
	for _, unit := range []string{"U1", "U2"} {
		if step := l.lane(t, unit)["step"]; step != "final" {
			t.Errorf("%s step = %v, want final", unit, step)
		}
	}
	if problems := model.VerifyChain(l.H, l.Run("demo-1")); len(problems) != 0 {
		t.Errorf("the event chain is broken: %v", problems)
	}
}

func TestTwoLanesIntegrateAndTheRunReachesLocalVerified(t *testing.T) {
	t.Parallel()
	l := theLanesRun(t)
	out := l.Last.Stdout
	record := l.Run("demo-1")
	if record["phase"] != "local-verified" {
		t.Fatalf("phase = %v, want local-verified\n%s", record["phase"], out)
	}
	var got []string
	for _, row := range model.List(record["lanes"]) {
		lane := model.Obj(row)
		got = append(got, model.Str(lane["unit"])+":"+model.Str(lane["status"]))
	}
	if !slices.Equal(got, []string{"U1:merged", "U2:merged"}) {
		t.Errorf("lanes = %v, want both merged", got)
	}
	if notes := l.NoteLines(); !slices.Equal(notes, []string{"waiting demo-1: human: merge"}) {
		t.Errorf("notes = %q", notes)
	}
	if strings.Contains(out, "did not move the run") {
		t.Errorf("a step did not move the run:\n%s", out)
	}
	for _, unit := range []string{"U1", "U2"} {
		if want := "demo-1@" + unit + ": tdd-step: integrate ->"; !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	worktree := model.Str(record["worktree"])
	for _, name := range []string{"a", "b"} {
		text, err := os.ReadFile(filepath.Join(worktree, name+".go"))
		if err != nil || !strings.Contains(string(text), "return 1") {
			t.Errorf("%s.go in the run's worktree (%v):\n%s", name, err, text)
		}
		if _, err := os.Stat(filepath.Join(worktree, name+"_test.go")); err != nil {
			t.Errorf("%s_test.go is not in the run's worktree: %v", name, err)
		}
	}
	if problems := model.VerifyChain(l.H, record); len(problems) != 0 {
		t.Errorf("the event chain is broken: %v", problems)
	}
}

func TestARateLimitedAnalyzerIsRetriedAndTheLanesStopOverlappingAfterThePoolIsLowered(t *testing.T) {
	t.Parallel()
	slot(t)
	l := newLaneFixture(t, t.TempDir(), recordtest.New(t))
	l.drive(t, map[string]string{"FAKE_OMP_RATE_LIMITS": "1"}, "rate-limit")
	out := l.Last.Stdout
	for _, want := range []string{"analyzer rate-limited", "demo-1: rate limited; trying again in 0.1s"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "did not move the run: analyzer") {
		t.Errorf("the rate-limited analyzer was given up on:\n%s", out)
	}
	if n, want := len(l.Sessions()), len(l.modelLog(t, ""))+1; n != want {
		t.Errorf("%d omp sessions, want %d: one per model call and the rate-limited one", n, want)
	}
	if slices.Contains(l.EventTypes("demo-1"), "worker-output-rejected") {
		t.Errorf("a call was rejected")
	}
	for _, unit := range []string{"U1", "U2"} {
		if step := l.lane(t, unit)["step"]; step != "final" {
			t.Errorf("%s step = %v, want final\n%s", unit, step, out)
		}
	}
	var sessions []laneRecord
	units := map[string]bool{}
	for _, r := range l.modelLog(t, "") {
		if r.Unit != "" {
			sessions = append(sessions, r)
			units[r.Unit] = true
		}
	}
	if len(units) != 2 {
		t.Errorf("lane sessions ran for units %v, want both", units)
	}
	for i, a := range sessions {
		for _, b := range sessions[i+1:] {
			if overlap(a, b) {
				t.Errorf("lane sessions overlapped after the pool was lowered: %+v and %+v", a, b)
			}
		}
	}
}
