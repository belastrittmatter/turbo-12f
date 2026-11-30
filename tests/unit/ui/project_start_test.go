package ui_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// A person who signed up starts a project of their own: it joins their team (a personal one when they have none),
// nobody else sees it, and the Operator is not needed.
func TestAnyoneStartsAProjectInTheirOwnTeamAndOthersDoNotSeeIt(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	kim := a.member(op, "kim@example.com", "florist", "viewer")
	lee := a.member(op, "lee@example.com", "florist", "viewer")

	a.connectGitHub(kim)
	rec := a.post("/api/projects", url.Values{"name": {"kims-shop"}, "type": {"web-app"}}, kim)
	if rec.Code != http.StatusOK {
		t.Fatalf("kim creates a project: %d %s", rec.Code, rec.Body.String())
	}
	home := decode[struct {
		Seen  []string
		Teams []struct {
			Slug, Name, Role string
			Projects         []string
		}
	}](t, a.get("/api/home", kim))
	if !slices.Contains(home.Seen, "kims-shop") {
		t.Fatalf("kim does not see their own project: %v", home.Seen)
	}
	var found bool
	for _, tm := range home.Teams {
		if slices.Contains(tm.Projects, "kims-shop") && tm.Role == "owner" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the project is in no team of kim's: %+v", home.Teams)
	}
	if other := decode[struct{ Seen []string }](t, a.get("/api/home", lee)); slices.Contains(other.Seen, "kims-shop") {
		t.Fatalf("another person sees kim's project: %v", other.Seen)
	}
	if rec := a.post("/api/projects", url.Values{"name": {"kims-shop"}, "type": {"web-app"}}, lee); rec.Code == http.StatusOK {
		t.Fatalf("lee took kim's project name: %d", rec.Code)
	}

	// With a team already, the project goes there, not into a second personal team.
	a.connectGitHub(lee)
	a.post("/api/teams", url.Values{"name": {"Lee's studio"}}, lee)
	if rec := a.post("/api/projects", url.Values{"name": {"lees-site"}, "type": {"web-app"}}, lee); rec.Code != http.StatusOK {
		t.Fatalf("lee creates a project: %d %s", rec.Code, rec.Body.String())
	}
	lh := decode[struct {
		Teams []struct {
			Slug     string
			Projects []string
		}
	}](t, a.get("/api/home", lee))
	if len(lh.Teams) != 1 || !slices.Contains(lh.Teams[0].Projects, "lees-site") {
		t.Fatalf("lee's project did not join their team: %+v", lh.Teams)
	}
	// A team they are not a member of is refused.
	if rec := a.post("/api/projects", url.Values{"name": {"sneaky"}, "type": {"web-app"}, "team": {lh.Teams[0].Slug}}, kim); rec.Code != http.StatusForbidden {
		t.Fatalf("kim put a project into lee's team: %d %s", rec.Code, rec.Body.String())
	}
}
