package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

// slowT12 swaps the app's t12 for one that keeps running until the returned release is called, then fails with a
// message: an action that is still going on, and then one that did not go through.
func (a *app) slowT12(t *testing.T) (release func()) {
	t.Helper()
	fake, release := slowFake(t)
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: fake}).Handler()
	return release
}

// slowFake is the t12 of slowT12. It also ends when its folder is gone, so one that no test released does not
// outlive the test.
func slowFake(t *testing.T) (fake string, release func()) {
	t.Helper()
	dir := t.TempDir()
	stop := filepath.Join(dir, "stop")
	fake = filepath.Join(dir, "t12")
	script := "#!/bin/sh\nwhile [ ! -e '" + stop + "' ] && [ -d '" + dir + "' ]; do sleep 0.05; done\necho 'port is already allocated' >&2\nexit 1\n"
	if err := exefile.Write(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	release = func() { _ = os.WriteFile(stop, nil, 0o600) }
	t.Cleanup(release)
	return fake, release
}

// openedOnBakery is a confirmed request on bakery-blog opened by the person.
func (a *app) openedOnBakery(t *testing.T, req, by string) {
	t.Helper()
	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	if _, err := a.home.Create(req, map[string]any{"title": "Comments", "opened_by": "person:" + by}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(req, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
}

func TestAMemberTakenOffTheTeamCannotActOnTheirOwnRequest(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed@example.com", "bakery-blog", "editor")
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "ed@example.com")
	if page := decode[requestPayload](t, a.get("/api/r/"+req, ed)); !page.Access.Acceptor || !page.Access.Editor || !page.Bound {
		t.Fatalf("the Editor's Request tab: %+v", page)
	}

	if rec := a.post("/api/access/level", url.Values{"email": {"ed@example.com"}, "project": {"bakery-blog"}, "level": {"viewer"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("downgrade to viewer: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/r/"+req+"/build", nil, ed); rec.Code != http.StatusForbidden {
		t.Errorf("a downgraded viewer built: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"x@example.com"}}, ed); rec.Code != http.StatusForbidden {
		t.Errorf("a downgraded viewer invited a tester: %d", rec.Code)
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, ed)); page.Access.Acceptor || page.Access.Editor {
		t.Errorf("a downgraded viewer's Request tab still offers actions: %+v", page.Access)
	}
	if rec := a.post("/api/access/level", url.Values{"email": {"ed@example.com"}, "project": {"bakery-blog"}, "level": {""}}, op); rec.Code != http.StatusOK {
		t.Fatalf("remove member: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.get("/api/r/"+req, ed); rec.Code != http.StatusNotFound {
		t.Errorf("a removed member reads their own request: %d, want 404", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/build", nil, ed); rec.Code != http.StatusNotFound {
		t.Errorf("a removed member built: %d, want 404", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"x@example.com"}}, ed); rec.Code != http.StatusNotFound {
		t.Errorf("a removed member invited a tester: %d, want 404", rec.Code)
	}
}

func TestAViewerInvitedToTestMarksAndReports(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "lan@example.com")

	report := url.Values{"note": {"The comment box loses emoji"}}
	if rec := a.post("/api/r/"+req+"/bugbash/report", report, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("a Viewer who was not invited reported: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"viewer@example.com"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/r/"+req+"/bugbash/report", report, viewer); rec.Code != http.StatusOK {
		t.Errorf("the invited Viewer's report: %d %s", rec.Code, rec.Body.String())
	}
}

// A build goes on for hours; the acceptor's OK for a part that waits goes through meanwhile. The preview takes
// one port: another project's page says so instead of starting a second one, and a preview that fails says why.
func TestABuildDoesNotBlockTheOKAndOnePreviewRunsAtATime(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	release := a.slowT12(t)
	op := a.operator()
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "lan@example.com")

	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("build: %d %s", rec.Code, rec.Body.String())
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, op)); !page.Building || !page.Busy {
		t.Errorf("the Request tab during a build: %+v", page)
	}
	if rec := a.post("/api/r/"+req+"/approve", url.Values{"lane": {"t1"}}, op); rec.Code != http.StatusOK {
		t.Errorf("the OK during a build: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/r/"+req+"/merge", nil, op); rec.Code != http.StatusConflict {
		t.Errorf("Release during a build: %d", rec.Code)
	}

	if rec := a.post("/api/r/"+req+"/preview", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, op)); !page.Preview.Running || page.Preview.URL != "http://127.0.0.1:8800" || page.Preview.Other != "" {
		t.Fatalf("the bakery's Request tab: %+v", page.Preview)
	}
	if rec := a.post("/api/r/"+req+"/preview", nil, op); rec.Code != http.StatusOK {
		t.Errorf("asking again for the running preview: %d", rec.Code)
	}
	if other := decode[requestPayload](t, a.get("/api/r/"+floristReq, op)); other.Preview.Running || other.Preview.Other != "bakery-blog" {
		t.Errorf("another project's Request tab: %+v", other.Preview)
	}
	if rec := a.post("/api/r/"+floristReq+"/preview", nil, op); rec.Code != http.StatusConflict {
		t.Errorf("a second preview: %d", rec.Code)
	}

	release()
	deadline := time.Now().Add(15 * time.Second)
	for decode[requestPayload](t, a.get("/api/r/"+req, op)).Preview.Failed != "port is already allocated" {
		if time.Now().After(deadline) {
			t.Fatal("the failed preview left no message on the Request tab")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// One request whose record cannot be read is left off the home page; the page and the other requests stay.
func TestOneBrokenRequestDoesNotTakeDownTheHomePage(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const bad = "r-20261122-100000-eeee"
	if _, err := a.home.Create(bad, map[string]any{"title": "Broken", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	corruptEvents(t, a.home, bad)
	rec := a.get("/api/home", op)
	if h := decode[homePayload](t, rec); rec.Code != http.StatusOK || !slices.Contains(h.ids(), bakeryReq) || slices.Contains(h.ids(), bad) {
		t.Fatalf("home with one broken request: %d\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(a.log.String(), bad) {
		t.Errorf("the broken request %s is not in the log: %q", bad, a.log.String())
	}
}

// Confirm and Release share the request's job with the project's repository; a build, which has its own job,
// must wait for that action to end instead of starting beside it, and the Request tab must say it is busy meanwhile.
func TestABuildWaitsForTheRequestsOwnActionToEnd(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.slowT12(t)
	op := a.operator()
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "lan@example.com")
	if page := decode[requestPayload](t, a.get("/api/r/"+req, op)); page.Busy || page.Building {
		t.Fatalf("the idle Request tab: %+v", page)
	}

	if rec := a.post("/api/r/"+req+"/approve", url.Values{"lane": {"t1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("the OK: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusConflict {
		t.Errorf("build while the request's own action runs: %d", rec.Code)
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, op)); !page.Busy || page.Building {
		t.Errorf("the Request tab while the request's own action runs: %+v", page)
	}
}

// Release reads the gate before it starts, so a build posted with it starts first and the merge must be refused;
// the other order is TestABuildWaitsForTheRequestsOwnActionToEnd.
func TestABuildAndAReleaseStartedTogetherDoNotBothRun(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "lan@example.com")
	events, _ := a.home.Events(req)
	repo, _ := events[len(events)-1].Detail["repo"].(string)
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment form"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
	} {
		if _, err := a.home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "rev-parse", "staging^{tree}")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	tree := strings.TrimSpace(string(out))
	ledger := release.LedgerOf(a.home, "bakery-blog")
	if err := ledger.SaveChecks(release.Checks{Tree: tree, Checks: []release.Check{{Name: "full E2E and the build", Verdict: "pass"}}}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.SignOff(release.SignOff{Request: req, Tree: tree, By: "lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if page := decode[releasePayload](t, a.get("/api/r/"+req+"/release", op)); !page.CanRelease {
		t.Fatalf("the fixture's gate is not green: %+v", page)
	}

	for i := range 30 {
		release := a.slowT12(t)
		codes := make([]int, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for j, path := range []string{"/build", "/merge"} {
			wg.Go(func() {
				<-start
				codes[j] = a.post("/api/r/"+req+path, nil, op).Code
			})
		}
		close(start)
		wg.Wait()
		release()
		started := 0
		for _, c := range codes {
			if c == http.StatusOK {
				started++
			}
		}
		if started != 1 {
			t.Fatalf("round %d: build and merge answered %v, want one to start and the other to wait", i, codes)
		}
	}
}

func holdExternalLock(t *testing.T, h record.Home, kind record.RequestLock, req string) func() {
	name := kind.Name(req)
	t.Helper()
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	var lockErr error
	var once sync.Once
	unlock := func() {
		once.Do(func() { close(release) })
		<-done
	}
	go func() {
		defer close(done)
		lockErr = h.LockRequest(kind, req, func() error {
			close(locked)
			<-release
			return nil
		})
	}()
	t.Cleanup(func() {
		unlock()
		if lockErr != nil {
			t.Errorf("lock %s: %v", name, lockErr)
		}
	})
	select {
	case <-locked:
	case <-done:
		t.Fatalf("lock %s failed before acquiring: %v", name, lockErr)
	}
	return func() {
		unlock()
		if lockErr != nil {
			t.Fatal(lockErr)
		}
	}
}

func (a *app) prepareConfirmedAndGreenRelease(t *testing.T, req, by string) {
	t.Helper()
	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	runGit := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("checkout", "-q", "staging")
	change := spec.Change{
		ID: "reader-comments", Title: "Reader comments", Why: "Readers talk back.",
		Capabilities: []spec.Capability{{Name: "comments", Story: "As a reader, I want to comment.",
			Requirements: []spec.Requirement{{ID: "BLOG-REQ-010", Title: "Comment", Priority: spec.Must, Source: spec.Said, Turn: 1,
				Text:      "A reader SHALL leave a comment.",
				Scenarios: []spec.Scenario{{ID: "BLOG-SC-010", Name: "A reader comments", Given: []string{"a post"}, When: []string{"sending"}, Then: []string{"saved"}}}}}}},
	}
	if _, err := spec.Write(repo, change); err != nil {
		t.Fatal(err)
	}
	runGit("add", "-A")
	runGit("commit", "-q", "-m", "reader comments")
	runGit("checkout", "-q", "main")

	if _, err := a.home.Create(req, map[string]any{"title": "Comments", "opened_by": "person:" + by}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo, "change": "reader-comments"}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment form"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
	} {
		if _, err := a.home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	tree := runGit("rev-parse", "staging^{tree}")
	ledger := release.LedgerOf(a.home, "bakery-blog")
	if err := ledger.SaveChecks(release.Checks{Tree: tree, Checks: []release.Check{{Name: "full E2E and the build", Verdict: "pass"}}}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.SignOff(release.SignOff{Request: req, Tree: tree, By: by}); err != nil {
		t.Fatal(err)
	}
}

func TestConversationPageShowsBusyWhileExternalContextLockIsHeld(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	type busyPayload struct {
		Busy bool
	}
	if got := decode[busyPayload](t, a.get("/api/r/"+bakeryReq+"/conversation", op)); got.Busy {
		t.Fatalf("idle conversation reported busy: %+v", got)
	}

	unlock := holdExternalLock(t, a.home, record.LockContext, bakeryReq)
	if got := decode[busyPayload](t, a.get("/api/r/"+bakeryReq+"/conversation", op)); !got.Busy {
		t.Fatalf("conversation while external context lock held reported busy=false: %+v", got)
	}

	unlock()
	if got := decode[busyPayload](t, a.get("/api/r/"+bakeryReq+"/conversation", op)); got.Busy {
		t.Fatalf("conversation after external context lock released reported busy=true: %+v", got)
	}
}

func TestExternalRequestLocksBlockUIDispatchWithoutSpawningT12(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const req = "r-20261122-100000-acac"
	a.prepareConfirmedAndGreenRelease(t, req, "lan@example.com")

	unlockRunMerge := holdExternalLock(t, a.home, record.LockRunMerge, req)
	unlockRun := holdExternalLock(t, a.home, record.LockRun, req)
	mergeRec := a.post("/api/r/"+req+"/merge", nil, op)
	if mergeRec.Code != http.StatusConflict || decode[errorBody](t, mergeRec).Error != "the build of this conversation is still running; release when it has ended" {
		t.Fatalf("merge while external run lock held = %d %s", mergeRec.Code, mergeRec.Body.String())
	}
	if buildRec := a.post("/api/r/"+req+"/build", nil, op); buildRec.Code != http.StatusConflict {
		t.Fatalf("build while external run lock held = %d %s", buildRec.Code, buildRec.Body.String())
	}
	if _, err := os.Stat(a.calls); !os.IsNotExist(err) {
		t.Fatalf("t12 was unexpectedly invoked while run lock held (stat err=%v)", err)
	}
	unlockRun()
	unlockRunMerge()

	const (
		wantActionBusy   = "the factory is still working on the last action for this conversation; wait for it"
		wantBuildBlocked = "the factory is still working on the last action for this conversation; build when it has ended"
	)
	for _, tc := range []struct {
		name  string
		locks []record.RequestLock
	}{
		{"ask", []record.RequestLock{record.LockContext, record.LockAsk}},
		{"ask-only", []record.RequestLock{record.LockAsk}},
		{"confirm", []record.RequestLock{record.LockConfirm, record.LockContext}},
		{"release", []record.RequestLock{record.LockRelease}},
		{"release-merge", []record.RequestLock{record.LockRelease, record.LockRunMerge}},
	} {
		var unlocks []func()
		for _, kind := range tc.locks {
			unlocks = append(unlocks, holdExternalLock(t, a.home, kind, req))
		}
		if rec := a.post("/api/r/"+req+"/answer", url.Values{"text": {"Add moderation"}}, op); rec.Code != http.StatusConflict || decode[errorBody](t, rec).Error != wantActionBusy {
			t.Fatalf("answer while %s locks held = %d %s", tc.name, rec.Code, rec.Body.String())
		}
		if rec := a.post("/api/r/"+req+"/confirm", url.Values{"name": {"bakery-blog"}}, op); rec.Code != http.StatusConflict || decode[errorBody](t, rec).Error != wantActionBusy {
			t.Fatalf("confirm while %s locks held = %d %s", tc.name, rec.Code, rec.Body.String())
		}
		if rec := a.post("/api/r/"+req+"/merge", nil, op); rec.Code != http.StatusConflict || decode[errorBody](t, rec).Error != wantActionBusy {
			t.Fatalf("merge while %s locks held = %d %s", tc.name, rec.Code, rec.Body.String())
		}
		if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusConflict || decode[errorBody](t, rec).Error != wantBuildBlocked {
			t.Fatalf("build while %s locks held = %d %s", tc.name, rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(a.calls); !os.IsNotExist(err) {
			t.Fatalf("t12 was unexpectedly invoked while %s locks held (stat err=%v)", tc.name, err)
		}
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}

	if rec := a.post("/api/r/"+req+"/merge", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("merge after external locks released = %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, op, "/api/r/"+req+"/release")
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "release|merge|") {
		t.Fatalf("calls after unlocked merge = %v", calls)
	}
}

func TestRequestStatusPagesReflectExternalLocks(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const req = "r-20261122-100000-adad"
	a.prepareConfirmedAndGreenRelease(t, req, "lan@example.com")

	type statusPayload struct {
		Busy     bool
		Building bool
		Working  bool
		Job      string
	}
	checkAll := func(wantBuild, wantAction, wantWorking bool, label string) {
		t.Helper()
		for _, path := range []string{"/api/r/" + req, "/api/r/" + req + "/overview", "/api/r/" + req + "/settings"} {
			rec := a.get(path, op)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s GET %s = %d %s", label, path, rec.Code, rec.Body.String())
			}
			got := decode[statusPayload](t, rec)
			if got.Building != wantBuild || got.Busy != (wantBuild || wantAction) {
				t.Fatalf("%s GET %s = %+v, want busy=%v building=%v", label, path, got, wantBuild || wantAction, wantBuild)
			}
		}
		for _, path := range []string{"/api/r/" + req + "/release", "/api/r/" + req + "/decisions", "/api/r/" + req + "/bugbash"} {
			rec := a.get(path, op)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s GET %s = %d %s", label, path, rec.Code, rec.Body.String())
			}
			got := decode[statusPayload](t, rec)
			if got.Busy != wantAction {
				t.Fatalf("%s GET %s = %+v, want busy=%v", label, path, got, wantAction)
			}
		}
		convRec := a.get("/api/r/"+req+"/conversation", op)
		if convRec.Code != http.StatusOK {
			t.Fatalf("%s GET /conversation = %d %s", label, convRec.Code, convRec.Body.String())
		}
		conv := decode[statusPayload](t, convRec)
		if conv.Busy != wantAction || conv.Working != wantWorking || conv.Job != "" {
			t.Fatalf("%s GET /conversation = %+v, want busy=%v working=%v job=\"\"", label, conv, wantAction, wantWorking)
		}
		graphRec := a.get("/api/r/"+req+"/graph", op)
		if graphRec.Code != http.StatusOK {
			t.Fatalf("%s GET /graph = %d %s", label, graphRec.Code, graphRec.Body.String())
		}
		graph := decode[statusPayload](t, graphRec)
		if graph.Working != wantWorking || graph.Job != "" {
			t.Fatalf("%s GET /graph = %+v, want working=%v job=\"\"", label, graph, wantWorking)
		}
	}

	checkAll(false, false, false, "idle")

	for _, tc := range []struct {
		label       string
		locks       []record.RequestLock
		wantBuild   bool
		wantAction  bool
		wantWorking bool
	}{
		{"run-locks", []record.RequestLock{record.LockRunMerge, record.LockRun}, true, false, true},
		{"run-lock", []record.RequestLock{record.LockRun}, true, false, true},
		{"ask-locks", []record.RequestLock{record.LockContext, record.LockAsk}, false, true, true},
		{"ask-lock", []record.RequestLock{record.LockAsk}, false, true, true},
		{"context-lock", []record.RequestLock{record.LockContext}, false, true, false},
		{"confirm-locks", []record.RequestLock{record.LockConfirm, record.LockContext}, false, true, false},
		{"confirm-lock", []record.RequestLock{record.LockConfirm}, false, true, false},
		{"release-lock", []record.RequestLock{record.LockRelease}, false, true, false},
		{"release-merge-locks", []record.RequestLock{record.LockRelease, record.LockRunMerge}, false, true, false},
	} {
		var unlocks []func()
		for _, kind := range tc.locks {
			unlocks = append(unlocks, holdExternalLock(t, a.home, kind, req))
		}
		checkAll(tc.wantBuild, tc.wantAction, tc.wantWorking, tc.label)
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
		checkAll(false, false, false, "after-"+tc.label)
	}
}

func TestPausedConversationShowsWorkingAndRejectsResumeWhileExternalContextLockHeld(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.workingT12(t)
	op := a.operator()
	const req = "r-20261122-100000-aeae"
	a.openedOnBakery(t, req, "lan@example.com")

	if rec := a.post("/api/r/"+req+"/answer", url.Values{"text": {"Moderate every comment"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("answer: %d %s", rec.Code, rec.Body.String())
	}
	a.lastCall(t, 1)
	a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return c.Job == "ask" && c.Busy })
	if rec := a.post("/api/r/"+req+"/pause", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("pause: %d %s", rec.Code, rec.Body.String())
	}
	paused := a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return !c.Busy })
	if paused.Paused == nil || paused.Paused.Job != "ask" {
		t.Fatalf("expected paused ask job, got %+v", paused)
	}

	unlockAskCtx := holdExternalLock(t, a.home, record.LockContext, req)
	unlockAsk := holdExternalLock(t, a.home, record.LockAsk, req)
	c := decode[controlPayload](t, a.get("/api/r/"+req+"/conversation", op))
	if !c.Busy || !c.Working || c.Job != "" || c.Paused != nil || c.Stopped != nil {
		t.Fatalf("conversation while external ask locks held after pause = %+v", c)
	}
	if rec := a.post("/api/r/"+req+"/pause", nil, op); rec.Code != http.StatusConflict {
		t.Fatalf("pause while external ask locks held = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusConflict {
		t.Fatalf("resume while external ask locks held = %d %s", rec.Code, rec.Body.String())
	}
	rawCalls, err := os.ReadFile(a.calls)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(rawCalls)), "\n"); len(lines) != 1 {
		t.Fatalf("unexpected t12 call while locked:\n%s", rawCalls)
	}

	unlockAsk()
	unlockAskCtx()
	c = a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return !c.Busy })
	if c.Working || c.Paused == nil || c.Paused.Job != "ask" {
		t.Fatalf("conversation after external ask locks released = %+v", c)
	}

	unlockConfirm := holdExternalLock(t, a.home, record.LockConfirm, req)
	unlockConfirmCtx := holdExternalLock(t, a.home, record.LockContext, req)
	c = decode[controlPayload](t, a.get("/api/r/"+req+"/conversation", op))
	if !c.Busy || c.Working || c.Job != "" || c.Paused == nil || c.Paused.Job != "ask" || c.Stopped != nil {
		t.Fatalf("conversation while external confirm locks held after pause = %+v", c)
	}
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusConflict {
		t.Fatalf("resume while external confirm locks held = %d %s", rec.Code, rec.Body.String())
	}
	rawCalls, err = os.ReadFile(a.calls)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(rawCalls)), "\n"); len(lines) != 1 {
		t.Fatalf("unexpected t12 call while confirm locks held:\n%s", rawCalls)
	}
	unlockConfirmCtx()
	unlockConfirm()

	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("resume after external ask locks released = %d %s", rec.Code, rec.Body.String())
	}
	if call := a.lastCall(t, 2); call != "ask|--home|"+a.home.Dir+"|--request|"+req+"|--resume|" {
		t.Fatalf("resumed call = %s", call)
	}
}

func TestPausedBuildPreservesPausedStateDuringReleaseMergeAndClearsDuringExternalRun(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.workingT12(t)
	op := a.operator()
	const req = "r-20261122-100000-afaf"
	a.openedOnBakery(t, req, "lan@example.com")

	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("build: %d %s", rec.Code, rec.Body.String())
	}
	a.lastCall(t, 1)
	a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return c.Job == "run" && c.Working })
	if rec := a.post("/api/r/"+req+"/pause", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("pause: %d %s", rec.Code, rec.Body.String())
	}
	paused := a.control(t, req, op, func(_ controlPayload, p requestPayload) bool { return !p.Busy })
	if paused.Paused == nil || paused.Paused.Job != "run" {
		t.Fatalf("expected paused run job, got %+v", paused)
	}

	type overviewPayload struct {
		Busy     bool
		Building bool
	}

	unlockRel := holdExternalLock(t, a.home, record.LockRelease, req)
	unlockMerge := holdExternalLock(t, a.home, record.LockRunMerge, req)
	ov := decode[overviewPayload](t, a.get("/api/r/"+req+"/overview", op))
	if !ov.Busy || ov.Building {
		t.Fatalf("overview while external release merge locks held = %+v", ov)
	}
	c := decode[controlPayload](t, a.get("/api/r/"+req+"/conversation", op))
	if !c.Busy || c.Working || c.Job != "" || c.Paused == nil || c.Paused.Job != "run" || c.Stopped != nil {
		t.Fatalf("conversation while external release merge locks held = %+v", c)
	}
	const wantBuildBlocked = "the factory is still working on the last action for this conversation; build when it has ended"
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusConflict || decode[errorBody](t, rec).Error != wantBuildBlocked {
		t.Fatalf("resume while external release merge locks held = %d %s", rec.Code, rec.Body.String())
	}
	unlockMerge()
	unlockRel()

	unlockRunMerge := holdExternalLock(t, a.home, record.LockRunMerge, req)
	unlockRun := holdExternalLock(t, a.home, record.LockRun, req)
	ov = decode[overviewPayload](t, a.get("/api/r/"+req+"/overview", op))
	if !ov.Busy || !ov.Building {
		t.Fatalf("overview while external run locks held = %+v", ov)
	}
	c = decode[controlPayload](t, a.get("/api/r/"+req+"/conversation", op))
	if c.Busy || !c.Working || c.Job != "" || c.Paused != nil || c.Stopped != nil {
		t.Fatalf("conversation while external run locks held = %+v", c)
	}
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusConflict {
		t.Fatalf("resume while external run locks held = %d %s", rec.Code, rec.Body.String())
	}
	rawCalls, err := os.ReadFile(a.calls)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(rawCalls)), "\n"); len(lines) != 1 {
		t.Fatalf("unexpected t12 call while locked:\n%s", rawCalls)
	}
	unlockRun()
	unlockRunMerge()

	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("resume after external run locks released = %d %s", rec.Code, rec.Body.String())
	}
	if call := a.lastCall(t, 2); call != "run|--home|"+a.home.Dir+"|--request|"+req+"|" {
		t.Fatalf("resumed call = %s", call)
	}
}

func TestRequestActionStatusMappingsAndObserverRightsErrorLog(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")

	if rec := a.post("/api/r/r-20261122-100000-ffff/answer", url.Values{"text": {"hello"}}, op); rec.Code != http.StatusNotFound {
		t.Errorf("missing request status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if rec := a.post("/api/r/"+bakeryReq+"/answer", url.Values{"text": {"hello"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("viewer answer status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if rec := a.post("/api/r/"+bakeryReq+"/approve", url.Values{"lane": {"not-a-lane"}}, op); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid lane approve status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	const unboundReq = "r-20261122-100000-efef"
	if _, err := a.home.Create(unboundReq, map[string]any{"title": "Unbound project", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/r/"+unboundReq+"/confirm", url.Values{"name": {"Bad/Slug"}}, op); rec.Code != http.StatusConflict {
		t.Errorf("invalid confirm slug status = %d, want %d", rec.Code, http.StatusConflict)
	}

	const corruptReq = "r-20261122-100000-cccc"
	corruptRepo := filepath.Join(t.TempDir(), "broken")
	if err := os.MkdirAll(filepath.Join(corruptRepo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corruptRepo, ".t12", "config.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Create(corruptReq, map[string]any{"title": "Broken", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(corruptReq, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": corruptRepo}}); err != nil {
		t.Fatal(err)
	}
	if err := observer.WriteSetting(a.home, observer.Setting{On: true, By: "lan@example.com", Conversations: []string{corruptReq}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = observer.WriteSetting(a.home, observer.Setting{}) })

	srv := &ui.Server{
		Home:     a.home,
		Access:   a.acc,
		BaseURL:  base,
		Log:      a.log,
		T12:      filepath.Join(t.TempDir(), "t12"),
		Observer: ui.Observer{Every: 20 * time.Millisecond},
	}
	_ = srv.Handler()
	t.Cleanup(srv.Close)

	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(a.log.String(), "t12 ui: request "+corruptReq+": project at ") {
		if time.Now().After(deadline) {
			t.Fatalf("observer Rights did not log corrupt project error; log = %q", a.log.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDemotedOperatorAndBadEmailOnBugbashInvite(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	op2Sess := a.member(op, "minh@example.com", "bakery-blog", "editor")
	st, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.acc.SetOperator(operatorOf(st), "minh@example.com", true); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/r/"+bakeryReq+"/bugbash/invite", url.Values{"email": {"not-an-email"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad email invite status = %d %s, want 400", rec.Code, rec.Body.String())
	}

	const req = "r-20261122-100000-abac"
	a.openedOnBakery(t, req, "lan@example.com")
	if _, err := a.acc.Invite(operatorOf(st), "bakery-blog", "lan@example.com", "viewer", access.InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	st, err = a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.acc.SetOperator(st.Users[1], "lan@example.com", false); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"tess@example.com"}}, op); rec.Code != http.StatusForbidden {
		t.Fatalf("demoted Operator invite status = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if err := a.acc.SetLevel(st.Users[1], "bakery-blog", "lan@example.com", "editor"); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"tess@example.com"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("demoted Operator restored to project Editor invite status = %d %s, want 200", rec.Code, rec.Body.String())
	}
	_ = op2Sess
}

func TestConfirmAutostartChainsBuildAndConversationIncludesLiveActivity(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	dir := t.TempDir()
	callsPath := filepath.Join(dir, "calls")
	seen := filepath.Join(dir, "seen")
	fake := filepath.Join(dir, "t12")
	script := "#!/bin/sh\nfor x in \"$@\"; do printf '%s|' \"$x\"; done >> '" + callsPath + "'\necho >> '" + callsPath + "'\nif [ \"$1\" = \"confirm\" ]; then\n  echo 'setup: setting up project repository...'\n  echo 'project-gate: running unit'\n  while [ ! -f '" + seen + "' ]; do sleep 0.05; done\n  exit 0\nfi\necho 'build: planning lanes'\nwhile [ -d '" + dir + "' ]; do sleep 0.05; done\n"
	if err := exefile.Write(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: fake}
	a.srv = srv.Handler()
	t.Cleanup(srv.Close)

	const req = "r-20261122-100000-a070"
	a.openedOnBakery(t, req, "lan@example.com")

	if rec := a.post("/api/c/"+req+"/confirm", url.Values{"name": {"bakery-blog"}, "autostart": {"1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("confirm autostart = %d %s", rec.Code, rec.Body.String())
	}

	type convPayload struct {
		Bound    bool `json:"bound"`
		Building bool `json:"building"`
		Activity *struct {
			Action string   `json:"action"`
			Label  string   `json:"label"`
			Detail string   `json:"detail"`
			Lines  []string `json:"lines"`
		} `json:"activity"`
	}
	deadline := time.Now().Add(10 * time.Second)
	var sawConfirmActivity, sawRunCall bool
	for time.Now().Before(deadline) {
		p := decode[convPayload](t, a.get("/api/c/"+req+"/conversation", op))
		if p.Activity != nil && p.Activity.Action == "confirm" && len(p.Activity.Lines) > 0 {
			sawConfirmActivity = true
			// The confirm command waits for this, so a slow page cannot miss its output.
			if err := os.WriteFile(seen, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if raw, err := os.ReadFile(callsPath); err == nil && strings.Contains(string(raw), "run|--home|") {
			sawRunCall = true
			if p.Building && p.Activity != nil && p.Activity.Action == "run" {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !sawConfirmActivity {
		t.Fatalf("expected conversation endpoint to expose live confirm activity and stdout lines")
	}
	if !sawRunCall {
		raw, _ := os.ReadFile(callsPath)
		t.Fatalf("expected autostart=1 confirm to chain into t12 run; calls:\n%s", raw)
	}
}
