package backend

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

// ownersGitHub is a GitHub where Ada's token belongs to @ada, who has the app installed on acme-org, and Bob's to
// @bob, whose token cannot list installations but who belongs to bob-club. It records where repositories are created.
func ownersGitHub(t *testing.T) (*httptest.Server, func() []seenRequest) {
	t.Helper()
	var mu sync.Mutex
	var created []seenRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		auth := r.Header.Get("Authorization")
		switch {
		case r.URL.Path == "/user":
			login := map[string]string{"Bearer ghu_ada_own": "ada", "Bearer ghu_bob_own": "bob", "Bearer ghu_dee_own": "dee", "Bearer FACTORY": "factory-bot"}[auth]
			_, _ = w.Write([]byte(`{"login":"` + login + `"}`))
		case r.URL.Path == "/user/installations" && auth == "Bearer ghu_ada_own":
			_, _ = w.Write([]byte(`{"installations":[{"app_slug":"turbo-12f","repository_selection":"all","account":{"login":"ada","type":"User"}},{"app_slug":"turbo-12f","repository_selection":"all","account":{"login":"acme-org","type":"Organization"}},{"app_slug":"turbo-12f","repository_selection":"selected","account":{"login":"picky-org","type":"Organization"}}]}`))
		case r.URL.Path == "/user/installations" && auth == "Bearer ghu_dee_own":
			_, _ = w.Write([]byte(`{"installations":[{"app_slug":"turbo-12f","repository_selection":"all","account":{"login":"acme-org","type":"Organization"}}]}`))
		case r.URL.Path == "/user/installations":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/user/orgs":
			_, _ = w.Write([]byte(`[{"login":"bob-club"}]`))
		case r.Method == http.MethodPost && (r.URL.Path == "/user/repos" || strings.HasPrefix(r.URL.Path, "/orgs/")):
			mu.Lock()
			created = append(created, seenRequest{auth: auth, path: r.URL.Path, body: string(raw)})
			mu.Unlock()
			var in struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(raw, &in)
			owner := "ada"
			if org, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/orgs/"), "/repos"); ok && strings.HasPrefix(r.URL.Path, "/orgs/") {
				owner = org
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"full_name":"` + owner + `/` + in.Name + `","name":"` + in.Name + `","default_branch":"main","private":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []seenRequest {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(created)
	}
}

func TestRepoOwnersAreThePersonsOwnLoginAndOrganisationsNeverTheFactorysOrg(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	srv, _ := ownersGitHub(t)
	home := recordtest.New(t)
	connectUser(t, home, "ada@x.test", "ghu_ada_own")
	connectUser(t, home, "bob@x.test", "ghu_bob_own")
	b := &Backend{Client: &ghapi.Client{Token: "FACTORY", BaseURL: srv.URL}, GitHubOwner: "factory-org"}

	ada, err := b.RepoOwners(context.Background(), home, "ada@x.test")
	if err != nil || ada.Login != "ada" || !ada.LoginReady || !slices.Equal(ada.Orgs, []string{"acme-org"}) {
		t.Fatalf("Ada's owners = %+v, %v; want her login and the org the app is installed on for all repositories", ada, err)
	}
	bob, err := b.RepoOwners(context.Background(), home, "bob@x.test")
	if err != nil || bob.Login != "bob" || !bob.LoginReady || !slices.Equal(bob.Orgs, []string{"bob-club"}) {
		t.Fatalf("Bob's owners = %+v, %v; want his login and the orgs he belongs to", bob, err)
	}
	// Dee signed in with the App but installed it only on an organisation: GitHub would refuse a repository in her
	// own account, so she is told so and given the App's install page.
	connectUser(t, home, "dee@x.test", "ghu_dee_own")
	dee, err := b.RepoOwners(context.Background(), home, "dee@x.test")
	if err != nil || dee.Login != "dee" || dee.LoginReady || dee.InstallURL != "https://github.com/apps/turbo-12f/installations/new" {
		t.Fatalf("Dee's owners = %+v, %v; want her login not ready, with the install page", dee, err)
	}

	// A person without a connection is told to connect; the factory's owner is not offered to them.
	connectUser(t, home, "cy@x.test", "")
	var nc *connections.NotConnectedError
	if _, err := b.RepoOwners(context.Background(), home, "cy@x.test"); !errors.As(err, &nc) {
		t.Fatalf("a person with no GitHub = %v, want a not-connected error", err)
	}

	// Only an Operator on shared credentials gets the factory's owner, as the fallback.
	makeOperator(t, home, "op@x.test")
	if _, err := b.RepoOwners(context.Background(), home, "op@x.test"); !errors.As(err, &nc) {
		t.Fatalf("an Operator with shared credentials off = %v, want a not-connected error", err)
	}
	t.Setenv(connections.SharedEnv, "1")
	op, err := b.RepoOwners(context.Background(), home, "op@x.test")
	if err != nil || op.Login != "factory-org" || len(op.Orgs) != 0 {
		t.Fatalf("an Operator on shared credentials = %+v, %v; want the factory's owner as fallback", op, err)
	}
}

func TestANewProjectsRepositoryGoesWhereThePersonChose(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	srv, created := ownersGitHub(t)
	home := recordtest.New(t)
	connectUser(t, home, "ada@x.test", "ghu_ada_own")
	b := &Backend{Client: &ghapi.Client{Token: "FACTORY", BaseURL: srv.URL}, GitHubOwner: "factory-org"}

	choose := func(req, owner string) {
		t.Helper()
		if _, err := home.Create(req, map[string]any{"title": "Shop", "opened_by": "person:ada@x.test"}); err != nil {
			t.Fatal(err)
		}
		detail := map[string]any{"name": "shop-" + req}
		if owner != "" {
			detail["owner"] = owner
		}
		if _, err := home.Append(req, record.Event{Type: record.EvRepoNameConfirmed, Detail: detail}); err != nil {
			t.Fatal(err)
		}
	}
	// SyncBoardPlan creates the repository first and fails later, on the fake GitHub's missing issue endpoints.
	syncPlan := func(req string) error {
		_, _, err := b.SyncBoardPlan(context.Background(), home, req, "shop-"+req, "", "ada@x.test")
		return err
	}

	choose("r-own", "")
	_ = syncPlan("r-own")
	choose("r-self", "Ada")
	_ = syncPlan("r-self")
	choose("r-org", "acme-org")
	_ = syncPlan("r-org")
	want := []string{"/user/repos", "/user/repos", "/orgs/acme-org/repos"}
	var got []string
	for _, r := range created() {
		got = append(got, r.path)
		if r.auth != "Bearer ghu_ada_own" {
			t.Fatalf("a repository was created with %q, want Ada's own token", r.auth)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("repositories were created at %v, want %v (her own account by default, the org she chose)", got, want)
	}

	// An account she does not belong to is refused, and nothing is created.
	choose("r-other", "cone-labs")
	if err := syncPlan("r-other"); !errors.Is(err, devops.ErrBadInput) {
		t.Fatalf("an organisation she is not in = %v, want a bad-input error", err)
	}
	if len(created()) != len(want) {
		t.Fatalf("a repository was created in an organisation the person is not in: %v", created())
	}
}
