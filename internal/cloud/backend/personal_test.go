package backend

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

// connectUser makes an account and connects its own GitHub token.
func connectUser(t *testing.T, home record.Home, email, ghToken string) {
	t.Helper()
	if _, err := home.DB.Exec(context.Background(), `INSERT INTO users (email) VALUES ($1) ON CONFLICT DO NOTHING`, email); err != nil {
		t.Fatal(err)
	}
	if ghToken == "" {
		return
	}
	if err := connections.Open(home).SaveGitHub(email, strings.Split(email, "@")[0], connections.GitHubToken{AccessToken: ghToken, RefreshToken: "ghr_x", ExpiresIn: 8 * 3600}); err != nil {
		t.Fatal(err)
	}
}

// makeOperator makes an account an Operator: the one kind of person the factory's own credentials may stand in for.
func makeOperator(t *testing.T, home record.Home, email string) {
	t.Helper()
	if _, err := home.DB.Exec(context.Background(), `INSERT INTO users (email, operator) VALUES ($1, true) ON CONFLICT (email) DO UPDATE SET operator = true`, email); err != nil {
		t.Fatal(err)
	}
}

type seenRequest struct{ auth, path, body string }

func recordingGitHub(t *testing.T) (*httptest.Server, func() []seenRequest) {
	t.Helper()
	var mu sync.Mutex
	var seen []seenRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, seenRequest{auth: r.Header.Get("Authorization"), path: r.URL.Path, body: string(raw)})
		mu.Unlock()
		switch {
		case r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"ada"}`))
		case r.Method == http.MethodPost && (r.URL.Path == "/user/repos" || strings.HasPrefix(r.URL.Path, "/orgs/")):
			var in struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(raw, &in)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"full_name":"ada/` + in.Name + `","name":"` + in.Name + `","default_branch":"main","private":true}`))
		case strings.Contains(r.URL.Path, "/dispatches"):
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []seenRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]seenRequest(nil), seen...)
	}
}

func TestDispatchPassesAReferenceNotSecrets(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	srv, seen := recordingGitHub(t)
	home := recordtest.New(t)
	connectUser(t, home, "ada@x.test", "ghu_ada_secret_token")
	b := &Backend{Client: &ghapi.Client{Token: "FACTORY-TOKEN", BaseURL: srv.URL}, WorkflowRepo: "cone-labs/turbo-12f"}

	if err := b.Dispatch(home, "r-1", "r-1", "run", "shop", "ada/shop", "Ada@X.test", nil); err != nil {
		t.Fatal(err)
	}
	var inputs map[string]string
	for _, r := range seen() {
		if strings.Contains(r.path, "/dispatches") {
			var body struct {
				Inputs map[string]string `json:"inputs"`
			}
			if err := json.Unmarshal([]byte(r.body), &body); err != nil {
				t.Fatal(err)
			}
			inputs = body.Inputs
			if r.auth != "Bearer FACTORY-TOKEN" {
				t.Fatalf("the workflow is dispatched with %q, want the factory's infrastructure token", r.auth)
			}
		}
	}
	ref := inputs["credentials"]
	if !strings.HasPrefix(ref, "rc_") {
		t.Fatalf("credentials input = %q, want a run reference", ref)
	}
	for k, v := range inputs {
		for _, secret := range []string{"ghu_ada_secret_token", "ghr_x", "FACTORY-TOKEN"} {
			if strings.Contains(v, secret) {
				t.Fatalf("workflow input %s carries a secret", k)
			}
		}
	}
	email, ok, err := connections.Open(home).Redeem(ref)
	if err != nil || !ok || email != "ada@x.test" {
		t.Fatalf("the worker resolves %q to %q, %v, %v; want ada@x.test", ref, email, ok, err)
	}
	// The job record and its log lines hold no secret either.
	rec, _, _ := cloudstate.Open(home).LoadJob("r-1")
	raw, _ := json.Marshal(rec)
	if strings.Contains(string(raw), "ghu_ada_secret_token") || strings.Contains(string(raw), ref) {
		t.Fatalf("job record shows a secret or the reference: %s", raw)
	}
}

func TestAnObserverRunsForTheConversationsOwner(t *testing.T) {
	projectenvtest.UseKey(t)
	srv, seen := recordingGitHub(t)
	home := recordtest.New(t)
	connectUser(t, home, "ada@x.test", "ghu_ada")
	if _, err := home.Create("r-obs", map[string]any{"title": "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.DB.Exec(context.Background(), `UPDATE conversations SET created_by = 'ada@x.test' WHERE request_id = 'r-obs'`); err != nil {
		t.Fatal(err)
	}
	b := &Backend{Client: &ghapi.Client{Token: "F", BaseURL: srv.URL}, WorkflowRepo: "cone-labs/turbo-12f"}
	if err := b.Dispatch(home, "r-obs", "r-obs", "ask", "", "", "observer", nil); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range seen() {
		found = found || strings.Contains(r.body, `"credentials":"rc_`)
	}
	if !found {
		t.Fatal("an observer action carried no per-run reference to the conversation's owner")
	}
}

func TestRepositoriesAreCreatedAsThePersonNotTheFactory(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	srv, seen := recordingGitHub(t)
	home := recordtest.New(t)
	connectUser(t, home, "ada@x.test", "ghu_ada_own")
	connectUser(t, home, "bob@x.test", "")
	b := &Backend{Client: &ghapi.Client{Token: "FACTORY", BaseURL: srv.URL}, WorkflowRepo: "cone-labs/turbo-12f", GitHubOwner: "factory-org"}

	res, err := b.InitProject(home, "shop", "web-app", "ada@x.test")
	if err != nil || res.Repository != "ada/shop" {
		t.Fatalf("InitProject = %+v, %v", res, err)
	}
	for _, r := range seen() {
		if r.path == "/user/repos" && r.auth != "Bearer ghu_ada_own" {
			t.Fatalf("the repository was created with %q, want Ada's own token", r.auth)
		}
		if r.path != "" && strings.HasPrefix(r.path, "/orgs/") {
			t.Fatalf("the repository was created in the factory's org: %s", r.path)
		}
	}

	// A person who has not connected GitHub is told so, not served by the factory's token.
	_, err = b.InitProject(home, "other", "web-app", "bob@x.test")
	var nc *connections.NotConnectedError
	if !errors.As(err, &nc) || nc.Kind != connections.GitHub {
		t.Fatalf("InitProject without a connection = %v", err)
	}
	for _, r := range seen() {
		if r.auth == "Bearer FACTORY" && r.path == "/user/repos" {
			t.Fatal("the factory's token created a repository for a person with no connection")
		}
	}

	// With the Operator's opt-in the factory's token serves an Operator with no connection, never a regular user.
	t.Setenv(connections.SharedEnv, "1")
	if _, err := b.InitProject(home, "third", "web-app", "bob@x.test"); err == nil {
		t.Fatal("the factory's shared token created a repository for a regular user")
	}
	makeOperator(t, home, "bob@x.test")
	if _, err := b.InitProject(home, "third", "web-app", "bob@x.test"); err != nil {
		t.Fatalf("shared fallback for an Operator: %v", err)
	}
}

func TestATurnRunsOnThePersonsOwnClaudeKeyOrTheWorker(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	t.Setenv("ANTHROPIC_API_KEY", "FACTORY-ANTHROPIC")
	t.Setenv("GEMINI_API_KEY", "FACTORY-GEMINI")
	home := recordtest.New(t)
	connectUser(t, home, "ada@x.test", "")
	connectUser(t, home, "bob@x.test", "")
	if err := connections.Open(home).Save("ada@x.test", connections.Omp, map[string]string{connections.FieldAnthropicKey: "sk-ant-ada-own-key-123456"}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	b := &Backend{WorkflowRepo: "cone-labs/turbo-12f"}
	claude := &project.RoleModel{Harness: "claude", Model: "claude-sonnet-4-5"}

	cfg, worker := b.askRoute(home, "ada@x.test", claude)
	if worker || cfg.APIKey != "sk-ant-ada-own-key-123456" {
		t.Fatalf("Ada's turn: worker=%v key=%q, want direct on her own key", worker, cfg.APIKey)
	}
	if _, worker := b.askRoute(home, "bob@x.test", claude); !worker {
		t.Fatal("a person without a Claude key must run on the worker with their own sign-ins, not on the factory's key")
	}
	if _, worker := b.askRoute(home, "ada@x.test", &project.RoleModel{Harness: "agy"}); !worker {
		t.Fatal("agy runs on the worker")
	}
	t.Setenv(connections.SharedEnv, "1")
	if cfg, _ := b.askRoute(home, "bob@x.test", claude); cfg.APIKey != "FACTORY-ANTHROPIC" {
		t.Fatalf("shared fallback key = %q", cfg.APIKey)
	}
}

func TestExpiredGitHubSignInAsksForANewOne(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	srv, _ := recordingGitHub(t)
	home := recordtest.New(t)
	connectUser(t, home, "ada@x.test", "")
	now := time.Now()
	st := connections.Open(home).WithClock(func() time.Time { return now.Add(-10 * time.Hour) })
	if err := st.SaveGitHub("ada@x.test", "ada", connections.GitHubToken{AccessToken: "ghu_old", RefreshToken: "", ExpiresIn: 8 * 3600}); err != nil {
		t.Fatal(err)
	}
	b := &Backend{Client: &ghapi.Client{Token: "F", BaseURL: srv.URL}}
	_, err := b.userClient(context.Background(), home, "ada@x.test")
	if err == nil || !strings.Contains(err.Error(), "sign in with GitHub again") {
		t.Fatalf("userClient = %v", err)
	}
}
