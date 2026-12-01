package rollup

import (
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestRoleCostsCountEverySession(t *testing.T) {
	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	span := func(role, lane string, start, secs int, tokens int64, usd float64) session {
		s := at.Add(time.Duration(start) * time.Second)
		return session{Span: metrics.Span{Role: role, Lane: lane, Harness: "omp", Model: "m1", Started: s, Ended: s.Add(time.Duration(secs) * time.Second),
			TokensIn: tokens, CostUSD: usd, CostSource: "reported"}, reportedUSD: usd}
	}
	report := func(role, lane string, start, secs int, cost record.Cost) record.RoleReport {
		cost.Seconds = float64(secs)
		return record.RoleReport{Role: role, Lane: lane, Ended: at.Add(time.Duration(start+secs) * time.Second), Cost: cost}
	}
	d := data{
		priced: true,
		// Before the build: no lane. The context creator ran three sessions for one report; the observer has none.
		sessions: []session{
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

func TestUnpricedSessionsCarryOnlyWhatTheHarnessReported(t *testing.T) {
	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	mk := func(role, harness string, start int, tokens int64, listPrice, reported float64) session {
		s := at.Add(time.Duration(start) * time.Second)
		return session{Span: metrics.Span{Role: role, Harness: harness, Model: "m1", Started: s, Ended: s.Add(10 * time.Second), TokensIn: tokens,
			CostUSD: listPrice, CostSource: "estimated:2026-01-01"}, reportedUSD: reported}
	}
	d := data{sessions: []session{
		mk("strategist", "omp", 0, 100, 0.50, 0.30), // the harness reported part of the cost; the rest is a list-price estimate
		mk("observer", "omp", 20, 10, 0.05, 0.04),   // no report carries the observer
		mk("analyzer", "agy", 40, 40, 0.20, 0),      // agy reports no cost
	}, reports: []record.RoleReport{{Role: "strategist", Cost: record.Cost{Harness: "omp", Model: "m1", Tokens: 100, USD: 0.30}}}}
	roles, _ := d.roleCosts()
	got := map[string]RoleCost{}
	for _, r := range roles {
		got[r.Role] = r
	}
	if r := got["strategist"]; r.USD != 0.30 {
		t.Fatalf("strategist = $%v, want the $0.30 its harness reported", r.USD)
	}
	if r := got["observer"]; r.USD != 0.04 {
		t.Fatalf("observer = $%v, want $0.04", r.USD)
	}
	if r := got["analyzer"]; r.USD != 0 || r.Tokens != 40 {
		t.Fatalf("analyzer = %+v, want 40 tokens and no cost", r)
	}
	spend := d.spendOf(roles)
	var sum float64
	for _, r := range roles {
		sum += r.USD
	}
	if spend.USD != sum || spend.USD < 0.339 || spend.USD > 0.341 {
		t.Fatalf("headline $%v, role rows add to $%v, want both $0.34", spend.USD, sum)
	}
}

func TestReportedCostSumsTheUsageAndIgnoresAgy(t *testing.T) {
	detail := map[string]any{"usage": []any{map[string]any{"cost_usd": 0.25}, map[string]any{"cost_usd": 0.05}, map[string]any{"model": "x"}}}
	if got := reportedCost("omp", detail); got < 0.299 || got > 0.301 {
		t.Fatalf("reportedCost = %v, want 0.30", got)
	}
	if got := reportedCost("agy", detail); got != 0 {
		t.Fatalf("agy reportedCost = %v, want 0", got)
	}
}

func TestThinkingFallsBackToTheRolesHarness(t *testing.T) {
	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	d := data{
		sessions: []session{{Span: metrics.Span{Role: "engineer", Harness: "omp", Model: "configured-name", Started: at, Ended: at.Add(time.Second), TokensIn: 5}}},
		reports:  []record.RoleReport{{Role: "engineer", Cost: record.Cost{Harness: "omp", Model: "normalized-name", Thinking: "high", Tokens: 5}}},
	}
	_, models := d.roleCosts()
	if len(models) != 1 || models[0].Thinking != "high" {
		t.Fatalf("models = %+v, want the report's reasoning level on the session's row", models)
	}
}
