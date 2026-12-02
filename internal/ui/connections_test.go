package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/credhome"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
)

func viewerOf(f accountFixture, t *testing.T, email string) viewer {
	t.Helper()
	return viewer{User: f.user(t, email)}
}

func (f accountFixture) addUser(t *testing.T, email string) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.srv.Home.DB.Exec(ctx, `INSERT INTO users (email) VALUES ($1)`, email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.srv.Home.DB.Exec(ctx, `UPDATE access_head SET rev = rev + 1`); err != nil {
		t.Fatal(err)
	}
	f.acc.Invalidate()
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
	agyB64 := base64.StdEncoding.EncodeToString([]byte(agyFile))
	for _, tc := range []struct {
		kind string
		form url.Values
	}{
		{"omp", url.Values{"anthropicKey": {claudeKey}}},
		{"agy", url.Values{"token": {agyB64}}},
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
	if !connected(page, "agy") || !connected(page, "omp") || connected(page, "github") {
		t.Fatalf("Ada's page = %s", raw)
	}
	for _, secret := range []string{claudeKey, "agy-secret", "omp-secret"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("the connections page shows a credential: %s", raw)
		}
	}
	if opPage, _ := connectionsOf(t, f, op); connected(opPage, "agy") || connected(opPage, "omp") {
		t.Fatal("a person sees another person's connections as their own")
	}
	creds, err := connections.Open(f.srv.Home).Load("ada@example.com")
	if err != nil || creds.Get(connections.Agy, connections.FieldOAuthToken) != agyB64 {
		t.Fatalf("the base64 agy token was not stored as the file: %v %v", creds, err)
	}

	if rec := postForm(f.srv.connectionSave, "/api/connections/omp", ada, url.Values{"openaiKey": {"short"}}, map[string]string{"kind": "omp"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("a short key = %d", rec.Code)
	}
	if rec := postForm(f.srv.connectionSave, "/api/connections/github", ada, url.Values{"apiKey": {claudeKey}}, map[string]string{"kind": "github"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("GitHub is connected by signing in, not pasted: %d", rec.Code)
	}
	if rec := postForm(f.srv.connectionSave, "/api/connections/claude", ada, url.Values{"apiKey": {claudeKey}}, map[string]string{"kind": "claude"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("there is no Claude connection any more: %d", rec.Code)
	}
	if rec := postForm(f.srv.connectionSave, "/api/connections/omp", ada, url.Values{"openaiKey": {"sk-openai-ada-0123456789"}}, map[string]string{"kind": "omp"}); rec.Code != http.StatusOK {
		t.Fatalf("add OpenAI key: %d %s", rec.Code, rec.Body.String())
	}
	page, _ = connectionsOf(t, f, ada)
	var ompParts []string
	for _, c := range page.Connections {
		if c.Kind == "omp" {
			for _, p := range c.Provides {
				ompParts = append(ompParts, p.Field)
			}
		}
	}
	if strings.Join(ompParts, ",") != "anthropic_api_key,openai_api_key,auth_json" {
		t.Fatalf("omp holds %v", ompParts)
	}
	if rec := postForm(f.srv.connectionRemove, "/api/connections/omp/remove", ada, url.Values{"part": {"openai_api_key"}}, map[string]string{"kind": "omp"}); rec.Code != http.StatusOK {
		t.Fatalf("remove part = %d", rec.Code)
	}
	if rec := postForm(f.srv.connectionRemove, "/api/connections/agy/remove", ada, nil, map[string]string{"kind": "agy"}); rec.Code != http.StatusOK {
		t.Fatalf("remove = %d", rec.Code)
	}
	if page, _ := connectionsOf(t, f, ada); connected(page, "agy") {
		t.Fatal("a removed connection stays")
	}
}

func TestSavingNeedsTheSealingKey(t *testing.T) {
	f := newAccountFixture(t)
	t.Setenv(projectenvKey, "")
	ada := viewerOf(f, t, "op@example.com")
	rec := postForm(f.srv.connectionSave, "/api/connections/omp", ada, url.Values{"anthropicKey": {"sk-ant-0123456789012345678"}}, map[string]string{"kind": "omp"})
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
	if err := store.Save("ada@example.com", connections.Agy, map[string]string{connections.FieldOAuthToken: base64.StdEncoding.EncodeToString([]byte("ada-agy-file"))}, "", time.Time{}); err != nil {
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
	dir := envValue(env, credhome.Env)
	if b, _ := os.ReadFile(filepath.Join(dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")); string(b) != "ada-agy-file" {
		t.Fatalf("agy token file = %q", b)
	}
	release()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the credential home outlived the job")
	}

	_, _, err = f.srv.personalEnv(actionSlot("r-2").as("op@example.com"), "ask", factoryEnv)
	if err == nil || err.Error() != reasonNoAI {
		t.Fatalf("an unconnected person's job = %v", err)
	}
	if _, release, err := f.srv.personalEnv(localSlot("preview").as("op@example.com"), "preview", factoryEnv); err != nil {
		t.Fatalf("preview: %v", err)
	} else {
		release()
	}
	if _, _, err := f.srv.personalEnv(actionSlot("r-3"), "ask", factoryEnv); err == nil {
		t.Fatal("a job with no person ran")
	}
	t.Setenv(connections.SharedEnv, "1")
	if _, _, err = f.srv.personalEnv(actionSlot("r-4").as("op@example.com"), "ask", factoryEnv); err == nil || err.Error() != reasonNoAI {
		t.Fatalf("shared credentials let an Operator without agy or omp start an agent: %v", err)
	}
	env, release, err = f.srv.personalEnv(localSlot("preview").as("op@example.com"), "preview", factoryEnv)
	if err != nil || !strings.Contains(strings.Join(env, "\n"), "GITHUB_TOKEN=OWNER-GH") || strings.Contains(strings.Join(env, "\n"), "OWNER-ANT") {
		t.Fatalf("shared fallback covers GitHub, never an agent key: %v\n%v", err, env)
	}
	release()
}

func TestTestingAConnectionAsksTheProviderAndReturnsOnlyWords(t *testing.T) {
	projectenvtest.UseKey(t)
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	ada := viewerOf(f, t, "ada@example.com")
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") == "sk-ant-ada-0123456789-good" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`echo ` + r.Header.Get("x-api-key")))
	}))
	t.Cleanup(provider.Close)
	f.srv.ConnVerifier = connections.Verifier{AnthropicURL: provider.URL}

	if rec := postForm(f.srv.connectionTest, "/api/connections/omp/test", ada, nil, map[string]string{"kind": "omp"}); rec.Code != http.StatusConflict {
		t.Fatalf("testing what is not connected = %d", rec.Code)
	}
	for _, key := range []string{"sk-ant-ada-0123456789-good", "sk-ant-ada-0123456789-bad!"} {
		postForm(f.srv.connectionSave, "/api/connections/omp", ada, url.Values{"anthropicKey": {key}}, map[string]string{"kind": "omp"})
		rec := postForm(f.srv.connectionTest, "/api/connections/omp/test", ada, nil, map[string]string{"kind": "omp"})
		var res connectionTestResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || len(res.Results) != 1 {
			t.Fatalf("test: %d %s", rec.Code, rec.Body.String())
		}
		if res.Results[0].OK != strings.HasSuffix(key, "good") || strings.Contains(rec.Body.String(), "sk-ant") {
			t.Fatalf("test of %s = %s", key, rec.Body.String())
		}
	}
}

func TestTheAgentPickerOffersAgyAndOmpForWhatThePersonConnected(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	f := newAccountFixture(t)
	f.srv.Cloud = stubCloudBackend{}
	f.addUser(t, "ada@example.com")
	ada, bob := viewerOf(f, t, "ada@example.com"), viewerOf(f, t, "op@example.com")
	postForm(f.srv.connectionSave, "/api/connections/omp", ada, url.Values{"anthropicKey": {"sk-ant-ada-0123456789-good"}}, map[string]string{"kind": "omp"})

	page := func(v viewer) agentPage {
		rec := httptest.NewRecorder()
		f.srv.agentPage(rec, httptest.NewRequest(http.MethodGet, "/api/agent", nil), v)
		var p agentPage
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatalf("not JSON: %s", rec.Body.String())
		}
		return p
	}
	a := page(ada)
	if strings.Join(a.Harnesses, ",") != "agy,omp" || a.Models["claude"] != nil || a.ThinkingLevels["claude"] != nil {
		t.Fatalf("harnesses = %v models = %v", a.Harnesses, a.Models)
	}
	if a.Availability["omp"].Connected != true || a.Availability["agy"].Connected {
		t.Fatalf("Ada's availability = %+v", a.Availability)
	}
	if !strings.Contains(a.Availability["agy"].Reason, "Your connections") {
		t.Fatalf("reason = %q", a.Availability["agy"].Reason)
	}
	for _, m := range a.Models["omp"] {
		if !strings.HasPrefix(m, "anthropic/") {
			t.Fatalf("omp offers %s though Ada only has an Anthropic key", m)
		}
	}
	if b := page(bob); b.Availability["omp"].Connected || b.Availability["agy"].Connected {
		t.Fatalf("the operator is connected through Ada: %+v", b.Availability)
	}
	t.Setenv(connections.SharedEnv, "1")
	if b := page(bob); b.Availability["omp"].Connected || b.Availability["agy"].Connected {
		t.Fatalf("shared credentials made a harness available to an Operator with none connected: %+v", b.Availability)
	}
	if a := page(ada); a.Harness != "omp" || !strings.HasPrefix(a.Model, "anthropic/") {
		t.Fatalf("Ada has only omp, yet the composer defaults to %s %s", a.Harness, a.Model)
	}
}

func TestAgyConnectsToAGoogleCloudProjectAndThePageNamesTheLicence(t *testing.T) {
	projectenvtest.UseKey(t)
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	ada := viewerOf(f, t, "ada@example.com")
	agyFile := base64.StdEncoding.EncodeToString([]byte(`{"access_token":"agy-secret-in-file"}`))
	save := func(form url.Values) *httptest.ResponseRecorder {
		return postForm(f.srv.connectionSave, "/api/connections/agy", ada, form, map[string]string{"kind": "agy"})
	}
	licence := func() string {
		t.Helper()
		page, _ := connectionsOf(t, f, ada)
		for _, c := range page.Connections {
			if c.Kind == "agy" {
				return c.Licence
			}
		}
		return ""
	}

	if rec := save(url.Values{"token": {agyFile}}); rec.Code != http.StatusOK {
		t.Fatalf("personal sign-in: %d %s", rec.Code, rec.Body.String())
	}
	if got := licence(); got != "Personal Google account" {
		t.Fatalf("licence = %q", got)
	}
	if rec := save(url.Values{"gcpProject": {"ada-enterprise-1"}}); rec.Code != http.StatusOK {
		t.Fatalf("project only: %d %s", rec.Code, rec.Body.String())
	}
	if got := licence(); got != "Google Cloud project ada-enterprise-1 (global)" {
		t.Fatalf("licence = %q", got)
	}
	if rec := save(url.Values{"gcpProject": {"ada-enterprise-1"}, "gcpLocation": {"europe-west4"}}); rec.Code != http.StatusOK {
		t.Fatalf("project and location: %d %s", rec.Code, rec.Body.String())
	}
	creds, err := connections.Open(f.srv.Home).Load("ada@example.com")
	if err != nil || creds.Get(connections.Agy, connections.FieldOAuthToken) != agyFile || creds.Get(connections.Agy, connections.FieldGCPLocation) != "europe-west4" {
		t.Fatalf("the sign-in was not kept: %v %v", creds.Fields[connections.Agy], err)
	}
	if rec := save(url.Values{"token": {agyFile}, "gcpProject": {"other-project-2"}}); rec.Code != http.StatusOK {
		t.Fatalf("sign-in and project: %d %s", rec.Code, rec.Body.String())
	}
	if got := licence(); got != "Google Cloud project other-project-2 (global)" {
		t.Fatalf("licence = %q", got)
	}
	for name, form := range map[string]url.Values{
		"a display name":       {"gcpProject": {"My Project"}},
		"a project number":     {"gcpProject": {"123456789012"}},
		"a bad location":       {"gcpProject": {"ada-enterprise-1"}, "gcpLocation": {"Moon Base"}},
		"a location alone":     {"gcpLocation": {"europe-west4"}},
		"a project with a key": {"apiKey": {"AIza-ada-0123456789-key"}, "gcpProject": {"ada-enterprise-1"}},
	} {
		if rec := save(form); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if rec := postForm(f.srv.connectionRemove, "/api/connections/agy/remove", ada, url.Values{"part": {connections.FieldGCPProject}}, map[string]string{"kind": "agy"}); rec.Code != http.StatusOK {
		t.Fatalf("remove project: %d %s", rec.Code, rec.Body.String())
	}
	if got := licence(); got != "Personal Google account" {
		t.Fatalf("licence = %q", got)
	}
	if _, raw := connectionsOf(t, f, ada); strings.Contains(raw, "agy-secret") {
		t.Fatalf("the page shows the sign-in: %s", raw)
	}
}
