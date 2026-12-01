package db

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// NeonFreeTransferBytes is the network transfer Neon's free plan allows a month. Past it the database stops answering,
// so the Usage page shows the month against it.
const NeonFreeTransferBytes int64 = 5_000_000_000

// MeterEvery is the least time between two writes of one process's counts.
const MeterEvery = time.Minute

// Source names who a db_usage row is counted for.
const (
	SourceUI     = "ui"
	SourceWorker = "worker"
)

// flushTimeout bounds one write of the counts: a slow database must not hold up a process that is exiting.
const flushTimeout = 5 * time.Second

// Meter saves what a Client has read from the database into db_usage, so a runaway shows on the Usage page before
// Neon cuts the factory off. One Meter per process: it writes the difference since its last successful write as an
// addition to the row of (UTC day, source), so many processes (several Vercel instances, workers) add up.
//
// Its own writes are not counted: they go through a Client with counters of its own. Without that an idle process
// would find a call to save every time it saved one, and keep Neon's compute awake for nothing.
type Meter struct {
	c      *Client // the counted client whose traffic is saved
	w      *Client // the client the saving goes through
	source string
	every  time.Duration
	now    func() time.Time

	mu        sync.Mutex
	sentBytes int64
	sentCalls int64
	last      time.Time // the last attempt, successful or not
}

// NewMeter meters c as source. It writes nothing until Flush, FlushDue or Run.
func NewMeter(c *Client, source string) *Meter {
	w := *c
	w.calls, w.bytes, w.memo = new(atomic.Int64), new(atomic.Int64), new(sync.Map)
	m := &Meter{c: c, w: &w, source: source, every: MeterEvery, now: time.Now}
	m.last = m.now()
	return m
}

const upsertUsage = `INSERT INTO db_usage (day, source, bytes, calls) VALUES ($1::date, $2, $3, $4)
ON CONFLICT (day, source) DO UPDATE SET bytes = db_usage.bytes + EXCLUDED.bytes, calls = db_usage.calls + EXCLUDED.calls`

// Flush saves what has accrued since the last successful Flush, whatever the time since. A failure keeps the counts for
// the next one. Call it once as the process exits; anything else wants FlushDue.
func (m *Meter) Flush(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flushLocked(ctx)
}

// FlushDue is Flush when the last attempt was at least MeterEvery ago, and nothing otherwise, so a caller on every
// request still writes at most once a minute. It never fails its caller: a failure is logged and the counts are kept.
func (m *Meter) FlushDue(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.now().Sub(m.last) < m.every {
		return
	}
	if err := m.flushLocked(ctx); err != nil {
		m.c.cfg.Logger.LogAttrs(ctx, slog.LevelWarn, "db usage not saved", slog.String("source", m.source), slog.String("err", err.Error()))
	}
}

// Run calls FlushDue every MeterEvery until ctx ends, then saves once more. It returns after that last write.
func (m *Meter) Run(ctx context.Context) {
	t := time.NewTicker(m.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			// ctx is over; the last write has its own deadline.
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
			defer cancel()
			if err := m.Flush(last); err != nil {
				m.c.cfg.Logger.LogAttrs(last, slog.LevelWarn, "db usage not saved", slog.String("source", m.source), slog.String("err", err.Error()))
			}
			return
		case <-t.C:
			m.FlushDue(ctx)
		}
	}
}

func (m *Meter) flushLocked(ctx context.Context) error {
	m.last = m.now()
	bytes, calls := m.c.Bytes(), m.c.Calls()
	dBytes, dCalls := bytes-m.sentBytes, calls-m.sentCalls
	if dBytes == 0 && dCalls == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	day := m.last.UTC().Format(time.DateOnly)
	if _, err := m.w.Exec(ctx, upsertUsage, day, m.source, dBytes, dCalls); err != nil {
		return err
	}
	m.sentBytes, m.sentCalls = bytes, calls
	return nil
}

// Usage is what db_usage holds for the month of a day.
type Usage struct {
	TodayBytes int64
	MonthBytes int64
	TodayCalls int64
}

// ReadUsage sums db_usage over every source for the UTC day of now and its month. ok is false when the month has no
// row at all (nothing measured yet), so a page shows that as unknown instead of as zero.
func ReadUsage(ctx context.Context, c *Client, now time.Time) (u Usage, ok bool, err error) {
	row, err := c.QueryRow(ctx, `SELECT
		COALESCE(sum(bytes) FILTER (WHERE day = $1::date), 0),
		COALESCE(sum(bytes), 0),
		COALESCE(sum(calls) FILTER (WHERE day = $1::date), 0),
		count(*)
		FROM db_usage WHERE day >= date_trunc('month', $1::date)::date AND day <= $1::date`, now.UTC().Format(time.DateOnly))
	if err != nil {
		return Usage{}, false, err
	}
	var rows int64
	if err := row.Scan(&u.TodayBytes, &u.MonthBytes, &u.TodayCalls, &rows); err != nil {
		return Usage{}, false, err
	}
	return u, rows > 0, nil
}
