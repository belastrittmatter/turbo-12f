package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func TestDraftProjectNamePrefersWhatThePersonChose(t *testing.T) {
	cases := []struct {
		name                                  string
		repoName, changeID, firstInput, title string
		want                                  string
	}{
		{"a name on record wins", "bakery-orders", "ignored-change", "Build a bakery app", "Title", "bakery-orders"},
		{"the draft's change id comes next", "", "weekly-budget", "Build a bakery app", "Title", "weekly-budget"},
		{"a reserved change id is skipped", "", "cache", "Plan my week and budget", "Title", "plan-week-budget"},
		{"the first request is slugged", "", "", "Personal time, priority and budget planner please", "Title", "personal-time-priority-budget"},
		{"the title is the last resort", "", "", "   ", "Garden journal", "garden-journal"},
		{"nothing to go on", "", "", "", "", "new-project"},
	}
	for _, c := range cases {
		if got := draftProjectName(c.repoName, c.changeID, c.firstInput, c.title); got != c.want {
			t.Errorf("%s: draftProjectName = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestProvisionalProjectBecomesConfirmedProject(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{Home: home, Access: access.Open(home.DB), BaseURL: "https://t12.example.com", Cloud: stubCloudBackend{}}
	v := viewer{User: access.User{Email: "op@example.com", Operator: true}}

	id := "r-20261129-161653-3f42"
	if _, err := home.Create(id, map[string]any{"title": "Personal time planner", "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(id, record.Event{Type: record.EvInput, Detail: map[string]any{"text": "Build a personal time, priority and budget planner"}}); err != nil {
		t.Fatal(err)
	}

	row := func() requestRow {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.home(rec, httptest.NewRequest(http.MethodGet, "/api/home", nil), v)
		if rec.Code != http.StatusOK {
			t.Fatalf("home = %d %s", rec.Code, rec.Body.String())
		}
		var hp homePage
		if err := json.Unmarshal(rec.Body.Bytes(), &hp); err != nil {
			t.Fatal(err)
		}
		for _, r := range hp.Requests {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("conversation %s is not on the home page: %+v", id, hp.Requests)
		return requestRow{}
	}
	pageDraft := func() string {
		t.Helper()
		return srv.baseOf(reqAccess{ID: id, Caps: access.Caps{Notes: true}}, httptest.NewRequest(http.MethodGet, "/api/c/"+id, nil)).DraftProject
	}

	if r := row(); r.Project != "" || r.DraftProject != "personal-time-priority-budget" {
		t.Fatalf("first message: project %q, draft %q", r.Project, r.DraftProject)
	}
	if got := pageDraft(); got != "personal-time-priority-budget" {
		t.Fatalf("the page's draft = %q, want the same name as the home page", got)
	}

	if _, err := home.Append(id, record.Event{Type: record.EvRepoNameSuggested, Detail: map[string]any{"name": "time-planner"}}); err != nil {
		t.Fatal(err)
	}
	if r := row(); r.DraftProject != "time-planner" {
		t.Fatalf("suggested: draft %q", r.DraftProject)
	}

	form := url.Values{"name": {"my-planner"}}
	req := httptest.NewRequest(http.MethodPost, "/api/c/"+id+"/repo-name", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	srv.setRepoName(rec, req, v)
	if rec.Code != http.StatusOK {
		t.Fatalf("setRepoName = %d %s", rec.Code, rec.Body.String())
	}
	if r := row(); r.Project != "" || r.DraftProject != "my-planner" {
		t.Fatalf("named: project %q, draft %q", r.Project, r.DraftProject)
	}
	if got := pageDraft(); got != "my-planner" {
		t.Fatalf("the page's draft = %q after the person chose a name", got)
	}

	if _, err := home.Append(id, record.Event{Type: record.EvProjectBound, Detail: map[string]any{
		"repo": "/tmp/worker/projects/my-planner", "github": "acme/my-planner", "change": "c-1",
	}}); err != nil {
		t.Fatal(err)
	}
	if r := row(); r.Project != "my-planner" || r.DraftProject != "" {
		t.Fatalf("confirmed: project %q, draft %q; the real project must replace the draft", r.Project, r.DraftProject)
	}
	if got := srv.baseOf(reqAccess{ID: id, Project: "my-planner", Caps: access.Caps{Notes: true}}, httptest.NewRequest(http.MethodGet, "/api/c/"+id, nil)).DraftProject; got != "" {
		t.Fatalf("the page still carries the draft %q once the project exists", got)
	}
}

func TestDraftStaysInSelectedTeamThroughConfirmation(t *testing.T) {
	f := newChatFixture(t, false, func(home record.Home, in CloudAskInput) error {
		return rolecontext.Open(home, in.RequestID, in.Text, rolecontext.Options{Person: in.By, DraftTeam: in.DraftTeam})
	})
	for _, slug := range []string{"also-mine", "the-selected-team"} {
		if _, err := f.srv.Access.CreateTeam(f.v.User, slug, slug, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := connections.Open(f.srv.Home).SaveGitHub(f.v.User.Email, "ada", connections.GitHubToken{AccessToken: "ghu_" + strings.Repeat("b", 20)}); err != nil {
		t.Fatal(err)
	}
	start := func(team string) *httptest.ResponseRecorder {
		return postForm(f.srv.startRequest, "/api/conversations", f.v, url.Values{"text": {"Build a bakery website"}, "team": {team}}, nil)
	}
	if rec := start("unknown-team"); rec.Code != http.StatusForbidden {
		t.Fatalf("starting in a team without access = %d %s", rec.Code, rec.Body)
	}
	rec := start("the-selected-team")
	var started struct{ ID string }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &started) != nil || started.ID == "" {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	home := httptest.NewRecorder()
	f.srv.home(home, httptest.NewRequest(http.MethodGet, "/api/home", nil), f.v)
	var hp homePage
	if home.Code != http.StatusOK || json.Unmarshal(home.Body.Bytes(), &hp) != nil {
		t.Fatalf("home = %d %s", home.Code, home.Body)
	}
	found := false
	for _, row := range hp.Requests {
		if row.ID == started.ID {
			found = row.Project == "" && row.DraftTeam == "the-selected-team"
		}
	}
	if !found {
		t.Fatalf("draft's home row lost its team: %+v", hp.Requests)
	}
	if _, err := f.srv.Access.ClaimProject(f.v.User, "already-taken", "also-mine"); err != nil {
		t.Fatal(err)
	}
	if err := f.srv.confirmRequest(f.v, started.ID, "already-taken", false); err == nil {
		t.Fatal("draft confirmed into another team's project")
	}
	if err := f.srv.confirmRequest(f.v, started.ID, "new-bakery", false); err != nil {
		t.Fatal(err)
	}
	st, err := f.srv.Access.Read()
	if err != nil {
		t.Fatal(err)
	}
	if team, ok := st.TeamOfProject("new-bakery"); !ok || team.Slug != "the-selected-team" {
		t.Fatalf("confirmed project belongs to %+v", team)
	}
	if err := f.srv.Access.DeleteTeam(f.v.User, "the-selected-team"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.accessTo(started.ID, f.v); !errors.Is(err, errNoRequest) {
		t.Fatalf("draft outside an accessible team can still be opened: %v", err)
	}
}
