package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func ownersServer(t *testing.T) (*Server, string) {
	t.Helper()
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := "r-20261130-101500-ab12"
	if _, err := home.Create(id, map[string]any{"title": "Planning", "opened_by": "person:ada@example.com"}); err != nil {
		t.Fatal(err)
	}
	return &Server{Home: home, Access: access.Open(home.DB), BaseURL: "https://t12.example.com", Cloud: stubCloudBackend{}}, id
}

func chooseRepo(t *testing.T, srv *Server, v viewer, id string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/c/"+id+"/repo-name", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	srv.setRepoName(rec, req, v)
	return rec
}

// The draft card offers the person's own GitHub login, never the factory-wide T12_GITHUB_OWNER.
func TestDefaultRepoOwnerIsThePersonsLoginNotTheFactorysOwner(t *testing.T) {
	t.Setenv("T12_GITHUB_OWNER", "cone-labs")
	t.Setenv(connections.SharedEnv, "")
	srv, _ := ownersServer(t)
	ada := viewer{User: access.User{Email: "ada@example.com", GitHubLogin: "huyhuyhuy8s"}}
	if got := srv.defaultRepoOwner(ada); got != "huyhuyhuy8s" {
		t.Fatalf("defaultRepoOwner = %q, want the person's own login", got)
	}
	if got := srv.defaultRepoOwner(viewer{User: access.User{Email: "bob@example.com"}}); got != "" {
		t.Fatalf("a person with no GitHub login got owner %q, want none (not the factory's)", got)
	}

	// Only an Operator on shared credentials, with no GitHub of their own, falls back to the factory's owner.
	if _, err := srv.Home.DB.Exec(t.Context(), `INSERT INTO users (email, operator) VALUES ('op@example.com', true), ('reg@example.com', false)`); err != nil {
		t.Fatal(err)
	}
	op, reg := viewer{User: access.User{Email: "op@example.com", Operator: true}}, viewer{User: access.User{Email: "reg@example.com"}}
	if got := srv.defaultRepoOwner(op); got != "" {
		t.Fatalf("shared credentials off: Operator owner = %q, want none", got)
	}
	t.Setenv(connections.SharedEnv, "1")
	if got := srv.defaultRepoOwner(op); got != "cone-labs" {
		t.Fatalf("Operator on shared credentials: owner = %q, want the T12_GITHUB_OWNER fallback", got)
	}
	if got := srv.defaultRepoOwner(reg); got != "" {
		t.Fatalf("a regular user got the factory's owner %q", got)
	}
}

func TestConversationPageCarriesThePersonsLoginAndTheirChoice(t *testing.T) {
	t.Setenv("T12_GITHUB_OWNER", "cone-labs")
	t.Setenv(connections.SharedEnv, "")
	srv, id := ownersServer(t)
	ada := viewer{User: access.User{Email: "ada@example.com", Operator: true, GitHubLogin: "huyhuyhuy8s"}}
	if _, err := srv.Home.Append(id, record.Event{Type: record.EvInput, Detail: map[string]any{"text": "In the video '22 kỹ năng…' … planning…"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Home.Append(id, record.Event{Type: record.EvRepoNameSuggested, Detail: map[string]any{"name": record.FallbackRepoName}}); err != nil {
		t.Fatal(err)
	}
	page := func() conversationPage {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/r/"+id+"/conversation", nil)
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		srv.conversationPage(rec, req, ada)
		if rec.Code != http.StatusOK {
			t.Fatalf("conversation = %d %s", rec.Code, rec.Body.String())
		}
		var p conversationPage
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := page()
	if p.GitHubOwner != "huyhuyhuy8s" {
		t.Fatalf("githubOwner = %q, want the person's own login", p.GitHubOwner)
	}
	if p.SuggestedRepoName != "video-22-ky-nang" {
		t.Fatalf("suggestedRepoName = %q, want a slug of the first message, not new-project", p.SuggestedRepoName)
	}

	if rec := chooseRepo(t, srv, ada, id, url.Values{"name": {"planner"}, "owner": {"acme-org"}}); rec.Code != http.StatusOK {
		t.Fatalf("choose org = %d %s", rec.Code, rec.Body.String())
	}
	if p := page(); p.GitHubOwner != "acme-org" || p.SuggestedRepoName != "planner" || !p.RepoConfirmed {
		t.Fatalf("after choosing: owner %q name %q confirmed %v", p.GitHubOwner, p.SuggestedRepoName, p.RepoConfirmed)
	}
}

func TestRepoNameOnlyAcceptsTheirOwnAccountOrTheirOrganisations(t *testing.T) {
	t.Setenv("T12_GITHUB_OWNER", "cone-labs")
	t.Setenv(connections.SharedEnv, "")
	srv, id := ownersServer(t)
	ada := viewer{User: access.User{Email: "ada@example.com", Operator: true, GitHubLogin: "ada-gh"}}

	for owner, want := range map[string]int{
		"ada-gh":    http.StatusOK,
		"acme-org":  http.StatusOK,
		"cone-labs": http.StatusBadRequest,
		"":          http.StatusOK,
	} {
		rec := chooseRepo(t, srv, ada, id, url.Values{"name": {"planner"}, "owner": {owner}})
		if rec.Code != want {
			t.Errorf("owner %q = %d %s, want %d", owner, rec.Code, rec.Body.String(), want)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/github/owners", nil)
	rec := httptest.NewRecorder()
	srv.githubOwners(rec, req, ada)
	var got githubOwnersResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Login != "ada-gh" || !slices.Equal(got.Orgs, []string{"acme-org"}) {
		t.Fatalf("owners = %d %s, want the person's login and org choices", rec.Code, rec.Body.String())
	}
}
