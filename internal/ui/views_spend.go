package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

// Where a conversation's cost figure comes from. Every page shows the priced total from the recorded agent spans,
// the same figure as the agent timeline. Role reports carry cost only for harnesses that report it, so they stand in
// only for a conversation with no spans, and a conversation that used tokens but has neither is "unreported".
const (
	costPriced     = "priced"
	costReported   = "reported"
	costUnreported = "unreported"
)

// pricedSpend prices conversations from their spans. It returns nil when there is no metrics database or it cannot be
// read, so the callers fall back to what the role reports say.
func (s *Server) pricedSpend(ids []string) map[string]metrics.Spend {
	st := s.Metrics
	if st == nil {
		st = metrics.DefaultStore()
	}
	if st == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := st.SpendOf(ctx, ids)
	if err != nil {
		if s.Log != nil {
			fmt.Fprintf(s.Log, "t12 ui: priced spend: %v\n", err)
		}
		return nil
	}
	return out
}

// withPricedCost returns spend with its dollar figure replaced by the priced span total when the conversation has
// spans, and says which source the figure now has.
func withPricedCost(spend rollup.Spend, priced map[string]metrics.Spend, id string) (rollup.Spend, string) {
	if sp, ok := priced[id]; ok && sp.Spans > 0 {
		spend.USD, spend.EstimatedUSD = sp.CostUSD, 0
		return spend, costPriced
	}
	if spend.USD <= 0 && spend.EstimatedUSD <= 0 && spend.Tokens > 0 {
		return spend, costUnreported
	}
	return spend, costReported
}
