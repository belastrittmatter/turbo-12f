package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

type fakeIssue struct {
	Number   int
	Title    string
	Body     string
	State    string
	Labels   []string
	Comments []string
}

// fakeBoard is a GitHub that keeps issues, as the kanban sync sees it.
type fakeBoard struct {
	mu          sync.Mutex
	issues      []*fakeIssue
	milestones  int
	creates     int
	updates     int
	listCalls   int
	srv         *httptest.Server
	milestoneID int
}

func newFakeBoard(t *testing.T) *fakeBoard {
	t.Helper()
	b := &fakeBoard{}
	b.srv = httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *fakeBoard) client() *ghapi.Client { return &ghapi.Client{Token: "tok", BaseURL: b.srv.URL} }

func (b *fakeBoard) find(n int) *fakeIssue {
	for _, iss := range b.issues {
		if iss.Number == n {
			return iss
		}
	}
	return nil
}

func (b *fakeBoard) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	defer b.mu.Unlock()
	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/repos/acme/app/milestones":
		b.milestones++
		_, _ = w.Write([]byte(`[]`))
	case r.Method == http.MethodPost && path == "/repos/acme/app/milestones":
		b.milestoneID++
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"number":%d,"title":"x","state":"open"}`, b.milestoneID)
	case r.Method == http.MethodGet && path == "/repos/acme/app/issues":
		b.listCalls++
		out := []map[string]any{}
		state := r.URL.Query().Get("state")
		for _, iss := range b.issues {
			if state == "open" && iss.State != "open" {
				continue
			}
			labels := []map[string]string{}
			for _, l := range iss.Labels {
				labels = append(labels, map[string]string{"name": l})
			}
			out = append(out, map[string]any{"number": iss.Number, "title": iss.Title, "body": iss.Body, "state": iss.State, "labels": labels,
				"html_url": fmt.Sprintf("https://github.com/acme/app/issues/%d", iss.Number)})
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodPost && path == "/repos/acme/app/issues":
		var in struct {
			Title  string   `json:"title"`
			Body   string   `json:"body"`
			Labels []string `json:"labels"`
		}
		_ = json.Unmarshal(raw, &in)
		b.creates++
		iss := &fakeIssue{Number: 100 + len(b.issues), Title: in.Title, Body: in.Body, State: "open", Labels: in.Labels}
		b.issues = append(b.issues, iss)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"number":%d,"title":%q,"state":"open","html_url":"https://github.com/acme/app/issues/%d"}`, iss.Number, iss.Title, iss.Number)
	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/repos/acme/app/issues/"):
		var n int
		_, _ = fmt.Sscanf(strings.TrimPrefix(path, "/repos/acme/app/issues/"), "%d", &n)
		iss := b.find(n)
		if iss == nil {
			http.NotFound(w, r)
			return
		}
		var in struct {
			State  string   `json:"state"`
			Title  string   `json:"title"`
			Body   string   `json:"body"`
			Labels []string `json:"labels"`
		}
		_ = json.Unmarshal(raw, &in)
		b.updates++
		if in.Labels != nil {
			iss.Labels = in.Labels
		}
		if in.State != "" {
			iss.State = in.State
		}
		if in.Title != "" {
			iss.Title = in.Title
		}
		if in.Body != "" {
			iss.Body = in.Body
		}
		_, _ = w.Write([]byte(`{}`))
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/comments"):
		var n int
		_, _ = fmt.Sscanf(strings.TrimPrefix(path, "/repos/acme/app/issues/"), "%d", &n)
		iss := b.find(n)
		if iss == nil {
			http.NotFound(w, r)
			return
		}
		var in struct {
			Body string `json:"body"`
		}
		_ = json.Unmarshal(raw, &in)
		iss.Comments = append(iss.Comments, in.Body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	default:
		http.NotFound(w, r)
	}
}

func (b *fakeBoard) issueFor(t *testing.T, lane string) *fakeIssue {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, iss := range b.issues {
		if strings.HasPrefix(iss.Title, "["+lane+"]") {
			return iss
		}
	}
	t.Fatalf("no issue for lane %s", lane)
	return nil
}

func newPlannedRequest(t *testing.T, reqID string, lanes ...string) record.Home {
	t.Helper()
	home := recordtest.New(t)
	if _, err := home.Create(reqID, map[string]any{"title": "Shop"}); err != nil {
		t.Fatal(err)
	}
	for _, l := range lanes {
		appendEvents(t, home, reqID, record.Event{Lane: l, Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": l, "type": "feature", "title": "feature: " + l, "sprint": 1}})
	}
	return home
}

func appendEvents(t *testing.T, home record.Home, reqID string, evs ...record.Event) {
	t.Helper()
	for _, ev := range evs {
		if _, err := home.Append(reqID, ev); err != nil {
			t.Fatal(err)
		}
	}
}

func syncOnce(t *testing.T, board *fakeBoard, home record.Home, reqID string) {
	t.Helper()
	if err := syncLaneIssues(context.Background(), board.client(), home, reqID, "acme/app", "", "staging", io.Discard); err != nil {
		t.Fatalf("syncLaneIssues: %v", err)
	}
}

func TestLaneIssuesOpenWithFactoryLabelAndFollowTheLane(t *testing.T) {
	const reqID = "r-20261201-100000-aa01"
	board := newFakeBoard(t)
	home := newPlannedRequest(t, reqID, "t1", "t2")
	appendEvents(t, home, reqID, record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer})

	syncOnce(t, board, home, reqID)
	t1, t2 := board.issueFor(t, "t1"), board.issueFor(t, "t2")
	if !slices.Contains(t1.Labels, kanban.LabelFactory) || !slices.Contains(t1.Labels, kanban.StatusInProgress) {
		t.Fatalf("t1 labels = %v", t1.Labels)
	}
	if !slices.Contains(t2.Labels, kanban.LabelFactory) || !slices.Contains(t2.Labels, kanban.StatusBacklog) {
		t.Fatalf("t2 labels = %v", t2.Labels)
	}
	if !strings.Contains(t1.Body, kanban.LaneMarker(reqID, "t1")) {
		t.Fatalf("lane issue lacks its marker:\n%s", t1.Body)
	}

	// Nothing changed: a second sync neither opens an issue nor touches one, nor asks GitHub for the milestones again.
	board.mu.Lock()
	creates, updates, milestoneCalls := board.creates, board.updates, board.milestones
	board.mu.Unlock()
	syncOnce(t, board, home, reqID)
	board.mu.Lock()
	if board.creates != creates || board.updates != updates || board.milestones != milestoneCalls || board.creates != 2 {
		t.Fatalf("second sync: creates %d->%d updates %d->%d milestone calls %d->%d", creates, board.creates, updates, board.updates, milestoneCalls, board.milestones)
	}
	board.mu.Unlock()

	// A person's own label on the issue survives the lane moving on, and the factory label stays.
	board.mu.Lock()
	t1.Labels = append(t1.Labels, "priority:p1")
	board.mu.Unlock()
	appendEvents(t, home, reqID, record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.QC})
	syncOnce(t, board, home, reqID)
	board.mu.Lock()
	defer board.mu.Unlock()
	for _, want := range []string{kanban.LabelFactory, "priority:p1", kanban.StatusInQC} {
		if !slices.Contains(t1.Labels, want) {
			t.Fatalf("t1 labels = %v, want %s", t1.Labels, want)
		}
	}
	if slices.Contains(t1.Labels, kanban.StatusInProgress) || board.creates != 2 {
		t.Fatalf("t1 labels = %v creates = %d", t1.Labels, board.creates)
	}
}

func TestPausedLaneIsBlockedWithOneReasonComment(t *testing.T) {
	const reqID = "r-20261201-100000-aa02"
	board := newFakeBoard(t)
	home := newPlannedRequest(t, reqID, "t1")
	appendEvents(t, home, reqID,
		record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		record.Event{Lane: "t1", Type: record.EvProblem, Step: orchestrator.Engineer, Detail: map[string]any{"reason": "The payment provider key is missing."}},
	)
	syncOnce(t, board, home, reqID)
	syncOnce(t, board, home, reqID)
	iss := board.issueFor(t, "t1")
	board.mu.Lock()
	if !slices.Contains(iss.Labels, kanban.StatusBlocked) || len(iss.Comments) != 1 || !strings.Contains(iss.Comments[0], "The payment provider key is missing.") {
		t.Fatalf("labels = %v comments = %q", iss.Labels, iss.Comments)
	}
	board.mu.Unlock()

	appendEvents(t, home, reqID,
		record.Event{Lane: "t1", Type: record.EvAnswer, Detail: map[string]any{"by": "person:op@example.com", "answer": "Try again."}},
		record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
	)
	syncOnce(t, board, home, reqID)
	board.mu.Lock()
	defer board.mu.Unlock()
	if !slices.Contains(iss.Labels, kanban.StatusInProgress) || slices.Contains(iss.Labels, kanban.StatusBlocked) || len(iss.Comments) != 1 {
		t.Fatalf("after the answer: labels = %v comments = %d", iss.Labels, len(iss.Comments))
	}
}

func TestConcurrentSyncsOpenEachLaneOnce(t *testing.T) {
	const reqID = "r-20261201-100000-aa03"
	board := newFakeBoard(t)
	home := newPlannedRequest(t, reqID, "t1", "t2", "t3")

	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := syncKanbanAndLanePRs(context.Background(), board.client(), home, reqID, "acme/app", "", "staging", nil, io.Discard); err != nil {
				t.Errorf("sync: %v", err)
			}
		}()
	}
	wg.Wait()
	board.mu.Lock()
	defer board.mu.Unlock()
	if board.creates != 3 || len(board.issues) != 3 {
		t.Fatalf("creates = %d, issues = %d, want 3 each", board.creates, len(board.issues))
	}
}

func TestLaneWhoseRecordWasLostIsTakenOverNotOpenedAgain(t *testing.T) {
	const reqID = "r-20261201-100000-aa04"
	board := newFakeBoard(t)
	home := newPlannedRequest(t, reqID, "t1")
	board.issues = append(board.issues, &fakeIssue{Number: 7, Title: "[t1] feature: t1", State: "open",
		Body: "story\n\n" + kanban.LaneMarker(reqID, "t1"), Labels: []string{"feature", kanban.StatusBacklog}})
	appendEvents(t, home, reqID, record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer})

	syncOnce(t, board, home, reqID)
	board.mu.Lock()
	defer board.mu.Unlock()
	if board.creates != 0 || !slices.Contains(board.issues[0].Labels, kanban.StatusInProgress) || !slices.Contains(board.issues[0].Labels, kanban.LabelFactory) {
		t.Fatalf("creates = %d labels = %v", board.creates, board.issues[0].Labels)
	}
}

func TestRunningFactoryOpensIssuesBeforeItEnds(t *testing.T) {
	const reqID = "r-20261201-100000-aa05"
	board := newFakeBoard(t)
	home := newPlannedRequest(t, reqID, "t1")

	bin := filepath.Join(t.TempDir(), "t12")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	prev := kanbanSyncInterval
	kanbanSyncInterval = 50 * time.Millisecond
	t.Cleanup(func() { kanbanSyncInterval = prev })

	cfg := workerConfig{HomeDir: home.Dir, State: cloudstate.Open(home), JobKey: reqID, Token: "tok", T12Bin: bin}
	var tail rollingTail
	if err := cfg.runT12Live(&tail, board.client(), home, reqID, "acme/app", "", "run"); err != nil {
		t.Fatalf("runT12Live: %v", err)
	}
	board.mu.Lock()
	defer board.mu.Unlock()
	if board.creates != 1 || !slices.Contains(board.issues[0].Labels, kanban.LabelFactory) {
		t.Fatalf("the loop should have opened the lane issue while t12 ran: creates = %d", board.creates)
	}
}
