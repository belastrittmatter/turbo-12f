package release_test

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

// Production r-20261202-074418-705f: three of five parts merged and one blocked, yet the page said "Waiting for your
// sign-off". A request is carried by the release, and so waits for a sign-off, only once every part is merged.
func TestARequestWaitsForSignOffOnlyOnceEveryPartIsMerged(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	const repo, req = "/p/linkedin", "r-parts"
	if _, err := h.Create(req, map[string]any{"title": "scan"}); err != nil {
		t.Fatal(err)
	}
	add := func(evs ...record.Event) {
		t.Helper()
		for _, ev := range evs {
			if _, err := h.Append(req, ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	merge := func(lane string) record.Event {
		return record.Event{Lane: lane, Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}
	}
	add(record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}})
	for _, lane := range []string{"t1", "t2", "t3", "t4", "t5"} {
		add(record.Event{Lane: lane, Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": lane}})
	}
	add(merge("t1"), merge("t2"), merge("t3"),
		record.Event{Lane: "t4", Type: record.EvRequestBlocked, Step: orchestrator.QC, Detail: map[string]any{"reason": "shots are not byte-identical"}})

	carried := func() int {
		cs, _, err := release.CarriedBy(h, repo)
		if err != nil {
			t.Fatal(err)
		}
		return len(cs)
	}
	if n := carried(); n != 0 {
		t.Fatalf("%d request(s) wait for sign-off with t4 blocked and t5 unbuilt", n)
	}
	add(merge("t4"))
	if n := carried(); n != 0 {
		t.Fatalf("%d request(s) wait for sign-off with t5 unbuilt", n)
	}
	add(merge("t5"))
	if n := carried(); n != 1 {
		t.Fatalf("%d request(s) wait for sign-off with every part merged, want 1", n)
	}
}
