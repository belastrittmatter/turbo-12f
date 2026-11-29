package rollup

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// Every dollar figure in the rollups is the priced total of the conversation's recorded agent spans, the same
// number as the agent timeline. A role report's own cost is only what its harness chose to report (agy reports none),
// so a conversation that has spans takes its cost from them, and one that has none keeps the report cost.

// noPricing prices nothing, for a rollup that does not read cost and so need not read the spans.
var noPricing = &Pricing{}

// Pricing holds the span costs of a set of conversations, read in one query.
type Pricing struct {
	rows map[string][]metrics.SpendRow
}

// Unattached is span cost of a role that has no report to carry it, such as the observer.
type Unattached struct {
	Role    string
	Spans   int
	Seconds float64
	USD     float64
	Models  []ModelUse
}

// PricingOf reads the span costs of ids. It returns nil, which prices nothing, when the home has no database or the
// spans cannot be read; the reports' own cost then stands.
func PricingOf(h record.Home, ids []string) *Pricing {
	if h.DB == nil || len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := metrics.NewStore(h.DB).SpendRows(ctx, ids)
	if err != nil {
		return nil
	}
	return &Pricing{rows: rows}
}

// apply returns the reports with their cost taken from the conversation's spans, and the span cost no report carries.
// Spans of one lane, role and step go to the reports of that lane, role and step, spread by tokens; failing that to
// the reports of the lane and role, then of the role. A role without any report is returned as unattached.
func (p *Pricing) apply(id string, reports []record.RoleReport) (out []record.RoleReport, extra []Unattached, priced bool) {
	if p == nil || len(p.rows[id]) == 0 {
		return reports, nil, false
	}
	out = slices.Clone(reports)
	for i := range out {
		out[i].Cost.USD = 0
		out[i].Priced = true
	}
	type group struct{ lane, role, step string }
	spans := map[group]*Unattached{}
	var order []group
	for _, r := range p.rows[id] {
		g := group{r.Lane, r.Role, cmp.Or(r.Mode, r.Role)}
		if spans[g] == nil {
			spans[g] = &Unattached{Role: r.Role}
			order = append(order, g)
		}
		spans[g].Spans += r.Spans
		spans[g].Seconds += r.Seconds
		spans[g].USD += r.CostUSD
		spans[g].Models = append(spans[g].Models, ModelUse{Harness: r.Harness, Model: r.Model, Runs: r.Spans, USD: r.CostUSD, Seconds: r.Seconds})
	}
	lost := map[string]*Unattached{}
	for _, g := range order {
		s := spans[g]
		tiers := []func(record.RoleReport) bool{
			func(r record.RoleReport) bool { return r.Role == g.role && r.Lane == g.lane && r.Step == g.step },
			func(r record.RoleReport) bool { return r.Role == g.role && r.Lane == g.lane },
			func(r record.RoleReport) bool { return r.Role == g.role },
		}
		var at []int
		for _, match := range tiers {
			for i, r := range out {
				if match(r) {
					at = append(at, i)
				}
			}
			if len(at) > 0 {
				break
			}
		}
		if len(at) == 0 {
			u := lost[g.role]
			if u == nil {
				u = &Unattached{Role: g.role}
				lost[g.role] = u
			}
			u.Spans += s.Spans
			u.Seconds += s.Seconds
			u.USD += s.USD
			u.Models = append(u.Models, s.Models...)
			continue
		}
		weight := 0
		for _, i := range at {
			weight += out[i].Cost.Tokens
		}
		for _, i := range at {
			share := 1 / float64(len(at))
			if weight > 0 {
				share = float64(out[i].Cost.Tokens) / float64(weight)
			}
			out[i].Cost.USD += s.USD * share
		}
	}
	for _, u := range lost {
		extra = append(extra, *u)
	}
	slices.SortFunc(extra, func(a, b Unattached) int { return cmp.Compare(a.Role, b.Role) })
	return out, extra, true
}

func unattachedUSD(extra []Unattached) float64 {
	var sum float64
	for _, u := range extra {
		sum += u.USD
	}
	return sum
}

// addExtraModels counts the span cost of roles with no report in a model table.
func addExtraModels(into map[modelKey]*ModelUse, extra []Unattached) {
	for _, u := range extra {
		for _, m := range u.Models {
			k := modelKey{m.Harness, m.Model, ""}
			if into[k] == nil {
				into[k] = &ModelUse{Harness: m.Harness, Model: m.Model}
			}
			into[k].Runs += m.Runs
			into[k].USD += m.USD
			into[k].Seconds += m.Seconds
		}
	}
}

// PricedReports reads the role reports of ids with their cost taken from the conversations' spans.
func PricedReports(h record.Home, ids []string) []record.RoleReport {
	pricing := PricingOf(h, ids)
	var out []record.RoleReport
	for _, id := range ids {
		reps, err := h.Reports(id)
		if err != nil {
			continue
		}
		reps, _, _ = pricing.apply(id, reps)
		out = append(out, reps...)
	}
	return out
}
