package rollup_test

import (
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

// stampEvents moves a request's first and last event to the given times; the home stamps every event with the clock.
func stampEvents(t *testing.T, h record.Home, req string, first, last time.Time) {
	t.Helper()
	events, err := h.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	recordtest.Restamp(t, h, req, map[int]time.Time{0: first, len(events) - 1: last})
}

func TestAProjectRollupSumsItsRequestsAndSplitsElapsedTimeIntoWorkAndWaiting(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	t0 := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	open := func(req string, events ...record.Event) {
		t.Helper()
		if _, err := h.Create(req, map[string]any{"title": "Title of " + req}); err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if _, err := h.Append(req, e); err != nil {
				t.Fatal(err)
			}
		}
	}
	report := func(req, role, lane string, from, to int, cost record.Cost) {
		t.Helper()
		cost.Seconds = float64(to - from)
		if _, err := h.WriteReport(record.RoleReport{Role: role, Request: req, Lane: lane, Step: role, Verdict: record.Pass,
			Did: []string{"Worked."}, Next: "Merge", Started: at(from), Ended: at(to), Cost: cost}); err != nil {
			t.Fatal(err)
		}
	}
	open("r-1",
		record.Event{Lane: "a", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Pages"}},
		record.Event{Lane: "a", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		record.Event{Lane: "b", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Search"}},
		record.Event{Lane: "b", Type: record.EvProblem, Detail: map[string]any{"reason": "stuck"}})
	open("r-2", record.Event{Type: record.EvConfirmed})
	report("r-1", "engineer", "a", 1000, 1300, record.Cost{Tokens: 1000, USD: 0.5, Model: "m1"})
	report("r-2", "engineer", "a", 1100, 1400, record.Cost{Tokens: 2000, USD: 1, Model: "m1"})
	report("r-2", "qc", "a", 8900, 9000, record.Cost{Tokens: 500, USD: 0.25, Model: "m2"})
	stampEvents(t, h, "r-1", at(0), at(1300))
	stampEvents(t, h, "r-2", at(1050), at(9000))

	got := rollup.OfProject(h, []string{"r-1", "r-2", "r-missing"})

	if len(got.Requests) != 2 || got.Requests[0].ID != "r-2" || got.Requests[1].ID != "r-1" {
		t.Fatalf("requests %+v, want r-2 then r-1 (newest first)", got.Requests)
	}
	if got.Tokens != 3500 || got.USD != 1.75 {
		t.Errorf("spend %d tokens $%v, want 3500 and $1.75 summed over both requests", got.Tokens, got.USD)
	}
	if want := 500.0; got.Seconds != want {
		t.Errorf("working time %v s, want %v: 1000 to 1400 s is one stretch where the requests overlap, plus 100 s of qc", got.Seconds, want)
	}
	if got.Started != at(0).Unix() || got.Updated != at(9000).Unix() || got.Elapsed != 9000 || got.Waiting != 8500 {
		t.Errorf("elapsed %v waiting %v from %d to %d, want 9000 and 8500 from the first request's opening to the last event", got.Elapsed, got.Waiting, got.Started, got.Updated)
	}
	if len(got.Models) != 2 || got.Models[0].Model != "m1" || got.Models[0].Tokens != 3000 || got.Models[1].Model != "m2" {
		t.Errorf("models %+v", got.Models)
	}
	r1 := got.Requests[1]
	if r1.Title != "Title of r-1" || r1.Lanes != 2 || r1.LanesDone != 1 || r1.Tokens != 1000 || r1.Seconds != 300 {
		t.Errorf("request r-1 line %+v", r1)
	}
	if len(got.Unreadable) != 1 || got.Unreadable[0] != "r-missing" {
		t.Errorf("unreadable %v, want the request with no record named, not counted", got.Unreadable)
	}
}

func TestAProjectWithNoRequestsRollsUpToZero(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	got := rollup.OfProject(h, nil)
	if len(got.Requests) != 0 || got.Elapsed != 0 || got.Waiting != 0 || got.Tokens != 0 || got.Started != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestOfProjectCountsFoundAndEscapedDefectsOncePerRequestNotMultipliedByRequestCount(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	open := func(req string, events ...record.Event) {
		t.Helper()
		if _, err := h.Create(req, map[string]any{"title": req}); err != nil {
			t.Fatal(err)
		}
		for _, e := range append([]record.Event{{Type: record.EvProjectBound, Detail: map[string]any{"repo": "/p/app"}}}, events...) {
			if _, err := h.Append(req, e); err != nil {
				t.Fatal(err)
			}
		}
	}
	sendBack := func(lane, from, hash string) record.Event {
		return record.Event{Lane: lane, Type: orchestrator.EvSendBack, Detail: map[string]any{"from": from, "kind": "retry-token", "hash": hash}}
	}

	open("r-1",
		record.Event{Type: record.EvConfirmed},
		record.Event{Type: record.EvQuestion, Detail: map[string]any{"question": "Q1?"}},
		sendBack("t1", "code-review", "h1"),
		sendBack("t1", "red-team", "h2"),
		record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Escaped 1", "type": "bug", "parent": "", "severity": "sev-2"}})
	open("r-2",
		record.Event{Type: record.EvConfirmed},
		record.Event{Type: record.EvQuestion, Detail: map[string]any{"question": "Q2?"}},
		record.Event{Type: record.EvQuestion, Detail: map[string]any{"question": "Q3?"}},
		sendBack("t1", "qc", "h3"))
	open("r-3")
	open("r-unlisted",
		sendBack("t1", "code-review", "h4"),
		sendBack("t1", "red-team", "h5"),
		record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Unlisted bug", "type": "bug", "parent": "", "severity": "sev-2"}})

	got := rollup.OfProject(h, []string{"r-1", "r-2", "r-3"})
	if got.Found != 3 || got.Escaped != 1 || got.Questions != 3 {
		t.Fatalf("got found=%d escaped=%d questions=%d, want found=3 escaped=1 questions=3", got.Found, got.Escaped, got.Questions)
	}
	if got.CatchRate == nil || *got.CatchRate != 0.75 {
		t.Fatalf("expected catchRate=0.75, got %v", got.CatchRate)
	}
}

func TestAProjectsWorkTimeCoversSessionsNoReportCarries(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	t0 := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	if _, err := h.Create("r-1", map[string]any{"title": "Title"}); err != nil {
		t.Fatal(err)
	}
	// One 300 s report and, outside it, a 120 s session of a role that has no report (the observer).
	if _, err := h.WriteReport(record.RoleReport{Role: "qc", Request: "r-1", Lane: "a", Step: "qc", Verdict: record.Pass, Did: []string{"Worked."}, Next: "Merge",
		Started: t0, Ended: t0.Add(300 * time.Second), Cost: record.Cost{Seconds: 300}}); err != nil {
		t.Fatal(err)
	}
	start := t0.Add(1000 * time.Second)
	if err := h.SessionDone("r-1", "", "observer", "decide", record.Session{ID: "o-1", Harness: "omp", Model: "m", Started: record.Unix(start),
		Ended: record.Unix(start.Add(120 * time.Second)), Status: "accepted", Usage: []record.SessionUsage{{Model: "m", Input: 10}}}); err != nil {
		t.Fatal(err)
	}
	stampEvents(t, h, "r-1", t0, t0.Add(2000*time.Second))
	got := rollup.OfProject(h, []string{"r-1"})
	if want := 420.0; got.Seconds != want {
		t.Errorf("project work time %v s, want %v: the report plus the observer's session", got.Seconds, want)
	}
	if got.Requests[0].Seconds != got.Seconds {
		t.Errorf("request work time %v s differs from the project's %v s", got.Requests[0].Seconds, got.Seconds)
	}
}
