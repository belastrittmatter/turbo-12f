package rollup_test

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func TestSummarizeEventsComputesSinglePassSummaryWithoutReadingBlobs(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)

	if _, err := h.Create("r-ask", map[string]any{"title": "Draft title", "opened_by": "ada@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": "/tmp/shop"}},
		{Type: record.EvInput, Detail: map[string]any{"text": "First prompt"}},
		{Type: record.EvInput, Detail: map[string]any{"text": ""}},
	} {
		if _, err := h.Append("r-ask", e); err != nil {
			t.Fatal(err)
		}
	}

	askSum, err := rollup.Summarize(h, "r-ask")
	if err != nil {
		t.Fatal(err)
	}
	askNow, err := rollup.Now(h, "r-ask")
	if err != nil {
		t.Fatal(err)
	}
	if askSum.Request != "r-ask" || askSum.Title != "Draft title" || askSum.State != "asking" {
		t.Fatalf("unexpected unconfirmed header: %+v", askSum)
	}
	if askSum.Opener != "ada@example.com" || askSum.BoundRepo != "/tmp/shop" || askSum.Delivered {
		t.Fatalf("unexpected opener/product/delivered: %+v", askSum)
	}
	if !slices.Equal(askSum.Inputs, []string{"First prompt"}) {
		t.Fatalf("inputs = %v", askSum.Inputs)
	}
	if len(askSum.Tasks) != 0 || askSum.Updated == 0 || askSum.Now != askNow {
		t.Fatalf("unexpected ask tasks/now: %+v now=%q", askSum, askNow)
	}

	wantTasks, err := rollup.Tasks(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	wantNow, err := rollup.Now(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	wantStatus, err := h.Status("r-1")
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": "/tmp/bakery"}},
		{Type: record.EvRoleReport, Detail: map[string]any{"ref": map[string]any{"path": "blobs/missing-report.json", "sha256": "dead"}}},
		{Type: record.EvDecision, Detail: map[string]any{"ref": map[string]any{"path": "blobs/missing-decision.json", "sha256": "dead"}}},
		{Type: record.EvDelivered},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := rollup.Tasks(h, "r-1"); err == nil {
		t.Fatal("expected rollup.Tasks to fail when report/decision blobs are missing")
	}
	sum, err := rollup.Summarize(h, "r-1")
	if err != nil {
		t.Fatalf("Summarize failed despite needing no blobs: %v", err)
	}
	now, err := rollup.Now(h, "r-1")
	if err != nil {
		t.Fatalf("Now failed despite needing no blobs: %v", err)
	}
	events, err := h.Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	if sum.BoundRepo != "/tmp/bakery" || !sum.Delivered || sum.Title != "Bakery blog" || sum.State != wantStatus.State {
		t.Fatalf("unexpected summary: %+v want state=%q", sum, wantStatus.State)
	}
	if sum.Now != wantNow || now != wantNow {
		t.Fatalf("now = %q / %q, want %q", sum.Now, now, wantNow)
	}
	if !slices.Equal(sum.Inputs, []string{"I want a blog for my bakery"}) {
		t.Fatalf("inputs = %v", sum.Inputs)
	}
	if !slices.Equal(sum.Tasks, wantTasks) || !slices.Equal(rollup.TasksFromEvents(events), wantTasks) {
		t.Fatalf("tasks = %+v, want %+v", sum.Tasks, wantTasks)
	}
	if wantTS := int64(events[len(events)-1].TS); sum.Updated != wantTS {
		t.Fatalf("updated = %d, want %d", sum.Updated, wantTS)
	}
	if _, err := h.Create("r-corrupt", map[string]any{"title": "Bad"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.RequestDir("r-corrupt"), "events.jsonl"), []byte("not json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rollup.Summarize(h, "r-corrupt"); err == nil {
		t.Fatal("expected error for corrupt events.jsonl")
	}
}

func TestQualityOfReadsEachRequestOnceAndIncludesEscapedBugs(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"r-empty", "r-a", "r-b", "r-other", "r-unbound"} {
		if _, err := h.Create(id, map[string]any{"title": id}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := h.Append("r-empty", record.Event{Type: record.EvProductBound, Detail: map[string]any{"repo": "/tmp/empty"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("r-empty", record.Event{Type: record.EvConfirmed}); err != nil {
		t.Fatal(err)
	}
	emptyQ, err := rollup.QualityOf(h, "r-empty")
	if err != nil {
		t.Fatal(err)
	}
	if emptyQ.CatchRate != -1 || emptyQ.Found != 0 || len(emptyQ.Escaped) != 0 || emptyQ.BlockingQuestions != 0 {
		t.Fatalf("empty quality = %+v", emptyQ)
	}

	for _, e := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": "/tmp/prod-a"}},
		{Type: record.EvQuestion, Detail: map[string]any{"question": "before confirm"}},
		{Type: record.EvConfirmed},
		{Type: record.EvQuestion, Detail: map[string]any{"question": "domain?"}},
		{Type: record.EvQuestion, Detail: map[string]any{"question": "domain?"}},
		{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{"kind": "retry-token", "from": "code-review", "hash": "h1"}},
		{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{"kind": "retry-token", "from": orchestrator.Engineer, "hash": "h2"}},
		{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{"kind": "retry-token", "from": orchestrator.Analyze, "hash": "h3"}},
		{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{"kind": "note", "from": "qc", "hash": "h4"}},
	} {
		if _, err := h.Append("r-a", e); err != nil {
			t.Fatal(err)
		}
	}

	for _, e := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": "/tmp/prod-a"}},
		{Type: record.EvConfirmed},
		{Lane: "t2", Type: orchestrator.EvSendBack, Detail: map[string]any{"kind": "retry-token", "from": "qc", "hash": "h5"}},
		{Lane: "b1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"type": "bug", "parent": "", "title": "broken footer", "severity": "major"}},
		{Lane: "b1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"type": "bug", "parent": "b1", "title": "child bug", "severity": "minor"}},
	} {
		if _, err := h.Append("r-b", e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.WriteDecision(record.Decision{
		Request: "r-b", Lane: "b1", Kind: "cause-class", Question: "Why?", Options: []string{"missing test"},
		Choice: "missing test", Reason: "No footer check", By: "factory:qc",
	}); err != nil {
		t.Fatal(err)
	}

	for _, e := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": "/tmp/prod-b"}},
		{Type: record.EvConfirmed},
		{Lane: "t9", Type: orchestrator.EvSendBack, Detail: map[string]any{"kind": "retry-token", "from": "qc", "hash": "h9"}},
		{Lane: "b9", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"type": "bug", "parent": "", "title": "other bug", "severity": "minor"}},
	} {
		if _, err := h.Append("r-other", e); err != nil {
			t.Fatal(err)
		}
	}

	q, err := rollup.QualityOf(h, "r-a")
	if err != nil {
		t.Fatal(err)
	}
	if q.Found != 2 || q.BlockingQuestions != 1 || len(q.Escaped) != 1 {
		t.Fatalf("unexpected quality counts: %+v", q)
	}
	if got := q.Escaped[0]; got.Request != "r-b" || got.Task != "b1" || got.Title != "broken footer" || got.Severity != "major" || got.CauseClass != "missing test" {
		t.Fatalf("unexpected escaped bug: %+v", got)
	}
	if math.Abs(q.CatchRate-2.0/3.0) > 1e-9 {
		t.Fatalf("catch rate = %v, want 2/3", q.CatchRate)
	}

	unboundEvents, err := h.Events("r-unbound")
	if err != nil {
		t.Fatal(err)
	}
	otherEvents, err := h.Events("r-other")
	if err != nil {
		t.Fatal(err)
	}
	unboundQ, err := rollup.QualityFromEvents(h, "r-unbound", "", map[string][]record.Event{
		"r-unbound": unboundEvents,
		"r-x":       append(otherEvents, record.Event{Lane: "t10", Type: orchestrator.EvSendBack, Detail: map[string]any{"kind": "retry-token", "from": "qc", "hash": "h10"}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if unboundQ.Found != 0 || len(unboundQ.Escaped) != 0 {
		t.Fatalf("unbound request should not aggregate other requests: %+v", unboundQ)
	}
	if _, err := h.Create("r-corrupt", map[string]any{"title": "Bad"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.RequestDir("r-corrupt"), "events.jsonl"), []byte("not json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rollup.QualityOf(h, "r-corrupt"); err == nil {
		t.Fatal("expected error when request events are corrupt")
	}
}
