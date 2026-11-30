package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
)

// Repositories are listed, read and connected with the person's own GitHub: the Operator's login (the factory's
// own) never shows one person another's repositories.
func TestBrowsingAndConnectingRepositoriesUsesThePersonsOwnGitHub(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	var sawToken string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawToken = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/user/repos"):
			_, _ = w.Write([]byte(`[{"full_name":"ada/notes","name":"notes","owner":{"login":"ada"},"default_branch":"main","html_url":"https://github.com/ada/notes","private":true,"permissions":{"push":true}}]`))
		case r.URL.Path == "/repos/ada/notes":
			_, _ = w.Write([]byte(`{"full_name":"ada/notes","name":"notes","owner":{"login":"ada"},"default_branch":"main","html_url":"https://github.com/ada/notes","permissions":{"push":true}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	f := newAccountFixture(t)
	f.srv.GitHub = &GitHubOAuth{ClientID: "id", ClientSecret: "secret", APIURL: api.URL}
	factoryHits := 0
	f.srv.ListGitHubRepos = func(string, int) ([]ghrepo.Repo, error) {
		factoryHits++
		return []ghrepo.Repo{{FullName: "owner/secret-repo", Owner: "owner", Name: "secret-repo"}}, nil
	}
	f.addUser(t, "ada@example.com")
	ada, op := viewerOf(f, t, "ada@example.com"), viewerOf(f, t, "op@example.com")

	get := func(v viewer) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.srv.githubRepos(rec, httptest.NewRequest(http.MethodGet, "/api/github/repos", nil), v)
		return rec
	}
	rec := get(ada)
	if rec.Code != http.StatusConflict || !strings.Contains(errorOf(t, rec), "Connect GitHub") || factoryHits != 0 {
		t.Fatalf("a person with no GitHub connection: %d %s (factory hits %d)", rec.Code, rec.Body.String(), factoryHits)
	}
	if rec := postForm(f.srv.createProject, "/api/projects", ada, url.Values{"repo": {"ada/notes"}}, nil); rec.Code != http.StatusConflict {
		t.Fatalf("connecting a repo with no GitHub connection: %d %s", rec.Code, rec.Body.String())
	}

	if err := connections.Open(f.srv.Home).SaveGitHub("ada@example.com", "ada", connections.GitHubToken{AccessToken: "ghu_ada"}); err != nil {
		t.Fatal(err)
	}
	rec = get(ada)
	var page struct {
		Authenticated bool `json:"authenticated"`
		Repos         []struct {
			Repo struct {
				FullName string `json:"fullName"`
			}
		} `json:"repos"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil || !strings.Contains(rec.Body.String(), "ada/notes") || strings.Contains(rec.Body.String(), "secret-repo") {
		t.Fatalf("a connected person's repositories: %d %s", rec.Code, rec.Body.String())
	}
	if sawToken != "Bearer ghu_ada" || factoryHits != 0 {
		t.Fatalf("GitHub was asked with %q; the factory's own login was used %d times", sawToken, factoryHits)
	}

	// An Operator without a connection of their own reads with the factory's login only while the Operator allows
	// shared credentials.
	if rec := get(op); rec.Code != http.StatusConflict {
		t.Fatalf("operator without shared credentials: %d %s", rec.Code, rec.Body.String())
	}
	t.Setenv(connections.SharedEnv, "1")
	if rec := get(op); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "secret-repo") || factoryHits != 1 {
		t.Fatalf("operator fallback: %d %s", rec.Code, rec.Body.String())
	}
}
