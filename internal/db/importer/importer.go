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

const (
	OrderEvents        = 10
	OrderFiles         = 20
	OrderRuns          = 30
	OrderIdentity      = 100
	OrderProjects      = 110
	OrderProjectEnv    = 120
	OrderConversations = 200
	OrderUI            = 300
	OrderObserver      = 400
	OrderCloud         = 500
	OrderRelease       = 600
	OrderMetrics       = 700
	OrderBoard         = 800
)

type Hook func(ctx context.Context, e *Env) error

type Step struct {
	Name  string
	Order int
	Run   Hook
}

var (
	mu    sync.Mutex
	steps []Step
)

func Register(name string, order int, run Hook) {
	mu.Lock()
	defer mu.Unlock()
	if slices.ContainsFunc(steps, func(s Step) bool { return s.Name == name }) {
		panic("importer: step " + name + " registered twice")
	}
	steps = append(steps, Step{name, order, run})
}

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

type StepReport struct {
	Name     string
	Duration time.Duration
	Counts   map[string]int
	Warnings []string
	Err      error
}

type Report struct {
	Home   string
	DryRun bool
	Steps  []StepReport
}

func (r Report) Failed() bool {
	return slices.ContainsFunc(r.Steps, func(s StepReport) bool { return s.Err != nil })
}

type Options struct {
	DryRun bool
	Only   []string
	Log    func(format string, args ...any)
}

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

type Env struct {
	DB     *db.Client
	Home   string
	DryRun bool

	rep *StepReport
}

func (e *Env) Path(rel ...string) string { return filepath.Join(append([]string{e.Home}, rel...)...) }

func (e *Env) ProjectDir(slug string) string { return filepath.Join(filepath.Dir(e.Home), slug) }

func (e *Env) Count(what string, n int) { e.rep.Counts[what] += n }

func (e *Env) Warnf(format string, args ...any) {
	e.rep.Warnings = append(e.rep.Warnings, fmt.Sprintf(format, args...))
}

func (e *Env) Exec(ctx context.Context, stmts ...db.Stmt) error {
	if e.DryRun || len(stmts) == 0 {
		return nil
	}
	_, err := e.DB.Batch(ctx, stmts...)
	return err
}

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

func (e *Env) ReadDir(rel string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(e.Path(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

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
