package ui_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

func TestGraphAndStreamHideUnauthorizedAndMissingRequestsEqually(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	member := a.member(op, "baker@example.com", "bakery-blog", "viewer")
	missingID := "r-20261122-100000-cccc"
	for _, suffix := range []string{"/graph", "/stream"} {
		hidden := a.get("/api/r/"+floristReq+suffix, member)
		missing := a.get("/api/r/"+missingID+suffix, member)
		if hidden.Code != http.StatusNotFound || missing.Code != http.StatusNotFound || hidden.Body.String() != missing.Body.String() {
			t.Fatalf("%s: hidden=%d %q missing=%d %q", suffix, hidden.Code, hidden.Body.String(), missing.Code, missing.Body.String())
		}
	}
}

func TestGraphEndpointReturnsFlowGraphAndHonorsDetailedView(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.worked(t, "lan@example.com")

	type graphPayload struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Detailed bool   `json:"detailed"`
		rollup.FlowGraph
	}

	simple := decode[graphPayload](t, a.get("/api/r/"+workedReq+"/graph", op))
	if simple.Detailed || len(simple.Pre) != 3 || len(simple.Lanes) != 2 || len(simple.Post) != 3 {
		t.Fatalf("simple graph: %+v", simple)
	}
	var qcSimple rollup.StepNode
	for _, s := range simple.Lanes[0].Steps {
		if s.ID == orchestrator.QC {
			qcSimple = s
		}
	}
	if qcSimple.FindingCount != 1 || qcSimple.Did != "" || len(qcSimple.Findings) != 0 {
		t.Fatalf("simple qc step leaked details or missed count: %+v", qcSimple)
	}

	det := decode[graphPayload](t, a.get("/api/r/"+workedReq+"/graph?view=detailed", op))
	if !det.Detailed {
		t.Fatalf("expected detailed=true")
	}
	var qcDet rollup.StepNode
	for _, s := range det.Lanes[0].Steps {
		if s.ID == orchestrator.QC {
			qcDet = s
		}
	}
	if qcDet.Did != "Ran 12 tests." || len(qcDet.Findings) != 1 || qcDet.Findings[0].Message != "the form loses text\nmore" {
		t.Fatalf("detailed qc step: %+v", qcDet)
	}
	if det.Title == "" {
		t.Fatalf("expected non-empty title in graph endpoint response: %+v", det)
	}
}

func TestGraphStreamClosesOnSessionRevocationAndServerClose(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.worked(t, "lan@example.com")
	member := a.member(op, "viewer@example.com", "bakery-blog", "viewer")

	srv := &ui.Server{
		Home:           a.home,
		Access:         a.acc,
		BaseURL:        base,
		Log:            a.log,
		StreamInterval: 20 * time.Millisecond,
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/r/"+workedReq+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: ui.CookieName, Value: member})

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	streamDone := make(chan int, 1)
	firstReady := make(chan struct{}, 1)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		count := 0
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "event: graph") {
				count++
				if count == 1 {
					firstReady <- struct{}{}
				}
			}
		}
		streamDone <- count
	}()

	select {
	case <-firstReady:
	case <-ctx.Done():
		t.Fatal("timed out waiting for first SSE frame")
	}

	if err := a.acc.SignOut(member); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(workedReq, record.Event{Lane: "t2", Type: record.EvStepStarted, Step: orchestrator.Merge}); err != nil {
		t.Fatal(err)
	}

	select {
	case seen := <-streamDone:
		if seen != 1 {
			t.Fatalf("expected SSE stream to terminate without pushing post-revocation event, got %d graph events", seen)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("expected SSE stream to terminate after session revocation")
	}

	req2, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/r/"+workedReq+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req2.AddCookie(&http.Cookie{Name: ui.CookieName, Value: op})
	resp2, err := ts.Client().Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()

	firstOpReady := make(chan struct{}, 1)
	opClosed := make(chan struct{}, 1)
	go func() {
		scanner := bufio.NewScanner(resp2.Body)
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "event: graph") {
				select {
				case firstOpReady <- struct{}{}:
				default:
				}
			}
		}
		close(opClosed)
	}()

	select {
	case <-firstOpReady:
	case <-ctx.Done():
		t.Fatal("timed out waiting for operator initial SSE frame")
	}

	srv.Close()

	select {
	case <-opClosed:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected srv.Close() to close open SSE stream immediately")
	}
}

func TestGraphStreamPushesLiveUpdatesOnEventAppend(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.worked(t, "lan@example.com")

	srv := &ui.Server{
		Home:           a.home,
		Access:         a.acc,
		BaseURL:        base,
		Log:            a.log,
		StreamInterval: 20 * time.Millisecond,
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/r/"+workedReq+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: ui.CookieName, Value: op})

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("unexpected content-type: %q", ct)
	}

	type streamEvent struct {
		LastSeq int               `json:"lastSeq"`
		Active  bool              `json:"active"`
		Lanes   []rollup.FlowLane `json:"lanes"`
	}

	events := make(chan streamEvent, 4)
	errs := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		var eventName, dataLine string
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if eventName == "graph" && dataLine != "" {
					var ev streamEvent
					if err := json.Unmarshal([]byte(dataLine), &ev); err != nil {
						errs <- err
						return
					}
					events <- ev
				}
				eventName, dataLine = "", ""
				continue
			}
			if strings.HasPrefix(line, "event:") {
				eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				dataLine = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			}
		}
		if err := scanner.Err(); err != nil && ctx.Err() == nil {
			errs <- err
		}
	}()

	var first streamEvent
	select {
	case first = <-events:
	case err := <-errs:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("timed out waiting for initial SSE graph event")
	}

	if _, err := a.home.Append(workedReq, record.Event{Lane: "t2", Type: record.EvStepStarted, Step: orchestrator.Merge}); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(1 * time.Second)
	for {
		select {
		case second := <-events:
			if second.LastSeq > first.LastSeq {
				var mergeStatus rollup.NodeStatus
				for _, s := range second.Lanes[1].Steps {
					if s.ID == orchestrator.Merge {
						mergeStatus = s.Status
					}
				}
				if !second.Active || mergeStatus != rollup.NodeRunning {
					t.Fatalf("second SSE graph did not reflect started step: active=%v merge=%s", second.Active, mergeStatus)
				}
				cancel()
				return
			}
		case err := <-errs:
			t.Fatal(err)
		case <-deadline:
			t.Fatal("timed out waiting for updated SSE graph event within 1s")
		}
	}
}
