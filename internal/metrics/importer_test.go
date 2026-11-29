package metrics_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func counts(t *testing.T, c *db.Client) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, table := range []string{"agent_spans", "human_waits", "sloppiness_samples"} {
		row, err := c.QueryRow(context.Background(), `SELECT count(*)::bigint FROM `+table)
		if err != nil {
			t.Fatal(err)
		}
		var n int64
		if err := row.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out[table] = n
	}
	return out
}

// History written before metrics existed (no recorder was running) gets its spans, waits and samples from the
// import step, under the project the conversation was bound to even though the conversation row names none, and
// a second run changes nothing.
func TestImportStepReplaysHistoryIdempotently(t *testing.T) {
	h := recordtest.New(t)
	repo := filepath.Join(t.TempDir(), "bakery")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "config.json"), []byte(`{"name":"bakery-blog"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	const req = "r-20261122-100000-aaaa"
	if _, err := h.Create(req, map[string]any{"title": "Bakery"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Role: "context-creator", Type: record.EvInput, Detail: map[string]any{"text": "a bakery", "by": "person:a"}},
		{Role: "context-creator", Type: record.EvQuestion, Detail: map[string]any{"id": "q1-1", "turn": 1, "text": "Name?"}},
		{Role: "context-creator", Type: record.EvInput, Detail: map[string]any{"text": "Crumb", "by": "person:a"}},
		{Role: "context-creator", Type: record.EvSpecWritten, Detail: map[string]any{"draft": true, "gate_open": false}},
		{Role: "context-creator", Type: record.EvConfirmed},
	} {
		if _, err := h.Append(req, e); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	for i, role := range []string{"context-creator", "analyzer"} {
		err := h.SessionDone(req, "t"+string(rune('1'+i)), role, role, record.Session{ID: role + "-1", Harness: "omp", Model: "claude-sonnet-5-5",
			Started: record.Unix(t0), Ended: record.Unix(t0.Add(time.Minute)), Status: "accepted",
			Usage: []record.SessionUsage{{Model: "claude-sonnet-5-5", Input: 1000, Output: 100}}, Tools: []record.SessionTool{{Name: "bash"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.WriteReport(record.RoleReport{Role: "qc", Request: req, Lane: "t1", Step: "static", Verdict: record.Pass, Did: []string{"ran"}, Next: "review",
		Checks: []record.CheckResult{{Name: "mutation", Coverage: record.CoverageRan, Detail: "3 mutants killed, 1 survived; 1 changed test files checked"}}}); err != nil {
		t.Fatal(err)
	}
	if got := counts(t, h.DB); got["agent_spans"] != 0 || got["sloppiness_samples"] != 0 {
		t.Fatalf("nothing is recorded without a recorder: %v", got)
	}

	home := t.TempDir()
	run := func() importer.Report {
		rep, err := importer.Run(context.Background(), h.DB, home, importer.Options{Only: []string{"metrics"}})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Failed() {
			t.Fatalf("import failed: %+v", rep.Steps)
		}
		return rep
	}
	rep := run()
	first := counts(t, h.DB)
	if first["agent_spans"] != 2 || first["human_waits"] != 2 || first["sloppiness_samples"] == 0 {
		t.Fatalf("after the import: %v (%+v)", first, rep.Steps)
	}
	run()
	if again := counts(t, h.DB); again["agent_spans"] != first["agent_spans"] || again["human_waits"] != first["human_waits"] || again["sloppiness_samples"] != first["sloppiness_samples"] {
		t.Fatalf("a second import changed the rows: %v then %v", first, again)
	}

	store := metrics.NewStore(h.DB)
	now := time.Now()
	page, err := store.Timeline(context.Background(), req, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Spans) != 2 || page.Project != "bakery-blog" || page.Spans[0].ToolCalls != 1 || page.Spans[0].CostUSD <= 0 || len(page.Waits) != 2 {
		t.Fatalf("timeline %+v", page)
	}
	pm, err := store.ProjectMetrics(context.Background(), "bakery-blog", 90, "90d", t0.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if pm.Totals.Spans != 2 || pm.Totals.Conversations != 1 {
		t.Fatalf("the project's metrics find the imported spans without conversations.project: %+v", pm.Totals)
	}
}
