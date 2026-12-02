package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

const (
	pauseParked   = "r-20261201-110000-aaaa"
	pauseStuck    = "r-20261201-110000-bbbb"
	pauseAsking   = "r-20261201-110000-cccc"
	pauseBuilding = "r-20261201-110000-dddd"
)

// The log's event times come from the real clock, so these tests move the server's clock instead: they read the same
// log at different times.
func appendAll(t *testing.T, h record.Home, id string, events ...record.Event) {
	t.Helper()
	if _, err := h.Create(id, map[string]any{"title": id, "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if _, err := h.Append(id, e); err != nil {
			t.Fatal(err)
		}
	}
}

func partAdded() record.Event {
	return record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Layout"}}
}

func TestHomeListsAConversationAsPausedOnceItWaitedPastTheLimit(t *testing.T) {
	f := newAccountFixture(t)
	h := f.srv.Home
	appendAll(t, h, pauseParked, record.Event{Type: record.EvConfirmed}, partAdded(),
		record.Event{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"waiting_for": "auth OK"}})
	appendAll(t, h, pauseStuck, record.Event{Type: record.EvConfirmed}, partAdded(),
		record.Event{Lane: "t1", Type: record.EvProblem, Step: orchestrator.Engineer, Detail: map[string]any{"reason": "- [blocking] question for a person: Which port?"}})
	appendAll(t, h, pauseAsking)
	appendAll(t, h, pauseBuilding, record.Event{Type: record.EvConfirmed}, partAdded(),
		record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer})

	opened := time.Now()
	read := func(after time.Duration) homePage {
		t.Helper()
		f.srv.cond.now = func() time.Time { return opened.Add(after) }
		rec := httptest.NewRecorder()
		f.srv.home(rec, httptest.NewRequest(http.MethodGet, "/api/home", nil), viewer{User: f.op})
		if rec.Code != http.StatusOK {
			t.Fatalf("home = %d %s", rec.Code, rec.Body.String())
		}
		var page homePage
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	row := func(page homePage, id string) requestRow {
		t.Helper()
		for _, r := range page.Requests {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("no row for %s in %+v", id, page.Requests)
		return requestRow{}
	}

	fresh := read(23 * time.Hour)
	if len(fresh.Inbox) != 1 || fresh.Inbox[0].Request != pauseParked {
		t.Fatalf("a part that waits for an OK is in the inbox before the limit: %+v", fresh.Inbox)
	}
	for _, id := range []string{pauseParked, pauseStuck, pauseAsking, pauseBuilding} {
		if r := row(fresh, id); r.WaitPaused {
			t.Fatalf("%s is paused before the limit: %+v", id, r)
		}
	}

	late := read(25 * time.Hour)
	if len(late.Inbox) != 0 || len(late.Notifications) != 0 {
		t.Fatalf("a paused conversation is nobody's inbox or notification: %+v %+v", late.Inbox, late.Notifications)
	}
	line := rollup.PausedNow(24 * time.Hour)
	for _, id := range []string{pauseParked, pauseStuck, pauseAsking} {
		if r := row(late, id); !r.WaitPaused || r.Now != line {
			t.Fatalf("%s should be paused after the limit, got paused=%v now=%q", id, r.WaitPaused, r.Now)
		}
	}
	if r := row(late, pauseBuilding); r.WaitPaused {
		t.Fatalf("a conversation the factory is building waits on nobody, so it never pauses: %+v", r)
	}
}

func TestAConversationPageIsPausedAndAnAnswerEndsIt(t *testing.T) {
	f := newCondFixture(t)
	for _, e := range []record.Event{
		{Type: record.EvConfirmed}, partAdded(),
		{Lane: "t1", Type: record.EvProblem, Step: orchestrator.Engineer, Detail: map[string]any{"reason": "- [blocking] question for a person: Which port?"}},
	} {
		if _, err := f.srv.Home.Append(condConvA, e); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/c/" + condConvA + "/conversation"
	opened := time.Now()
	at := func(after time.Duration) { f.now = opened.Add(after) }
	read := func() (page struct {
		WaitPaused bool   `json:"waitPaused"`
		Now        string `json:"now"`
		State      string `json:"state"`
	}) {
		t.Helper()
		rec := f.get(path, "", f.cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}

	at(time.Hour)
	if p := read(); p.WaitPaused || p.State != "blocked" {
		t.Fatalf("an hour after the problem: %+v", p)
	}
	// Pages are versioned by the hour once paused, so the times below stay inside one clock hour or leave it on purpose.
	day := opened.Add(25 * time.Hour).Truncate(time.Hour).Add(10 * time.Minute)
	at(day.Sub(opened))
	p := read()
	if !p.WaitPaused || p.Now != rollup.PausedNow(24*time.Hour) || p.State != "blocked" {
		t.Fatalf("a day after the problem: %+v", p)
	}

	// A paused conversation's page changes only with an event: its version outlasts the minute but not the hour.
	tag := f.etag(t, path)
	at(day.Sub(opened) + 20*time.Minute)
	if f.etag(t, path) != tag {
		t.Fatal("the version of a paused conversation's page expired within the hour")
	}
	if rec := f.get(path, tag, f.cookie); rec.Code != http.StatusNotModified {
		t.Fatalf("polling a paused conversation = %d, want 304", rec.Code)
	}
	at(day.Sub(opened) + 2*time.Hour)
	if f.etag(t, path) == tag {
		t.Fatal("the version of a paused conversation's page never expires")
	}

	// Any new event is an end to the pause: the person's answer, read a minute after it was given.
	if _, err := f.srv.Home.Append(condConvA, record.Event{Lane: "t1", Type: record.EvAnswer, Detail: map[string]any{"by": "person:op@example.com", "text": "8080"}}); err != nil {
		t.Fatal(err)
	}
	if rec := f.get(path, tag, f.cookie); rec.Code != http.StatusOK {
		t.Fatalf("a paused conversation that got an event answered %d, want a new page", rec.Code)
	}
	at(time.Since(opened) + time.Minute)
	if p := read(); p.WaitPaused {
		t.Fatalf("still paused after the answer: %+v", p)
	}
}

type budgetCloud struct {
	stubCloudBackend
	prefs project.Preferences
}

func (c budgetCloud) ReadProjectConfig(record.Home, string, string, string) (project.Config, bool, error) {
	return project.Config{Preferences: c.prefs}, true, nil
}

func TestTheWaitLimitIsReadFromTheProjectsBudgets(t *testing.T) {
	f := newAccountFixture(t)
	srv := f.srv
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	for name, hours := range map[string]int{"plain": 0, "quick": 6, "patient": 100, "never": -1} {
		dir := t.TempDir()
		prefs := project.DefaultPreferences()
		prefs.Budgets.WaitHours = hours
		if err := project.Write(dir, cat.NewProject(name), prefs); err != nil {
			t.Fatal(err)
		}
		if err := srv.Home.RegisterProject(record.ConnectedProject{Name: name, RepoDir: dir, Repository: "acme/" + name}); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]time.Duration{"": 24 * time.Hour, "unknown": 24 * time.Hour, "plain": 24 * time.Hour, "quick": 6 * time.Hour, "patient": 100 * time.Hour, "never": 0} {
		if got := srv.waitLimit(name); got != want {
			t.Errorf("limit of %q = %v, want %v", name, got, want)
		}
	}

	cloud := &Server{Home: srv.Home, Access: srv.Access, Cloud: budgetCloud{prefs: func() project.Preferences {
		p := project.DefaultPreferences()
		p.Budgets.WaitHours = 12
		return p
	}()}}
	if got := cloud.waitLimit("shop"); got != 12*time.Hour {
		t.Errorf("cloud limit = %v, want the snapshot's 12h", got)
	}
}
