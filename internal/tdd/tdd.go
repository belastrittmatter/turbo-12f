// Package tdd is the deterministic TDD engine: what the core does with each tool
// call of the analyzer, red, green and refactor roles, and with the final step.
//
// No role grades its own work. A role proposes (a test list, a red test, a
// patch); this package checks the proposal against git and the project's test and
// lint commands, then moves the loop to its next step or refuses with an error the
// same role can act on. Green and refactor work blind: their errors are sanitized
// here so no test path, test name or test list reaches them.
//
// The package imports nothing of the command line. The caller hands each handler
// an Engine: the run record, the worktree's git (Repo) and a Host that runs a test
// tier or the lint command on a commit and saves the run with an event. Every
// handler saves before it returns an error, so a refusal is on record. Handlers
// change the run in place and return the message the command prints; a refusal is
// an error.
//
// A handler works on a lane: a tdd record, the worktree it lives in and the unit
// it belongs to. The serial run is the implicit lane (the run's tdd record and
// worktree, no unit).
package tdd

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const (
	OutputChars   = 4000
	FailureLines  = 40
	FallbackLines = 10
	FileListLimit = 200
	NoNewCommit   = "no-new-commit"
	RedundantTag  = "redundant:"
	unitTier      = "unit"
)

// TDDLimitS is the unit tier's time limit in seconds, as the analyzer's context states it. It
// is the runner's constant, not a setting.
var TDDLimitS = int(runner.UnitLimit / time.Second)

// Repo is one worktree's git. The real one is gitio.Tree; unit tests pass an in-memory fake.
type Repo interface {
	IsRepo() bool
	CurrentBranch() (string, error)
	Head() (string, error)
	IsClean() (bool, error)
	FileExists(path string) bool
	ExistsAt(commit, path string) bool
	DirtyPaths() ([]string, error)
	CommitAll(message string) (string, error)
	DiffNumstat(a, b string) ([]gitio.FileLines, error)
	ChangedLines(a, b string, keep func(path string) bool) (int, error)
	BlobMap(commit string, keep func(path string) bool) (map[string]string, error)
	MoveBranchTo(commit string) error
	ResetHard(commit string) error
	ApplyPatch(patch string) error
	ChangedPaths(a, b string) ([]string, error)
	MergeBase(a, b string) (string, error)
	DiffStat(a, b string, paths []string) (string, error)
	TrackedFiles() ([]string, error)
	// Merge merges branch into the checked-out branch with a merge commit and returns it. A merge that
	// cannot complete is aborted: no commit, and the conflicting files (or git's message) instead.
	Merge(branch, message string) (commit string, conflicts []string, err error)
}

// Outcome is what running a tier or the lint command on a commit observed.
type Outcome struct {
	ExitCode int
	// Output is stdout and stderr together; the build's when the build failed.
	Output string
	// Ref is the evidence the run was stored as.
	Ref map[string]any
	// TimedOut: the test process was killed at its limit.
	TimedOut bool
	// Slow: the tier ran past its time limit (killed at it, or finished after it).
	Slow bool
	// BuildFailed: test_build_command did not succeed, so the tests did not run.
	BuildFailed bool
	DurationS   float64
}

// Passed is a run that ran, in time, and succeeded.
func (o Outcome) Passed() bool { return !o.BuildFailed && !o.TimedOut && !o.Slow && o.ExitCode == 0 }

// Host is what an Engine needs from outside: the test runs and the run's persistence.
type Host interface {
	// RunTier runs test_build_command untimed, then the tier's command on the commit
	// under the tier's time limit, and stores the observation as evidence `name`.
	RunTier(commit, tier string, argv []string, name string) (Outcome, error)
	// RunLint runs the lint command on the commit and stores the observation as evidence `name`.
	RunLint(commit string, argv []string, name string) (Outcome, error)
	// Save persists the run and appends an event.
	Save(event string, detail map[string]any) error
}

// LaneHost is what the parallel lanes need beyond Host. A Host that is not a LaneHost cannot
// start a lane or integrate one.
type LaneHost interface {
	// Home is the state home the lanes' worktrees live under.
	Home() string
	Host
	// StartLane makes the lane's branch and worktree from fork, replacing what a crashed step left,
	// and links the declared dependencies in.
	StartLane(lane map[string]any, fork string) error
	// LaneRepo is the git of the lane's worktree.
	LaneRepo(lane map[string]any) Repo
	// Lanes is every lane record of the run, as saved.
	Lanes() ([]map[string]any, error)
	// SaveLanes persists the run, the lane records and one event, as one change.
	SaveLanes(event string, detail map[string]any, lanes ...map[string]any) error
	// WriteEvidence stores data as evidence `name`.
	WriteEvidence(name string, data []byte) (map[string]any, error)
}

// Engine is one run's handlers. With Lane set it works on that lane record (its worktree is Repo)
// and Host saves through the lane; without, on the run's own tdd record.
type Engine struct {
	// Home is the state home the run's evidence is read from.
	Home record.Home
	Run  model.Run
	Host Host
	Repo Repo
	Lane map[string]any
}

// lane is what a handler works on. scoped lanes may write only owns (production files) and tests;
// an integration green is scoped to the merged units' files but belongs to no unit.
type lane struct {
	tdd         map[string]any
	repo        Repo
	worktree    string
	unit        string
	scoped      bool
	owns, tests []string
}

func (e Engine) lane() lane {
	if e.Lane != nil {
		return lane{tdd: e.Lane, repo: e.Repo, worktree: model.Str(e.Lane["worktree"]), unit: model.Str(e.Lane["unit"]),
			scoped: true, owns: model.StringList(e.Lane["owns"]), tests: model.StringList(e.Lane["tests"])}
	}
	return lane{tdd: model.Obj(e.Run["tdd"]), repo: e.Repo, worktree: model.Str(e.Run["worktree"])}
}

func repr(v any) string { return profile.Repr(v) }

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func lastOutput(text string) string {
	if len(text) <= OutputChars {
		return text
	}
	return text[len(text)-OutputChars:]
}

func tail(output string) []string {
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if output == "" {
		return []string{}
	}
	return lines[max(0, len(lines)-FailureLines):]
}

// enter checks the call fits the run's phase and step and returns the lane it works on.
func (e Engine) enter(steps ...string) (lane, error) {
	if e.Lane != nil {
		l := e.lane()
		status := model.Str(l.tdd["status"])
		step := model.Str(l.tdd["step"])
		if model.Str(e.Run["phase"]) != "tdd" || status != "active" || !slices.Contains(steps, step) {
			return lane{}, fmt.Errorf("this call needs tdd step %s; lane %s is %s, step %s, in a run in phase %s",
				strings.Join(steps, " or "), l.unit, repr(status), repr(step), repr(model.Str(e.Run["phase"])))
		}
		return l, nil
	}
	tdd := model.Obj(e.Run["tdd"])
	if tdd == nil {
		return lane{}, fmt.Errorf("this run has no tdd state; it was not prepared for the tdd lane")
	}
	phase := model.Str(e.Run["phase"])
	phaseOK := phase == "tdd" || (phase == "ready" && (slices.Contains(steps, "analyzer") || slices.Contains(steps, EngineerStep)))
	step := model.Str(tdd["step"])
	if !phaseOK || !slices.Contains(steps, step) {
		return lane{}, fmt.Errorf("this call needs tdd step %s; the run is in phase %s, step %s",
			strings.Join(steps, " or "), repr(phase), repr(step))
	}
	return e.lane(), nil
}

// atLastGood checks the worktree is a git repo at the last good commit, and clean when asked.
func (e Engine) atLastGood(l lane, requireClean bool) error {
	if !l.repo.IsRepo() {
		return fmt.Errorf("worktree missing or not a git repo: %s", l.worktree)
	}
	lastGood := model.Str(l.tdd["last_good_commit"])
	head, err := l.repo.Head()
	if err != nil {
		return err
	}
	if head != lastGood {
		return fmt.Errorf("worktree HEAD %.12s is not the last good commit %.12s", head, lastGood)
	}
	if requireClean {
		clean, err := l.repo.IsClean()
		if err != nil {
			return err
		}
		if !clean {
			return fmt.Errorf("worktree has uncommitted changes")
		}
	}
	return nil
}

func (e Engine) bumpOp(l lane) {
	if l.unit == "" {
		model.BumpOp(e.Run)
		return
	}
	l.tdd["ops_used"] = model.Int(l.tdd["ops_used"]) + 1
}

func accepted(tdd map[string]any, step string) {
	model.Obj(tdd["attempts"])[step] = 0
	tdd["last_error"] = nil
}

// pause stops the run for a human and saves it; a lane's pause stops that lane only. kind says
// why; extra is more fields of the question (a lane budget names its dimension).
func (e Engine) pause(l lane, question, kind string, extra map[string]any) error {
	if l.unit == "" {
		if err := model.Pause(e.Run, question, kind); err != nil {
			return err
		}
		return e.Host.Save("human-contact", map[string]any{"question": question, "kind": kind})
	}
	entry := map[string]any{"question": question, "kind": kind, "asked_at": model.NowS(), "answer": nil, "answered_at": nil}
	for k, v := range extra {
		entry[k] = v
	}
	l.tdd["escalations"] = append(model.List(l.tdd["escalations"]), entry)
	l.tdd["status"] = "paused"
	return e.Host.Save("human-contact", map[string]any{"question": question, "kind": kind})
}

// refusal is what a refused step records besides its message.
type refusal struct {
	exitCode any
	tail     []string
	output   string
	evidence map[string]any
	item     any
	nextStep string
}

// refuse records a refused step: the error the role sees, the attempt it costs, and the
// event. Past the attempt limit the run pauses for a human instead of returning an error;
// the returned message then says so.
func (e Engine) refuse(l lane, step, event, check, message string, r refusal) (string, error) {
	tdd := l.tdd
	if r.nextStep != "" {
		tdd["step"] = r.nextStep
		if l.unit != "" {
			tdd["status"], tdd["finished_at"] = "active", nil
		}
	}
	attempts := model.BumpAttempt(tdd, step)
	lines := r.tail
	if lines == nil {
		lines = tail(r.output)
	}
	tdd["last_error"] = map[string]any{"check": check, "message": message, "exit_code": r.exitCode, "tail": model.Anys(lines)}
	var evidence any
	if r.evidence != nil {
		evidence = r.evidence
	}
	err := e.Host.Save(event, map[string]any{
		"step": step, "check": check, "message": message, "exit_code": r.exitCode,
		"output": lastOutput(strings.Join(lines, "\n")), "evidence": evidence, "item": r.item, "attempt": attempts})
	if err != nil {
		return "", err
	}
	limit := model.Int(model.Obj(e.Run["budgets"])["attempt_limit"])
	if attempts > limit {
		question := fmt.Sprintf("%s was refused %d times (last check: %s); the attempt limit is %d. A human must look.",
			step, attempts, check, limit)
		if err := e.pause(l, question, "attempt-limit", nil); err != nil {
			return "", err
		}
		return "paused: " + question, nil
	}
	return "", fmt.Errorf("refusing %s: %s", step, message)
}

// tierCommand is the argv of a tier in the run's tdd record.
func tierCommand(tdd map[string]any, tier string) []string {
	return model.StringList(model.Obj(model.Obj(tdd["tiers"])[tier])["command"])
}

// tierGlobs are the globs of one tier's test files.
func tierGlobs(tdd map[string]any, tier string) []string {
	return model.StringList(model.Obj(model.Obj(tdd["tiers"])[tier])["globs"])
}

// TierNames are the tiers the run has, in the fixed order unit, e2e.
func TierNames(tdd map[string]any) []string {
	var names []string
	for _, name := range []string{"unit", "e2e"} {
		if _, ok := model.Obj(tdd["tiers"])[name]; ok {
			names = append(names, name)
		}
	}
	return names
}

// TestGlobs are the globs of every tier: the files that count as tests.
func TestGlobs(tdd map[string]any) []string {
	var all []string
	for _, name := range TierNames(tdd) {
		all = append(all, tierGlobs(tdd, name)...)
	}
	return all
}

// SuiteSeconds is the latest measured time of the whole unit tier: the last run's, or
// the one prepare measured on the base commit. Zero when neither exists.
func SuiteSeconds(run model.Run) float64 {
	if tdd := model.Obj(run["tdd"]); tdd != nil {
		if s, ok := tdd["unit_suite_s"]; ok && s != nil {
			return model.Float(s)
		}
	}
	unit := model.Obj(model.Obj(run["prepare"])["unit"])
	return model.Float(model.Obj(unit["observation"])["duration_s"])
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// limitS is the time limit of a fast tier in seconds.
func limitS(string) int { return TDDLimitS }
