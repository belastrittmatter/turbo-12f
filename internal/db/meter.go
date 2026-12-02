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

const MeterEvery = time.Minute

const (
	SourceUI     = "ui"
	SourceWorker = "worker"
)

const flushTimeout = 5 * time.Second

type Meter struct {
	c      *Client
	w      *Client
	source string
	every  time.Duration
	now    func() time.Time

	mu        sync.Mutex
	sentBytes int64
	sentCalls int64
	last      time.Time
}

func NewMeter(c *Client, source string) *Meter {
	w := *c
	w.calls, w.bytes, w.memo = new(atomic.Int64), new(atomic.Int64), new(sync.Map)
	m := &Meter{c: c, w: &w, source: source, every: MeterEvery, now: time.Now}
	m.last = m.now()
	return m
}

const upsertUsage = `INSERT INTO db_usage (day, source, bytes, calls) VALUES ($1::date, $2, $3, $4)
ON CONFLICT (day, source) DO UPDATE SET bytes = db_usage.bytes + EXCLUDED.bytes, calls = db_usage.calls + EXCLUDED.calls`

func (m *Meter) Flush(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flushLocked(ctx)
}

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

func (m *Meter) Run(ctx context.Context) {
	t := time.NewTicker(m.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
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

type Usage struct {
	TodayBytes int64
	MonthBytes int64
	TodayCalls int64
}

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
