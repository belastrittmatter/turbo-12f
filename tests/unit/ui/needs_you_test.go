package ui_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func (a *app) openedBy(t *testing.T, req, by string) {
	t.Helper()
	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	if _, err := a.home.Create(req, map[string]any{"title": "Comments", "opened_by": by}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(req, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
}

func TestAnOperatorActsOnARequestStartedFromTheCommandLine(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed@example.com", "bakery-blog", "developer")
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "client")
	const req = "r-20261122-100000-abab"
	a.openedBy(t, req, "person")

	if page := decode[requestPayload](t, a.get("/api/r/"+req, op)); !page.Access.Acceptor || !page.Access.Run {
		t.Fatalf("the Operator's access: %+v", page.Access)
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, ed)); !page.Access.Acceptor || !page.Access.Run {
		t.Fatalf("project Editor access: %+v", page.Access)
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, viewer)); page.Access.Acceptor || page.Access.Run {
		t.Fatalf("project Viewer access: %+v", page.Access)
	}
	if rec := a.post("/api/r/"+req+"/build", nil, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer built: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/approve", url.Values{"lane": {"t1"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer approved: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"tess@example.com"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer invited a tester on a CLI request: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"tess@example.com"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("the Operator invited a tester on a CLI request: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("the Operator's build: %d", rec.Code)
	}
	a.callsAfter(1, op, "/api/r/"+req)
	if rec := a.post("/api/r/"+req+"/approve", url.Values{"lane": {"t1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("the Operator's approval: %d", rec.Code)
	}
	calls := a.callsAfter(2, op, "/api/r/"+req)
	at := "|--home|" + a.home.Dir + "|--request|" + req + "|"
	if calls[0] != "run"+at || calls[1] != "approve"+at+"--lane|t1|--by|lan@example.com|" {
		t.Fatalf("actions handed to t12:\n%s", strings.Join(calls, "\n"))
	}
}

func TestAnOperatorBuildsAnotherPersonsRequestAndTellsTheFactoryWhatHelps(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	a.member(op, "ed@example.com", "bakery-blog", "developer") // runs on a request use the credentials of whoever started it
	const req = "r-20261122-100000-abab"
	a.openedBy(t, req, "person:ed@example.com")

	if page := decode[requestPayload](t, a.get("/api/r/"+req, op)); !page.Access.Acceptor || !page.Access.Run {
		t.Fatalf("the Operator's access to another person's request: %+v", page.Access)
	}
	if rec := a.post("/api/r/"+req+"/approve", url.Values{"lane": {"t1"}}, op); rec.Code != http.StatusOK {
		t.Errorf("Operator approve on project conversation = %d %s, want 200", rec.Code, rec.Body.String())
	}
	a.callsAfter(1, op, "/api/r/"+req)
	if rec := a.post("/api/r/"+req+"/build", url.Values{"text": {"  "}}, op); rec.Code != http.StatusOK {
		t.Fatalf("Operator blank build on project conversation = %d %s", rec.Code, rec.Body.String())
	}
	a.callsAfter(2, op, "/api/r/"+req)
	if rec := a.post("/api/r/"+req+"/build", url.Values{"text": {" use the 10 newest "}}, op); rec.Code != http.StatusOK {
		t.Fatalf("Operator build with note on project conversation = %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(3, op, "/api/r/"+req)
	at := "|--home|" + a.home.Dir + "|--request|" + req + "|"
	if calls[1] != "run"+at || calls[2] != "run"+at+"--answer|use the 10 newest|" {
		t.Fatalf("actions handed to t12:\n%s", strings.Join(calls, "\n"))
	}
	if page := decode[struct{ CanBuild bool }](t, a.get("/api/r/"+req+"/settings", op)); !page.CanBuild {
		t.Error("the Operator is not offered Build it")
	}
}

func TestTheAcceptorSendsAPartBackWithANote(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "client")
	const req = "r-20261122-100000-abab"
	a.openedBy(t, req, "person:lan@example.com")

	if rec := a.post("/api/r/"+req+"/approve", url.Values{"lane": {"t1"}, "sendBack": {"no"}}, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer sent a part back: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/approve", url.Values{"lane": {"t1"}, "sendBack": {" keep drafts off the page "}}, op); rec.Code != http.StatusOK {
		t.Fatalf("sending back: %d", rec.Code)
	}
	calls := a.callsAfter(1, op, "/api/r/"+req)
	want := "approve|--home|" + a.home.Dir + "|--request|" + req + "|--lane|t1|--by|lan@example.com|--send-back|keep drafts off the page|"
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("actions handed to t12:\n%s", strings.Join(calls, "\n"))
	}
}
