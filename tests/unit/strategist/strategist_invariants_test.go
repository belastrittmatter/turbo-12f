package strategist_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func TestAProductRuleChoosesOnlyTheRouteAndTheTokenCostFollowsFromIt(t *testing.T) {
	t.Parallel()
	base, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	for route, tokens := range map[string]int{strategist.ToAnalyzer: 1, strategist.ToEngineer: 0, strategist.ToChore: 0, strategist.ToReport: 0} {
		rules, err := base.WithProduct([]string{"sre/blocking=" + route})
		if err != nil {
			t.Fatal(err)
		}
		r, ok := rules.Match("sre", record.Blocking)
		if !ok || r.Route != route || r.Tokens != tokens {
			t.Errorf("a product rule for %s: %+v, want %d token(s)", route, r, tokens)
		}
	}
}
