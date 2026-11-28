package observer_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const (
	base = "http://t12.test"
	req  = "r-20261124-100000-abcd"
	op   = "op@example.com"
)

// In Request Review mode a command waits for an OK; the Observer, switched on by the Operator, decides it once
// and leaves the options it weighed and its reason in its log and on the request's Decisions. A part that waits
// for an OK is approved under the Operator's name, as the Approve button does, and the build goes on.
func TestTheObserverDecidesACommandAndApprovesAPartOnceWithItsReasons(t *testing.T) {
	t.Parallel()
	f := newFactory(t, parked)
	f.switchOn()
	f.waitFor("both items decided", func() bool { return len(f.log()) >= 2 })
	f.waitFor("the build after the OK", func() bool {
		return len(f.calledT12()) >= 2
	})

	cmd, n := entryOf(f.log(), observer.Command)
	if n != 1 || cmd.Result != observer.Done || cmd.Chosen != observer.ActAllow || cmd.Item != f.ask || cmd.Request != req ||
		len(cmd.Options) != 2 || cmd.Reason == "" || len(cmd.Evidence) == 0 {
		t.Fatalf("the command's log entry (%d of them): %+v", n, cmd)
	}
	a, err := approvals.Get(f.home.Dir, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	if a.Decision == nil || a.Decision.Decision != approvals.Allow || !a.Decision.Observer || a.Decision.Reason == "" {
		t.Fatalf("the approval: %+v", a.Decision)
	}

	part, n := entryOf(f.log(), observer.ApprovePart)
	if n != 1 || part.Result != observer.Done || part.Chosen != observer.ActApprove || !strings.HasPrefix(part.Item, "t1@") ||
		part.For != op || part.EnabledBy != op {
		t.Fatalf("the part's log entry (%d of them): %+v", n, part)
	}
	calls := f.calledT12()
	if want := "approve|--home|" + f.home.Dir + "|--request|" + req + "|--lane|t1|--by|" + op + "|"; calls[0] != want {
		t.Errorf("the OK ran t12 as %q, want %q", calls[0], want)
	}
	if want := "run|--home|" + f.home.Dir + "|--request|" + req + "|"; calls[1] != want {
		t.Errorf("the build after the OK ran t12 as %q, want %q", calls[1], want)
	}

	ds, err := f.home.Decisions(req)
	if err != nil {
		t.Fatal(err)
	}
	var byObserver []record.Decision
	for _, d := range ds {
		if d.By == "observer" {
			byObserver = append(byObserver, d)
		}
	}
	if len(byObserver) != 2 || len(byObserver[0].Options) != 2 || byObserver[0].Reason == "" || !byObserver[0].DecidedForYou {
		t.Fatalf("the request's decisions by the Observer: %+v", byObserver)
	}
	refusals := f.decider.refusals()
	if len(refusals) != 4 {
		t.Fatalf("refusals of wrong decisions: %q", refusals)
	}
	for i, want := range []string{`"release" is not one of`, `evidence "/no/such/file" is not a file`} {
		for _, refusal := range []string{refusals[i], refusals[i+2]} {
			if !strings.Contains(refusal, want) {
				t.Errorf("a wrong decision was refused with %q, want %q", refusal, want)
			}
		}
	}

	p := f.page()
	if !p.On || p.By != op || p.Status == "off" || len(p.Log) != 2 || p.Log[0].At < p.Log[1].At {
		t.Errorf("GET /api/observer: %+v", p)
	}
}

// The log is what the Observer has decided: another start of the factory over the same home decides nothing again,
// even though the part still waits.
func TestARestartDoesNotDecideTheSameItemTwice(t *testing.T) {
	t.Parallel()
	f := newFactory(t, parked)
	f.switchOn()
	f.waitFor("both items decided", func() bool { return len(f.log()) >= 2 })
	sessions := len(f.decider.calls())

	f.start()
	f.waitNextTicks(2)
	if got := len(f.decider.calls()); got != sessions {
		t.Errorf("after the restart the Observer ran %d more sessions", got-sessions)
	}
	if entries := f.log(); len(entries) != 2 {
		t.Errorf("after the restart the log has %d entries: %+v", len(entries), entries)
	}
}

// Switched off, or never switched on, the Observer reads nothing and decides nothing: the command still waits.
func TestTheObserverOffDoesNothing(t *testing.T) {
	t.Parallel()
	f := newFactory(t, parked)
	f.waitNextTicks(2)
	if rec := f.do(http.MethodPost, "/api/observer", url.Values{"on": {"false"}}); rec.Code != http.StatusOK {
		t.Fatalf("switching the Observer off: %d %s", rec.Code, rec.Body.String())
	}
	f.waitNextTicks(2)
	if calls := f.decider.calls(); len(calls) != 0 {
		t.Errorf("the Observer ran sessions while off: %v", calls)
	}
	if entries := f.log(); len(entries) != 0 {
		t.Errorf("the Observer logged while off: %+v", entries)
	}
	if a, err := approvals.Get(f.home.Dir, f.ask); err != nil || a.Decision != nil {
		t.Errorf("the command was decided while the Observer was off: %+v %v", a.Decision, err)
	}
	if calls := f.calledT12(); len(calls) != 0 {
		t.Errorf("t12 ran while the Observer was off: %v", calls)
	}
	if p := f.page(); p.On || p.Status != "off" || len(p.Log) != 0 {
		t.Errorf("GET /api/observer: %+v", p)
	}
}

// A part that stopped and can go on is tried again with the Observer's hint, as the Try again button does.
func TestAStuckPartIsTriedAgainWithAHint(t *testing.T) {
	t.Parallel()
	f := newFactory(t, []record.Event{
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment list"}},
		{Lane: "t2", Type: record.EvRequestBlocked, Detail: map[string]any{"reason": "the tests fail on a missing table"}},
	})
	f.switchOn()
	f.waitFor("both items decided", func() bool { return len(f.log()) >= 2 })
	f.waitFor("the retry", func() bool { return len(f.calledT12()) >= 1 })
	stuck, n := entryOf(f.log(), observer.Stuck)
	if n != 1 || stuck.Result != observer.Done || stuck.Chosen != observer.ActRetry || stuck.Text != choose[observer.Stuck][1] {
		t.Fatalf("the stuck part's log entry (%d of them): %+v", n, stuck)
	}
	want := "run|--home|" + f.home.Dir + "|--request|" + req + "|--answer|" + choose[observer.Stuck][1] + "|--by|observer|"
	if calls := f.calledT12(); len(calls) != 1 || calls[0] != want {
		t.Errorf("the retry ran t12 as %q, want %q", calls, want)
	}
}

var confirmed = []record.Event{{Type: record.EvConfirmed, Detail: map[string]any{"acceptor": op}}}

// A confirmed request whose work has not started is built once, as the Build it button does.
func TestAConfirmedRequestIsBuiltOnce(t *testing.T) {
	t.Parallel()
	f := newFactory(t, confirmed)
	f.switchOn()
	f.waitFor("the build", func() bool { _, n := entryOf(f.log(), observer.Build); return n == 1 })
	f.waitFor("the build handed to t12", func() bool { return len(f.calledT12()) >= 1 })
	f.waitNextTicks(2)
	e, n := entryOf(f.log(), observer.Build)
	if n != 1 || e.Result != observer.Done || e.Chosen != observer.ActBuild || e.For != op {
		t.Fatalf("the build's log entry (%d of them): %+v", n, e)
	}
	want := "run|--home|" + f.home.Dir + "|--request|" + req + "|"
	if calls := slices.DeleteFunc(f.calledT12(), func(c string) bool { return !strings.HasPrefix(c, "run|") }); len(calls) != 1 || calls[0] != want {
		t.Errorf("the build ran t12 as %q, want %q", calls, want)
	}
}

// A confirmed request whose run already started is not offered as a build.
func TestARequestWhoseRunStartedIsNotBuilt(t *testing.T) {
	t.Parallel()
	f := newFactory(t, append(append([]record.Event(nil), confirmed...), parked...))
	f.switchOn()
	f.waitFor("the part decided", func() bool { _, n := entryOf(f.log(), observer.ApprovePart); return n == 1 })
	f.waitNextTicks(2)
	if _, n := entryOf(f.log(), observer.Build); n != 0 || slices.Contains(f.decider.calls(), observer.Build) {
		t.Errorf("a started run was offered as a build: %v", f.decider.calls())
	}
}

func TestAConfirmedRequestAfterBootstrapAndProjectGateStepsIsBuiltOnce(t *testing.T) {
	t.Parallel()
	f := newFactoryWith(t, "", nil, false)
	for _, ev := range []record.Event{
		{Step: "bootstrap", Type: record.EvStepStarted},
		{Step: "bootstrap", Type: record.EvStepDone, Detail: map[string]any{"verdict": string(record.Pass)}},
		{Step: "project-gate", Type: record.EvStepStarted},
		{Step: "project-gate", Type: record.EvStepDone, Detail: map[string]any{"verdict": string(record.Pass)}},
		{Type: record.EvConfirmed, Detail: map[string]any{"by": op}},
		{Type: record.EvProductBound, Detail: map[string]any{"repo": f.repo}},
	} {
		if _, err := f.home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	f.switchOn()
	f.waitFor("the build", func() bool { _, n := entryOf(f.log(), observer.Build); return n == 1 })
	f.waitFor("the build handed to t12", func() bool { return len(f.calledT12()) >= 1 })
	f.waitNextTicks(2)
	e, n := entryOf(f.log(), observer.Build)
	if n != 1 || e.Result != observer.Done || e.Chosen != observer.ActBuild || e.For != op {
		t.Fatalf("the build's log entry (%d of them): %+v", n, e)
	}
	want := "run|--home|" + f.home.Dir + "|--request|" + req + "|"
	if calls := slices.DeleteFunc(f.calledT12(), func(c string) bool { return !strings.HasPrefix(c, "run|") }); len(calls) != 1 || calls[0] != want {
		t.Errorf("the build ran t12 as %q, want %q", calls, want)
	}
}

// On a request the product owner opened, the Observer stands in for her, not for the Operator who switched it on:
// the part is approved under her name, and the log says for whom it acted and who switched it on.
func TestTheObserverApprovesAPartForTheProductOwnerWhoOpenedTheRequest(t *testing.T) {
	t.Parallel()
	const chau = "chau@example.com"
	f := newFactoryOpenedBy(t, "person:"+chau, parked)
	if _, err := f.acc.Invite(access.User{Email: op, Operator: true}, "bakery", chau, access.Editor, access.InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	f.switchOn()
	f.waitFor("both items decided", func() bool { return len(f.log()) >= 2 })
	f.waitFor("the OK", func() bool { return len(f.calledT12()) >= 1 })

	part, n := entryOf(f.log(), observer.ApprovePart)
	if n != 1 || part.Result != observer.Done || part.By != "observer" || part.For != chau || part.EnabledBy != op {
		t.Fatalf("the part's log entry (%d of them): %+v", n, part)
	}
	if want := "approve|--home|" + f.home.Dir + "|--request|" + req + "|--lane|t1|--by|" + chau + "|"; f.calledT12()[0] != want {
		t.Errorf("the OK ran t12 as %q, want %q", f.calledT12()[0], want)
	}
	ds, err := f.home.Decisions(req)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range ds {
		if d.By == "observer" && d.Kind == "observer-"+string(observer.ApprovePart) {
			found = strings.Contains(d.Reason, chau) && strings.Contains(d.Reason, op)
		}
	}
	if !found {
		t.Errorf("the decision does not name for whom the Observer acted and who switched it on: %+v", ds)
	}
	p := f.page()
	if _, n := entryOf(p.Log, observer.ApprovePart); n != 1 {
		t.Fatalf("GET /api/observer: %+v", p)
	}
	if e, _ := entryOf(p.Log, observer.ApprovePart); e.For != chau || e.EnabledBy != op {
		t.Errorf("GET /api/observer shows the part as %+v", e)
	}
}

func writeConversation(t *testing.T, h record.Home, st map[string]any) {
	t.Helper()
	path := filepath.Join(h.RequestDir(req), "context", "state.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A question the factory asked in Chat is answered with the Observer's text, as the Send button does.
func TestAQuestionInChatIsAnswered(t *testing.T) {
	t.Parallel()
	f := newFactory(t, nil)
	writeConversation(t, f.home, map[string]any{"version": 1, "turns": 1,
		"messages": []map[string]any{{"from": "person", "text": "A comment box", "turn": 1}, {"from": "creator", "text": "Who moderates comments?", "turn": 1}}})
	f.switchOn()
	f.waitFor("the answer", func() bool { _, n := entryOf(f.log(), observer.Answer); return n == 1 })
	f.waitFor("the answer handed to t12", func() bool { return len(f.calledT12()) >= 1 })
	e, _ := entryOf(f.log(), observer.Answer)
	if e.Result != observer.Done || e.Chosen != observer.ActAnswer || e.Text != choose[observer.Answer][1] || e.For != op {
		t.Fatalf("the answer's log entry: %+v", e)
	}
	want := "ask|--home|" + f.home.Dir + "|--request|" + req + "|--by|observer|--answer|" + choose[observer.Answer][1] + "|"
	if calls := f.calledT12(); calls[0] != want {
		t.Errorf("the answer ran t12 as %q, want %q", calls, want)
	}
}

func holdLock(t *testing.T, home record.Home, name string) func() {
	t.Helper()
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	var lockErr error
	var once sync.Once
	unlock := func() { once.Do(func() { close(release) }) }
	go func() {
		defer close(done)
		lockErr = home.Lock(name, func() error {
			close(locked)
			<-release
			return nil
		})
	}()
	t.Cleanup(func() {
		unlock()
		<-done
	})
	select {
	case <-locked:
	case <-done:
		t.Fatalf("lock %s failed before acquiring: %v", name, lockErr)
	}
	return func() {
		unlock()
		<-done
		if lockErr != nil {
			t.Fatal(lockErr)
		}
	}
}

func TestTheObserverWaitsWhileAnExternalCommandHoldsTheContextLock(t *testing.T) {
	t.Parallel()
	f := newFactory(t, nil)
	draft := readyDraft()
	writeConversation(t, f.home, map[string]any{
		"version":    1,
		"turns":      1,
		"pending":    false,
		"must_haves": draft.MustHaves,
		"questions":  []map[string]any{{"must_have": "open_point", "text": "Who moderates comments?", "recommended": "The bakery owner"}},
		"draft":      draft,
		"messages": []map[string]any{
			{"from": "person", "text": "A comment box", "turn": 1},
			{"from": "factory", "text": "Who moderates comments?", "turn": 1},
		},
	})
	unlock := holdLock(t, f.home, "context-"+req)

	f.switchOn()
	f.waitNextTicks(2)
	if entries, n := entryOf(f.log(), observer.Answer); n != 0 {
		t.Fatalf("Observer answered while context lock was held (%d): %+v", n, entries)
	}
	if calls := f.calledT12(); len(calls) != 0 {
		t.Fatalf("t12 ran while context lock was held: %v", calls)
	}

	unlock()
	f.waitFor("the answer", func() bool { _, n := entryOf(f.log(), observer.Answer); return n == 1 })
	f.waitFor("the answer handed to t12", func() bool { return len(f.calledT12()) >= 1 })
	f.waitNextTicks(2)
	e, n := entryOf(f.log(), observer.Answer)
	if n != 1 || e.Result != observer.Done || e.Item != "message-2" || e.Chosen != observer.ActAnswer || e.Text != choose[observer.Answer][1] || e.For != op {
		t.Fatalf("the answer's log entry (%d of them): %+v", n, e)
	}
	want := "ask|--home|" + f.home.Dir + "|--request|" + req + "|--by|observer|--answer|" + choose[observer.Answer][1] + "|"
	if calls := f.calledT12(); len(calls) != 1 || calls[0] != want {
		t.Errorf("the answer ran t12 as %q, want %q", calls, want)
	}
}

func readyDraft() spec.Change {
	return spec.Change{
		ID: "bakery-blog", Title: "A blog for the bakery", Product: "Rosa's Bakery blog", Request: "I want a blog for my bakery",
		Why: "Customers can read news and recipes from the bakery.",
		MustHaves: spec.MustHaves{
			Goal:        spec.MustHave{Text: "A blog for the bakery", Quote: "I want a blog for my bakery"},
			Users:       spec.MustHave{Text: "Customers who read; Rosa who writes", Quote: "customers read it and I write"},
			CoreJourney: spec.MustHave{Text: "Rosa writes a post and customers read it", Quote: "I write a post"},
			OutOfScope:  spec.MustHave{Text: "No shop and no payments", Quote: "no shop"},
			Pages:       spec.MustHave{Text: "Home with the newest posts; one page per post", Quote: "a home page and a page per post"},
			Look:        spec.MustHave{Text: "Warm and calm: cream background, brown accent, 17 px serif body text", Quote: "warm, like a bakery"},
		},
		Capabilities: []spec.Capability{
			{Name: "posts", Story: "As a customer, I want to read the bakery's posts, so that I know what is new.",
				Requirements: []spec.Requirement{
					{ID: "BLOG-REQ-001", Title: "List posts", Priority: spec.Must, Source: spec.Said, Turn: 1,
						Text: "The blog SHALL list every published post, newest first.",
						Scenarios: []spec.Scenario{{
							ID: "BLOG-SC-001", Name: "Customer sees newest first",
							Given: []string{"3 posts published on 1, 2 and 3 May"}, When: []string{"a customer opens the home page"},
							Then: []string{"the 3 May post is first", "the 1 May post is last"},
						}, {
							ID: "BLOG-SC-002", Name: "No posts yet", Error: true,
							Given: []string{"no post is published"}, When: []string{"a customer opens the home page"},
							Then: []string{"the page says No posts yet"},
						}}},
					{ID: "BLOG-REQ-002", Title: "Show a feed", Priority: spec.Could, Source: spec.DecidedForYou, Decision: "rss-feed",
						Text: "The blog SHALL offer an RSS feed of the latest 20 posts."},
				}},
			{Name: "quality", Story: "As a customer, I want pages to open quickly, so that I do not give up.",
				Requirements: []spec.Requirement{{ID: "QUAL-REQ-001", Title: "Fast pages", Priority: spec.Should, Source: spec.DecidedForYou,
					Decision: "rss-feed", Text: "Pages SHALL open in at most 800 ms for 95% of visits."}}},
		},
		Glossary: []spec.Term{{Term: "post", Meaning: "one article the bakery publishes"},
			{Term: "home page", Meaning: "the page that lists the posts", Screen: "home"}},
		Decisions: []spec.Decision{{ID: "rss-feed", Question: "Should there be a feed?", Options: []string{"RSS", "none"}, Choice: "RSS",
			Reason: "Readers can follow the blog in their own app.", Source: spec.DecidedForYou, Changeable: true}},
		Design: "Server-render pages; keep posts in a table.",
	}
}

func writeReadyPlan(t *testing.T, home record.Home) {
	t.Helper()
	draft := readyDraft()
	writeConversation(t, home, map[string]any{"version": 1, "turns": 2, "must_haves": draft.MustHaves, "draft": draft,
		"messages": []map[string]any{{"from": "person", "text": "A blog", "turn": 1}, {"from": "creator", "text": "The plan is ready.", "turn": 2}}})
	plain := filepath.Join(home.RequestDir(req), "context", "draft", "plain.md")
	if err := os.MkdirAll(filepath.Dir(plain), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plain, []byte("# A blog for the bakery\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A plan that passed its gate is confirmed under the Acceptor's name, with the product name the Observer chose,
// as the Confirm button does.
func TestAReadyPlanIsConfirmed(t *testing.T) {
	t.Parallel()
	f := newFactory(t, nil)
	writeReadyPlan(t, f.home)
	f.switchOn()
	f.waitFor("the confirmation", func() bool { _, n := entryOf(f.log(), observer.Confirm); return n == 1 })
	f.waitFor("the confirmation handed to t12", func() bool { return len(f.calledT12()) >= 1 })
	e, _ := entryOf(f.log(), observer.Confirm)
	if e.Result != observer.Done || e.Chosen != observer.ActConfirm || e.For != op || e.EnabledBy != op {
		t.Fatalf("the confirmation's log entry: %+v", e)
	}
	call := f.calledT12()[0]
	if !strings.HasPrefix(call, "confirm|--home|"+f.home.Dir+"|--request|"+req+"|--acceptor|"+op+"|--product-dir|") ||
		!strings.HasSuffix(call, "/bakery-blog|--name|bakery-blog|") {
		t.Errorf("the confirmation ran t12 as %q", call)
	}
}

func TestTheObserverWaitsWhileAnExternalCommandHoldsConfirmOrRunLock(t *testing.T) {
	t.Parallel()
	t.Run("confirm", func(t *testing.T) {
		t.Parallel()
		f := newFactory(t, nil)
		writeReadyPlan(t, f.home)
		unlock := holdLock(t, f.home, "confirm-"+req)

		f.switchOn()
		f.waitNextTicks(2)
		if _, n := entryOf(f.log(), observer.Confirm); n != 0 {
			t.Fatalf("Observer confirmed while confirm lock was held (%d)", n)
		}
		if calls := f.calledT12(); len(calls) != 0 {
			t.Fatalf("t12 ran while confirm lock was held: %v", calls)
		}

		unlock()
		f.waitFor("the confirmation", func() bool { _, n := entryOf(f.log(), observer.Confirm); return n == 1 })
		f.waitFor("the confirmation handed to t12", func() bool { return len(f.calledT12()) >= 1 })
		f.waitNextTicks(2)
		e, n := entryOf(f.log(), observer.Confirm)
		if n != 1 || e.Result != observer.Done || e.Chosen != observer.ActConfirm {
			t.Fatalf("the confirmation's log entry (%d of them): %+v", n, e)
		}
		if calls := f.calledT12(); len(calls) != 1 || !strings.HasPrefix(calls[0], "confirm|") {
			t.Errorf("the confirmation ran t12 as %q", calls)
		}
	})

	t.Run("run", func(t *testing.T) {
		t.Parallel()
		f := newFactory(t, confirmed)
		unlock := holdLock(t, f.home, "run-"+req)

		f.switchOn()
		f.waitNextTicks(2)
		if _, n := entryOf(f.log(), observer.Build); n != 0 {
			t.Fatalf("Observer built while run lock was held (%d)", n)
		}
		if calls := f.calledT12(); len(calls) != 0 {
			t.Fatalf("t12 ran while run lock was held: %v", calls)
		}

		unlock()
		f.waitFor("the build", func() bool { _, n := entryOf(f.log(), observer.Build); return n == 1 })
		f.waitFor("the build handed to t12", func() bool { return len(f.calledT12()) >= 1 })
		f.waitNextTicks(2)
		e, n := entryOf(f.log(), observer.Build)
		if n != 1 || e.Result != observer.Done || e.Chosen != observer.ActBuild {
			t.Fatalf("the build's log entry (%d of them): %+v", n, e)
		}
		want := "run|--home|" + f.home.Dir + "|--request|" + req + "|"
		if calls := slices.DeleteFunc(f.calledT12(), func(c string) bool { return !strings.HasPrefix(c, "run|") }); len(calls) != 1 || calls[0] != want {
			t.Errorf("the build ran t12 as %q, want %q", calls, want)
		}
	})
}

func TestTheObserverApprovesAParkedLaneWithoutStartingASecondRunWhileRunLockIsHeld(t *testing.T) {
	t.Parallel()
	f := newFactory(t, parked)
	unlock := holdLock(t, f.home, "run-"+req)
	defer unlock()

	f.switchOn()
	f.waitFor("both items decided", func() bool { return len(f.log()) >= 2 })
	f.waitFor("the approval handed to t12", func() bool { return len(f.calledT12()) >= 1 })
	f.waitNextTicks(2)

	part, n := entryOf(f.log(), observer.ApprovePart)
	if n != 1 || part.Result != observer.Done || part.Chosen != observer.ActApprove {
		t.Fatalf("the part's log entry (%d of them): %+v", n, part)
	}
	want := "approve|--home|" + f.home.Dir + "|--request|" + req + "|--lane|t1|--by|" + op + "|"
	if calls := f.calledT12(); len(calls) != 1 || calls[0] != want {
		t.Fatalf("expected only approve t12 call while run lock held, got %q", calls)
	}
}

// An item the Observer was deciding when the factory stopped is logged as failed on the next start and left to a
// person: it is not decided again.
func TestAnItemLeftInFlightIsFailedAndNotDecidedAgain(t *testing.T) {
	t.Parallel()
	f := newFactory(t, parked)
	events, err := f.home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	seq := events[len(events)-1].Seq
	source := "t1@" + strconv.Itoa(seq)
	left, err := json.Marshal(map[string]any{"item": observer.Item{Kind: observer.ApprovePart, Request: req, Lane: "t1", Source: source,
		For: op, EnabledBy: op}})
	if err != nil {
		t.Fatal(err)
	}
	inflight := filepath.Join(f.home.Dir, "observer", "inflight.json")
	if err := os.MkdirAll(filepath.Dir(inflight), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inflight, left, 0o600); err != nil {
		t.Fatal(err)
	}
	f.switchOn()
	f.waitFor("the command decided", func() bool { _, n := entryOf(f.log(), observer.Command); return n == 1 })
	f.waitNextTicks(2)

	part, n := entryOf(f.log(), observer.ApprovePart)
	if n != 1 || part.Result != observer.Failed || part.Item != source || !strings.Contains(part.Error, "stopped") || part.For != op {
		t.Fatalf("the part left in flight (%d entries): %+v", n, part)
	}
	if slices.Contains(f.decider.calls(), observer.ApprovePart) {
		t.Errorf("the part left in flight was decided again: %v", f.decider.calls())
	}
	if calls := f.calledT12(); len(calls) != 0 {
		t.Errorf("t12 ran for the part left in flight: %v", calls)
	}
	if _, err := os.Stat(inflight); !os.IsNotExist(err) {
		t.Errorf("inflight.json is still there: %v", err)
	}
}

func (f *factory) member(email, level string) string {
	f.t.Helper()
	link, err := f.acc.Invite(access.User{Email: op, Operator: true}, "bakery", email, level, access.InviteOptions{})
	if err != nil {
		f.t.Fatal(err)
	}
	session, _, err := f.acc.Redeem(link, email, "")
	if err != nil {
		f.t.Fatal(err)
	}
	return session
}

func TestTheObserverDoesNotDecideACommandForAnOpenerWhoIsNowAViewer(t *testing.T) {
	t.Parallel()
	const chau = "chau@example.com"
	f := newFactoryOpenedBy(t, "person:"+chau, parked)
	f.member(chau, access.Viewer)
	f.switchOn()
	f.waitNextTicks(2)

	if _, n := entryOf(f.log(), observer.Command); n != 0 {
		t.Fatalf("the Observer decided a command for a Viewer: %+v", f.log())
	}
	a, err := approvals.Get(f.home.Dir, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	if a.Decision != nil {
		t.Errorf("the command was decided: %+v", a.Decision)
	}
	if slices.Contains(f.decider.calls(), observer.Command) {
		t.Errorf("the Observer was asked about the command: %v", f.decider.calls())
	}
}

func TestClosingTheServerStopsADecisionInFlightFromStartingAJob(t *testing.T) {
	t.Parallel()
	f := newFactory(t, parked)
	if err := approvals.Decide(f.home.Dir, f.ask, approvals.Decision{Decision: approvals.Allow, By: op}); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	f.decider.mu.Lock()
	f.decider.hold = func() {
		once.Do(func() { close(started) })
		<-release
	}
	f.decider.mu.Unlock()
	f.switchOn()
	select {
	case <-started:
	case <-time.After(20 * time.Second):
		t.Fatalf("the Observer never started deciding; the factory said:\n%s", f.out.String())
	}
	closed := make(chan struct{})
	go func() {
		f.ui.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close returned while a decision was in flight")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(20 * time.Second):
		t.Fatal("Close did not return after the decision ended")
	}

	if calls := f.calledT12(); len(calls) != 0 {
		t.Errorf("t12 ran after Close: %v", calls)
	}
	if _, n := entryOf(f.log(), observer.ApprovePart); n != 0 {
		t.Errorf("the part was logged while the factory stopped (%d entries); it should wait for the next start", n)
	}
}

func TestOnlyAnOperatorSwitchesTheObserver(t *testing.T) {
	t.Parallel()
	f := newFactory(t, nil)
	ed := f.member("ed@example.com", access.Editor)
	if rec := f.doAs(ed, http.MethodPost, "/api/observer", url.Values{"on": {"true"}}); rec.Code != http.StatusForbidden {
		t.Fatalf("an Editor switched the Observer: %d %s", rec.Code, rec.Body.String())
	}
	if s, err := observer.ReadSetting(f.acc.Dir); err != nil || s.On {
		t.Errorf("the setting after an Editor's switch: %+v %v", s, err)
	}
}

func TestAViewerSeesOnlyTheObserverLogOfRequestsTheyCanSee(t *testing.T) {
	t.Parallel()
	f := newFactory(t, nil)
	const hidden = "r-20261124-100000-ffff"
	if _, err := f.home.Create(hidden, map[string]any{"title": "Elsewhere"}); err != nil {
		t.Fatal(err)
	}
	viewer := f.member("viewer@example.com", access.Viewer)
	var lines []byte
	for _, r := range []string{req, hidden} {
		line, err := json.Marshal(observer.Entry{At: "2026-11-24T10:00:00Z", Request: r, Kind: observer.Command, Item: "x-" + r,
			Result: observer.Done, By: "observer", For: op, EnabledBy: op})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(append(lines, line...), '\n')
	}
	if err := os.MkdirAll(filepath.Dir(observer.LogPath(f.home)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(observer.LogPath(f.home), lines, 0o600); err != nil {
		t.Fatal(err)
	}

	var p page
	rec := f.doAs(viewer, http.MethodGet, "/api/observer", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("%v in %d %s", err, rec.Code, rec.Body.String())
	}
	if len(p.Log) != 1 || p.Log[0].Request != req {
		t.Errorf("a Viewer of bakery sees the log %+v, want only %s", p.Log, req)
	}
	if got := f.page(); len(got.Log) != 2 {
		t.Errorf("the Operator sees the log %+v, want both entries", got.Log)
	}
}

func (f *factory) addProductConversation(id, prodName, title string, lanes []record.Event) string {
	f.t.Helper()
	repo := filepath.Join(filepath.Dir(f.repo), prodName)
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "product.json"), []byte(`{"name":"`+prodName+`"}`), 0o644); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.home.Create(id, map[string]any{"title": title}); err != nil {
		f.t.Fatal(err)
	}
	events := append([]record.Event{{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}}}, lanes...)
	for _, e := range events {
		if _, err := f.home.Append(id, e); err != nil {
			f.t.Fatal(err)
		}
	}
	return repo
}

func TestObserverScopeValidationAndLegacyUnscopedSetting(t *testing.T) {
	t.Parallel()
	f := newFactory(t, parked)

	if rec := f.do(http.MethodPost, "/api/observer", url.Values{"on": {"true"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unscoped POST /api/observer = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if rec := f.do(http.MethodPost, "/api/observer", url.Values{"on": {"true"}, "products": {"no-such-project"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown product POST /api/observer = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if rec := f.do(http.MethodPost, "/api/observer", url.Values{"on": {"true"}, "conversations": {"r-missing"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown conversation POST /api/observer = %d %s, want 400", rec.Code, rec.Body.String())
	}

	if err := storeWriteRawSetting(f.acc.Dir, `{"on":true,"by":"`+op+`","since":"2026-11-26T00:00:00Z"}`); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if calls := f.decider.calls(); len(calls) != 0 {
		t.Fatalf("legacy unscoped observer ran sessions: %v", calls)
	}
	if entries := f.log(); len(entries) != 0 {
		t.Fatalf("legacy unscoped observer logged entries: %+v", entries)
	}
	if p := f.page(); p.On || p.Status != "off" {
		t.Fatalf("legacy unscoped GET /api/observer = %+v, want off", p)
	}
}

func storeWriteRawSetting(accessDir, raw string) error {
	return os.WriteFile(observer.SettingPath(accessDir), []byte(raw), 0o600)
}

func TestObserverProductScopeIgnoresOtherProjects(t *testing.T) {
	t.Parallel()
	f := newFactory(t, nil)
	if err := approvals.Decide(f.home.Dir, f.ask, approvals.Decision{Decision: approvals.Allow, By: op}); err != nil {
		t.Fatal(err)
	}
	const otherReq = "r-20261124-100001-f001"
	f.addProductConversation(otherReq, "florist", "Bouquet page", confirmed)
	if _, err := f.home.Append(req, record.Event{Type: record.EvConfirmed, Detail: map[string]any{"acceptor": op}}); err != nil {
		t.Fatal(err)
	}

	f.switchOnWith(url.Values{"on": {"true"}, "products": {"florist"}})
	f.waitFor("florist build decided", func() bool {
		for _, e := range f.log() {
			if e.Request == otherReq && e.Kind == observer.Build {
				return true
			}
		}
		return false
	})
	time.Sleep(300 * time.Millisecond)
	for _, e := range f.log() {
		if e.Request == req {
			t.Fatalf("observer acted on unscoped bakery request %s: %+v", req, f.log())
		}
	}
}

func TestObserverConversationScopeDoesNotRetriggerOlderConversationInSameProduct(t *testing.T) {
	t.Parallel()
	f := newFactory(t, nil)
	if err := approvals.Decide(f.home.Dir, f.ask, approvals.Decision{Decision: approvals.Allow, By: op}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.home.Append(req, record.Event{Type: record.EvConfirmed, Detail: map[string]any{"acceptor": op}}); err != nil {
		t.Fatal(err)
	}
	const secondReq = "r-20261124-100002-a002"
	if _, err := f.home.Create(secondReq, map[string]any{"title": "Menu filters"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range append([]record.Event{{Type: record.EvProductBound, Detail: map[string]any{"repo": f.repo}}}, confirmed...) {
		if _, err := f.home.Append(secondReq, e); err != nil {
			t.Fatal(err)
		}
	}

	f.switchOnWith(url.Values{"on": {"true"}, "conversations": {secondReq}})
	f.waitFor("second conversation decided", func() bool {
		for _, e := range f.log() {
			if e.Request == secondReq && e.Kind == observer.Build {
				return true
			}
		}
		return false
	})
	time.Sleep(300 * time.Millisecond)
	for _, e := range f.log() {
		if e.Request == req {
			t.Fatalf("observer retriggered older bakery conversation %s when scoped to %s: %+v", req, secondReq, f.log())
		}
	}
}

func TestUnscopingDuringDecisionSkipsCarryOutAndVisibilityFiltersAvailableTargets(t *testing.T) {
	t.Parallel()
	f := newFactory(t, parked)
	const hiddenReq = "r-20261124-100003-f003"
	f.addProductConversation(hiddenReq, "florist", "Secret project", nil)

	viewer := f.member("viewer@example.com", access.Viewer)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	f.decider.mu.Lock()
	f.decider.hold = func() {
		once.Do(func() { close(started) })
		<-release
	}
	f.decider.mu.Unlock()

	f.switchOnWith(url.Values{"on": {"true"}, "conversations": {req}, "products": {"florist"}})
	select {
	case <-started:
	case <-time.After(20 * time.Second):
		t.Fatalf("observer did not start deciding")
	}

	var vp page
	vRec := f.doAs(viewer, http.MethodGet, "/api/observer", nil)
	if err := json.Unmarshal(vRec.Body.Bytes(), &vp); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(vp.AvailableProducts, []string{"bakery"}) || slices.Contains(vp.Products, "florist") {
		t.Fatalf("viewer saw hidden products: avail=%v active=%v", vp.AvailableProducts, vp.Products)
	}
	if len(vp.AvailableConversations) != 1 || vp.AvailableConversations[0].ID != req {
		t.Fatalf("viewer saw hidden conversations: %+v", vp.AvailableConversations)
	}

	f.switchOnWith(url.Values{"on": {"true"}, "products": {"florist"}})
	close(release)
	f.waitFor("skipped decision logged", func() bool { return len(f.log()) >= 1 })
	time.Sleep(200 * time.Millisecond)

	e := f.log()[0]
	if e.Result != observer.Skipped || !strings.Contains(e.Error, "unscoped") {
		t.Fatalf("unscoped in-flight result = %+v, want skipped unscoped", e)
	}
	if calls := f.calledT12(); len(calls) != 0 {
		t.Fatalf("t12 ran after unscoping: %v", calls)
	}
	if a, err := approvals.Get(f.home.Dir, f.ask); err != nil || a.Decision != nil {
		t.Fatalf("command decided after unscoping: %+v %v", a.Decision, err)
	}
}
