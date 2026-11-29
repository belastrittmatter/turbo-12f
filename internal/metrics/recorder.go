package metrics

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// job is one deferred database write. build runs on a recorder goroutine, so it may read the database (the
// file churn of a conversation does) and return no statements when there is nothing to write.
type job struct {
	kind  string
	stmts []db.Stmt
	build func(ctx context.Context, c *db.Client) ([]db.Stmt, error)
	// onDrop runs when the queue refuses the job.
	onDrop func()
}

// Options tunes a Recorder. The zero value is right for production.
type Options struct {
	// Queue is how many rows may wait; a row that finds it full is dropped and counted (default 512).
	Queue int
	// Workers is how many goroutines write (default 2).
	Workers int
	// Attempts is how many times a transient failure is tried in all (default 3).
	Attempts int
	// Backoff is the first delay between attempts, doubled each time (default 250ms).
	Backoff time.Duration
	// Timeout bounds one attempt (default 20s).
	Timeout time.Duration
	// Warn is told about every drop worth a log line (the first, then every 100th); default slog.Warn.
	Warn func(msg string, dropped int64)
}

// Stats counts what a Recorder has done.
type Stats struct {
	Queued  int64
	Written int64
	Dropped int64
	Retried int64
}

// Recorder writes metrics rows in the background. A nil *Recorder is valid and records nothing, so a caller
// never checks for one.
type Recorder struct {
	db   *db.Client
	opt  Options
	jobs chan job

	mu       sync.Mutex
	inflight int
	idle     chan struct{} // closed when inflight reaches 0; nil while nothing waits for it
	// observing holds the load of each queued observation by key, so a newer one replaces it.
	observing map[string]func() (Snapshot, error)
	// projects remembers the project resolved for a conversation, so a burst of writes asks the database once.
	projects map[string]string

	queued, written, dropped, retried atomic.Int64
	stop                              sync.Once
	done                              chan struct{}
	wg                                sync.WaitGroup
}

// New starts a Recorder that writes through c.
func New(c *db.Client, opt Options) *Recorder {
	if opt.Queue <= 0 {
		opt.Queue = 512
	}
	if opt.Workers <= 0 {
		opt.Workers = 2
	}
	if opt.Attempts <= 0 {
		opt.Attempts = 3
	}
	if opt.Backoff <= 0 {
		opt.Backoff = 250 * time.Millisecond
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 20 * time.Second
	}
	if opt.Warn == nil {
		opt.Warn = func(msg string, dropped int64) { slog.Warn(msg, "dropped", dropped) }
	}
	r := &Recorder{db: c, opt: opt, jobs: make(chan job, opt.Queue), done: make(chan struct{})}
	for range opt.Workers {
		r.wg.Add(1)
		go r.work()
	}
	return r
}

// Store reads the rows this Recorder writes.
func (r *Recorder) Store() *Store {
	if r == nil {
		return nil
	}
	return &Store{db: r.db}
}

// Stats returns the counters.
func (r *Recorder) Stats() Stats {
	if r == nil {
		return Stats{}
	}
	return Stats{Queued: r.queued.Load(), Written: r.written.Load(), Dropped: r.dropped.Load(), Retried: r.retried.Load()}
}

// Span records one agent invocation.
func (r *Recorder) Span(s Span) {
	if r == nil || s.ID == "" || s.Started.IsZero() {
		return
	}
	if s.Project == "" && s.Conversation != "" {
		r.enqueue(job{kind: "span", build: func(ctx context.Context, _ *db.Client) ([]db.Stmt, error) {
			s.Project = r.projectFor(ctx, s.Conversation)
			return []db.Stmt{spanStmt(s)}, nil
		}})
		return
	}
	r.enqueue(job{kind: "span", stmts: []db.Stmt{spanStmt(s)}})
}

// Wait records one wait on a person; a wait without an answer time is open.
func (r *Recorder) Wait(w Wait) {
	if r == nil || w.ID == "" || w.Asked.IsZero() {
		return
	}
	if w.Project == "" && w.Conversation != "" {
		r.enqueue(job{kind: "wait", build: func(ctx context.Context, _ *db.Client) ([]db.Stmt, error) {
			w.Project = r.projectFor(ctx, w.Conversation)
			return []db.Stmt{waitStmt(w)}, nil
		}})
		return
	}
	r.enqueue(job{kind: "wait", stmts: []db.Stmt{waitStmt(w)}})
}

// Samples records measurements. A sample needs a key, a scope and a metric.
func (r *Recorder) Samples(samples ...Sample) {
	if r == nil {
		return
	}
	var valid []Sample
	for _, s := range samples {
		if s.Key == "" || s.Metric == "" || (s.Scope != ScopeUI && s.Scope != ScopeCode && s.Scope != ScopeQuestions) {
			continue
		}
		valid = append(valid, s)
	}
	if len(valid) == 0 {
		return
	}
	r.enqueue(job{kind: "samples", build: func(ctx context.Context, _ *db.Client) ([]db.Stmt, error) {
		stmts := make([]db.Stmt, 0, len(valid))
		for _, s := range valid {
			if s.Project == "" && s.Conversation != "" {
				s.Project = r.projectFor(ctx, s.Conversation)
			}
			stmts = append(stmts, sampleStmt(s))
		}
		return stmts, nil
	}})
}

// Observe derives waits and samples from a conversation and records them. load runs on a recorder goroutine,
// after the caller has released whatever lock it held, so it can read the conversation's log and reports.
// Observations are coalesced by key (the conversation): while one waits in the queue, a newer call replaces
// its load instead of queueing a second read of the same log.
func (r *Recorder) Observe(key string, load func() (Snapshot, error)) {
	if r == nil || load == nil {
		return
	}
	r.mu.Lock()
	if r.observing == nil {
		r.observing = map[string]func() (Snapshot, error){}
	}
	_, queued := r.observing[key]
	r.observing[key] = load
	r.mu.Unlock()
	if queued {
		return
	}
	var taken func() (Snapshot, error)
	r.enqueue(job{kind: "observe", build: func(ctx context.Context, c *db.Client) ([]db.Stmt, error) {
		if taken == nil { // the first attempt takes the newest load; a retry reuses it
			r.mu.Lock()
			taken = r.observing[key]
			delete(r.observing, key)
			r.mu.Unlock()
		}
		snap, err := taken()
		if err != nil {
			return nil, err
		}
		return observeStmts(ctx, c, snap)
	}, onDrop: func() {
		r.mu.Lock()
		delete(r.observing, key)
		r.mu.Unlock()
	}})
}

func (r *Recorder) enqueue(j job) {
	r.begin()
	select {
	case r.jobs <- j:
		r.queued.Add(1)
	default:
		if j.onDrop != nil {
			j.onDrop()
		}
		r.drop("metrics queue is full: a row was dropped")
		r.end()
	}
}

func (r *Recorder) begin() {
	r.mu.Lock()
	r.inflight++
	r.mu.Unlock()
}

func (r *Recorder) end() {
	r.mu.Lock()
	r.inflight--
	if r.inflight == 0 && r.idle != nil {
		close(r.idle)
		r.idle = nil
	}
	r.mu.Unlock()
}

func (r *Recorder) drop(msg string) {
	n := r.dropped.Add(1)
	if n == 1 || n%100 == 0 {
		r.opt.Warn(msg, n)
	}
}

func (r *Recorder) work() {
	defer r.wg.Done()
	for {
		select {
		case j := <-r.jobs:
			r.run(j)
		case <-r.done:
			for {
				select {
				case j := <-r.jobs:
					r.run(j)
				default:
					return
				}
			}
		}
	}
}

func (r *Recorder) run(j job) {
	defer r.end()
	wait := r.opt.Backoff
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), r.opt.Timeout)
		err := r.exec(ctx, j)
		cancel()
		if err == nil {
			r.written.Add(1)
			return
		}
		if attempt >= r.opt.Attempts || !retryable(err) {
			r.drop("metrics row dropped after " + strconv.Itoa(attempt) + " attempt(s): " + errText(err))
			return
		}
		r.retried.Add(1)
		select {
		case <-time.After(wait):
		case <-r.done:
			r.drop("metrics row dropped: the recorder closed while it was retrying: " + errText(err))
			return
		}
		wait *= 2
	}
}

func (r *Recorder) exec(ctx context.Context, j job) error {
	stmts := j.stmts
	if j.build != nil {
		built, err := j.build(ctx, r.db)
		if err != nil {
			return err
		}
		stmts = built
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err := r.db.Batch(ctx, stmts...)
	return err
}

func retryable(err error) bool {
	return errors.Is(err, db.ErrTransient) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, db.ErrSerialization)
}

// errText is an error's message without any parameter text; the db package never puts parameters or the
// connection string in an error, so the message is safe to log.
func errText(err error) string {
	return clampText(err.Error(), 300)
}

// Flush waits until every queued row has been written or dropped, or ctx ends.
func (r *Recorder) Flush(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	if r.inflight == 0 {
		r.mu.Unlock()
		return nil
	}
	if r.idle == nil {
		r.idle = make(chan struct{})
	}
	idle := r.idle
	r.mu.Unlock()
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close flushes for up to limit, then stops the writers. Rows still queued after the limit are dropped.
func (r *Recorder) Close(limit time.Duration) {
	if r == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	_ = r.Flush(ctx)
	r.stop.Do(func() { close(r.done) })
	r.wg.Wait()
}

var def atomic.Pointer[Recorder]

// SetDefault makes r the recorder the package-level functions write through. A process calls it once at start,
// after it has opened the database; tests that do not call it record nothing.
func SetDefault(r *Recorder) { def.Store(r) }

// Default is the recorder set by SetDefault, or nil.
func Default() *Recorder { return def.Load() }

// DefaultStore reads through the default recorder's database, or is nil when none is set.
func DefaultStore() *Store { return Default().Store() }
