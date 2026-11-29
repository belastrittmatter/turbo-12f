package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"slices"
	"testing"
)

type metaRow struct {
	ID     string
	Title  string
	Pinned bool
}

type metaHome struct {
	Requests         []metaRow
	ArchivedRequests []metaRow
}

func (h metaHome) find(id string) (metaRow, bool) {
	for _, r := range h.Requests {
		if r.ID == id {
			return r, true
		}
	}
	return metaRow{}, false
}

func TestConversationRowActionsPersistAndPinnedSortsFirst(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	home := func() metaHome { return decode[metaHome](t, a.get("/api/home", op)) }

	if rec := a.post("/api/r/"+bakeryReq+"/rename", url.Values{"title": {"  Bakery  *comments*  "}}, op); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body.String())
	}
	if row, ok := home().find(bakeryReq); !ok || row.Title != "Bakery comments" {
		t.Fatalf("home row after rename: %+v", row)
	}
	if page := decode[requestPayload](t, a.get("/api/r/"+bakeryReq, op)); page.Title != "Bakery comments" {
		t.Fatalf("the conversation's own page keeps the old title: %q", page.Title)
	}
	if rec := a.post("/api/r/"+bakeryReq+"/rename", url.Values{"title": {""}}, op); rec.Code != http.StatusOK {
		t.Fatalf("clear title: %d", rec.Code)
	}
	if row, _ := home().find(bakeryReq); row.Title == "Bakery comments" {
		t.Fatalf("an empty title did not restore the automatic one: %+v", row)
	}

	before := home()
	if len(before.Requests) < 2 {
		t.Fatalf("need two conversations, have %+v", before.Requests)
	}
	last := before.Requests[len(before.Requests)-1].ID
	if rec := a.post("/api/r/"+last+"/pin", url.Values{"pinned": {"1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("pin: %d %s", rec.Code, rec.Body.String())
	}
	pinned := home()
	if pinned.Requests[0].ID != last || !pinned.Requests[0].Pinned {
		t.Fatalf("a pinned conversation is not first: %+v", pinned.Requests)
	}
	if rec := a.post("/api/r/"+last+"/pin", url.Values{"pinned": {"0"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("unpin: %d", rec.Code)
	}
	if got := home().Requests[0].ID; got != before.Requests[0].ID {
		t.Fatalf("after unpinning, %s leads instead of %s", got, before.Requests[0].ID)
	}

	if rec := a.post("/api/r/"+bakeryReq+"/archive", url.Values{"archived": {"1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body.String())
	}
	archived := home()
	if _, ok := archived.find(bakeryReq); ok {
		t.Fatalf("an archived conversation is still listed: %+v", archived.Requests)
	}
	if !slices.ContainsFunc(archived.ArchivedRequests, func(r metaRow) bool { return r.ID == bakeryReq }) {
		t.Fatalf("an archived conversation is not in the archive: %+v", archived.ArchivedRequests)
	}
	if rec := a.get("/api/r/"+bakeryReq, op); rec.Code != http.StatusOK {
		t.Fatalf("an archived conversation must stay reachable: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+bakeryReq+"/archive", url.Values{"archived": {"0"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("restore: %d", rec.Code)
	}
	if _, ok := home().find(bakeryReq); !ok {
		t.Fatalf("a restored conversation is not listed again")
	}
}

func TestOnlyEditorsChangeAConversationAndDeleteRemovesIt(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "vi@example.com", "bakery-blog", "viewer")
	for _, action := range []string{"rename", "pin", "archive", "delete"} {
		if rec := a.post("/api/r/"+bakeryReq+"/"+action, url.Values{"title": {"x"}}, viewer); rec.Code != http.StatusForbidden {
			t.Errorf("a viewer's %s: %d, want 403", action, rec.Code)
		}
	}

	const req = "r-20261123-090000-abcd"
	if _, err := a.home.Create(req, map[string]any{"title": "Throwaway"}); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/r/"+req+"/delete", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(a.home.RequestDir(req)); !os.IsNotExist(err) {
		t.Fatalf("the conversation's record is still on disk: %v", err)
	}
	if rec := a.get("/api/r/"+req, op); rec.Code != http.StatusNotFound {
		t.Fatalf("a deleted conversation is still served: %d", rec.Code)
	}
	if _, ok := decode[metaHome](t, a.get("/api/home", op)).find(req); ok {
		t.Fatalf("a deleted conversation is still listed")
	}
}
