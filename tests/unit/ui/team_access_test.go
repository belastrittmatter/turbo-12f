package ui_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type teamAsk struct {
	Slug, Name, State, Code string
}

type teamRequests struct {
	Role      string
	CanManage bool
	Requests  []struct {
		Email, Code string
	}
}

func (a *app) acceptTeamInvitation(team, email, sender, recipient string) {
	a.t.Helper()
	base := "/api/t/" + team
	page := decode[struct {
		Invites []struct{ Email, Invite string }
	}](a.t, a.get(base, sender))
	for _, inv := range page.Invites {
		if inv.Email == email {
			rec := a.post(base+"/invites/respond", url.Values{"action": {"accept"}, "invite": {inv.Invite}}, recipient)
			if rec.Code != http.StatusOK {
				a.t.Fatalf("accept invitation for %s: %d %s", email, rec.Code, rec.Body)
			}
			return
		}
	}
	a.t.Fatalf("no invitation for %s", email)
}

// A person who opens a team they are not on gets a request page with a check code; the team's admin sees the same
// code on the team page and in the notifications, and answers with a role.
func TestAskingATeamForAccessShowsAdminsTheCodeAndTheyAnswerIt(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ada := a.member(op, "ada@example.com", "florist", "pm")
	kim := a.member(op, "kim@example.com", "florist", "pm")
	if rec := a.post("/api/teams", url.Values{"name": {"Bakery"}}, ada); rec.Code != http.StatusOK {
		t.Fatalf("create team: %d %s", rec.Code, rec.Body.String())
	}

	if rec := a.get("/api/t/bakery", kim); rec.Code != http.StatusNotFound {
		t.Fatalf("a stranger opened the team: %d", rec.Code)
	}
	page := decode[teamAsk](t, a.get("/api/t/bakery/request", kim))
	if page.Slug != "bakery" || page.Name != "Bakery" || page.State != "none" || page.Code != "" {
		t.Fatalf("request page before asking: %+v", page)
	}
	if rec := a.get("/api/t/no-such-team/request", kim); rec.Code != http.StatusNotFound {
		t.Fatalf("a team that does not exist: %d", rec.Code)
	}
	if rec := a.get("/api/t/bakery/request", ada); rec.Code != http.StatusConflict {
		t.Fatalf("a member's request page: %d", rec.Code)
	}

	asked := decode[struct{ Code string }](t, a.post("/api/t/bakery/request", nil, kim))
	if len(asked.Code) != 6 {
		t.Fatalf("code = %q", asked.Code)
	}
	if page := decode[teamAsk](t, a.get("/api/t/bakery/request", kim)); page.State != "asked" || page.Code != asked.Code {
		t.Fatalf("request page after asking: %+v", page)
	}

	admin := decode[teamRequests](t, a.get("/api/t/bakery", ada))
	if !admin.CanManage || len(admin.Requests) != 1 || admin.Requests[0].Email != "kim@example.com" || admin.Requests[0].Code != asked.Code {
		t.Fatalf("the admin sees %+v", admin)
	}
	home := decode[struct {
		Notifications []struct{ ID, Kind, Title, What, Team, Email, Code string }
	}](t, a.get("/api/home", ada))
	var found bool
	for _, n := range home.Notifications {
		if n.Kind == "access" {
			found = n.Team == "bakery" && n.Email == "kim@example.com" && n.Code == asked.Code && strings.Contains(n.What, asked.Code)
		}
	}
	if !found {
		t.Fatalf("the admin's notifications: %+v", home.Notifications)
	}
	if other := decode[struct{ Notifications []struct{ Kind string } }](t, a.get("/api/home", kim)); len(other.Notifications) != 0 {
		t.Fatalf("the requester was notified of their own request: %+v", other.Notifications)
	}

	if rec := a.post("/api/t/bakery/requests/approve", url.Values{"email": {"kim@example.com"}, "code": {asked.Code}, "role": {"client"}}, kim); rec.Code != http.StatusForbidden {
		t.Fatalf("the requester approved themselves: %d", rec.Code)
	}
	if rec := a.post("/api/t/bakery/requests/approve", url.Values{"email": {"kim@example.com"}, "code": {"ZZZZZZ"}, "role": {"client"}}, ada); rec.Code != http.StatusConflict {
		t.Fatalf("a wrong code: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/t/bakery/requests/approve", url.Values{"email": {"kim@example.com"}, "code": {asked.Code}, "role": {"client"}}, ada); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	if got := decode[teamRequests](t, a.get("/api/t/bakery", kim)); got.Role != "client" || got.CanManage {
		t.Fatalf("the approved person's team page: %+v", got)
	}
	if got := decode[teamRequests](t, a.get("/api/t/bakery", ada)); len(got.Requests) != 0 {
		t.Fatalf("the answered request stayed: %+v", got.Requests)
	}
}

func TestATeamAdminCanDenyARequestAndTheRequesterCanWithdraw(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ada := a.member(op, "ada@example.com", "florist", "pm")
	kim := a.member(op, "kim@example.com", "florist", "pm")
	lee := a.member(op, "lee@example.com", "florist", "pm")
	a.post("/api/teams", url.Values{"name": {"Bakery"}}, ada)
	a.post("/api/t/bakery/request", nil, kim)
	a.post("/api/t/bakery/request", nil, lee)

	if rec := a.post("/api/t/bakery/requests/deny", url.Values{"email": {"kim@example.com"}}, lee); rec.Code != http.StatusForbidden {
		t.Fatalf("a stranger denied: %d", rec.Code)
	}
	if rec := a.post("/api/t/bakery/requests/deny", url.Values{"email": {"kim@example.com"}}, ada); rec.Code != http.StatusOK {
		t.Fatalf("deny: %d %s", rec.Code, rec.Body.String())
	}
	if page := decode[teamAsk](t, a.get("/api/t/bakery/request", kim)); page.State != "none" {
		t.Fatalf("after a denial: %+v", page)
	}
	if rec := a.post("/api/t/bakery/request/cancel", nil, lee); rec.Code != http.StatusOK {
		t.Fatalf("withdraw: %d", rec.Code)
	}
	if got := decode[teamRequests](t, a.get("/api/t/bakery", ada)); len(got.Requests) != 0 {
		t.Fatalf("requests left: %+v", got.Requests)
	}
}

// The view of a project is decided by the viewer's role in the team that owns it: the same person is a client in
// one team and a factory member in another, and a client asks for work without running the factory.
func TestTheViewOfAProjectFollowsTheRoleInTheOwningTeam(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ada := a.member(op, "ada@example.com", "florist", "pm")
	kim := a.member(op, "kim@example.com", "florist", "pm")
	a.post("/api/teams", url.Values{"name": {"Bakery"}}, ada)
	if rec := a.post("/api/t/bakery/projects", url.Values{"project": {"bakery-blog"}}, ada); rec.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/t/bakery/members/invite", url.Values{"email": {"kim@example.com"}, "role": {"client"}}, ada); rec.Code != http.StatusOK {
		t.Fatalf("invite as client: %d %s", rec.Code, rec.Body.String())
	}
	a.acceptTeamInvitation("bakery", "kim@example.com", ada, kim)
	if rec := a.post("/api/t/bakery/members/invite", url.Values{"email": {"kim@example.com"}, "role": {"boss"}}, ada); rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown role: %d", rec.Code)
	}

	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "kim@example.com")
	clientPage := decode[requestPayload](t, a.get("/api/r/"+req, kim))
	if clientPage.Access.Editor || clientPage.Access.Run || clientPage.Access.Acceptor {
		t.Fatalf("a client's access to their own request: %+v", clientPage.Access)
	}
	if rec := a.post("/api/r/"+req+"/build", nil, kim); rec.Code != http.StatusForbidden {
		t.Fatalf("a client built: %d", rec.Code)
	}
	role := func(session, path string) string {
		return decode[struct {
			Access struct{ Role string }
			Role   string
		}](t, a.get(path, session)).Access.Role
	}
	if got := role(kim, "/api/r/"+req); got != "client" {
		t.Fatalf("the client's role on the request: %q", got)
	}
	if got := role(ada, "/api/r/"+req); got != "admin" {
		t.Fatalf("the admin's role on the request: %q", got)
	}
	if rec := a.get("/api/r/"+req, op); rec.Code != http.StatusNotFound {
		t.Fatalf("an Operator outside the team opened the request: %d", rec.Code)
	}
	project := func(session string) (string, string) {
		p := decode[struct{ Role string }](t, a.get("/api/p/bakery-blog", session))
		return p.Role, p.Role
	}
	if r, l := project(kim); r != "client" || l != "client" {
		t.Fatalf("the client's project page: role %q level %q", r, l)
	}
	if r, l := project(ada); r != "admin" || l != "admin" {
		t.Fatalf("the admin's project page: role %q level %q", r, l)
	}
}

// Overview, board and deployments are open to a client; the factory's own pages (CI, logs, analytics data,
// variables, storage, usage, settings and the access list) refuse them, on the data routes behind each page.
func TestAClientIsRefusedTheFactorysOwnProjectPages(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ada := a.member(op, "ada@example.com", "florist", "pm")
	kim := a.member(op, "kim@example.com", "florist", "pm")
	lee := a.member(op, "lee@example.com", "florist", "pm")
	a.post("/api/teams", url.Values{"name": {"Bakery"}}, ada)
	if rec := a.post("/api/t/bakery/projects", url.Values{"project": {"bakery-blog"}}, ada); rec.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", rec.Code, rec.Body.String())
	}
	a.post("/api/t/bakery/members/invite", url.Values{"email": {"kim@example.com"}, "role": {"client"}}, ada)
	a.post("/api/t/bakery/members/invite", url.Values{"email": {"lee@example.com"}, "role": {"pm"}}, ada)
	a.acceptTeamInvitation("bakery", "kim@example.com", ada, kim)
	a.acceptTeamInvitation("bakery", "lee@example.com", ada, lee)

	gets := []string{"ci", "logs", "env", "storage", "usage", "metrics", "preferences", "access"}
	for _, page := range gets {
		rec := a.get("/api/p/bakery-blog/"+page, kim)
		if rec.Code != http.StatusForbidden || decode[errorBody](t, rec).Error != "This page is for the team running the project." {
			t.Errorf("client GET %s: %d %s, want 403 with the team-only message", page, rec.Code, rec.Body.String())
		}
		if rec := a.get("/api/p/bakery-blog/"+page, lee); rec.Code == http.StatusForbidden {
			t.Errorf("viewer GET %s refused: %s", page, rec.Body.String())
		}
	}
	if rec := a.get("/api/metrics/sloppiness?project=bakery-blog", kim); rec.Code != http.StatusForbidden {
		t.Errorf("client sloppiness of the project: %d", rec.Code)
	}
	posts := map[string]url.Values{
		"env":                {"name": {"X"}, "value": {"1"}, "environment": {"staging"}},
		"env/delete":         {"name": {"X"}},
		"storage/cleanup":    {"target": {"caches"}},
		"preferences":        {"key": {"k"}, "value": {"v"}},
		"preferences/decide": {"proposal": {"p"}, "decision": {"approve"}},
		"access/invite":      {"email": {"x@example.com"}, "level": {"pm"}},
		"access/level":       {"email": {"x@example.com"}, "level": {"pm"}},
	}
	for path, form := range posts {
		if rec := a.post("/api/p/bakery-blog/"+path, form, kim); rec.Code != http.StatusForbidden || decode[errorBody](t, rec).Error != "This page is for the team running the project." {
			t.Errorf("client POST %s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	for _, page := range []string{"", "/deployments", "/board"} {
		if rec := a.get("/api/p/bakery-blog"+page, kim); rec.Code != http.StatusOK {
			t.Errorf("client GET /%s: %d %s, want it open", page, rec.Code, rec.Body.String())
		}
	}
}
