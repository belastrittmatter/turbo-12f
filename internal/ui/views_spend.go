package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

const (
	costPriced     = "priced"
	costReported   = "reported"
	costUnreported = "unreported"
)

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
