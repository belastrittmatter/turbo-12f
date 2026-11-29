package metrics

import (
	"context"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Spend is what one conversation's recorded agent spans cost, priced from their tokens. Spans is how many were
// recorded: a conversation with none has no priced cost, which is different from a priced cost of zero.
type Spend struct {
	Spans   int
	CostUSD float64
}

// SpendOf prices the given conversations from their spans. A conversation with no spans is absent from the result.
func (s *Store) SpendOf(ctx context.Context, conversations []string) (map[string]Spend, error) {
	out := map[string]Spend{}
	if len(conversations) == 0 {
		return out, nil
	}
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

// SpendRow is the cost of the spans of one conversation that share a lane, role, mode, harness and model.
type SpendRow struct {
	Lane, Role, Mode, Harness, Model string
	Spans                            int
	Seconds                          float64
	CostUSD                          float64
}

// SpendRows prices the given conversations from their spans, one row per lane, role, mode, harness and model. A
// conversation with no spans is absent from the result.
func (s *Store) SpendRows(ctx context.Context, conversations []string) (map[string][]SpendRow, error) {
	out := map[string][]SpendRow{}
	if len(conversations) == 0 {
		return out, nil
	}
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
