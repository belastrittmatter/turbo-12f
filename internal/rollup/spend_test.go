package rollup

import (
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestRoleCostsCountEverySession(t *testing.T) {
	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	span := func(role, lane string, start, secs int, tokens int64, usd float64) metrics.Span {
		s := at.Add(time.Duration(start) * time.Second)
		return metrics.Span{Role: role, Lane: lane, Harness: "omp", Model: "m1", Started: s, Ended: s.Add(time.Duration(secs) * time.Second),
			TokensIn: tokens, CostUSD: usd, CostSource: "reported"}
	}
	report := func(role, lane string, start, secs int, cost record.Cost) record.RoleReport {
		cost.Seconds = float64(secs)
		return record.RoleReport{Role: role, Lane: lane, Ended: at.Add(time.Duration(start+secs) * time.Second), Cost: cost}
	}
	d := data{
		priced: true,
		// Before the build: no lane. The context creator ran three sessions for one report; the observer has none.
		sessions: []metrics.Span{
			span("context-creator", "", 0, 30, 100, 0.10),
			span("context-creator", "", 40, 20, 50, 0.05),
			span("context-creator", "", 70, 10, 25, 0.02),
			span("strategist", "", 100, 15, 200, 0.20),
			span("observer", "", 120, 5, 10, 0.01),
			span("engineer", "t1", 200, 60, 1000, 1),
		},
		reports: []record.RoleReport{
			report("context-creator", "", 0, 80, record.Cost{Harness: "omp", Model: "m1", Tokens: 100, USD: 0.17}),
			report("strategist", "", 100, 15, record.Cost{Harness: "omp", Model: "m1", Tokens: 200, USD: 0.20}),
			report("engineer", "t1", 200, 60, record.Cost{Harness: "omp", Model: "m1", Tokens: 1000, USD: 1}),
			report("qc", "t1", 270, 30, record.Cost{}),
		},
		extra: []Unattached{{Role: "observer", Spans: 1, USD: 0.01}},
	}
	roles, models := d.roleCosts()
	got := map[string]RoleCost{}
	for _, r := range roles {
		got[r.Role] = r
	}
	if r := got["context-creator"]; r.Runs != 3 || r.Tokens != 175 || r.Seconds != 60 || r.USD < 0.169 || r.USD > 0.171 {
		t.Fatalf("context-creator = %+v, want 3 runs, 175 tokens, 60s, $0.17", r)
	}
	if r := got["observer"]; r.Runs != 1 || r.Tokens != 10 || r.USD != 0.01 {
		t.Fatalf("observer = %+v, want its session counted once", r)
	}
	if r := got["strategist"]; r.Runs != 1 || r.Tokens != 200 {
		t.Fatalf("strategist = %+v", r)
	}
	if r := got["qc"]; r.Runs != 1 || r.Seconds != 30 || len(r.Models) != 1 || r.Models[0].Model != "" {
		t.Fatalf("qc = %+v, want its one script run kept", r)
	}
	var runs int
	for _, m := range models {
		runs += m.Runs
	}
	if runs != 7 {
		t.Fatalf("model rows count %d runs, want 7 (6 sessions + 1 script)", runs)
	}
	spend := d.spendOf(roles)
	if spend.Tokens != 1385 {
		t.Fatalf("tokens = %d, want every session's (1385)", spend.Tokens)
	}
	// Work time is the time at least one run was busy: reports 0-80, 100-115, 200-260, 270-300, session 120-125.
	if want := 80 + 15 + 60 + 30 + 5.0; spend.Seconds != want {
		t.Fatalf("seconds = %v, want %v", spend.Seconds, want)
	}
}
