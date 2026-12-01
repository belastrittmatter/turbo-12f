package ui_test

import (
	"net/http"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

// coldServer is a server over the same database as a.home that holds nothing in memory, as one that has just started.
func (a *app) coldServer(t *testing.T, noStore bool) http.Handler {
	t.Helper()
	c, err := a.home.DB.WithSchema(a.home.DB.Schema())
	if err != nil {
		t.Fatal(err)
	}
	home, err := record.Open(c, a.home.Dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := &ui.Server{Home: home, Access: a.acc, BaseURL: base, Log: a.log, T12: "missing", NoSummaryStore: noStore}
	t.Cleanup(srv.Close)
	return srv.Handler()
}

// The overview, conversation and map pages of a server that starts from what is stored (the rollups, the quality facts,
// the release gate) are the pages a server that reads the logs shows, and stay so as the conversation moves on.
func TestPagesBuiltFromStoredSummariesEqualPagesBuiltFromTheLog(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	for _, ev := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "Add comments", "turn": 1}},
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comments", "type": "feature", "parent": ""}},
		{Lane: "t1", Step: orchestrator.Engineer, Type: record.EvStepStarted},
	} {
		if _, err := a.home.Append(bakeryReq, ev); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.home.WriteReport(record.RoleReport{Role: "engineer", Step: orchestrator.Engineer, Request: bakeryReq, Lane: "t1", Verdict: record.Pass,
		Did: []string{"built it"}, Next: "qc", Cost: record.Cost{Tokens: 100, USD: 0.2, Seconds: 9}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.WriteDecision(record.Decision{Request: bakeryReq, Lane: "t1", Kind: "decided-for-you", Question: "q", Choice: "c", Reason: "r", By: "factory", DecidedForYou: true}); err != nil {
		t.Fatal(err)
	}

	pages := []string{"/overview", "/conversation", "/graph"}
	body := func(h http.Handler, page string) string {
		t.Helper()
		a.srv = h
		rec := a.get("/api/c/"+bakeryReq+page, op)
		if rec.Code != 200 {
			t.Fatalf("GET %s = %d %s", page, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	compare := func(label string) {
		t.Helper()
		reference := a.coldServer(t, true)
		for _, page := range pages {
			want := body(reference, page)
			// Twice: the first computes and stores, the second is a new process that reads what was stored.
			for _, round := range []string{"computing", "from storage"} {
				if got := body(a.coldServer(t, false), page); got != want {
					t.Fatalf("%s, %s, %s:\n got %.600s\nwant %.600s", label, page, round, got, want)
				}
			}
		}
	}
	compare("first")

	for _, ev := range []record.Event{
		{Lane: "t1", Step: orchestrator.Engineer, Type: record.EvStepDone},
		{Lane: "t1", Step: orchestrator.QC, Type: record.EvStepStarted},
	} {
		if _, err := a.home.Append(bakeryReq, ev); err != nil {
			t.Fatal(err)
		}
	}
	compare("after events were appended")

	for _, kind := range []string{rollup.KindDerived, rollup.KindQualityFacts} {
		docs, err := a.home.DB.ListDocs(t.Context(), kind, "")
		if err != nil || len(docs) == 0 {
			t.Fatalf("nothing of kind %s was stored (%v): the pages did not use it", kind, err)
		}
	}
}
