// Package importer loads an existing on-disk state home into Postgres. It is the one-way bridge from the file
// stores to Neon: `t12 db import --home DIR`.
//
// The importer is a framework plus the steps for the entities whose shape the db package defines (event logs,
// request and evidence files, run records and lanes). Every domain package registers its own step with Register
// from an init function and the framework runs them in Order.
//
// A step reads the home through the Env helpers and writes through Env.Exec, so --dry-run reads and verifies
// everything and writes nothing. Steps must be idempotent: re-running the import upserts by natural key and leaves
// the same rows. Event logs are verified first and copied byte-exact; a log that fails verification is not imported.
//
// Stop the factory first: the importer assumes nothing else writes the home or the database's imported rows.
package importer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Order says when a step runs. Steps run lowest first, ties by name. The core steps come first; domain steps use
// the bands below so a step's foreign keys (sessions need users, files need blobs) are loaded before it runs.
const (
	OrderEvents        = 10
	OrderFiles         = 20
	OrderRuns          = 30
	OrderIdentity      = 100 // users, tokens, sessions, teams, workspaces, testers, access log, profiles
	OrderProjects      = 110 // projects, project snapshots
	OrderProjectEnv    = 120 // encrypted project variables
	OrderConversations = 200 // conversations, context state, role reports, decisions
	OrderUI            = 300 // notifications, inbox-sent, agent config
	OrderObserver      = 400 // observer setting, log, in-flight state, approvals
	OrderCloud         = 500 // cloud jobs and tasks, project cache
	OrderRelease       = 600 // release ledger, artifacts, proposals, sre, deslop, limits
	OrderMetrics       = 700 // agent spans, human waits, sloppiness samples derived from old data
	OrderBoard         = 800 // board issues
)

// Hook imports one domain's files. It must be idempotent and must write only through e.
type Hook func(ctx context.Context, e *Env) error

// Step is a registered hook.
type Step struct {
	Name  string
	Order int
	Run   Hook
}

var (
	mu    sync.Mutex
	steps []Step
)

// Register adds a domain step. Call it from an init function. A repeated name is a programming error.
func Register(name string, order int, run Hook) {
	mu.Lock()
	defer mu.Unlock()
	if slices.ContainsFunc(steps, func(s Step) bool { return s.Name == name }) {
		panic("importer: step " + name + " registered twice")
	}
	steps = append(steps, Step{name, order, run})
}

// Steps returns the registered steps in run order.
func Steps() []Step {
	mu.Lock()
	defer mu.Unlock()
	out := slices.Clone(steps)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func init() {
	Register("events", OrderEvents, importEvents)
	Register("files", OrderFiles, importFiles)
	Register("runs", OrderRuns, importRuns)
}

// StepReport is what one step did.
type StepReport struct {
	Name     string
	Duration time.Duration
	Counts   map[string]int
	Warnings []string
	Err      error
}

// Report is the outcome of a whole import.
type Report struct {
	Home   string
	DryRun bool
	Steps  []StepReport
}

// Failed reports whether any step failed.
func (r Report) Failed() bool {
	return slices.ContainsFunc(r.Steps, func(s StepReport) bool { return s.Err != nil })
}

// Options tunes Run.
type Options struct {
	// DryRun reads and verifies the home but writes nothing.
	DryRun bool
	// Only runs just the named steps (all when empty).
	Only []string
	// Log receives one line per step as it finishes (default: discarded).
	Log func(format string, args ...any)
}

// Run imports home into c. A failing step is recorded and the others still run, so one bad file does not hide the
// rest; the caller exits non-zero when Report.Failed. Only one real import runs at a time (a lease), so two
// operators cannot interleave.
func Run(ctx context.Context, c *db.Client, home string, opts Options) (Report, error) {
	if !filepath.IsAbs(home) {
		return Report{}, fmt.Errorf("importer: state home must be an absolute path, got %q", home)
	}
	if info, err := os.Stat(home); err != nil || !info.IsDir() {
		return Report{}, fmt.Errorf("importer: %s is not a state home directory", home)
	}
	if opts.Log == nil {
		opts.Log = func(string, ...any) {}
	}
	rep := Report{Home: home, DryRun: opts.DryRun}
	body := func(ctx context.Context) error {
		for _, s := range Steps() {
			if len(opts.Only) > 0 && !slices.Contains(opts.Only, s.Name) {
				continue
			}
			sr := StepReport{Name: s.Name, Counts: map[string]int{}}
			e := &Env{DB: c, Home: home, DryRun: opts.DryRun, rep: &sr}
			start := time.Now()
			sr.Err = s.Run(ctx, e)
			sr.Duration = time.Since(start)
			rep.Steps = append(rep.Steps, sr)
			opts.Log("%s", sr.summary())
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		return nil
	}
	if opts.DryRun {
		return rep, body(ctx)
	}
	err := c.WithLease(ctx, "db-import", time.Minute, false, func(ctx context.Context, _ *db.Lease) error { return body(ctx) })
	if errors.Is(err, db.ErrLeaseHeld) {
		err = errors.New("importer: another import is running against this database")
	}
	return rep, err
}

func (s StepReport) summary() string {
	var b strings.Builder
	status := "ok"
	if s.Err != nil {
		status = "FAILED: " + s.Err.Error()
	}
	fmt.Fprintf(&b, "%-14s %s (%s)", s.Name, status, s.Duration.Round(time.Millisecond))
	keys := make([]string, 0, len(s.Counts))
	for k := range s.Counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, " %s=%d", k, s.Counts[k])
	}
	for _, w := range s.Warnings {
		fmt.Fprintf(&b, "\n  warning: %s", w)
	}
	return b.String()
}

// Env is what a step sees: the home on disk, the database, and a place to report.
type Env struct {
	DB     *db.Client
	Home   string // absolute path of the state home
	DryRun bool

	rep *StepReport
}

// Path joins rel under the home.
func (e *Env) Path(rel ...string) string { return filepath.Join(append([]string{e.Home}, rel...)...) }

// ProjectDir is the checkout directory of a project, a sibling of the home.
func (e *Env) ProjectDir(slug string) string { return filepath.Join(filepath.Dir(e.Home), slug) }

// Count adds n to a named counter shown in the step's summary.
func (e *Env) Count(what string, n int) { e.rep.Counts[what] += n }

// Warnf records a problem that does not fail the step (a file skipped, a torn last line).
func (e *Env) Warnf(format string, args ...any) {
	e.rep.Warnings = append(e.rep.Warnings, fmt.Sprintf(format, args...))
}

// Exec runs stmts as one transaction unless this is a dry run. Every statement should be Idem: an import repeats.
func (e *Env) Exec(ctx context.Context, stmts ...db.Stmt) error {
	if e.DryRun || len(stmts) == 0 {
		return nil
	}
	_, err := e.DB.Batch(ctx, stmts...)
	return err
}

// ReadFile reads a regular file of the home; a symlink is refused, as the stores refuse it. A missing file is
// fs.ErrNotExist.
func (e *Env) ReadFile(rel string) ([]byte, error) { return readRegular(e.Path(rel)) }

func readRegular(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file (symlinks are refused)", path)
	}
	return os.ReadFile(path)
}

// ReadJSON decodes the JSON file rel into v, keeping numbers as written. found is false (and err nil) when the file
// does not exist.
func (e *Env) ReadJSON(rel string, v any) (found bool, err error) {
	data, err := e.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := store.Decode(data, v); err != nil {
		return true, fmt.Errorf("%s: %w", rel, err)
	}
	return true, nil
}

// ReadDir lists a directory of the home; a missing directory is empty. Entries are sorted by name.
func (e *Env) ReadDir(rel string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(e.Path(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

// ReadLines returns the complete lines of a JSON-lines file exactly as written (no newline), skipping blank lines.
// A last line without a newline is a write cut short by a kill: it is dropped with a warning. A missing file has
// no lines.
func (e *Env) ReadLines(rel string) ([][]byte, error) {
	data, err := e.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return e.splitLines(rel, data), nil
}

func (e *Env) splitLines(rel string, data []byte) [][]byte {
	if torn := len(data) - (bytes.LastIndexByte(data, '\n') + 1); torn > 0 {
		e.Warnf("%s ends in a partial line (%d bytes), left out", rel, torn)
		data = data[:len(data)-torn]
	}
	var lines [][]byte
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) > 0 {
			lines = append(lines, line)
		}
	}
	return lines
}
