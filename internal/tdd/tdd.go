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

var TDDLimitS = int(runner.UnitLimit / time.Second)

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
	Merge(branch, message string) (commit string, conflicts []string, err error)
}

type Outcome struct {
	ExitCode    int
	Output      string
	Ref         map[string]any
	TimedOut    bool
	Slow        bool
	BuildFailed bool
	DurationS   float64
}

func (o Outcome) Passed() bool { return !o.BuildFailed && !o.TimedOut && !o.Slow && o.ExitCode == 0 }

type Host interface {
	RunTier(commit, tier string, argv []string, name string) (Outcome, error)
	RunLint(commit string, argv []string, name string) (Outcome, error)
	Save(event string, detail map[string]any) error
}

type LaneHost interface {
	Home() string
	Host
	StartLane(lane map[string]any, fork string) error
	LaneRepo(lane map[string]any) Repo
	Lanes() ([]map[string]any, error)
	SaveLanes(event string, detail map[string]any, lanes ...map[string]any) error
	WriteEvidence(name string, data []byte) (map[string]any, error)
}

type Engine struct {
	Home record.Home
	Run  model.Run
	Host Host
	Repo Repo
	Lane map[string]any
}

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

type refusal struct {
	exitCode any
	tail     []string
	output   string
	evidence map[string]any
	item     any
	nextStep string
}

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

func tierCommand(tdd map[string]any, tier string) []string {
	return model.StringList(model.Obj(model.Obj(tdd["tiers"])[tier])["command"])
}

func tierGlobs(tdd map[string]any, tier string) []string {
	return model.StringList(model.Obj(model.Obj(tdd["tiers"])[tier])["globs"])
}

func TierNames(tdd map[string]any) []string {
	var names []string
	for _, name := range []string{"unit", "e2e"} {
		if _, ok := model.Obj(tdd["tiers"])[name]; ok {
			names = append(names, name)
		}
	}
	return names
}

func TestGlobs(tdd map[string]any) []string {
	var all []string
	for _, name := range TierNames(tdd) {
		all = append(all, tierGlobs(tdd, name)...)
	}
	return all
}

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

func limitS(string) int { return TDDLimitS }
