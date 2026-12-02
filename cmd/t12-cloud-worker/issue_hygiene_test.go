package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/issuelink"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func (b *fakeBoard) seed(number int, title, body string, labels ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.issues = append(b.issues, &fakeIssue{Number: number, Title: title, Body: body, State: "open", Labels: labels})
}

func (b *fakeBoard) state(number int) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.find(number).State
}

func ask(question string) record.Event {
	return record.Event{Lane: "t1", Role: "engineer", Step: "engineer", Type: record.EvQuestion, Detail: map[string]any{"question": question}}
}

func syncDecisions(t *testing.T, board *fakeBoard, home record.Home, reqID string) int {
	t.Helper()
	waiting, err := syncNeedDecisionIssues(context.Background(), board.client(), home, reqID, "acme/app", "", io.Discard)
	if err != nil {
		t.Fatalf("syncNeedDecisionIssues: %v", err)
	}
	return waiting
}

func TestALaneThatAsksAgainKeepsOneNeedDecisionIssue(t *testing.T) {
	const reqID = "r-20261201-100000-bb01"
	board := newFakeBoard(t)
	home := newPlannedRequest(t, reqID, "t1")

	appendEvents(t, home, reqID, ask("Which cache TTL?"))
	if waiting := syncDecisions(t, board, home, reqID); waiting != 1 || board.creates != 1 {
		t.Fatalf("first round: waiting=%d creates=%d", waiting, board.creates)
	}

	// A person answers in the app and the lane runs again; the worker round ends with the same question once more.
	appendEvents(t, home, reqID, record.Event{Lane: "t1", Type: record.EvAnswer, Detail: map[string]any{"answer": "Try again."}}, ask("Which cache TTL?"))
	if waiting := syncDecisions(t, board, home, reqID); waiting != 1 || board.creates != 1 {
		t.Fatalf("same question asked again opened a copy: waiting=%d creates=%d", waiting, board.creates)
	}
	if got := board.find(100); len(got.Comments) != 0 {
		t.Fatalf("an unchanged question needs no comment, got %q", got.Comments)
	}

	// A new question of the same lane replaces the text of the open issue.
	appendEvents(t, home, reqID, record.Event{Lane: "t1", Type: record.EvAnswer, Detail: map[string]any{"answer": "Try again."}}, ask("Which retry limit?"))
	if waiting := syncDecisions(t, board, home, reqID); waiting != 1 || board.creates != 1 {
		t.Fatalf("new question opened a second issue: waiting=%d creates=%d", waiting, board.creates)
	}
	iss := board.find(100)
	if !strings.Contains(iss.Body, "Which retry limit?") || strings.Contains(iss.Body, "Which cache TTL?") || len(iss.Comments) != 1 {
		t.Fatalf("issue was not updated to the new question: body=%q comments=%q", iss.Body, iss.Comments)
	}
	if open := decisions.OpenDecisionIssues(reqID, mustEvents(t, home, reqID)); len(open) != 1 || open[0].Number != 100 {
		t.Fatalf("the reused issue must be the one the lane waits on once, got %+v", open)
	}

	// The lane is answered: nothing waits and the issue is closed.
	appendEvents(t, home, reqID, record.Event{Lane: "t1", Type: record.EvAnswer, Detail: map[string]any{"answer": "30 s"}})
	if waiting := syncDecisions(t, board, home, reqID); waiting != 0 {
		t.Fatalf("waiting = %d after the answer", waiting)
	}
	if board.state(100) != "closed" || len(board.issues) != 1 {
		t.Fatalf("answered question's issue state = %s, issues = %d", board.state(100), len(board.issues))
	}
}

func TestOlderNeedDecisionIssuesOfAnAnsweredLaneAreClosed(t *testing.T) {
	const reqID = "r-20261201-100000-bb02"
	board := newFakeBoard(t)
	home := newPlannedRequest(t, reqID, "t1")

	// The state sproutdo was left in: one copy per worker round, each round's question a new id.
	var seqs []int
	for _, n := range []int{100, 101, 102} {
		ev, err := home.Append(reqID, ask("Which cache TTL?"))
		if err != nil {
			t.Fatal(err)
		}
		seqs = append(seqs, ev.Seq)
		title, body := decisions.FormatIssue(decisions.Metadata{RequestID: reqID, Lane: "t1", Step: "engineer", QuestionSeq: ev.Seq}, "feature: t1", "engineer", "Which cache TTL?", nil, "")
		board.seed(n, title, body, decisions.LabelNeedDecision)
		appendEvents(t, home, reqID, record.Event{Lane: "t1", Step: "engineer", Type: decisions.EvDecisionIssueOpened, Detail: map[string]any{"number": n, "question_seq": ev.Seq}})
		if n < 102 {
			appendEvents(t, home, reqID, record.Event{Lane: "t1", Type: record.EvAnswer, Detail: map[string]any{"answer": "Try again."}})
		}
	}
	if len(seqs) != 3 {
		t.Fatal("setup")
	}
	if waiting := syncDecisions(t, board, home, reqID); waiting != 0 {
		t.Fatalf("waiting = %d, the lane's question already has an issue", waiting)
	}
	if board.state(100) != "closed" || board.state(101) != "closed" || board.state(102) != "open" {
		t.Fatalf("states = %s %s %s, want closed closed open", board.state(100), board.state(101), board.state(102))
	}
	if board.creates != 0 {
		t.Fatalf("creates = %d", board.creates)
	}
}

func mustEvents(t *testing.T, home record.Home, reqID string) []record.Event {
	t.Helper()
	evs, err := home.Events(reqID)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func TestDeliveryClosesEveryIssueOfTheConversation(t *testing.T) {
	const reqID, other = "r-20261201-100000-bb03", "r-20261201-100000-bb99"
	board := newFakeBoard(t)
	home := newPlannedRequest(t, reqID, "t1")
	_, decisionBody := decisions.FormatIssue(decisions.Metadata{RequestID: reqID, Lane: "t1", Step: "engineer", QuestionSeq: 4}, "feature: t1", "engineer", "Which cache TTL?", nil, "")

	board.seed(100, "[Plan] Shop", kanban.RequestMarker(reqID), "plan", kanban.LabelFactory)
	board.seed(101, "[Feature] cart", kanban.RequestMarker(reqID), "feature", kanban.StatusBacklog, kanban.LabelFactory)
	board.seed(102, "[t1] feature: t1", kanban.LaneMarker(reqID, "t1"), "feature", kanban.StatusInReview, kanban.LabelFactory)
	board.seed(103, "[Need Decision] Which cache TTL?", decisionBody, decisions.LabelNeedDecision)
	board.seed(104, "[t2] lost record", kanban.LaneMarker(reqID, "t2"), "feature", kanban.StatusBlocked, kanban.LabelFactory)
	board.seed(105, "A person's own issue", "Please add dark mode.", "enhancement")
	board.seed(106, "[Plan] Another conversation", kanban.RequestMarker(other), "plan", kanban.LabelFactory)

	appendEvents(t, home, reqID,
		record.Event{Type: issuelink.EvIssueSynced, Detail: map[string]any{"kind": "plan", "number": 100}},
		record.Event{Type: issuelink.EvIssueSynced, Detail: map[string]any{"kind": "feature", "number": 101}},
		record.Event{Lane: "t1", Type: kanban.EvLaneIssueSynced, Detail: map[string]any{"number": 102, "status": kanban.StatusInReview}},
		record.Event{Lane: "t1", Type: decisions.EvDecisionIssueOpened, Detail: map[string]any{"number": 103, "question_seq": 4}},
		record.Event{Type: record.EvReleasePR, Detail: map[string]any{"url": "https://github.com/acme/app/pull/9"}},
	)

	// Not delivered yet: nothing is closed.
	if err := closeDeliveredIssues(context.Background(), board.client(), home, "acme/app", []string{reqID}, "main", "abc1234", io.Discard); err != nil {
		t.Fatal(err)
	}
	if board.updates != 0 {
		t.Fatalf("closed issues of an undelivered conversation: updates=%d", board.updates)
	}

	appendEvents(t, home, reqID, record.Event{Type: record.EvDelivered, Detail: map[string]any{"by": "ana"}})
	if err := closeDeliveredIssues(context.Background(), board.client(), home, "acme/app", []string{reqID}, "main", "abc1234", io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{100, 101, 102, 103, 104} {
		if board.state(n) != "closed" {
			t.Errorf("issue #%d is %s, want closed", n, board.state(n))
		}
		got := strings.Join(board.find(n).Comments, "\n")
		if !strings.Contains(got, "pull/9") || !strings.Contains(got, "abc1234") {
			t.Errorf("issue #%d close comment must name the release PR and commit, got %q", n, got)
		}
	}
	for _, n := range []int{105, 106} {
		if board.state(n) != "open" {
			t.Errorf("issue #%d belongs to nobody delivered, state = %s", n, board.state(n))
		}
	}
	if labels := board.find(101).Labels; !slices.Contains(labels, kanban.StatusDone) || slices.Contains(labels, kanban.StatusBacklog) {
		t.Errorf("feature issue labels = %v, want status:done in place of status:backlog", labels)
	}

	updates := board.updates
	if err := closeDeliveredIssues(context.Background(), board.client(), home, "acme/app", []string{reqID}, "main", "abc1234", io.Discard); err != nil {
		t.Fatal(err)
	}
	if board.updates != updates {
		t.Fatalf("closing again touched issues: updates %d -> %d", updates, board.updates)
	}
}

func TestLanePRIsTriedAgainWhenGitHubRefusesItAtFirst(t *testing.T) {
	prevAttempts, prevDelay := lanePRAttempts, lanePRRetryDelay
	lanePRAttempts, lanePRRetryDelay = 3, time.Millisecond
	t.Cleanup(func() { lanePRAttempts, lanePRRetryDelay = prevAttempts, prevDelay })

	var posts atomic.Int32
	failFirst := int32(2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/pulls":
			if posts.Add(1) <= failFirst {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Validation Failed"}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 7, "state": "open", "html_url": "https://github.com/acme/app/pull/7"})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := &ghapi.Client{Token: "tok", BaseURL: srv.URL}

	pr, err := ensureLanePR(context.Background(), client, "acme/app", "[t1] x", "body", "t12/r/t1", "staging", false)
	if err != nil || pr.Number != 7 || posts.Load() != 3 {
		t.Fatalf("pr=%+v err=%v posts=%d, want PR 7 on the third attempt", pr, err, posts.Load())
	}

	posts.Store(0)
	failFirst = 99
	if _, err := ensureLanePR(context.Background(), client, "acme/app", "[t1] x", "body", "t12/r/t1", "staging", false); err == nil || posts.Load() != 3 {
		t.Fatalf("err=%v posts=%d, want the error after 3 attempts", err, posts.Load())
	}
}
