package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const tryReq = "r-20261202-100000-ab12"

// tryFixture is a cloud server with an Operator and a conversation bound to the project "cloud-snap".
func tryFixture(t *testing.T) (accountFixture, *capturingCloudBackend) {
	t.Helper()
	f := newAccountFixture(t)
	cloud := &capturingCloudBackend{}
	f.srv.Cloud = cloud
	home := f.srv.Home
	if err := home.RegisterProject(record.ConnectedProject{Name: "cloud-snap", Repository: "acme/cloud-snap", RepoDir: "/tmp/worker/projects/cloud-snap"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(tryReq, map[string]any{"title": "Dashboard", "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(tryReq, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": "/tmp/worker/projects/cloud-snap", "github": "acme/cloud-snap", "change": "c-1"}}); err != nil {
		t.Fatal(err)
	}
	return f, cloud
}

func trySiteState(t *testing.T, f accountFixture, v viewer) *trySiteView {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/c/"+tryReq+"/conversation", nil)
	req.SetPathValue("id", tryReq)
	rec := httptest.NewRecorder()
	f.srv.conversationPage(rec, req, v)
	if rec.Code != http.StatusOK {
		t.Fatalf("conversationPage = %d %s", rec.Code, rec.Body.String())
	}
	var page conversationPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page.TrySite
}

func seedSite(t *testing.T, f accountFixture, project, state, url string, created, expires time.Time) {
	t.Helper()
	if _, err := f.srv.Home.DB.Exec(context.Background(), `INSERT INTO try_sites (project, provider, state, url, resource, created_at, expires_at)
VALUES ($1::text, 'vercel', $2::text, $3::text, $4::text, $5::timestamptz, $6::timestamptz)`, project, state, url, "try-"+project, created, expires); err != nil {
		t.Fatal(err)
	}
}

func TestTryItOnlineDispatchesTheWorkerAndTheConversationShowsTheSite(t *testing.T) {
	f, cloud := tryFixture(t)
	op := viewerOf(f, t, "op@example.com")
	if st := trySiteState(t, f, op); st == nil || st.State != "none" || !st.CanPublish || st.TTLMinutes != 120 {
		t.Fatalf("a project that never published: %+v", st)
	}
	rec := postForm(f.srv.tryPublish, "/api/c/"+tryReq+"/try", op, url.Values{}, map[string]string{"id": tryReq})
	if rec.Code != http.StatusOK {
		t.Fatalf("try = %d %s", rec.Code, rec.Body.String())
	}
	if !slices.Equal(cloud.dispatched, []string{"try-publish:cloud-snap:try:cloud-snap"}) {
		t.Fatalf("dispatched %v: one try-publish in the project's own slot", cloud.dispatched)
	}

	now := time.Now().UTC()
	seedSite(t, f, "cloud-snap", "live", "https://try-cloud-snap.vercel.app", now, now.Add(100*time.Minute))
	st := trySiteState(t, f, op)
	if st.State != "live" || st.URL != "https://try-cloud-snap.vercel.app" || st.RemainingSeconds < 99*60 || st.RemainingSeconds > 100*60 {
		t.Fatalf("a live site shows its link and time left: %+v", st)
	}
	seedSite(t, f, "cloud-snap", "live", "https://old.example", now.Add(time.Second), now.Add(-time.Minute))
	st = trySiteState(t, f, op)
	if st.State != "expired" || st.URL != "" || st.RemainingSeconds != 0 {
		t.Fatalf("an expired site must not be linked: %+v", st)
	}
}

func TestTryItOnlineAtALimitIsAnsweredAtOnceAndShownAsRefused(t *testing.T) {
	f, cloud := tryFixture(t)
	op := viewerOf(f, t, "op@example.com")
	now := time.Now().UTC()
	for _, p := range []string{"a", "b", "c"} {
		seedSite(t, f, p, "live", "https://x.test", now, now.Add(time.Hour))
	}
	rec := postForm(f.srv.tryPublish, "/api/c/"+tryReq+"/try", op, url.Values{}, map[string]string{"id": tryReq})
	if rec.Code != http.StatusConflict || !strings.Contains(errorOf(t, rec), "free test sites are all in use") {
		t.Fatalf("try = %d %s", rec.Code, rec.Body.String())
	}
	if len(cloud.dispatched) != 0 {
		t.Fatalf("a refused click must not start a worker run: %v", cloud.dispatched)
	}
	st := trySiteState(t, f, op)
	if st.State != "refused" || !strings.Contains(st.Reason, "frees up at") || st.URL != "" {
		t.Fatalf("the page must show the refusal and when it frees: %+v", st)
	}
}

func TestTheLimitsAreConfigurable(t *testing.T) {
	t.Setenv("T12_TRY_MAX_LIVE", "1")
	t.Setenv("T12_TRY_TTL", "30m")
	f, cloud := tryFixture(t)
	op := viewerOf(f, t, "op@example.com")
	now := time.Now().UTC()
	seedSite(t, f, "other", "live", "https://x.test", now, now.Add(time.Hour))
	if st := trySiteState(t, f, op); st.TTLMinutes != 30 {
		t.Fatalf("ttl = %d", st.TTLMinutes)
	}
	rec := postForm(f.srv.tryPublish, "/api/c/"+tryReq+"/try", op, url.Values{}, map[string]string{"id": tryReq})
	if rec.Code != http.StatusConflict || len(cloud.dispatched) != 0 {
		t.Fatalf("with one slot in use the second project is refused: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHostingAccountsAreConnectedByEditorsAndOperatorsAndNeverShownBack(t *testing.T) {
	projectenvtest.UseKey(t)
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	ada, op := viewerOf(f, t, "ada@example.com"), viewerOf(f, t, "op@example.com")
	const token, account = "cf-api-token-very-secret-0123456789", "0123456789abcdef0123456789abcdef"

	// Ada is no Operator and edits no project: she has no release to deploy.
	if page, _ := connectionsOf(t, f, ada); page.CanDeploy {
		t.Fatal("a person who edits no project was offered hosting accounts")
	}
	rec := postForm(f.srv.connectionSave, "/api/connections/cloudflare", ada, url.Values{"cloudflareToken": {token}, "cloudflareAccount": {account}}, map[string]string{"kind": "cloudflare"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("ada saved a Cloudflare account: %d %s", rec.Code, rec.Body.String())
	}

	if page, _ := connectionsOf(t, f, op); !page.CanDeploy {
		t.Fatal("an Operator may connect hosting accounts")
	}
	for name, form := range map[string]url.Values{
		"a token alone":           {"cloudflareToken": {token}},
		"a bad account id":        {"cloudflareToken": {token}, "cloudflareAccount": {"my-account"}},
		"nothing":                 {},
		"a token with whitespace": {"cloudflareToken": {"cf token with spaces in it 0123"}, "cloudflareAccount": {account}},
	} {
		if rec := postForm(f.srv.connectionSave, "/api/connections/cloudflare", op, form, map[string]string{"kind": "cloudflare"}); rec.Code != http.StatusBadRequest {
			t.Errorf("%s was accepted: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	rec = postForm(f.srv.connectionSave, "/api/connections/cloudflare", op, url.Values{"cloudflareToken": {token}, "cloudflareAccount": {account}}, map[string]string{"kind": "cloudflare"})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), token) {
		t.Fatalf("save = %d %s", rec.Code, rec.Body.String())
	}
	rec = postForm(f.srv.connectionSave, "/api/connections/vercel", op, url.Values{"vercelToken": {"vercel-token-secret-0123456789"}, "vercelTeam": {"cone-labs"}}, map[string]string{"kind": "vercel"})
	if rec.Code != http.StatusOK {
		t.Fatalf("vercel save = %d %s", rec.Code, rec.Body.String())
	}
	page, raw := connectionsOf(t, f, op)
	if !connected(page, "cloudflare") || !connected(page, "vercel") || strings.Contains(raw, token) || strings.Contains(raw, account) || strings.Contains(raw, "vercel-token-secret") {
		t.Fatalf("page = %s", raw)
	}
	creds, err := connections.Open(f.srv.Home).Load("op@example.com")
	if err != nil || creds.Get(connections.Cloudflare, connections.FieldCloudflareToken) != token || creds.Get(connections.Vercel, connections.FieldVercelTeam) != "cone-labs" {
		t.Fatalf("stored = %v, %v", creds, err)
	}
	// The team can be dropped on its own, and the token stays.
	if rec := postForm(f.srv.connectionRemove, "/api/connections/vercel/remove", op, url.Values{"part": {"vercel_team"}}, map[string]string{"kind": "vercel"}); rec.Code != http.StatusOK {
		t.Fatalf("remove team = %d %s", rec.Code, rec.Body.String())
	}
	if creds, _ := connections.Open(f.srv.Home).Load("op@example.com"); creds.Get(connections.Vercel, connections.FieldVercelTeam) != "" || creds.Get(connections.Vercel, connections.FieldVercelToken) == "" {
		t.Fatalf("after removing the team: %v", creds)
	}
}

func TestProductionCopyFollowsWhatThePersonConnected(t *testing.T) {
	projectenvtest.UseKey(t)
	f := newAccountFixture(t)
	op := viewerOf(f, t, "op@example.com")
	if got := f.srv.productionNote(op); !strings.Contains(got, "nothing is connected") || !strings.Contains(got, "Your connections") || !strings.Contains(got, "Try it online for 2 hours") {
		t.Fatalf("with nothing connected: %q", got)
	}
	if err := connections.Open(f.srv.Home).Save("op@example.com", connections.Vercel, map[string]string{connections.FieldVercelToken: "vercel-token-0123456789"}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := f.srv.productionNote(op); got != "a merge deploys to your Vercel account, checks the site answers and rolls back if it does not" {
		t.Fatalf("with Vercel connected: %q", got)
	}
}
