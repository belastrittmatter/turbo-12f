package cloudapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

// runtimeOn is a function instance serving the database c.
func runtimeOn(t *testing.T, c *db.Client) *cloudRuntime {
	t.Helper()
	cur, err := newRuntimeWithEnv(c, "production", "tok", "acme/factory", "t12-worker.yml", "main", t.TempDir(), "https://t12.example.com", "http://127.0.0.1:1", nil)
	if err != nil {
		t.Fatal(err)
	}
	return cur
}

func TestServeWithRuntimeBootstrapsTheOperatorAndAnotherInstanceSeesTheSession(t *testing.T) {
	t.Setenv("T12_OPERATOR_EMAIL", "op@example.com")
	t.Setenv("T12_OPERATOR_PASSWORD", "super-secret-pass-123")
	c := dbtest.New(t)
	cur := runtimeOn(t, c)

	rec := httptest.NewRecorder()
	serveWithRuntime(cur, rec, httptest.NewRequest(http.MethodGet, "/api/index?__path=session", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/session status=%d body=%s", rec.Code, rec.Body.String())
	}
	st, err := cur.server.Access.Read()
	if err != nil || !st.HasOperator() {
		t.Fatalf("the operator was not bootstrapped into the database: %v", err)
	}

	post := httptest.NewRequest(http.MethodPost, "/api/index?__path=signin/password", strings.NewReader("email=op%40example.com&password=super-secret-pass-123"))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.Header.Set("Origin", "https://t12.example.com")
	postRec := httptest.NewRecorder()
	serveWithRuntime(cur, postRec, post)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST /api/signin/password status=%d body=%s", postRec.Code, postRec.Body.String())
	}
	cookies := postRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected t12_session cookie after sign-in")
	}

	// A cold instance (a new runtime, nothing cached) answers for the same session: nothing lives in the process.
	other := runtimeOn(t, c)
	req := httptest.NewRequest(http.MethodGet, "/api/index?__path=session", nil)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	otherRec := httptest.NewRecorder()
	serveWithRuntime(other, otherRec, req)
	if otherRec.Code != http.StatusOK || !strings.Contains(otherRec.Body.String(), "op@example.com") {
		t.Fatalf("another instance did not see the signed-in session: %d %s", otherRec.Code, otherRec.Body.String())
	}
}

func TestHandlerMissingConfigurationReturns503WithTheSettingToFix(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	rec := httptest.NewRecorder()
	Handler(rec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "GITHUB_TOKEN") {
		t.Fatalf("status=%d body=%s, want 503 naming GITHUB_TOKEN", rec.Code, rec.Body.String())
	}

	t.Setenv("GITHUB_TOKEN", "tok")
	t.Setenv(db.EnvURL, "")
	rec = httptest.NewRecorder()
	Handler(rec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "DATABASE_URL") {
		t.Fatalf("status=%d body=%s, want 503 naming DATABASE_URL", rec.Code, rec.Body.String())
	}
}

func TestResolveCloudRuntimeParamsStagingIsolation(t *testing.T) {
	t.Setenv("T12_ENV", "staging")
	t.Setenv("T12_WORKFLOW_REPO", "acme/factory")
	t.Setenv("T12_WORKFLOW_REF", "")
	t.Setenv("VERCEL_GIT_COMMIT_REF", "")
	t.Setenv("T12_HOME", "")

	env, repo, _, wfRef, dir := resolveCloudRuntimeParams()
	if env != "staging" || repo != "acme/factory" || wfRef != "staging" {
		t.Fatalf("staging params = (%q, %q, %q)", env, repo, wfRef)
	}
	if !strings.Contains(dir, "t12-cloud-home-staging") {
		t.Fatalf("expected an isolated staging scratch dir, got %q", dir)
	}

	t.Setenv("T12_ENV", "production")
	env, _, _, wfRef, dir = resolveCloudRuntimeParams()
	if env != "production" || wfRef != "main" || strings.Contains(dir, "staging") {
		t.Fatalf("production params = (%q, %q, %q)", env, wfRef, dir)
	}
}
