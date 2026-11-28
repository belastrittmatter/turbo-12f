package observer_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

var merged = []record.Event{
	{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment box"}},
	{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
}

type releaseFixture struct {
	*factory
	repo   string
	tree   string
	ledger release.Ledger
}

func newRelease(t *testing.T, verdict string) *releaseFixture {
	t.Helper()
	f := newFactory(t, merged)
	r := &releaseFixture{factory: f}
	events, err := f.home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Type == record.EvProductBound {
			r.repo, _ = e.Detail["repo"].(string)
		}
	}
	cat, err := product.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	if err := product.Write(r.repo, cat.NewProduct("bakery"), product.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "product"}, {"branch", "staging"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = r.repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	cmd := exec.Command("git", "rev-parse", "staging^{tree}")
	cmd.Dir = r.repo
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	r.tree = strings.TrimSpace(string(out))
	r.ledger = release.LedgerOf(f.home, "bakery")
	if err := r.ledger.SaveChecks(release.Checks{Tree: r.tree, Checks: []release.Check{{Name: "full E2E and the build", Verdict: verdict}}}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *releaseFixture) addRequest(id string) {
	r.t.Helper()
	if _, err := r.home.Create(id, map[string]any{"title": "Comment list"}); err != nil {
		r.t.Fatal(err)
	}
	for _, e := range append([]record.Event{{Type: record.EvProductBound, Detail: map[string]any{"repo": r.repo}}}, merged...) {
		if _, err := r.home.Append(id, e); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *releaseFixture) signOff(id, by string) {
	r.t.Helper()
	if err := r.ledger.SignOff(release.SignOff{Request: id, Tree: r.tree, By: by, At: float64(time.Now().UnixMilli()) / 1000}); err != nil {
		r.t.Fatal(err)
	}
}

func (f *factory) releaseCalls(verb string) []string {
	return slices.DeleteFunc(f.calledT12(), func(c string) bool { return !strings.HasPrefix(c, "release|"+verb+"|") })
}

func TestARequestWithPassingChecksAndNoSignOffIsSignedOffOnce(t *testing.T) {
	t.Parallel()
	r := newRelease(t, "pass")
	r.switchOn()
	r.waitFor("the sign-off", func() bool { _, n := entryOf(r.log(), observer.SignOff); return n == 1 })
	r.waitFor("the sign-off handed to t12", func() bool { return len(r.releaseCalls("signoff")) >= 1 })
	r.waitNextTicks(3)
	e, n := entryOf(r.log(), observer.SignOff)
	if n != 1 || e.Result != observer.Done || e.Chosen != observer.ActSignOff || e.Request != req {
		t.Fatalf("the sign-off's log entry (%d of them): %+v", n, e)
	}
	want := "release|signoff|--home|" + r.home.Dir + "|--request|" + req + "|--by|" + op + "|"
	if calls := r.releaseCalls("signoff"); len(calls) != 1 || calls[0] != want {
		t.Errorf("the sign-off ran t12 as %q, want %q", calls, want)
	}
	if _, n := entryOf(r.log(), observer.Hold); n != 0 {
		t.Errorf("passing checks raised a hold item: %+v", r.log())
	}
}

func TestTheLastSignerReleasesOnceEveryRequestIsSignedOff(t *testing.T) {
	t.Parallel()
	r := newRelease(t, "pass")
	other := "r-20261124-100000-efgh"
	r.addRequest(other)
	r.signOff(other, "lan@example.com")
	r.signOff(req, op)
	r.switchOn()
	r.waitFor("the release", func() bool { _, n := entryOf(r.log(), observer.Release); return n == 1 })
	r.waitFor("the release handed to t12", func() bool { return len(r.releaseCalls("merge")) >= 1 })
	e, _ := entryOf(r.log(), observer.Release)
	if e.Result != observer.Done || e.Chosen != observer.ActRelease || e.Request != req {
		t.Fatalf("the release's log entry: %+v", e)
	}
	want := "release|merge|--home|" + r.home.Dir + "|--request|" + req + "|--by|" + op + "|"
	if calls := r.releaseCalls("merge"); len(calls) != 1 || calls[0] != want {
		t.Errorf("the release ran t12 as %q, want %q", calls, want)
	}
	for _, e := range r.log() {
		if e.Request == other {
			t.Errorf("the request %s signed off by another person was acted on: %+v", other, e)
		}
	}
}

func TestFailingChecksRaiseOneHoldThatAnotherRequestsSignOffDoesNotRaiseAgain(t *testing.T) {
	t.Parallel()
	r := newRelease(t, "fail")
	other := "r-20261124-100000-efgh"
	r.addRequest(other)
	r.switchOn()
	r.waitFor("the hold", func() bool { _, n := entryOf(r.log(), observer.Hold); return n == 1 })
	r.waitFor("the hold handed to t12", func() bool { return len(r.releaseCalls("hold")) >= 1 })
	r.signOff(other, "lan@example.com")
	r.waitNextTicks(3)
	var holds int
	for _, e := range r.log() {
		if e.Kind == observer.Hold && e.Request == req {
			holds++
		}
		if e.Kind == observer.SignOff {
			t.Errorf("failing checks were signed off: %+v", e)
		}
	}
	if holds != 1 {
		t.Fatalf("hold items for %s: %d, want 1: %+v", req, holds, r.log())
	}
	if e, _ := entryOf(r.log(), observer.Hold); e.Result != observer.Done || e.Chosen != observer.ActHold {
		t.Errorf("the hold's log entry: %+v", e)
	}
}
