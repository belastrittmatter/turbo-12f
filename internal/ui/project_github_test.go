package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// A project on a person's own GitHub account is invisible to the factory's login (GitHub answers 404), which left its
// board empty and its CI page without runs. Both read the repository with the GitHub connection of the person who
// connected the project, then with the viewer's own, and only then with the factory's login.
func TestAProjectsBoardAndCIReadGitHubWithTheProjectsConnectionBeforeTheFactorysLogin(t *testing.T) {
	projectenvtest.UseKey(t)
	var sawToken string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawToken = r.Header.Get("Authorization")
		if r.URL.Path != "/repos/ada/planner/actions/runs" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"workflow_runs":[{"id":7,"name":"CI","display_title":"Add inbox","status":"completed","conclusion":"success",` +
			`"html_url":"https://github.com/ada/planner/actions/runs/7","head_branch":"staging","head_sha":"abc123","run_number":3,"actor":{"login":"ada"}}]}`))
	}))
	defer api.Close()

	f := newAccountFixture(t)
	f.srv.GitHub = &GitHubOAuth{ClientID: "id", ClientSecret: "secret", APIURL: api.URL}
	f.addUser(t, "ada@example.com")
	f.addUser(t, "bob@example.com")
	if err := f.srv.Home.RegisterProject(record.ConnectedProject{Name: "planner", Repository: "ada/planner", ConnectedBy: "ada@example.com"}); err != nil {
		t.Fatal(err)
	}
	factory := &board.HTTPGitHub{BaseURL: api.URL, Token: func(context.Context) (string, error) { return "factory", nil }}
	svc := board.NewService(f.srv.Home.DB, factory)
	token := func(project, who string) string {
		t.Helper()
		tok, err := f.srv.boardWithGitHub(svc, project, who).GitHub.(*board.HTTPGitHub).Token(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}

	if got := token("planner", "bob@example.com"); got != "factory" {
		t.Fatalf("with no one's GitHub connected, the board reads with the factory's login, got %q", got)
	}
	if err := connections.Open(f.srv.Home).SaveGitHub("bob@example.com", "bob", connections.GitHubToken{AccessToken: "ghu_bob"}); err != nil {
		t.Fatal(err)
	}
	if got := token("planner", "bob@example.com"); got != "ghu_bob" {
		t.Fatalf("the viewer's own connection comes before the factory's login, got %q", got)
	}
	if err := connections.Open(f.srv.Home).SaveGitHub("ada@example.com", "ada", connections.GitHubToken{AccessToken: "ghu_ada"}); err != nil {
		t.Fatal(err)
	}
	if got := token("planner", "bob@example.com"); got != "ghu_ada" {
		t.Fatalf("the connection of the person who connected the project comes first, got %q", got)
	}

	runs, err := f.srv.listWorkflowRuns(context.Background(), "planner", "bob@example.com", "ada/planner", 20)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(sawToken, "ghu_ada") || len(runs) != 1 || runs[0].Title != "Add inbox" || runs[0].Branch != "staging" || runs[0].RunNumber != 3 {
		t.Fatalf("CI reads the runs through the API with the project's connection (auth %q): %+v", sawToken, runs)
	}
}
