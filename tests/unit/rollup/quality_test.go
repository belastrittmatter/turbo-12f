package rollup_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func request(t *testing.T, h record.Home, req, repo string, events ...record.Event) {
	t.Helper()
	if _, err := h.Create(req, map[string]any{"title": req}); err != nil {
		t.Fatal(err)
	}
	for _, e := range append([]record.Event{{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}}, events...) {
		if _, err := h.Append(req, e); err != nil {
			t.Fatal(err)
		}
	}
}

func sendBack(lane, from, kind, hash string) record.Event {
	return record.Event{Lane: lane, Type: orchestrator.EvSendBack, Detail: map[string]any{"from": from, "kind": kind, "hash": hash}}
}

func TestTheCatchRateCountsFoundCausesAgainstReportedBugsOnTheProject(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	request(t, h, "r-1", "/p/bakery",
		sendBack("t1", "code-review", "retry-token", "a"),
		sendBack("t1", "code-review", "retry-token", "a"),
		sendBack("t1", "red-team", "retry-token", "b"),
		sendBack("t1", "qc", "fix-attempt", "c"),
		sendBack("t1", "qc", "fix-attempt", "c"),
		sendBack("t1", "engineer", "retry-token", "d"),
		sendBack("t1", "analyze", "fix-attempt", "e"),
		record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{"from": "merge", "kind": "fix-attempt", "hash": "f", "sync_staging": true}})
	request(t, h, "r-2", "/p/bakery",
		record.Event{Type: record.EvQuestion, Detail: map[string]any{"question": "Who reads the blog?"}},
		record.Event{Type: record.EvConfirmed},
		record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"type": "bug", "severity": "sev-2", "title": "bug: drafts show", "parent": ""}},
		record.Event{Lane: "t2-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"type": "bug", "severity": "sev-2", "parent": "t2"}},
		record.Event{Lane: "t2", Type: record.EvQuestion, Detail: map[string]any{"question": "Hide drafts from the owner too?"}},
		record.Event{Lane: "t2", Type: record.EvQuestion, Detail: map[string]any{"question": "Hide drafts from the owner too?"}})
	if _, err := h.WriteDecision(record.Decision{Request: "r-2", Lane: "t2", Kind: "cause-class", Question: "why", Options: []string{"qc-miss", "code-defect"}, Choice: "qc-miss", Reason: "r", By: "factory:analyzer"}); err != nil {
		t.Fatal(err)
	}
	request(t, h, "r-3", "/p/other", sendBack("t1", "code-review", "retry-token", "z"))

	q, err := rollup.QualityOf(h, "r-2")
	if err != nil {
		t.Fatal(err)
	}
	if q.Found != 3 || len(q.Escaped) != 1 || q.CatchRate != 0.75 || q.BlockingQuestions != 1 {
		t.Fatalf("quality %+v", q)
	}
	if e := q.Escaped[0]; e.Request != "r-2" || e.Task != "t2" || e.Severity != "sev-2" || e.CauseClass != "qc-miss" {
		t.Fatalf("escaped %+v", e)
	}
	detailed, err := rollup.Detailed(h, "r-2")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Catch rate on this project: 75% (3 bugs the factory found, 1 reported by people)", "got through as a qc-miss", "Questions asked after confirm: 1."} {
		if !strings.Contains(detailed, want) {
			t.Errorf("detailed report lacks %q:\n%s", want, detailed)
		}
	}
	plain, err := rollup.Plain(h, "r-2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain, "Our checks caught 75% of the problems found so far: 3 by us, 1 reported by people.") ||
		!strings.Contains(plain, "We had to ask you 1 question(s) while building.") {
		t.Errorf("plain report:\n%s", plain)
	}
}
