package rollup_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

// coldHome is a process that has just started: the same database, nothing in memory.
func coldHome(t *testing.T, h record.Home) record.Home {
	t.Helper()
	c, err := h.DB.WithSchema(h.DB.Schema())
	if err != nil {
		t.Fatal(err)
	}
	cold, err := record.Open(c, h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return cold.WithEventCache()
}

func qualityFixture(t *testing.T) record.Home {
	t.Helper()
	h := recordtest.New(t)
	request(t, h, "r-1", "/p/bakery",
		sendBack("t1", "code-review", "retry-token", "a"),
		sendBack("t1", "red-team", "retry-token", "b"))
	request(t, h, "r-2", "/p/bakery",
		record.Event{Type: record.EvConfirmed},
		record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"type": "bug", "severity": "sev-2", "title": "bug: drafts show", "parent": ""}})
	if _, err := h.WriteDecision(record.Decision{Request: "r-2", Lane: "t2", Kind: "cause-class", Question: "why", Options: []string{"qc-miss"}, Choice: "qc-miss", Reason: "r", By: "factory"}); err != nil {
		t.Fatal(err)
	}
	request(t, h, "r-3", "/p/other", sendBack("t1", "code-review", "retry-token", "z"))
	return h
}

// The quality of a conversation built from what each conversation of its repository stored equals the one built from
// their logs, before and after a log moves on, and a stored fact of another build or of a log that has moved is not used.
func TestQualityFromStoredFactsEqualsQualityFromTheLogs(t *testing.T) {
	t.Parallel()
	h := qualityFixture(t)
	check := func(label string) {
		t.Helper()
		want, err := rollup.QualityOf(h, "r-2")
		if err != nil {
			t.Fatal(err)
		}
		got, err := rollup.QualityCached(coldHome(t, h), "r-2", "b1")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: from stored facts %+v, from the logs %+v", label, got, want)
		}
	}
	check("first")
	check("from the stored facts")

	if _, err := h.Append("r-1", sendBack("t9", "code-review", "retry-token", "new")); err != nil {
		t.Fatal(err)
	}
	check("after another conversation of the repository moved on")

	// Poison what is stored for r-1: it is used for the log it was stamped for...
	stamps, err := h.LogStamps()
	if err != nil {
		t.Fatal(err)
	}
	poison := func(build string, seq int64) {
		doc, _ := json.Marshal(map[string]any{"build": build, "seq": seq, "mod": stamps["r-1"].ModNano, "repo": "/p/bakery", "found": 50, "escaped": []any{}})
		if _, err := h.DB.ExecIdem(t.Context(), `UPDATE documents SET doc = $2::jsonb WHERE kind = $1 AND key = 'r-1'`, rollup.KindQualityFacts, json.RawMessage(doc)); err != nil {
			t.Fatal(err)
		}
	}
	poison("1/b1", stamps["r-1"].Seq)
	if q, err := rollup.QualityCached(coldHome(t, h), "r-2", "b1"); err != nil || q.Found < 50 {
		t.Fatalf("a stored fact for the current log and build was not used: %+v %v", q, err)
	}
	// ...and not for another build, or when the log has more events than it was stamped for.
	if q, err := rollup.QualityCached(coldHome(t, h), "r-2", "b2"); err != nil || q.Found >= 50 {
		t.Fatalf("a stored fact of another build was used: %+v %v", q, err)
	}
	poison("1/b1", stamps["r-1"].Seq-1)
	if q, err := rollup.QualityCached(coldHome(t, h), "r-2", "b1"); err != nil || q.Found >= 50 {
		t.Fatalf("a stored fact of an older log was used: %+v %v", q, err)
	}
}

func TestAStoredValueIsUsedOnlyForTheLogAndBuildItWasComputedFor(t *testing.T) {
	t.Parallel()
	h := qualityFixture(t)
	runs := 0
	value := func(h record.Home, build string) int {
		t.Helper()
		v, err := rollup.Stamped(h, "n", "r-2", build, "x", func() (int, error) {
			runs++
			events, err := h.Events("r-2")
			return len(events), err
		})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	events, _ := h.Events("r-2")
	if got := value(h, "b1"); got != len(events) || runs != 1 {
		t.Fatalf("first value %d after %d runs", got, runs)
	}
	if got := value(coldHome(t, h), "b1"); got != len(events) || runs != 1 {
		t.Fatalf("a cold process computed again (%d runs) or got %d", runs, got)
	}
	if got := value(coldHome(t, h), "b2"); got != len(events) || runs != 2 {
		t.Fatalf("another build used the stored value (%d runs)", runs)
	}
	if _, err := h.Append("r-2", record.Event{Type: record.EvInput, Detail: map[string]any{"text": "more"}}); err != nil {
		t.Fatal(err)
	}
	if got := value(coldHome(t, h), "b2"); got != len(events)+1 || runs != 3 {
		t.Fatalf("a log that moved on kept its stored value: %d after %d runs", got, runs)
	}
}

// The page values built from a stored copy equal the ones built from the log, cold and warm, and after events are appended.
func TestProgressAndGraphFromStoredValuesEqualThoseFromTheLog(t *testing.T) {
	t.Parallel()
	h := qualityFixture(t)
	for _, step := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Do the thing", "type": "feature", "parent": ""}},
		{Lane: "t1", Step: orchestrator.Engineer, Type: record.EvStepStarted},
	} {
		if _, err := h.Append("r-2", step); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.WriteReport(record.RoleReport{Role: "engineer", Step: orchestrator.Engineer, Request: "r-2", Lane: "t1", Verdict: record.Pass, Did: []string{"x"}, Next: "y",
		Cost: record.Cost{Tokens: 10, USD: 0.5, Seconds: 3}}); err != nil {
		t.Fatal(err)
	}
	same := func(label string) {
		t.Helper()
		wantP, err := rollup.ProgressOf(h, "r-2")
		if err != nil {
			t.Fatal(err)
		}
		wantG, err := rollup.GraphOf(h, "r-2", true)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal([]any{wantP, wantG})
		for name, home := range map[string]record.Home{"cold": coldHome(t, h), "warm": h.WithEventCache()} {
			for range 2 { // the second is read from what the first stored
				p, err := rollup.ProgressCached(home, "r-2", "b1")
				if err != nil {
					t.Fatal(err)
				}
				g, err := rollup.GraphCached(home, "r-2", true, "b1")
				if err != nil {
					t.Fatal(err)
				}
				if got, _ := json.Marshal([]any{p, g}); string(got) != string(want) {
					t.Fatalf("%s %s:\n got %.400s\nwant %.400s", label, name, got, want)
				}
			}
		}
	}
	same("first")
	if _, err := h.Append("r-2", record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: record.EvStepDone}); err != nil {
		t.Fatal(err)
	}
	same("after events were appended")
}
