package rollup_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func TestOutcomesAreRecordedOnceAndABadKindBecomesOneProposal(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	released := record.Event{Type: record.EvStepDone, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Detail: map[string]any{"by": "orchestrator"}}
	extraTry := sendBack("t1", "code-review", "retry-token", "x")
	decide := func(req string, d record.Decision) {
		t.Helper()
		d.Request, d.By, d.Reason = req, "factory:test", "because"
		if len(d.Options) == 0 {
			d.Options = []string{d.Choice, "other"}
		}
		if _, err := h.WriteDecision(d); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 10 {
		req := fmt.Sprintf("r-20261101-0000%02d-0001", i)
		events := []record.Event{released}
		if i < 4 {
			events = []record.Event{extraTry, released}
		}
		request(t, h, req, "/p/bakery", events...)
		decide(req, record.Decision{Kind: "route", Question: "Which tasks?", Choice: "one per type"})
	}
	first := "r-20261101-000000-0001"
	decide(first, record.Decision{Kind: "decided-for-you", Question: "How many posts on the home page?", Choice: "10", DecidedForYou: true})
	decide(first, record.Decision{Lane: "t1", Kind: "analyzer-approach", Question: "How?", Choice: "a list view"})
	decide(first, record.Decision{Lane: "t1", Kind: "analyzer-approach", Question: "How?", Choice: "a paged list"})
	if _, err := h.Append(first, record.Event{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	decide("r-20261101-000005-0001", record.Decision{Kind: "decided-for-you", Question: "How many posts on the home page?", Choice: "20"})

	outcomes, err := rollup.Outcomes(h)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, o := range outcomes {
		got[o.Kind+"="+o.Value]++
	}
	want := map[string]int{"route=bad": 4, "route=good": 6, "analyzer-approach=overturned": 1, "analyzer-approach=good": 1, "decided-for-you=changed": 1, "decided-for-you=kept": 1}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("outcomes %v, want %v", got, want)
	}
	if n, err := rollup.RecordOutcomes(h); err != nil || n != 14 {
		t.Fatalf("first run recorded %d, %v", n, err)
	}
	if n, err := rollup.RecordOutcomes(h); err != nil || n != 0 {
		t.Fatalf("a second run recorded %d more, %v: outcomes are recorded once", n, err)
	}

	now := time.Now()
	sc, err := rollup.Score(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Requests) != 10 || sc.Released != 10 || len(sc.Proposals) != 1 || sc.Proposals[0].Kind != "route" || sc.Proposals[0].Bad != 4 {
		t.Fatalf("scorecard %+v", sc)
	}
	text := sc.Render()
	for _, want := range []string{"Requests: 10, released: 10", "[proposed] Review the Strategist's routing rules", "(4 of 10, 40%)", "decided-for-you): changed, request r-20261101-000005-0001 chose differently"} {
		if !strings.Contains(text, want) {
			t.Errorf("the scorecard lacks %q:\n%s", want, text)
		}
	}
	path := filepath.Join(h.Dir, "proposals", "route-"+sc.From.UTC().Format("2006-01-02")+".json")
	if err := os.WriteFile(path, []byte(strings.Replace(mustRead(t, path), `"proposed"`, `"approved"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	sc, err = rollup.Score(h, 30*24*time.Hour, now)
	if err != nil || len(sc.Proposals) != 1 || sc.Proposals[0].Status != "approved" {
		t.Fatalf("a second scorecard in the window wrote another proposal or lost the approval: %v %+v", err, sc.Proposals)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestExpandedOutcomesGradeStrategistSRETriageAndObserver(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	mergedLane := func(lane string) record.Event {
		return record.Event{Type: record.EvStepDone, Lane: lane, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}
	}
	released := record.Event{Type: record.EvStepDone, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Detail: map[string]any{"by": "orchestrator"}}
	decide := func(req, lane, kind, choice string) string {
		t.Helper()
		if _, err := h.WriteDecision(record.Decision{
			Request: req, Lane: lane, Kind: kind,
			Question: kind + "?", Options: []string{choice, "other"}, Choice: choice, Reason: "because", By: "factory:test",
		}); err != nil {
			t.Fatal(err)
		}
		ds, err := h.Decisions(req)
		if err != nil {
			t.Fatal(err)
		}
		return ds[len(ds)-1].ID
	}

	reqStratMerged := "r-20261126-000001-0001"
	request(t, h, reqStratMerged, "/p/bakery", mergedLane("t1"), released)
	dStratGood := decide(reqStratMerged, "t1", "strategist-route", "engineer")
	dStratReroute1 := decide(reqStratMerged, "t2", "strategist-route", "engineer")
	dStratReroute2 := decide(reqStratMerged, "t2", "strategist-route", "analyzer")
	if _, err := h.Append(reqStratMerged, record.Event{Type: record.EvProblem, Lane: "t2", Step: orchestrator.Analyze, Detail: map[string]any{"why": "blocked"}}); err != nil {
		t.Fatal(err)
	}

	for i := range 4 {
		req := fmt.Sprintf("r-20261126-0000%02d-0001", i+2)
		request(t, h, req, "/p/bakery",
			record.Event{Type: record.EvProblem, Lane: "t1", Step: orchestrator.CodeReview, Detail: map[string]any{"why": "still failing"}})
		decide(req, "t1", "strategist-route", "engineer")
	}

	reqSREGood := "r-20261126-000010-0001"
	request(t, h, reqSREGood, "/p/bakery",
		mergedLane("t1"), released, record.Event{Type: record.EvDelivered, Detail: map[string]any{"rolled_back": false}})
	dSREKeep := decide(reqSREGood, "", "sre-triage", "project_defect")
	dSREDiff := decide(reqSREGood, "", "sre-triage", "platform_outage")
	dSREDelivered := decide(reqSREGood, "", "sre-triage", "project_defect")

	reqSRENoiseFail := "r-20261126-000011-0001"
	request(t, h, reqSRENoiseFail, "/p/bakery",
		record.Event{Type: record.EvDelivered, Detail: map[string]any{"rolled_back": true}})
	dSRENoiseBad := decide(reqSRENoiseFail, "", "sre-triage", "noise")
	dObsRollback := decide(reqSRENoiseFail, "", "observer-release", "merge")

	reqObs := "r-20261126-000012-0001"
	request(t, h, reqObs, "/p/bakery",
		mergedLane("t1"),
		record.Event{Type: orchestrator.EvSendBack, Lane: "t2", Step: orchestrator.Analyze, Detail: map[string]any{
			"from": orchestrator.Engineer, "to": orchestrator.Analyze, "kind": "retry-token", "hash": "approval-t2", "by": "alice",
		}})
	dObsGood := decide(reqObs, "t1", "observer-approval", "approve")
	dObsOverturned := decide(reqObs, "t2", "observer-approval", "approve")

	outcomes, err := rollup.Outcomes(h)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]rollup.Outcome{}
	for _, o := range outcomes {
		byID[o.Request+"/"+o.Decision] = o
	}
	want := map[string]string{
		reqStratMerged + "/" + dStratGood:     rollup.Good,
		reqStratMerged + "/" + dStratReroute1: rollup.Bad,
		reqStratMerged + "/" + dStratReroute2: rollup.Bad,
		reqSREGood + "/" + dSREKeep:           rollup.Overturned,
		reqSREGood + "/" + dSREDiff:           rollup.Overturned,
		reqSREGood + "/" + dSREDelivered:      rollup.Good,
		reqSRENoiseFail + "/" + dSRENoiseBad:  rollup.Bad,
		reqSRENoiseFail + "/" + dObsRollback:  rollup.Bad,
		reqObs + "/" + dObsGood:               rollup.Good,
		reqObs + "/" + dObsOverturned:         rollup.Overturned,
	}
	for k, wantVal := range want {
		if got := byID[k].Value; got != wantVal {
			t.Fatalf("outcome %s = %q (%+v), want %q", k, got, byID[k], wantVal)
		}
	}

	wrote, err := rollup.RecordOutcomes(h)
	if err != nil || wrote == 0 {
		t.Fatalf("first RecordOutcomes = %d, %v", wrote, err)
	}
	wroteAgain, err := rollup.RecordOutcomes(h)
	if err != nil || wroteAgain != 0 {
		t.Fatalf("second RecordOutcomes should be idempotent (0), got %d, %v", wroteAgain, err)
	}

	sc, err := rollup.Score(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	foundProposal := false
	for _, p := range sc.Proposals {
		if p.Kind == "strategist-route" {
			foundProposal = true
		}
	}
	if !foundProposal {
		t.Fatalf("expected strategist-route proposal in scorecard, got %+v", sc.Proposals)
	}
}

func TestRecordOutcomesConcurrentCallsDoNotDuplicateEvents(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	released := record.Event{Type: record.EvStepDone, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Detail: map[string]any{"by": "orchestrator"}}
	const reqCount = 10
	for i := range reqCount {
		req := fmt.Sprintf("r-20261126-0001%02d-0001", i)
		request(t, h, req, "/p/bakery", released)
		if _, err := h.WriteDecision(record.Decision{
			Request: req, Kind: "route", Question: "Which tasks?", Options: []string{"a", "b"}, Choice: "a", Reason: "best", By: "factory:test",
		}); err != nil {
			t.Fatal(err)
		}
	}

	const workers = 8
	start := make(chan struct{})
	var totalWritten atomic.Int64
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			n, err := rollup.RecordOutcomes(h)
			totalWritten.Add(int64(n))
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent RecordOutcomes error: %v", err)
		}
	}
	if got := totalWritten.Load(); got != reqCount {
		t.Fatalf("total outcomes written across concurrent callers = %d, want %d", got, reqCount)
	}
	for i := range reqCount {
		req := fmt.Sprintf("r-20261126-0001%02d-0001", i)
		events, err := h.Events(req)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, ev := range events {
			if ev.Type == rollup.EvOutcome {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("request %s has %d outcome events, want 1", req, count)
		}
	}
}

func TestRecordOutcomesForOnlyScansTargetRequests(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	released := record.Event{Type: record.EvStepDone, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Detail: map[string]any{"by": "orchestrator"}}

	corruptOld := "r-20261125-000001-0001"
	request(t, h, corruptOld, "/p/bakery", released)
	if err := os.WriteFile(filepath.Join(h.RequestDir(corruptOld), "events.jsonl"), []byte("{not-json\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	req1 := "r-20261126-000001-0001"
	request(t, h, req1, "/p/bakery", released)
	if _, err := h.WriteDecision(record.Decision{
		Request: req1, Kind: "decided-for-you", Question: "How many posts?", Options: []string{"10", "20"}, Choice: "10", Reason: "default", By: "factory:test", DecidedForYou: true,
	}); err != nil {
		t.Fatal(err)
	}

	req2 := "r-20261126-000002-0001"
	request(t, h, req2, "/p/bakery", released)
	if _, err := h.WriteDecision(record.Decision{
		Request: req2, Kind: "route", Question: "Which tasks?", Options: []string{"a", "b"}, Choice: "a", Reason: "best", By: "factory:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDecision(record.Decision{
		Request: req2, Kind: "decided-for-you", Question: "How many posts?", Options: []string{"10", "20"}, Choice: "20", Reason: "user changed", By: "person:alice",
	}); err != nil {
		t.Fatal(err)
	}

	n, err := rollup.RecordOutcomesFor(h, req2)
	if err != nil || n != 2 {
		t.Fatalf("RecordOutcomesFor(req2) = %d, %v; want 2, nil (must not read corruptOld)", n, err)
	}
	req1Events, err := h.Events(req1)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range req1Events {
		if ev.Type == rollup.EvOutcome {
			t.Fatalf("req1 should not be updated by RecordOutcomesFor(req2): %+v", ev)
		}
	}

	n, err = rollup.RecordOutcomesFor(h, req1)
	if err != nil || n != 1 {
		t.Fatalf("RecordOutcomesFor(req1) = %d, %v; want 1, nil", n, err)
	}
	req1Events, err = h.Events(req1)
	if err != nil {
		t.Fatal(err)
	}
	var gotVal string
	for _, ev := range req1Events {
		if ev.Type == rollup.EvOutcome {
			gotVal, _ = ev.Detail["value"].(string)
		}
	}
	if gotVal != rollup.Changed {
		t.Fatalf("req1 decided-for-you outcome = %q, want %q", gotVal, rollup.Changed)
	}
}
