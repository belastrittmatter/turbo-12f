package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commentsChange() spec.Change {
	return spec.Change{ID: "reader-comments", Title: "Reader comments", Why: "Readers talk back.",
		Capabilities: []spec.Capability{{Name: "comments", Story: "As a reader, I want to comment, so that I can say thanks.",
			Requirements: []spec.Requirement{{ID: "BLOG-REQ-010", Title: "Comment", Priority: spec.Must, Source: spec.Said, Turn: 1,
				Text: "A reader SHALL leave a comment under a post.",
				Scenarios: []spec.Scenario{
					{ID: "BLOG-SC-010", Name: "A reader comments", Given: []string{"a published post"}, When: []string{"a reader sends a comment"}, Then: []string{"it waits for Lan"}},
					{ID: "BLOG-SC-011", Name: "An empty comment", Error: true, Given: []string{"a published post"}, When: []string{"a reader sends nothing"}, Then: []string{"the form says Write something first"}},
				}}}}}}
}

type bugbashPayload struct {
	Access  struct{ Editor, Acceptor bool }
	Tester  bool
	CanTest bool
	NotYet  string
	Title   string
	Summary string
	Steps   []struct {
		N                      int
		Name, JourneyName      string
		Scenario               string
		Start, Do, Expect      string
		WhenSomethingGoesWrong bool
		Result, Note, By       string
		Journey                int
		Story, Checks          string
	}
	Backlog []struct{ Request, Title, Now, Severity string }
	Testers []string
}

func TestTheAcceptorsTesterMarksStepsAndReportsBugsUntilTheRequestIsDelivered(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")

	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	gitIn(t, repo, "checkout", "-q", "staging")
	if _, err := spec.Write(repo, commentsChange()); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "reader comments")
	gitIn(t, repo, "checkout", "-q", "main")
	const req = "r-20261122-100000-dddd"
	if _, err := a.home.Create(req, map[string]any{"title": "Reader comments", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if page := decode[bugbashPayload](t, a.get("/api/r/"+req+"/bugbash", op)); page.NotYet == "" || page.Steps == nil || page.Backlog == nil || page.Testers == nil {
		t.Fatalf("an unconfirmed request's bug bash: %+v", page)
	}
	if _, err := a.home.Append(req, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo, "change": "reader-comments"}}); err != nil {
		t.Fatal(err)
	}

	page := decode[bugbashPayload](t, a.get("/api/r/"+req+"/bugbash", op))
	if page.NotYet != "" || page.Title != "Reader comments" || page.Summary != "0 of 2 steps tried: 0 pass, 0 fail." || len(page.Steps) != 2 ||
		page.Steps[0].N != 1 || page.Steps[0].Name != "A reader comments" || page.Steps[0].Scenario != "BLOG-SC-010" || page.Steps[0].Do == "" || page.Steps[0].Journey == 0 || page.Steps[0].Story == "" || page.Steps[0].Checks == "" || page.Steps[0].Expect == "" ||
		page.Steps[0].WhenSomethingGoesWrong || !page.Steps[1].WhenSomethingGoesWrong || page.Steps[0].Result != "" ||
		!page.CanTest || page.Tester || !page.Access.Acceptor {
		t.Fatalf("the acceptor's bug-bash page: %+v", page)
	}
	before := a.log.Len()
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"Tess@Example.com"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("invite a tester: %d %s", rec.Code, rec.Body.String())
	}
	tester := a.signIn(linkRe.FindStringSubmatch(a.log.String()[before:])[1], "")
	if home := decode[homePayload](t, a.get("/api/home", tester)); !slices.Equal(home.Testing, []string{req}) || len(home.Requests) != 0 {
		t.Fatalf("the tester's home: %+v", home)
	}
	if page := decode[bugbashPayload](t, a.get("/api/r/"+req+"/bugbash", tester)); !page.Tester || !page.CanTest || page.Access.Acceptor || page.Access.Editor || len(page.Steps) != 2 {
		t.Fatalf("the tester's bug-bash page: %+v", page)
	}
	for _, path := range []string{"/api/r/" + req, "/api/r/" + req + "/conversation", "/api/r/" + bakeryReq + "/bugbash"} {
		if rec := a.get(path, tester); rec.Code != http.StatusNotFound {
			t.Errorf("the tester opened %s: %d", path, rec.Code)
		}
	}
	if rec := a.post("/api/r/"+req+"/bugbash/mark", url.Values{"step": {"1"}, "result": {"pass"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a team Viewer marked a step: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/mark", url.Values{"step": {"2"}, "result": {"fail"}}, tester); rec.Code != http.StatusConflict {
		t.Errorf("a fail without what the tester saw: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/mark", url.Values{"step": {"2"}, "result": {"maybe"}}, tester); rec.Code != http.StatusBadRequest {
		t.Errorf("a result that is neither pass nor fail: %d", rec.Code)
	}
	a.post("/api/r/"+req+"/bugbash/mark", url.Values{"step": {"1"}, "result": {"pass"}}, tester)
	a.callsAfter(1, tester, "/api/r/"+req+"/bugbash")
	a.post("/api/r/"+req+"/bugbash/report", url.Values{"note": {"The comment box loses emoji"}}, tester)
	calls := a.callsAfter(2, tester, "/api/r/"+req+"/bugbash")
	at := "|--home|" + a.home.Dir + "|--request|" + req + "|--by|tess@example.com|"
	if want := "bugbash|mark" + at + "--step|1|--result|pass|\nbugbash|report" + at + "--note|The comment box loses emoji|"; strings.Join(calls, "\n") != want {
		t.Fatalf("actions handed to t12:\n%s\nwant:\n%s", strings.Join(calls, "\n"), want)
	}

	const bug = "r-20261122-100000-eeee"
	if _, err := a.home.Create(bug, map[string]any{"title": "Emoji lost in comments", "opened_by": "person:tess@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvUATResult, Detail: map[string]any{"step": 1, "scenario": "BLOG-SC-010", "result": "pass", "by": "tess@example.com"}},
		{Type: record.EvBugReported, Detail: map[string]any{"request": bug, "by": "tess@example.com"}},
	} {
		if _, err := a.home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	page = decode[bugbashPayload](t, a.get("/api/r/"+req+"/bugbash", tester))
	if page.Summary != "1 of 2 steps tried: 1 pass, 0 fail." || page.Steps[0].Result != "pass" || page.Steps[0].By != "tess@example.com" ||
		len(page.Backlog) != 1 || page.Backlog[0].Request != bug || page.Backlog[0].Title != "Emoji lost in comments" || page.Backlog[0].Severity != "not triaged yet" ||
		!slices.Equal(page.Testers, []string{"tess@example.com"}) {
		t.Fatalf("after the bug bash: %+v", page)
	}
	if report := decode[struct{ Bugbash string }](t, a.get("/api/r/"+req+"/report", op)); report.Bugbash != "Bug bash so far: 1 step(s) passed, 0 failed, 1 bug(s) reported." {
		t.Errorf("the request report does not carry the bug bash: %q", report.Bugbash)
	}
	if ov := decode[struct {
		BugBash *struct{ Tried, Total, Pass, Fail, Bugs int }
	}](t, a.get("/api/r/"+req+"/overview", op)); ov.BugBash == nil || *ov.BugBash != (struct{ Tried, Total, Pass, Fail, Bugs int }{1, 2, 1, 0, 1}) {
		t.Errorf("the overview's bug bash tile: %+v", ov.BugBash)
	}

	if _, err := a.home.Append(req, record.Event{Type: record.EvDelivered, Detail: map[string]any{"by": "lan@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if rec := a.get("/api/r/"+req+"/bugbash", tester); rec.Code != http.StatusNotFound {
		t.Errorf("the tester still opens the bug bash of a delivered request: %d", rec.Code)
	}
	if home := decode[homePayload](t, a.get("/api/home", tester)); len(home.Testing) != 0 {
		t.Errorf("the tester's home still lists a delivered request: %+v", home)
	}
}

func seedBugbashTitleRepo(t *testing.T, a *app) string {
	t.Helper()
	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	gitIn(t, repo, "checkout", "-q", "staging")
	ch := commentsChange()
	ch.ID = "distinct-change"
	ch.Title = "Confirmed change title"
	if _, err := spec.Write(repo, ch); err != nil {
		t.Fatal(err)
	}
	emptyTitleCh := commentsChange()
	emptyTitleCh.ID = "empty-title-change"
	emptyTitleCh.Title = ""
	if _, err := spec.Write(repo, emptyTitleCh); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "bugbash title fixtures")
	gitIn(t, repo, "checkout", "-q", "main")
	return repo
}

func bindChangeForTest(t *testing.T, a *app, req, repo, change string) {
	t.Helper()
	if _, err := a.home.Append(req, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo, "change": change}}); err != nil {
		t.Fatal(err)
	}
}

func TestBugBashPreservesRequestTitleWhenUnconfirmedAndUsesChangeTitleWhenConfirmed(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	repo := seedBugbashTitleRepo(t, a)

	const req = "r-20261122-100000-ee01"
	if _, err := a.home.Create(req, map[string]any{"title": "Original request title", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	unconfirmed := decode[bugbashPayload](t, a.get("/api/r/"+req+"/bugbash", op))
	if unconfirmed.NotYet == "" || unconfirmed.Title != "Original request title" {
		t.Fatalf("unconfirmed bugbash lost request title: %+v", unconfirmed)
	}

	bindChangeForTest(t, a, req, repo, "empty-title-change")
	emptyChangeTitle := decode[bugbashPayload](t, a.get("/api/r/"+req+"/bugbash", op))
	if emptyChangeTitle.NotYet != "" || emptyChangeTitle.Title != "Original request title" {
		t.Fatalf("empty change title must preserve request title: %+v", emptyChangeTitle)
	}

	bindChangeForTest(t, a, req, repo, "distinct-change")
	confirmed := decode[bugbashPayload](t, a.get("/api/r/"+req+"/bugbash", op))
	if confirmed.NotYet != "" || confirmed.Title != "Confirmed change title" {
		t.Fatalf("confirmed bugbash did not use distinct change title: %+v", confirmed)
	}
}
