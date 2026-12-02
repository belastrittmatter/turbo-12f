package metrics

import (
	"context"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// spendTTL is how long a page's spend per conversation is reused: pages ask for it on every render and spans only end
// every few seconds at best. The maps returned are shared: callers read them, never change them.
const spendTTL = 5 * time.Second

type Spend struct {
	Spans   int
	CostUSD float64
}

func (s *Store) SpendOf(ctx context.Context, conversations []string) (map[string]Spend, error) {
	if len(conversations) == 0 {
		return map[string]Spend{}, nil
	}
	out, _, err := db.CacheOf[map[string]Spend](s.db, "metrics.spend").Load(strings.Join(conversations, ","), spendTTL, func() (map[string]Spend, bool, error) {
		out, err := s.readSpend(ctx, conversations)
		return out, true, err
	})
	return out, err
}

func (s *Store) readSpend(ctx context.Context, conversations []string) (map[string]Spend, error) {
	out := map[string]Spend{}
	res, err := s.db.Query(ctx, `SELECT conversation_id, count(*)::bigint, COALESCE(sum(cost_usd), 0)::float8
FROM agent_spans WHERE conversation_id = ANY($1::text[]) GROUP BY conversation_id`, db.TextArray(conversations))
	if err != nil {
		return nil, err
	}
	err = res.Each(func(r db.Row) error {
		var id string
		var n int64
		var sp Spend
		if err := r.Scan(&id, &n, &sp.CostUSD); err != nil {
			return err
		}
		sp.Spans = int(n)
		out[id] = sp
		return nil
	})
	return out, err
}

type SpendRow struct {
	Lane, Role, Mode, Harness, Model string
	Spans                            int
	Seconds                          float64
	CostUSD                          float64
}

func (s *Store) SpendRows(ctx context.Context, conversations []string) (map[string][]SpendRow, error) {
	if len(conversations) == 0 {
		return map[string][]SpendRow{}, nil
	}
	out, _, err := db.CacheOf[map[string][]SpendRow](s.db, "metrics.spendrows").Load(strings.Join(conversations, ","), spendTTL, func() (map[string][]SpendRow, bool, error) {
		out, err := s.readSpendRows(ctx, conversations)
		return out, true, err
	})
	return out, err
}

func (s *Store) readSpendRows(ctx context.Context, conversations []string) (map[string][]SpendRow, error) {
	out := map[string][]SpendRow{}
	res, err := s.db.Query(ctx, `SELECT conversation_id, lane, role, mode, harness, model, count(*)::bigint,
    COALESCE(sum(extract(epoch FROM (ended_at - started_at))) FILTER (WHERE ended_at IS NOT NULL), 0)::float8,
    COALESCE(sum(cost_usd), 0)::float8
FROM agent_spans WHERE conversation_id = ANY($1::text[])
GROUP BY conversation_id, lane, role, mode, harness, model
ORDER BY conversation_id, lane, role, mode, harness, model`, db.TextArray(conversations))
	if err != nil {
		return nil, err
	}
	err = res.Each(func(r db.Row) error {
		var id string
		var n int64
		var row SpendRow
		if err := r.Scan(&id, &row.Lane, &row.Role, &row.Mode, &row.Harness, &row.Model, &n, &row.Seconds, &row.CostUSD); err != nil {
			return err
		}
		row.Spans = int(n)
		out[id] = append(out[id], row)
		return nil
	})
	return out, err
}
