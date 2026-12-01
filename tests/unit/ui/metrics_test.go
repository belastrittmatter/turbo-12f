package ui_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func decodeJSON[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v
}

// A conversation that runs through the real recording path (sessions finishing, questions asked and answered, a plan
// written and confirmed) leaves spans, waits and samples that the three metrics endpoints return.
func TestMetricsEndpointsReturnWhatTheRecordingPathWrote(t *testing.T) { // not parallel: it owns the default recorder
	a := newApp(t)
	rec := metrics.New(a.home.DB, metrics.Options{Warn: func(msg string, n int64) { t.Logf("%s (%d)", msg, n) }})
	metrics.SetDefault(rec)
	t.Cleanup(func() {
		metrics.SetDefault(nil)
		rec.Close(10 * time.Second)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	flush := func() {
		t.Helper()
		if err := rec.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}

	t0 := time.Now().Add(-30 * time.Minute).Truncate(time.Second)
	outcome := omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 3,
		Usage:     []omprpc.ModelUsage{{Model: "anthropic/claude-sonnet-5-5", Input: 120_000, Output: 8_000, CacheRead: 400_000, CacheWrite: 30_000}},
		ToolCalls: []omprpc.ToolCall{{Name: "bash", Started: t0, Duration: time.Second}, {Name: "edit", Failed: true, Started: t0, Duration: time.Second}}}
	for _, s := range []struct {
		lane, role, step, id string
		from, to             time.Duration
	}{
		{"", "context-creator", "context-creator", "context-1", 0, 40 * time.Second},
		{"t1", "analyzer", "analyze", "analyzer-1", 5 * time.Minute, 6 * time.Minute},
		{"t1", "engineer", "engineer", "engineer-1", 6 * time.Minute, 14 * time.Minute},
	} {
		if err := a.home.SessionDone(bakeryReq, s.lane, s.role, s.step, omprpc.SessionOf(s.id, "omp", "anthropic/claude-sonnet-5-5", t0.Add(s.from), t0.Add(s.to), outcome)); err != nil {
			t.Fatal(err)
		}
	}
	steps := []record.Event{
		{Role: "context-creator", Type: record.EvQuestion, Detail: map[string]any{"id": "q1-1", "turn": 1, "must_have": "name", "text": "What is the bakery called?"}},
		{Role: "context-creator", Type: record.EvQuestion, Detail: map[string]any{"id": "q1-2", "turn": 1, "must_have": "style", "text": "Which style?", "recommended": "Warm",
			"options": []map[string]any{{"label": "Warm"}, {"label": "Plain"}}}},
		{Role: "context-creator", Type: record.EvInput, Detail: map[string]any{"turn": 2, "by": "person:ed@example.com",
			"text": "1. What is the bakery called?\nAnswer: Crumb\n\n2. Which style?\nAnswer: Warm"}},
		{Role: "context-creator", Type: record.EvSpecWritten, Detail: map[string]any{"turn": 2, "draft": true, "gate_open": false}},
		{Role: "context-creator", Type: record.EvConfirmed, Detail: map[string]any{"acceptor": "ed@example.com"}},
	}
	for _, e := range steps {
		if _, err := a.home.Append(bakeryReq, e); err != nil {
			t.Fatal(err)
		}
	}
	flush()
	if st := rec.Stats(); st.Dropped != 0 {
		t.Fatalf("the recording path dropped %d rows", st.Dropped)
	}

	op := a.operator()
	rr := a.get("/api/c/"+bakeryReq+"/timeline", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("timeline = %d %s", rr.Code, rr.Body)
	}
	page := decodeJSON[metrics.TimelinePage](t, rr.Body.Bytes())
	if page.Conversation != bakeryReq || len(page.Spans) != 3 || page.Running {
		t.Fatalf("timeline %+v", page)
	}
	if got := page.Spans[0]; got.Role != "context-creator" || got.Harness != "omp" || got.TokensIn != 120_000 || got.CacheRead != 400_000 ||
		got.ToolCalls != 2 || got.ToolFailures != 1 || got.Exit != "accepted" || got.CostUSD <= 0 || got.CostSource == "" {
		t.Fatalf("first span %+v", got)
	}
	if page.Spans[2].Lane != "t1" || page.Spans[2].Mode != "" || page.Spans[1].Mode != "analyze" {
		t.Fatalf("lanes and modes %+v", page.Spans)
	}
	if len(page.Waits) != 2 || page.Waits[0].Kind != metrics.WaitQuestion || page.Waits[0].EndMs == nil ||
		page.Waits[1].Kind != metrics.WaitPlanConfirm || page.Waits[1].EndMs == nil {
		t.Fatalf("waits %+v", page.Waits)
	}
	if page.Totals.Spans != 3 || page.Totals.ToolCalls != 6 || page.Totals.WaitSeconds <= 0 {
		t.Fatalf("totals %+v", page.Totals)
	}
	if rr := a.get("/api/c/"+floristReq+"/timeline", ""); rr.Code != http.StatusUnauthorized && rr.Code != http.StatusForbidden {
		t.Fatalf("a signed-out viewer got %d", rr.Code)
	}

	rr = a.get("/api/metrics/sloppiness?scope=questions&range=7d", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("sloppiness = %d %s", rr.Code, rr.Body)
	}
	sl := decodeJSON[metrics.SloppinessPage](t, rr.Body.Bytes())
	got := map[string]float64{}
	for _, m := range sl.Metrics {
		if m.Latest != nil {
			got[m.Metric] = *m.Latest
		}
	}
	if sl.Scope != "questions" || got[metrics.QuestionsAsked] != 2 || got[metrics.QuestionsRounds] != 1 || got[metrics.QuestionsDefaultRate] != 0.5 ||
		got[metrics.QuestionsCustomRate] != 0 || got[metrics.QuestionsTimeToAccept] <= 0 {
		t.Fatalf("question samples %v from %+v", got, sl)
	}
	if rr := a.get("/api/metrics/sloppiness?scope=nonsense", op); rr.Code != http.StatusBadRequest {
		t.Fatalf("bad scope = %d", rr.Code)
	}
	if rr := a.get("/api/metrics/sloppiness?range=1y", op); rr.Code != http.StatusBadRequest {
		t.Fatalf("bad range = %d", rr.Code)
	}
	member := a.member(op, "viewer@example.com", "bakery-blog", "viewer")
	if rr := a.get("/api/metrics/sloppiness", member); rr.Code != http.StatusForbidden {
		t.Fatalf("a member reading the factory-wide trends got %d, want 403", rr.Code)
	}
	if rr := a.get("/api/metrics/sloppiness?project=florist", member); rr.Code != http.StatusNotFound {
		t.Fatalf("a member reading a project they cannot see got %d, want 404", rr.Code)
	}
	if rr := a.get("/api/metrics/sloppiness?project=bakery-blog", member); rr.Code != http.StatusOK {
		t.Fatalf("a member reading their project got %d %s", rr.Code, rr.Body)
	}

	rr = a.get("/api/p/bakery-blog/metrics?range=30d", member)
	if rr.Code != http.StatusOK {
		t.Fatalf("project metrics = %d %s", rr.Code, rr.Body)
	}
	pm := decodeJSON[metrics.ProjectMetricsPage](t, rr.Body.Bytes())
	if pm.Project != "bakery-blog" || pm.Range != "30d" || len(pm.Sloppiness) == 0 || pm.ByRole == nil || pm.Phases == nil {
		t.Fatalf("project metrics %+v", pm)
	}
	if rr := a.get("/api/p/bakery-blog/metrics?range=2d", member); rr.Code != http.StatusBadRequest {
		t.Fatalf("bad project range = %d", rr.Code)
	}
}

// seedMetrics fills the metrics tables of a's database through a recorder of its own (not the default one) and
// returns the store that reads them: a finished span, a running one, an answered and an open wait, and a sample of
// each scope, all for the bakery project's conversation.
func seedMetrics(t *testing.T, a *app) *metrics.Store {
	t.Helper()
	rec := metrics.New(a.home.DB, metrics.Options{})
	defer rec.Close(10 * time.Second)
	now := time.Now().Add(-time.Hour).Truncate(time.Second)
	rec.Span(metrics.Span{ID: "seed:1", Conversation: workedReq, Project: "bakery-blog", Lane: "t1", Role: "engineer", Mode: "fix-attempt", Harness: "omp",
		Model: "claude-sonnet-5-5", Started: now, Ended: now.Add(3 * time.Minute), TokensIn: 1000, TokensOut: 200, CostUSD: 0.02, CostSource: "reported",
		ToolCalls: 4, ToolFailures: 1, Exit: "accepted"})
	rec.Span(metrics.Span{ID: "seed:2", Conversation: workedReq, Project: "bakery-blog", Lane: "t2", Role: "qc", Harness: "agy", Model: "gemini-4-carbon", Started: now.Add(time.Minute)})
	rec.Wait(metrics.Wait{ID: "seed:w1", Conversation: workedReq, Project: "bakery-blog", Kind: metrics.WaitQuestion, WaitingOn: "person", Asked: now, Answered: now.Add(2 * time.Minute)})
	rec.Wait(metrics.Wait{ID: "seed:w2", Conversation: workedReq, Project: "bakery-blog", Lane: "t1", Kind: metrics.WaitApproval, WaitingOn: "operator", Asked: now.Add(5 * time.Minute)})
	rec.Samples(
		metrics.Sample{Key: "seed:s1", Scope: metrics.ScopeUI, Metric: metrics.UIAxeSerious, Value: 2, Unit: "count", Conversation: workedReq, Project: "bakery-blog", At: now},
		metrics.Sample{Key: "seed:s2", Scope: metrics.ScopeCode, Metric: metrics.CodeMutationScore, Value: 0.5, Unit: "ratio", Conversation: workedReq, Project: "bakery-blog", At: now},
		metrics.Sample{Key: "seed:s3", Scope: metrics.ScopeQuestions, Metric: metrics.QuestionsAsked, Value: 9, Unit: "count", Conversation: workedReq, Project: "bakery-blog", At: now},
	)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if st := rec.Stats(); st.Dropped != 0 {
		t.Fatalf("seeding dropped %d rows", st.Dropped)
	}
	return rec.Store()
}

// A team agent that has started but not returned is a running span on the timeline; its finished span replaces it.
func TestTimelineShowsAWorkingAgentFromItsStepStartedEventUntilItsSpanArrives(t *testing.T) { // not parallel: it owns the default recorder
	a := newApp(t)
	rec := metrics.New(a.home.DB, metrics.Options{Warn: func(msg string, n int64) { t.Logf("%s (%d)", msg, n) }})
	metrics.SetDefault(rec)
	t.Cleanup(func() {
		metrics.SetDefault(nil)
		rec.Close(10 * time.Second)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, e := range []record.Event{
		{Type: orchestrator.EvFlowChosen, Detail: map[string]any{"flow": orchestrator.Team.Name}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment form"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Analyze},
	} {
		if _, err := a.home.Append(bakeryReq, e); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now().Add(-90 * time.Second).Truncate(time.Second)
	outcome := omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1,
		Usage: []omprpc.ModelUsage{{Model: "anthropic/claude-sonnet-5-5", Input: 1000, Output: 100}}}
	if err := a.home.SessionDone(bakeryReq, "t1", "analyzer", "analyze", omprpc.SessionOf("analyzer-1", "omp", "anthropic/claude-sonnet-5-5", started, started.Add(30*time.Second), outcome)); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
	} {
		if _, err := a.home.Append(bakeryReq, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	timeline := func() metrics.TimelinePage {
		t.Helper()
		rr := a.get("/api/c/"+bakeryReq+"/timeline", a.operator())
		if rr.Code != http.StatusOK {
			t.Fatalf("timeline = %d %s", rr.Code, rr.Body)
		}
		return decodeJSON[metrics.TimelinePage](t, rr.Body.Bytes())
	}

	if page := timeline(); len(page.Spans) != 1 || page.Running {
		t.Fatalf("with no build running, a step that started and never ended is not a working agent: %+v", page)
	}
	unlockRun := holdExternalLock(t, a.home, record.LockRun, bakeryReq)
	defer unlockRun()
	page := timeline()
	if len(page.Spans) != 2 || !page.Running || page.Totals.Spans != 2 {
		t.Fatalf("the finished plan and the working build: %+v", page)
	}
	plan, build := page.Spans[0], page.Spans[1]
	if plan.Role != "analyzer" || plan.EndMs == nil {
		t.Fatalf("the plan span is finished: %+v", plan)
	}
	if build.Role != "engineer" || build.Lane != "t1" || build.EndMs != nil || build.StartMs <= 0 {
		t.Fatalf("the build has started and has not returned, so its span runs: %+v", build)
	}

	buildStart := time.Now().Add(-time.Second).Truncate(time.Second)
	if err := a.home.SessionDone(bakeryReq, "t1", "engineer", "engineer", omprpc.SessionOf("engineer-1", "omp", "anthropic/claude-sonnet-5-5", buildStart, buildStart.Add(time.Second), outcome)); err != nil {
		t.Fatal(err)
	}
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	page = timeline()
	var builds []metrics.TimelineSpan
	for _, s := range page.Spans {
		if s.Role == "engineer" {
			builds = append(builds, s)
		}
	}
	if len(builds) != 1 || builds[0].EndMs == nil || builds[0].ID != metrics.SessionSpanID(bakeryReq, "engineer-1") || len(page.Spans) != 2 || page.Totals.Spans != 2 {
		t.Fatalf("the returned build is one finished span, with no running copy: %+v", page.Spans)
	}
}
