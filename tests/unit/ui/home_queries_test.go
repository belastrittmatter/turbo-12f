package ui_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

// addConversations opens n more conversations on the bakery's project, each with a few events.
func (a *app) addConversations(t *testing.T, first, n int) {
	t.Helper()
	events, err := a.home.Events(bakeryReq)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := events[1].Detail["repo"].(string)
	for i := range n {
		id := fmt.Sprintf("r-20261123-1000%02d-%04x", i, first+i)
		if _, err := a.home.Create(id, map[string]any{"title": fmt.Sprintf("Extra %d", first+i), "opened_by": "person:lan@example.com"}); err != nil {
			t.Fatal(err)
		}
		for _, ev := range []record.Event{
			{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
			{Type: record.EvInput, Detail: map[string]any{"text": fmt.Sprintf("Add feature %d", first+i)}},
		} {
			if _, err := a.home.Append(id, ev); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// homeCalls is how many requests to the database one GET /api/home makes.
func (a *app) homeCalls(session string) int64 {
	a.t.Helper()
	before := a.home.DB.Calls()
	if rec := a.get("/api/home", session); rec.Code != 200 {
		a.t.Fatalf("GET /api/home = %d %s", rec.Code, rec.Body.String())
	}
	return a.home.DB.Calls() - before
}

// The home page costs a small, constant number of requests to the database however many conversations there are: every
// request over the wire is a round trip, and a page that makes one per conversation is slow where the database is far.
func TestHomePageRequestsToTheDatabaseDoNotGrowWithTheConversations(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	a.homeCalls(op) // the first look fills the caches
	time.Sleep(1100 * time.Millisecond)
	small := a.homeCalls(op)

	a.addConversations(t, 1, 24)
	a.homeCalls(op)
	time.Sleep(1100 * time.Millisecond)
	large := a.homeCalls(op)

	const bound = 20
	if small > bound || large > bound {
		t.Fatalf("a warm home page made %d requests with 2 conversations and %d with 26; want at most %d", small, large, bound)
	}
	if large > small+4 {
		t.Fatalf("requests grew with the conversations: %d with 2, %d with 26", small, large)
	}

	// A page that has to look at conversations nobody has looked at yet (a server that was just started) still costs
	// a handful of requests, not one per conversation.
	fresh := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: "missing", NoSummaryStore: true}
	a.srv = fresh.Handler()
	t.Cleanup(fresh.Close)
	if cold := a.homeCalls(op); cold > 40 {
		t.Fatalf("a cold home page with 26 conversations made %d requests; want at most 40", cold)
	}
}

// A summary kept in the database is used by a server that has just started, and is never used once the conversation
// has moved on: the stamp decides, not the age.
func TestStoredHomeSummariesAreUsedOnlyWhileTheirStampIsCurrent(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	a.addConversations(t, 1, 6)
	a.get("/api/home", op) // computes and stores the summaries
	st := uistate.Open(a.home.DB)
	waitFor(t, "the summaries to be stored", func() bool {
		saved, err := st.Summaries(t.Context())
		return err == nil && len(saved) >= 8
	})

	// A new server, as after a restart, shows the page from what is stored.
	fresh := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: "missing"}
	a.srv = fresh.Handler()
	t.Cleanup(fresh.Close)
	time.Sleep(1100 * time.Millisecond)
	stored := a.homeCalls(op)

	nostore := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: "missing", NoSummaryStore: true}
	a.srv = nostore.Handler()
	t.Cleanup(nostore.Close)
	time.Sleep(1100 * time.Millisecond)
	computed := a.homeCalls(op)
	if stored >= computed {
		t.Fatalf("a server with stored summaries made %d requests, one without made %d: the stored summaries were not used", stored, computed)
	}

	// The conversation moves on: a server that holds the old summary must show the new state.
	type rows struct {
		Requests []struct {
			ID      string
			Updated int64
		}
	}
	updatedOf := func() int64 {
		for _, r := range decode[rows](t, a.get("/api/home", op)).Requests {
			if r.ID == bakeryReq {
				return r.Updated
			}
		}
		t.Fatal("the bakery conversation is not listed")
		return 0
	}
	before := updatedOf()
	time.Sleep(1100 * time.Millisecond)
	if _, err := a.home.Append(bakeryReq, record.Event{Lane: "t1", Type: record.EvProblem, Detail: map[string]any{"reason": "blocked on smtp"}}); err != nil {
		t.Fatal(err)
	}
	again := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: "missing"}
	a.srv = again.Handler()
	t.Cleanup(again.Close)
	time.Sleep(1100 * time.Millisecond)
	if after := updatedOf(); after <= before {
		t.Fatalf("the home page served a stored summary of a conversation that has changed since: updated %d, was %d", after, before)
	}

	// Deleting every summary is safe: the page builds them again.
	if err := st.DropSummaries(t.Context()); err != nil {
		t.Fatal(err)
	}
	rebuilt := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: "missing"}
	a.srv = rebuilt.Handler()
	t.Cleanup(rebuilt.Close)
	if got := len(decode[homePayload](t, a.get("/api/home", op)).Requests); got != 8 {
		t.Fatalf("after dropping the summaries the page lists %d conversations, want 8", got)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
