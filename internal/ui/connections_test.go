package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
)

func viewerOf(f accountFixture, t *testing.T, email string) viewer {
	t.Helper()
	return viewer{User: f.user(t, email)}
}

func (f accountFixture) addUser(t *testing.T, email string) {
	t.Helper()
	if _, err := f.srv.Home.DB.Exec(context.Background(), `INSERT INTO users (email) VALUES ($1)`, email); err != nil {
		t.Fatal(err)
	}
}

func connectionsOf(t *testing.T, f accountFixture, v viewer) (connectionsPage, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	f.srv.connectionsPage(rec, httptest.NewRequest(http.MethodGet, "/api/connections", nil), v)
	var page connectionsPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("not JSON: %s", rec.Body.String())
	}
	return page, rec.Body.String()
}

func connected(p connectionsPage, kind string) bool {
	for _, c := range p.Connections {
		if c.Kind == kind {
			return c.Connected
		}
	}
	return false
}

func TestEachPersonConnectsTheirOwnAndNothingIsShownBack(t *testing.T) {
	projectenvtest.UseKey(t)
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	ada, op := viewerOf(f, t, "ada@example.com"), viewerOf(f, t, "op@example.com")

	const claudeKey = "sk-ant-ada-private-key-0123456789"
	agyFile := `{"access_token":"agy-secret-in-file"}`
	for _, tc := range []struct {
		kind string
		form url.Values
	}{
		{"claude", url.Values{"apiKey": {claudeKey}}},
		{"agy", url.Values{"token": {base64.StdEncoding.EncodeToString([]byte(agyFile))}}},
		{"omp", url.Values{"authJson": {`{"anthropic":{"key":"omp-secret"}}`}}},
	} {
		rec := postForm(f.srv.connectionSave, "/api/connections/"+tc.kind, ada, tc.form, map[string]string{"kind": tc.kind})
		if rec.Code != http.StatusOK {
			t.Fatalf("save %s: %d %s", tc.kind, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), claudeKey) {
			t.Fatalf("the save response echoes the credential: %s", rec.Body.String())
		}
	}

	page, raw := connectionsOf(t, f, ada)
	if !connected(page, "claude") || !connected(page, "agy") || !connected(page, "omp") || connected(page, "github") {
		t.Fatalf("Ada's page = %s", raw)
	}
	for _, secret := range []string{claudeKey, "agy-secret", "omp-secret"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("the connections page shows a credential: %s", raw)
		}
	}
	// The operator is another person: nothing of Ada's is theirs.
	if opPage, _ := connectionsOf(t, f, op); connected(opPage, "claude") || connected(opPage, "agy") || connected(opPage, "omp") {
		t.Fatal("a person sees another person's connections as their own")
	}
	creds, err := connections.Open(f.srv.Home).Load("ada@example.com")
	if err != nil || creds.Get(connections.Agy, connections.FieldOAuthToken) != agyFile {
		t.Fatalf("the base64 agy token was not stored as the file: %v %v", creds, err)
	}

	if rec := postForm(f.srv.connectionSave, "/api/connections/claude", ada, url.Values{"apiKey": {"short"}}, map[string]string{"kind": "claude"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("a short key = %d", rec.Code)
	}
	if rec := postForm(f.srv.connectionSave, "/api/connections/github", ada, url.Values{"apiKey": {claudeKey}}, map[string]string{"kind": "github"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("GitHub is connected by signing in, not pasted: %d", rec.Code)
	}
	if rec := postForm(f.srv.connectionRemove, "/api/connections/claude/remove", ada, nil, map[string]string{"kind": "claude"}); rec.Code != http.StatusOK {
		t.Fatalf("remove = %d", rec.Code)
	}
	if page, _ := connectionsOf(t, f, ada); connected(page, "claude") {
		t.Fatal("a removed connection stays")
	}
}

func TestSavingNeedsTheSealingKey(t *testing.T) {
	f := newAccountFixture(t)
	t.Setenv(projectenvKey, "")
	ada := viewerOf(f, t, "op@example.com")
	rec := postForm(f.srv.connectionSave, "/api/connections/claude", ada, url.Values{"apiKey": {"sk-ant-0123456789012345678"}}, map[string]string{"kind": "claude"})
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(errorOf(t, rec), "T12_PROJECT_ENV_KEY") {
		t.Fatalf("no key: %d %s", rec.Code, rec.Body.String())
	}
	if page, _ := connectionsOf(t, f, ada); page.Sealing {
		t.Fatal("the page claims it can seal without a key")
	}
}

const projectenvKey = "T12_PROJECT_ENV_KEY"

func TestGitHubSignInStoresTheUsersOwnToken(t *testing.T) {
	projectenvtest.UseKey(t)
	f := newGitHubFixture(t)
	f.gh.id, f.gh.login = 100, "octo"
	op := f.signInOp(t)
	state, c := f.begin(t, true, op)
	rec := f.callback(t, goodCallback(state), c, op)
	wantRedirect(t, rec, "/settings?tab=security&github=linked")

	creds, err := connections.Open(f.srv.Home).Load(f.op.Email)
	if err != nil || creds.Get(connections.GitHub, connections.FieldAccessToken) != "gho_secret" {
		t.Fatalf("the sign-in token is not the person's GitHub connection: %v %v", creds, err)
	}
	list, _ := connections.Open(f.srv.Home).List(f.op.Email)
	if list[0].Label != "octo" || !list[0].Connected {
		t.Fatalf("status = %+v", list[0])
	}
	if strings.Contains(f.logs.String(), "gho_secret") || strings.Contains(rec.Body.String(), "gho_secret") || strings.Contains(rec.Header().Get("Location"), "gho_secret") {
		t.Fatal("the GitHub token reached a log or a response")
	}
}

func TestALocalJobStartsWithTheRequestingPersonsCredentials(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	store := connections.Open(f.srv.Home)
	if err := store.SaveGitHub("ada@example.com", "ada", connections.GitHubToken{AccessToken: "ghu_ada_local_token"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("ada@example.com", connections.Agy, map[string]string{connections.FieldOAuthToken: "ada-agy-file"}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	factoryEnv := []string{"PATH=/bin", "T12_HARNESS=agy", "GITHUB_TOKEN=OWNER-GH", "GH_TOKEN=OWNER-GH", "ANTHROPIC_API_KEY=OWNER-ANT"}

	env, release, err := f.srv.personalEnv(actionSlot("r-1").as("ada@example.com"), "ask", factoryEnv)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "OWNER-") || !strings.Contains(joined, "GITHUB_TOKEN=ghu_ada_local_token") {
		t.Fatalf("job env = %s", joined)
	}
	dir := envValue(env, connections.HomeEnv)
	if b, _ := os.ReadFile(filepath.Join(dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")); string(b) != "ada-agy-file" {
		t.Fatalf("agy token file = %q", b)
	}
	release()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the credential home outlived the job")
	}

	// The operator never connected agy: their job does not borrow Ada's or the host's.
	_, _, err = f.srv.personalEnv(actionSlot("r-2").as("op@example.com"), "ask", factoryEnv)
	var nc *connections.NotConnectedError
	if !errors.As(err, &nc) || nc.Kind != connections.Agy {
		t.Fatalf("an unconnected person's job = %v", err)
	}
	// A preview needs no agent.
	if _, release, err := f.srv.personalEnv(localSlot("preview").as("op@example.com"), "preview", factoryEnv); err != nil {
		t.Fatalf("preview: %v", err)
	} else {
		release()
	}
	// An action with nobody to run for is refused, not run on the host's credentials.
	if _, _, err := f.srv.personalEnv(actionSlot("r-3"), "ask", factoryEnv); err == nil {
		t.Fatal("a job with no person ran")
	}
	t.Setenv(connections.SharedEnv, "1")
	env, release, err = f.srv.personalEnv(actionSlot("r-4").as("op@example.com"), "ask", factoryEnv)
	if err != nil || !strings.Contains(strings.Join(env, "\n"), "GITHUB_TOKEN=OWNER-GH") {
		t.Fatalf("shared fallback: %v\n%v", err, env)
	}
	release()
}
