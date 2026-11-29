// Package drive is the omp runner: it drives runs to local-verified, or to a human, with no one in
// the inner loop.
//
// Plain code routes every step. Each pass admits queued tasks through `t12-queue`, then takes each
// run's `next` from `t12 board --json`:
//
//   - `tdd-step`, `qc` and `check` run as `t12` commands with no role and no session. No
//     model is called.
//   - Any other `<role>: ...` (analyzer, red, green, refactor, verifier, reviewer) is a worker step: one
//     `omp --mode rpc` session. `t12 context` builds the prompt, the role's tools are mounted as
//     host tools, and the final answer is a schema-checked tool call (parsed by host-tool) that
//     `t12 act` takes. A call `act` refuses goes back to the model in the same session, with the
//     error; one refused because the run was superseded while the session ran (`act --run-id`)
//     ends the session. The factory owns the prompt, the built-in tool list per role kind and a
//     guard extension, and keeps the whole frame stream as evidence.
//   - green and refactor are blind: omp runs in a worktree of the run with every test file (the
//     profile's test_globs) deleted, under a guard that denies the shell and anything outside it.
//     On `green_ready` or `refactor_done` the runner exports the worktree's change as a patch
//     and hands it to `t12 act --patch`. The blind worktree is removed after the step.
//   - The verifier (QC, after the e2e tier) works in a scratch worktree of the candidate with every file
//     visible. It drives the app by the project's verify skill and ends with `verification_done`;
//     the runner exports what it changed inside the skill folders as a patch, and the core keeps
//     that as evidence, never in the candidate.
//   - Both reviewers of a candidate run at once (two steps of one run in flight, the pool's width);
//     with the pool down to one they run in turn.
//   - A role the profile pins skills for (`context.skills`) gets exactly those: each is verified
//     against its pinned hash in the skills cache, mounted through a `--config` overlay with
//     every other skill provider off, and made readable under the guard. Other roles keep
//     `--no-skills`.
//   - Every session's transcript starts with a meta line: the mounted skills and the model and
//     thinking level passed to omp (null when omp's profile decides).
//   - A `local-verified` run whose profile names a `delivery` adapter is pushed, opened as a
//     change request, and recorded with `t12 deliver`. Without one the runner says it is ready to
//     deliver by hand. A failed step prints the command that retries it; an `uncertain` delivery
//     is never repeated and goes to `--notify-cmd` for `--resolves`.
//   - `human: ...`, `stopped: ...` and a spent budget are reported and skipped. The runner never
//     answers an escalation and never merges.
//   - Lane steps run at once, bounded by the run row's `max_lanes` and `--lane-cap`; integration
//     and every run-level step go one at a time per run.
//   - A session omprpc ends as `rate-limited` uses no attempt and does not mark the step as
//     stuck. The row is queued again after an exponential, capped backoff, and the pool is one
//     smaller for the rest of the invocation (never below one).
//
// The runner writes no state. The run records and event logs are the only state, so it can be
// killed at any point and started again anywhere.
package drive

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/fbreport"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/workspace"
)

// Superseded is what `t12 act` says about output of a run that was prepared again meanwhile.
const Superseded = "was superseded; its output is not accepted"

// Deterministic are the steps that run as `t12` commands with no role and no session.
var Deterministic = []string{"tdd-step", "check", "qc"}

// Forges are the change-request adapters: the adapter subcommand and the token it needs.
var Forges = map[string]struct{ Verb, TokenVar string }{
	"github":    {"create-pr", "GITHUB_TOKEN"},
	"gitlab":    {"create-mr", "GITLAB_TOKEN"},
	"bitbucket": {"create-pr", "BITBUCKET_TOKEN"},
}

// OmpConfig is how the workers are started.
type OmpConfig struct {
	Cmd          []string
	Profile      string
	Model        string
	MaxCost      *float64
	SkillsCache  string
	RoleModels   map[string]string
	RoleThinking map[string]string
}

// ModelFor is the role's own model, else the common one, else "" (the profile's).
func (o OmpConfig) ModelFor(role string) string {
	if m, ok := o.RoleModels[role]; ok {
		return m
	}
	return o.Model
}

func (o OmpConfig) ThinkingFor(role string) string { return o.RoleThinking[role] }

// Settings are the parts of the factory's config version that follow the runner and omp: the
// profile, the models (the common one, then each role's own) and the thinking levels. What the
// profile itself sets is not known here; a run with no model names the profile only.
func (o OmpConfig) Settings() []string {
	var settings []string
	if o.Profile != "" {
		settings = append(settings, "profile:"+o.Profile)
	}
	return append(settings, o.ModelSettings()...)
}

// ModelSettings returns only the model and thinking settings (for harnesses with no omp profile).
func (o OmpConfig) ModelSettings() []string {
	var settings []string
	if models := o.Model + roleList(o.Model != "", o.RoleModels); models != "" {
		settings = append(settings, "models:"+models)
	}
	if thinking := roleList(false, o.RoleThinking); thinking != "" {
		settings = append(settings, "thinking:"+thinking)
	}
	return settings
}

// roleList is `role=value` for each entry in role order, each led by a comma, the first only
// when more is true.
func roleList(more bool, entries map[string]string) string {
	roles := slices.Sorted(maps.Keys(entries))
	var list strings.Builder
	for _, role := range roles {
		if more {
			list.WriteString(",")
		}
		more = true
		list.WriteString(role + "=" + entries[role])
	}
	return list.String()
}

// Worktrees makes and removes the scratch worktrees a green, refactor or verifier session runs in:
// blind ones (hidden test files) for green and refactor, a plain one for the verifier.
type Worktrees interface {
	Blind(worktree, dest string, hidden []string) (base string, err error)
	Export(dest, base string, hidden []string) (patch string, err error)
	// ExportFolders is the change inside the folders only.
	ExportFolders(dest, base string, folders []string) (patch string, err error)
	Remove(dest string) error
}

type osWorktrees struct{}

func (osWorktrees) Blind(worktree, dest string, hidden []string) (string, error) {
	return workspace.BlindWorktree(worktree, dest, hidden)
}

func (osWorktrees) Export(dest, base string, hidden []string) (string, error) {
	return workspace.ExportPatch(dest, base, hidden)
}

func (osWorktrees) ExportFolders(dest, base string, folders []string) (string, error) {
	return workspace.ExportFolders(dest, base, folders)
}

func (osWorktrees) Remove(dest string) error { return workspace.Remove(dest) }

// Driver is one runner invocation. New fills the parts that are the same everywhere; a test
// replaces Cmd, Worktrees, Session, FB, Sleep, Now and NewSessionID.
type Driver struct {
	// Home is the factory's state: its database, and the scratch root the runner's subprocesses get as --home.
	Home record.Home
	// Queue is the directory of task files admitted each pass; "" admits none.
	Queue     string
	MaxActive int
	// NotifyCmd runs with each waiting message as its last argument.
	NotifyCmd []string
	Omp       OmpConfig
	Harness   string
	AgyCmd    []string
	BunBin    string
	RealHome  string
	RunsDir   string
	// BinDir holds t12, t12-queue and t12-adapter; the runner finds them nowhere else.
	BinDir string
	// Scratch holds the session files; Guard and Prompt are the guard extension and the worker
	// system prompt inside it; AgyGuardHook and AgyPrompt are the agy equivalents.
	Scratch, Guard, Prompt  string
	AgyGuardHook, AgyPrompt string

	LaneCap                 int
	BackoffBase, BackoffMax float64

	Cmd          Commander
	Worktrees    Worktrees
	Session      func(omprpc.Spec) omprpc.Outcome
	FB           fbreport.Exec
	FBDrain      time.Duration
	Getenv       func(string) string
	Environ      []string
	Sleep        func(time.Duration)
	Now          func() time.Time
	NewSessionID func() string
	Stdout       io.Writer
	Stderr       io.Writer

	// worktrees serialises blind worktree creation and removal: concurrent `git worktree add`
	// and `prune` in one repository race.
	worktrees sync.Mutex
	attempts  attempts
	runs      runsLogger
}

// New is a Driver with the real command runner, worktrees, omp session, clock and environment.
func New(home record.Home, omp OmpConfig, binDir, scratch string) *Driver {
	return &Driver{
		Home: home, Harness: "omp", AgyCmd: []string{"agy"}, Omp: omp, BinDir: binDir, Scratch: scratch,
		MaxActive: 1, LaneCap: LaneCap, BackoffBase: BackoffBaseS, BackoffMax: BackoffMaxS,
		Cmd: OSCommander{}, Worktrees: osWorktrees{}, Session: omprpc.RunWorker, FB: fbreport.OSExec{}, FBDrain: FBDrain,
		Getenv: os.Getenv, Environ: os.Environ(), Sleep: time.Sleep, Now: time.Now,
		NewSessionID: randomHex, Stdout: os.Stdout, Stderr: os.Stderr,
	}
}

func randomHex() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func (d *Driver) bin(name string) string { return filepath.Join(d.BinDir, name) }

func (d *Driver) record(taskID string) (model.Run, error) { return model.ReadRun(d.Home, taskID) }

// t12 runs a `t12` command; a command that could not run reads as a failed one.
func (d *Driver) t12(args ...string) Result {
	res, err := d.Cmd.Run(append([]string{d.bin("t12")}, args...), "", 0)
	if err != nil {
		res.Code, res.Stderr = -1, err.Error()
	}
	return res
}

// Rows is `t12 board --json`.
func (d *Driver) Rows() ([]Row, error) {
	res := d.t12("board", "--home", d.Home.Dir, "--json")
	if res.Code != 0 {
		return nil, fmt.Errorf("board failed: %s", strings.TrimSpace(res.Stderr))
	}
	var rows []Row
	if err := store.Decode([]byte(res.Stdout), &rows); err != nil {
		return nil, fmt.Errorf("board failed: %w", err)
	}
	return rows, nil
}

// Step takes the one step the row's `next` names, for the run or, when the row has a Unit, for
// that lane. Afterwards the check results the step logged go to FactoryBench.
func (d *Driver) Step(row Row) StepResult {
	result := d.step(row)
	d.attempts.checks(row.TaskID)
	return result
}

func (d *Driver) step(row Row) StepResult {
	head, _, _ := strings.Cut(row.Action(), ": ")
	for _, name := range Deterministic {
		if head == name {
			res := d.t12(append([]string{head, "--home", d.Home.Dir, "--task-id", row.TaskID}, row.UnitArgs()...)...)
			if res.Stdout != "" {
				return StepResult{Line: strings.TrimSpace(res.Stdout)}
			}
			return StepResult{Line: strings.TrimSpace(res.Stderr)}
		}
	}
	return d.workerStep(row, head)
}
