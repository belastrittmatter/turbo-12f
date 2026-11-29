package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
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

// A conversation that starts a new project is listed under a temporary project name from its first message; the
// name follows what the person confirms, and once the repository exists the conversation belongs to the real
// project and the draft is gone.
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
		return srv.baseOf(reqAccess{ID: id, Editor: true}, httptest.NewRequest(http.MethodGet, "/api/c/"+id, nil)).DraftProject
	}

	// First message: no project yet, so the conversation shows under a temporary name made from the request.
	if r := row(); r.Project != "" || r.DraftProject != "personal-time-priority-budget" {
		t.Fatalf("first message: project %q, draft %q", r.Project, r.DraftProject)
	}
	if got := pageDraft(); got != "personal-time-priority-budget" {
		t.Fatalf("the page's draft = %q, want the same name as the home page", got)
	}

	// The factory suggested a name when the conversation began; it replaces the slug of the request.
	if _, err := home.Append(id, record.Event{Type: record.EvRepoNameSuggested, Detail: map[string]any{"name": "time-planner"}}); err != nil {
		t.Fatal(err)
	}
	if r := row(); r.DraftProject != "time-planner" {
		t.Fatalf("suggested: draft %q", r.DraftProject)
	}

	// The person chooses a name: the draft takes it.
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

	// Confirm: the repository exists and the conversation is bound to it. The real project replaces the draft.
	if _, err := home.Append(id, record.Event{Type: record.EvProjectBound, Detail: map[string]any{
		"repo": "/tmp/worker/projects/my-planner", "github": "acme/my-planner", "change": "c-1",
	}}); err != nil {
		t.Fatal(err)
	}
	if r := row(); r.Project != "my-planner" || r.DraftProject != "" {
		t.Fatalf("confirmed: project %q, draft %q; the real project must replace the draft", r.Project, r.DraftProject)
	}
	if got := srv.baseOf(reqAccess{ID: id, Project: "my-planner", Editor: true}, httptest.NewRequest(http.MethodGet, "/api/c/"+id, nil)).DraftProject; got != "" {
		t.Fatalf("the page still carries the draft %q once the project exists", got)
	}
}
