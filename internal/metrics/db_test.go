package metrics

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func flush(t *testing.T, r *Recorder) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := r.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
}

func newRecorder(t *testing.T) (*Recorder, *db.Client) {
	t.Helper()
	c := dbtest.New(t)
	r := New(c, Options{Warn: func(msg string, n int64) { t.Logf("%s (%d)", msg, n) }})
	t.Cleanup(func() { r.Close(10 * time.Second) })
	return r, c
}

func addConversation(t *testing.T, c *db.Client, id, project, title string) {
	t.Helper()
	if _, err := c.Exec(context.Background(), `INSERT INTO conversations (request_id, project, title) VALUES ($1, $2, $3)`, id, project, title); err != nil {
		t.Fatal(err)
	}
}

func TestSpansAndWaitsReachTheTimeline(t *testing.T) {
	r, c := newRecorder(t)
	addConversation(t, c, "r-1", "demo", "A shop")
	base := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

	detail := func(id string, start, end float64) map[string]any {
		return map[string]any{"id": id, "harness": "omp", "model": "anthropic/claude-sonnet-5-5", "started": float64(base.Unix()) + start,
			"ended": float64(base.Unix()) + end, "status": "accepted", "turns": 3.0,
			"usage": []any{map[string]any{"model": "claude-sonnet-5-5", "input": 1_000_000.0, "output": 100_000.0}},
			"tools": []any{map[string]any{"name": "bash"}, map[string]any{"name": "edit", "failed": true}}}
	}
	for _, s := range []struct {
		lane, role, step, id string
		from, to             float64
	}{
		{"", "context-creator", "context-creator", "context-1", 0, 60},
		{"t1", "analyzer", "analyze", "analyzer-1", 120, 180},
		{"t1", "engineer", "engineer", "engineer-1", 180, 400},
	} {
		sp, ok := SpanFromSession("r-1", s.lane, s.role, s.step, detail(s.id, s.from, s.to))
		if !ok {
			t.Fatal("no span")
		}
		r.Span(sp)
	}
	r.Span(Span{ID: "s:r-1:running", Conversation: "r-1", Lane: "t2", Role: "qc", Harness: "omp", Started: base.Add(500 * time.Second)})
	for _, w := range WaitsFromEvents("r-1", "", []Event{
		ev(2, 0, EvQuestion, "", "context-creator", map[string]any{"text": "Name?"}),
		ev(3, 60, EvInput, "", "context-creator", map[string]any{"text": "x"}),
		ev(4, 1000, EvQuestion, "t1", "analyzer", map[string]any{"text": "Which db?"}),
	}) {
		w.Asked = w.Asked.Add(base.Sub(fromUnix(1_700_000_000)))
		if !w.Answered.IsZero() {
			w.Answered = w.Answered.Add(base.Sub(fromUnix(1_700_000_000)))
		}
		r.Wait(w)
	}
	flush(t, r)
	if st := r.Stats(); st.Dropped != 0 {
		t.Fatalf("dropped %d rows", st.Dropped)
	}

	page, err := r.Store().Timeline(context.Background(), "r-1", base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if page.Project != "demo" || len(page.Spans) != 4 || len(page.Waits) != 2 || !page.Running {
		t.Fatalf("page: project=%q spans=%d waits=%d running=%v", page.Project, len(page.Spans), len(page.Waits), page.Running)
	}
	first := page.Spans[0]
	if first.Role != "context-creator" || first.Harness != "omp" || first.EndMs == nil || *first.EndMs-first.StartMs != 60_000 {
		t.Fatalf("first span %+v", first)
	}
	if first.TokensIn != 1_000_000 || first.TokensOut != 100_000 || first.ToolCalls != 2 || first.ToolFailures != 1 {
		t.Fatalf("first span counts %+v", first)
	}
	if first.CostSource != "estimated:2026-11-18" || first.CostUSD < 2.99 || first.CostUSD > 3.01 { // 1M*2 + 0.1M*10 = 3
		t.Fatalf("cost %v from %s", first.CostUSD, first.CostSource)
	}
	if page.Spans[1].Mode != "analyze" || page.Spans[1].Lane != "t1" || page.Spans[3].EndMs != nil {
		t.Fatalf("spans %+v", page.Spans)
	}
	if page.Waits[0].Kind != WaitQuestion || page.Waits[0].EndMs == nil || page.Waits[1].EndMs != nil {
		t.Fatalf("waits %+v", page.Waits)
	}
	if page.Totals.Spans != 4 || page.Totals.Conversations != 1 || page.Totals.Seconds != 60+60+220 || page.Totals.ToolCalls != 6 {
		t.Fatalf("totals %+v", page.Totals)
	}
	if page.StartMs == nil || *page.StartMs != base.UnixMilli() {
		t.Fatalf("start %v", page.StartMs)
	}
	if page.AsOfMs != base.Add(time.Hour).UnixMilli() {
		t.Fatalf("asOf %d", page.AsOfMs)
	}

	// Replaying a session upserts: nothing is duplicated and the ended span replaces the running one.
	r.Span(Span{ID: "s:r-1:running", Conversation: "r-1", Lane: "t2", Role: "qc", Harness: "omp", Started: base.Add(500 * time.Second), Ended: base.Add(530 * time.Second), Exit: "accepted"})
	flush(t, r)
	page, err = r.Store().Timeline(context.Background(), "r-1", base.Add(time.Hour))
	if err != nil || len(page.Spans) != 4 || page.Spans[3].EndMs == nil || page.Spans[3].Exit != "accepted" {
		t.Fatalf("replay: %v %+v", err, page.Spans)
	}
}

func TestProjectMetrics(t *testing.T) {
	r, c := newRecorder(t)
	addConversation(t, c, "r-1", "demo", "A shop")
	addConversation(t, c, "r-2", "other", "Another")
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	span := func(id, conv, role, harness, model, mode string, ago, dur time.Duration, in int64, cost float64) Span {
		start := now.Add(-ago)
		return Span{ID: id, Conversation: conv, Role: role, Harness: harness, Model: model, Mode: mode, Started: start, Ended: start.Add(dur),
			TokensIn: in, TokensOut: 10, CostUSD: cost, ToolCalls: 3, ToolFailures: 1}
	}
	for _, s := range []Span{
		span("a", "r-1", "analyzer", "omp", "claude-sonnet-5-5", "analyze", 48*time.Hour, 60*time.Second, 100, 0.5),
		span("b", "r-1", "engineer", "omp", "claude-sonnet-5-5", "", 47*time.Hour, 600*time.Second, 400, 2),
		span("c", "r-1", "code-review", "agy", "gemini-4-carbon", "", 46*time.Hour, 120*time.Second, 50, 0.25),
		span("old", "r-1", "engineer", "omp", "claude-sonnet-5-5", "", 200*24*time.Hour, 10*time.Second, 1, 9),
		span("elsewhere", "r-2", "engineer", "omp", "claude-sonnet-5-5", "", time.Hour, 10*time.Second, 1, 9),
	} {
		r.Span(s)
	}
	r.Wait(Wait{ID: "w1", Conversation: "r-1", Kind: WaitQuestion, Asked: now.Add(-40 * time.Hour), Answered: now.Add(-40*time.Hour + 5*time.Minute)})
	flush(t, r)

	page, err := r.Store().ProjectMetrics(context.Background(), "demo", 30, "30d", now)
	if err != nil {
		t.Fatal(err)
	}
	if page.Totals.Spans != 3 || page.Totals.Conversations != 1 || page.Totals.Seconds != 780 || page.Totals.CostUSD != 2.75 ||
		page.Totals.TokensIn != 550 || page.Totals.ToolCalls != 9 || page.Totals.ToolFailures != 3 || page.Totals.WaitSeconds != 300 {
		t.Fatalf("totals %+v", page.Totals)
	}
	if len(page.ByRole) != 3 || page.ByRole[0].Key != "engineer" || page.ByRole[0].Seconds != 600 || page.ByRole[0].Tokens != 410 {
		t.Fatalf("by role %+v", page.ByRole)
	}
	if len(page.ByHarness) != 2 || page.ByHarness[0].Key != "omp" || len(page.ByModel) != 2 {
		t.Fatalf("by harness %+v by model %+v", page.ByHarness, page.ByModel)
	}
	modes := map[string]int{}
	for _, g := range page.ByMode {
		modes[g.Key] = g.Spans
	}
	if modes["analyze"] != 1 || modes["unspecified"] != 2 {
		t.Fatalf("by mode %+v", page.ByMode)
	}
	phases := map[string]float64{}
	for _, p := range page.Phases {
		phases[p.Phase] = p.Seconds
	}
	if phases["analyze"] != 60 || phases["implement"] != 600 || phases["review"] != 120 || phases["waiting"] != 300 {
		t.Fatalf("phases %+v", page.Phases)
	}
	if len(page.Sloppiness) == 0 {
		t.Fatal("the project page lists every metric, even without data")
	}
}

func TestSloppinessTrendsAndOffenders(t *testing.T) {
	r, c := newRecorder(t)
	addConversation(t, c, "r-1", "demo", "Sloppy one")
	addConversation(t, c, "r-2", "demo", "Clean one")
	addConversation(t, c, "r-3", "other", "Other project")
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	mk := func(conv, metric, scope, unit string, v float64, ago time.Duration, lane string) Sample {
		key := conv + ":" + metric + ":" + lane
		return Sample{Key: key, Scope: scope, Metric: metric, Value: v, Unit: unit, Conversation: conv, At: now.Add(-ago)}
	}
	r.Samples(
		mk("r-1", CodeMutationScore, ScopeCode, "ratio", 0.4, 24*time.Hour, ""),
		mk("r-2", CodeMutationScore, ScopeCode, "ratio", 0.95, 2*24*time.Hour, ""),
		mk("r-1", CodeRepairLoops, ScopeCode, "count", 6, 24*time.Hour, ""),
		mk("r-1", UIAxeSerious, ScopeUI, "count", 2, 20*time.Hour, "t1"), // two lanes add up for a count
		mk("r-1", UIAxeSerious, ScopeUI, "count", 3, 19*time.Hour, "t2"),
		mk("r-2", UIAxeSerious, ScopeUI, "count", 0, 19*time.Hour, "t1"),
		mk("r-3", CodeMutationScore, ScopeCode, "ratio", 0.1, 24*time.Hour, ""),
		mk("r-1", CodeMutationScore, ScopeCode, "ratio", 0.2, 40*24*time.Hour, "old"), // the period before the range: it is "previous"
		mk("r-1", CodeFilesTouched, ScopeCode, "count", 99, time.Hour, ""),
		Sample{Key: "ignored", Scope: "nonsense", Metric: "x"},
	)
	flush(t, r)
	if r.Stats().Dropped != 0 {
		t.Fatal("rows were dropped")
	}

	page, err := r.Store().Sloppiness(context.Background(), ScopeCode, "demo", 30, "30d", now)
	if err != nil {
		t.Fatal(err)
	}
	var mut, files *SloppinessMetric
	for i := range page.Metrics {
		switch page.Metrics[i].Metric {
		case CodeMutationScore:
			mut = &page.Metrics[i]
		case CodeFilesTouched:
			files = &page.Metrics[i]
		}
	}
	if files != nil {
		t.Fatal("a hidden metric is not listed")
	}
	if mut == nil || mut.Samples != 2 || len(mut.Points) != 2 || mut.Breaches != 1 || mut.Direction != Higher || mut.Limit != 0.8 {
		t.Fatalf("mutation metric %+v", mut)
	}
	if mut.Points[0].Day != "2026-11-26" || mut.Points[0].Value != 0.95 || mut.Points[1].Day != "2026-11-27" || mut.Points[1].Value != 0.4 {
		t.Fatalf("points %+v", mut.Points)
	}
	if mut.Latest == nil || mut.Previous == nil || math.Abs(*mut.Latest-0.675) > 1e-9 || *mut.Previous != 0.2 {
		t.Fatalf("latest/previous %v %v", mut.Latest, mut.Previous)
	}
	if len(page.Offenders) != 1 || page.Offenders[0].Conversation != "r-1" || page.Offenders[0].Title != "Sloppy one" ||
		page.Offenders[0].Project != "demo" || page.Offenders[0].Breaches != 2 {
		t.Fatalf("offenders %+v", page.Offenders)
	}
	if page.Offenders[0].Offences[0].Metric != CodeRepairLoops && page.Offenders[0].Offences[0].Metric != CodeMutationScore {
		t.Fatalf("offences %+v", page.Offenders[0].Offences)
	}

	all, err := r.Store().Sloppiness(context.Background(), "", "", 30, "30d", now)
	if err != nil {
		t.Fatal(err)
	}
	var axe *SloppinessMetric
	for i := range all.Metrics {
		if all.Metrics[i].Metric == UIAxeSerious {
			axe = &all.Metrics[i]
		}
	}
	if axe == nil || axe.Samples != 2 || axe.Breaches != 1 || axe.Latest == nil {
		t.Fatalf("axe %+v", axe)
	}
	if *axe.Latest != 2.5 { // r-1 = 2+3 over two lanes, r-2 = 0: the mean is 2.5
		t.Fatalf("axe latest %v", *axe.Latest)
	}
	if all.Samples == 0 || all.Offenders == nil {
		t.Fatalf("all %+v", all)
	}
	if _, err := r.Store().Sloppiness(context.Background(), "nope", "", 30, "30d", now); !errors.Is(err, ErrBadScope) {
		t.Fatalf("bad scope: %v", err)
	}
}

func TestObserveDerivesWaitsSamplesAndFileChurn(t *testing.T) {
	r, c := newRecorder(t)
	addConversation(t, c, "r-1", "demo", "First")
	addConversation(t, c, "r-2", "demo", "Second")
	base := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	at := func(sec float64) float64 { return float64(base.Unix()) + sec }
	step := func(seq int, sec float64, files ...any) Event {
		return Event{Seq: seq, TS: at(sec), Type: EvStepDone, Lane: "t1", Detail: map[string]any{"files": files}}
	}
	report := Report{Role: "code-review", Lane: "t1", Verdict: "fail"}

	r.Observe("k", func() (Snapshot, error) {
		return Snapshot{Conversation: "r-1", Events: []Event{step(1, 10, "a.go", "b.go", "c.go", "d.go")}, Reports: []Report{report}}, nil
	})
	flush(t, r)
	r.Observe("k", func() (Snapshot, error) {
		return Snapshot{Conversation: "r-2", Events: []Event{
			{Seq: 1, TS: at(86400 * 3), Type: EvQuestion, Detail: map[string]any{"text": "Which?"}},
			step(2, 86400*3+10, "b.go", "c.go", "x.go", "y.go"),
		}, Reports: []Report{report}}, nil
	})
	flush(t, r)
	r.Observe("k", func() (Snapshot, error) { return Snapshot{}, errors.New("the log could not be read") })
	flush(t, r)
	if st := r.Stats(); st.Dropped != 1 {
		t.Fatalf("a failed load is dropped and counted once: %+v", st)
	}

	row, err := c.QueryRow(context.Background(), `SELECT value, project, dims ->> 'retouched' FROM sloppiness_samples WHERE sample_key = $1`, "c:r-2:"+CodeFileChurn)
	if err != nil {
		t.Fatal(err)
	}
	var value float64
	var project, retouched string
	if err := row.Scan(&value, &project, &retouched); err != nil {
		t.Fatal(err)
	}
	if value != 0.5 || project != "demo" || retouched != "2" {
		t.Fatalf("churn %v project %q retouched %s", value, project, retouched)
	}
	row, err = c.QueryRow(context.Background(), `SELECT value FROM sloppiness_samples WHERE sample_key = $1`, "c:r-1:"+CodeFileChurn)
	if err != nil {
		t.Fatal(err)
	}
	if err := row.Scan(&value); err != nil || value != 0 {
		t.Fatalf("the first conversation touched files nobody had touched before, so its churn is 0: %v %v", value, err)
	}
	row, err = c.QueryRow(context.Background(), `SELECT answered_at IS NULL FROM human_waits WHERE conversation_id = 'r-2'`)
	if err != nil {
		t.Fatal(err)
	}
	var open bool
	if err := row.Scan(&open); err != nil || !open {
		t.Fatalf("the unanswered question is an open wait: %v %v", open, err)
	}
}

func TestRecorderDropsWhenTheQueueIsFullAndCountsIt(t *testing.T) {
	c := dbtest.New(t)
	var warned atomic.Int64
	block := make(chan struct{})
	r := New(c, Options{Queue: 1, Workers: 1, Warn: func(string, int64) { warned.Add(1) }})
	defer r.Close(time.Second)
	// the one worker blocks inside a build, so the queue cannot drain
	r.Observe("k", func() (Snapshot, error) { <-block; return Snapshot{}, nil })
	time.Sleep(100 * time.Millisecond)
	for i := range 5 {
		r.Wait(Wait{ID: "w" + string(rune('a'+i)), Asked: time.Now()})
	}
	st := r.Stats()
	close(block)
	if st.Dropped < 4 || warned.Load() != 1 {
		t.Fatalf("dropped=%d warned=%d", st.Dropped, warned.Load())
	}
}

func TestNilRecorderRecordsNothing(t *testing.T) {
	var r *Recorder
	r.Span(Span{ID: "x", Started: time.Now()})
	r.Wait(Wait{ID: "x", Asked: time.Now()})
	r.Samples(Sample{Key: "k", Scope: ScopeUI, Metric: "m"})
	r.Observe("k", func() (Snapshot, error) { return Snapshot{}, nil })
	if err := r.Flush(context.Background()); err != nil || r.Store() != nil || r.Stats() != (Stats{}) {
		t.Fatal("a nil recorder is a no-op")
	}
	RecordSession("r", "", "role", "step", map[string]any{"id": "x", "started": 1.0})
}

func TestRecorderGivesUpOnAPermanentError(t *testing.T) {
	c := dbtest.New(t)
	r := New(c, Options{Warn: func(string, int64) {}, Backoff: time.Millisecond})
	defer r.Close(time.Second)
	// the CHECK on the scope rejects this row; retrying would never help
	r.enqueue(job{kind: "bad", stmts: []db.Stmt{db.Idem(`INSERT INTO sloppiness_samples (sample_key, scope, metric, value) VALUES ('k', 'bogus', 'm', 1)`)}})
	flush(t, r)
	st := r.Stats()
	if st.Dropped != 1 || st.Retried != 0 || st.Written != 0 {
		t.Fatalf("%+v", st)
	}
}

func TestObserveCoalescesByKeyWhileQueued(t *testing.T) {
	c := dbtest.New(t)
	r := New(c, Options{Workers: 1, Warn: func(string, int64) {}})
	defer r.Close(5 * time.Second)
	block := make(chan struct{})
	r.Observe("busy", func() (Snapshot, error) { <-block; return Snapshot{}, nil })
	time.Sleep(100 * time.Millisecond) // the only worker is now inside the first load
	var first, second atomic.Int64
	r.Observe("c", func() (Snapshot, error) { first.Add(1); return Snapshot{}, nil })
	r.Observe("c", func() (Snapshot, error) { second.Add(1); return Snapshot{}, nil })
	close(block)
	flush(t, r)
	if first.Load() != 0 || second.Load() != 1 {
		t.Fatalf("the newer load replaces the queued one: first=%d second=%d", first.Load(), second.Load())
	}
}
