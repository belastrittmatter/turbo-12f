package ui_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestTheAcceptorBuildsAndTheTeamOpensTheBlogFromTheRequestTab(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "client")

	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	const req = "r-20261122-100000-abab"
	if _, err := a.home.Create(req, map[string]any{"title": "Bakery blog", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, op)); page.Bound {
		t.Fatal("bound before the request is confirmed")
	}
	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusConflict {
		t.Errorf("build before the request is confirmed: %d", rec.Code)
	}
	if _, err := a.home.Append(req, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, op)); !page.Bound || !page.Access.Acceptor || page.Lanes == nil || page.Preview.URL != "http://127.0.0.1:8800" {
		t.Fatalf("the acceptor's Request tab: %+v", page)
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+req, viewer)); !page.Bound || page.Access.Acceptor || page.Access.Editor {
		t.Fatalf("the Viewer's Request tab: %+v", page)
	}
	if rec := a.post("/api/r/"+req+"/build", nil, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer started the build: %d", rec.Code)
	}
	a.post("/api/r/"+req+"/build", nil, op)
	a.callsAfter(1, op, "/api/r/"+req)
	a.post("/api/r/"+req+"/preview", nil, viewer)
	calls := a.callsAfter(2, op, "/api/r/"+req)
	at := "|--home|" + a.home.Dir + "|--request|" + req + "|"
	if calls[0] != "run"+at || calls[1] != "preview"+at+"--port|8800|" {
		t.Fatalf("actions handed to t12:\n%s", strings.Join(calls, "\n"))
	}
}
