package lanesim

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// TestsFn decides what a run of a tier over the files of a commit looks like.
type TestsFn func(files map[string]string, tier string, argv []string) tdd.Outcome

// Passing is a run that passed in no time.
func Passing() tdd.Outcome { return tdd.Outcome{} }

// Failing is a run that failed with output.
func Failing(output string) tdd.Outcome { return tdd.Outcome{ExitCode: 1, Output: output} }

// Save is one event the engine saved, with the unit it was saved for ("" for the run's) and the
// tdd step of that record when it was saved.
type Save struct {
	Event  string
	Detail map[string]any
	Unit   string
	Step   string
}

// HostRun is one tier or lint run the host was asked for.
type HostRun struct {
	Commit, Tier, Name, Unit string
	Argv                     []string
	Lint                     bool
}

// Options shape a Sim; the zero value is a repo with a tests/ folder and one unit tier.
type Options struct {
	Files map[string]string
	// Tiers is the JSON of the tiers object.
	Tiers string
	// Task is merged over the keys the tdd record is built from (max_lanes, refactor_skip_max_lines,
	// test_report, ...); Run over the run record; Budgets over its budgets.
	Task, Run, Budgets map[string]any
	Criteria           []any
	Tests, Lint        TestsFn
	// SuiteS is the unit tier's duration prepare measured on the base commit.
	SuiteS float64
}

// Sim is a run record, its repository (an in-memory worktree for the run and one for each lane)
// and a host that records what the engine saved. Engine(unit) is a TDD engine for a lane, or for
// the run (integration included) when unit is "".
type Sim struct {
	T        *testing.T
	Run      model.Run
	Main     *World
	Base     string
	Lanes    map[string]map[string]any
	Worlds   map[string]*World
	Tests    TestsFn
	Lint     TestsFn
	Saves    []Save
	Runs     []HostRun
	Evidence map[string][]byte
	mu       sync.Mutex
	home     *record.Home
}

// DefaultFiles is a repo with an app and a tests folder.
var DefaultFiles = map[string]string{"app.py": "x = 0\n", "tests/__init__.py": ""}

// New is a run at the `ready` phase built the way prepare builds it.
func New(t *testing.T, o Options) *Sim {
	t.Helper()
	files := o.Files
	if files == nil {
		files = DefaultFiles
	}
	tiers := o.Tiers
	if tiers == "" {
		tiers = `{"unit": {"command": ["test"], "globs": ["tests/**"]}}`
	}
	var tierMap any
	if err := store.Decode([]byte(tiers), &tierMap); err != nil {
		t.Fatal(err)
	}
	task := map[string]any{
		"tiers": tierMap, "lint_command": nil, "assertion_pattern": "AssertionError", "failure_count_pattern": nil,
		"red_stub_max_lines": 10, "refactor_skip_max_lines": 0,
	}
	maps.Copy(task, o.Task)
	prof := profile.Profile{BuildTimeoutS: 300, QCTimeoutS: 1800, TestReport: "text"}
	if r, ok := o.Task["test_report"].(string); ok {
		prof.TestReport = r
	}
	main := NewRepo("task/demo-1", files)
	base, _ := main.Head()
	record, err := model.NewTDD(prof, task, base, model.DefaultMaxLanes)
	if err != nil {
		t.Fatal(err)
	}
	criteria := o.Criteria
	if criteria == nil {
		criteria = []any{"c0", "c1", "c2"}
	}
	budgets := map[string]any{"attempt_limit": 20, "cycle_limit": 50, "ops_used": 0, "op_limit": 200,
		"repairs_used": 0, "repair_cap": 3, "time_limit_s": 3600, "started_at": model.NowS()}
	maps.Copy(budgets, o.Budgets)
	run := model.Run{
		"task_id": "demo-1", "phase": "ready", "worktree": "/home/worktrees/demo-1", "branch": "task/demo-1",
		"base_commit": base, "trunk_commit": base, "protected_paths": []any{}, "security_review_paths": []any{},
		"acceptance_criteria": criteria, "static": []any{}, "reviews": []any{}, "candidate": nil,
		"escalations": []any{}, "touches": nil, "budgets": budgets, "tdd": record,
		"prepare": map[string]any{"unit": map[string]any{"observation": map[string]any{"duration_s": o.SuiteS}}},
	}
	maps.Copy(run, o.Run)
	return &Sim{T: t, Run: run, Main: main, Base: base, Lanes: map[string]map[string]any{}, Worlds: map[string]*World{},
		Tests: o.Tests, Lint: o.Lint, Evidence: map[string][]byte{}}
}

// Home is a state home (its own database schema, made on first use) holding the evidence the engine has written so
// far as the evidence of run demo-1, for the calls that read evidence back from the database. The sim itself keeps
// evidence in memory; this copies it, so call it after the evidence exists.
func (s *Sim) Home() record.Home {
	s.T.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.home == nil {
		h := recordtest.New(s.T)
		s.home = &h
	}
	for name, data := range s.Evidence {
		if _, err := evidence.Write(*s.home, model.TaskID(s.Run), name, data); err != nil {
			s.T.Fatal(err)
		}
	}
	return *s.home
}

// TDD is the run's tdd record.
func (s *Sim) TDD() map[string]any { return model.Obj(s.Run["tdd"]) }

// Lane is a lane's record.
func (s *Sim) Lane(unit string) map[string]any { return s.Lanes[unit] }

// Engine is a TDD engine for the lane `unit`, or for the run when unit is "".
func (s *Sim) Engine(unit string) tdd.Engine {
	if unit == "" {
		return tdd.Engine{Run: s.Run, Host: &Host{sim: s}, Repo: s.Main}
	}
	return tdd.Engine{Run: s.Run, Host: &Host{sim: s, unit: unit}, Repo: s.Worlds[unit], Lane: s.Lanes[unit]}
}

// Events are the saved event types, in order.
func (s *Sim) Events() []string {
	var out []string
	for _, save := range s.Saves {
		out = append(out, save.Event)
	}
	return out
}

// Details are the details of every saved event of a type, in order.
func (s *Sim) Details(event string) []map[string]any {
	var out []map[string]any
	for _, save := range s.Saves {
		if save.Event == event {
			out = append(out, save.Detail)
		}
	}
	return out
}

// Detail is the detail of the last saved event of a type (nil when none).
func (s *Sim) Detail(event string) map[string]any {
	all := s.Details(event)
	if len(all) == 0 {
		return nil
	}
	return all[len(all)-1]
}

// Units are the lanes' unit ids, sorted.
func (s *Sim) Units() []string {
	var units []string
	for u := range s.Lanes {
		units = append(units, u)
	}
	slices.Sort(units)
	return units
}

// Host is the engine's Host and LaneHost over a Sim; unit says whose saves they are.
type Host struct {
	sim  *Sim
	unit string
}

var _ tdd.LaneHost = (*Host)(nil)

func (h *Host) outcome(commit, name string, argv []string, tier string, lint bool) tdd.Outcome {
	fn := h.sim.Tests
	if lint {
		fn = h.sim.Lint
	}
	out := Passing()
	if fn != nil {
		out = fn(h.sim.Main.FilesAt(commit), tier, argv)
	}
	out.Ref = map[string]any{"name": name, "observation": map[string]any{
		"exit_code": out.ExitCode, "timed_out": out.TimedOut, "duration_s": out.DurationS}}
	return out
}

func (h *Host) RunTier(commit, tier string, argv []string, name string) (tdd.Outcome, error) {
	h.sim.mu.Lock()
	defer h.sim.mu.Unlock()
	h.sim.Runs = append(h.sim.Runs, HostRun{Commit: commit, Tier: tier, Name: name, Unit: h.unit, Argv: argv})
	return h.outcome(commit, name, argv, tier, false), nil
}

func (h *Host) RunLint(commit string, argv []string, name string) (tdd.Outcome, error) {
	h.sim.mu.Lock()
	defer h.sim.mu.Unlock()
	h.sim.Runs = append(h.sim.Runs, HostRun{Commit: commit, Name: name, Unit: h.unit, Argv: argv, Lint: true})
	return h.outcome(commit, name, argv, "", true), nil
}

func (h *Host) Save(event string, detail map[string]any) error {
	return h.SaveLanes(event, detail)
}

func (h *Host) SaveLanes(event string, detail map[string]any, lanes ...map[string]any) error {
	h.sim.mu.Lock()
	defer h.sim.mu.Unlock()
	for _, lane := range lanes {
		h.sim.Lanes[model.Str(lane["unit"])] = lane
		model.SyncLaneRow(h.sim.Run, lane)
	}
	record := h.sim.TDD()
	if h.unit != "" {
		record = h.sim.Lanes[h.unit]
		model.SyncLaneRow(h.sim.Run, record)
	}
	h.sim.Saves = append(h.sim.Saves, Save{event, detail, h.unit, model.Str(record["step"])})
	return nil
}

func (h *Host) Home() string { return "/home" }

func (h *Host) Lanes() ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(h.sim.Lanes))
	for _, u := range h.sim.Units() {
		out = append(out, h.sim.Lanes[u])
	}
	return out, nil
}

func (h *Host) LaneRepo(lane map[string]any) tdd.Repo { return h.sim.Worlds[model.Str(lane["unit"])] }

func (h *Host) StartLane(lane map[string]any, fork string) error {
	unit := model.Str(lane["unit"])
	h.sim.Worlds[unit] = h.sim.Main.AddWorktree(model.Str(lane["branch"]), fork)
	return nil
}

func (h *Host) WriteEvidence(name string, data []byte) (map[string]any, error) {
	h.sim.Evidence[name] = data
	return map[string]any{"name": name, "path": "/home/evidence/" + name, "sha256": store.SHA256(data), "bytes": len(data),
		"provenance": evidence.Provenance}, nil
}

// String is a one-line description of the sim's lanes, for failure messages.
func (s *Sim) String() string {
	var out strings.Builder
	for _, u := range s.Units() {
		l := s.Lanes[u]
		fmt.Fprintf(&out, "%s:%v/%v ", u, l["status"], l["step"])
	}
	return out.String()
}
