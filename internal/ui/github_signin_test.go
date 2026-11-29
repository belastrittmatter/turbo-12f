package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

type fakeGitHubEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

// fakeGitHub plays github.com: the token endpoint checks the PKCE verifier against the challenge the factory sent.
type fakeGitHub struct {
	mu        sync.Mutex
	id        int64
	login     string
	emails    []fakeGitHubEmail
	challenge string
	form      url.Values
	accept    string
	tokenHits int
	userHits  int
	mailHits  int
}

func (g *fakeGitHub) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.tokenHits++
		_ = r.ParseForm()
		g.form, g.accept = r.PostForm, r.Header.Get("Accept")
		w.Header().Set("Content-Type", "application/json")
		if pkceChallenge(r.PostForm.Get("code_verifier")) != g.challenge || r.PostForm.Get("code") != "good-code" || r.PostForm.Get("client_secret") != "app-secret" {
			_, _ = w.Write([]byte(`{"error":"bad_verification_code"}`))
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"gho_secret","token_type":"bearer"}`))
	})
	authed := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer gho_secret" {
			http.Error(w, "no", http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.userHits++
		if authed(w, r) {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": g.id, "login": g.login})
		}
	})
	mux.HandleFunc("GET /user/emails", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.mailHits++
		if authed(w, r) {
			_ = json.NewEncoder(w).Encode(g.emails)
		}
	})
	return mux
}

type githubFixture struct {
	accountFixture
	gh   *fakeGitHub
	logs *bytes.Buffer
}

func newGitHubFixture(t *testing.T) githubFixture {
	t.Helper()
	f := githubFixture{accountFixture: newAccountFixture(t), gh: &fakeGitHub{id: 100, login: "octo"}, logs: &bytes.Buffer{}}
	fake := httptest.NewServer(f.gh.handler())
	t.Cleanup(fake.Close)
	f.srv.Log = f.logs
	f.srv.GitHub = &GitHubOAuth{
		ClientID: "app-id", ClientSecret: "app-secret",
		AuthorizeURL: fake.URL + "/login/oauth/authorize", TokenURL: fake.URL + "/login/oauth/access_token", APIURL: fake.URL,
	}
	return f
}

func (f githubFixture) signInOp(t *testing.T) *http.Cookie {
	t.Helper()
	sid, _, err := f.acc.SignInPassword(f.op.Email, "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: CookieName, Value: sid}
}

// start opens GET /api/signin/github and returns the authorize URL and the state cookie the factory set.
func (f githubFixture) start(t *testing.T, link bool, cookies ...*http.Cookie) (*httptest.ResponseRecorder, *url.URL, *http.Cookie) {
	t.Helper()
	target := "/api/signin/github"
	if link {
		target += "?intent=link"
	}
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.srv.githubStart(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("start: status %d: %s", rec.Code, rec.Body.String())
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == githubCookieName {
			return rec, loc, c
		}
	}
	return rec, loc, nil
}

// begin starts a flow, tells the fake which PKCE challenge to expect and returns the state and its cookie.
func (f githubFixture) begin(t *testing.T, link bool, cookies ...*http.Cookie) (string, *http.Cookie) {
	t.Helper()
	_, loc, c := f.start(t, link, cookies...)
	if c == nil {
		t.Fatal("no state cookie was set (the flow did not start)")
	}
	f.gh.mu.Lock()
	f.gh.challenge = loc.Query().Get("code_challenge")
	f.gh.mu.Unlock()
	return loc.Query().Get("state"), c
}

func (f githubFixture) callback(t *testing.T, query url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, githubCallbackPath+"?"+query.Encode(), nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	f.srv.githubCallback(rec, req)
	return rec
}

func goodCallback(state string) url.Values {
	return url.Values{"code": {"good-code"}, "state": {state}}
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name && c.MaxAge >= 0 && c.Value != "" {
			return c
		}
	}
	return nil
}

func wantRedirect(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != want {
		t.Fatalf("redirect = %d %q, want 302 %q", rec.Code, rec.Header().Get("Location"), want)
	}
}

func TestGitHubStartSendsStatePKCEAndCookie(t *testing.T) {
	f := newGitHubFixture(t)
	rec, loc, c := f.start(t, false)
	q := loc.Query()
	if !strings.HasSuffix(loc.Path, "/login/oauth/authorize") || q.Get("client_id") != "app-id" ||
		q.Get("redirect_uri") != "https://t12.example.com/api/signin/github/callback" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
		t.Fatalf("authorize URL = %s", loc)
	}
	if c == nil || c.Value != q.Get("state") || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || !c.Secure || c.MaxAge <= 0 || c.MaxAge > 900 {
		t.Fatalf("state cookie = %+v (state %q)", c, q.Get("state"))
	}
	if strings.Contains(rec.Header().Get("Location"), "app-secret") {
		t.Fatal("the client secret went to the browser")
	}
	_, loc2, _ := f.start(t, false)
	if loc2.Query().Get("state") == q.Get("state") || loc2.Query().Get("code_challenge") == q.Get("code_challenge") {
		t.Fatal("two starts shared a state or a challenge")
	}
}

func TestGitHubSignInLinksByVerifiedEmailAndSendsVerifier(t *testing.T) {
	f := newGitHubFixture(t)
	f.gh.emails = []fakeGitHubEmail{
		{Email: "hidden@example.com", Verified: false},
		{Email: "op@example.com", Verified: true},
	}
	state, cookie := f.begin(t, false)
	rec := f.callback(t, goodCallback(state), cookie)
	wantRedirect(t, rec, "/")
	sc := cookieNamed(rec, CookieName)
	if sc == nil {
		t.Fatal("no session cookie")
	}
	if u, ok, _ := f.acc.User(sc.Value); !ok || u.Email != "op@example.com" || u.GitHubID != 100 || u.GitHubLogin != "octo" {
		t.Fatalf("session user = %+v ok=%v", u, ok)
	}
	if f.gh.accept != "application/json" || f.gh.form.Get("code_verifier") == "" || f.gh.form.Get("redirect_uri") != "https://t12.example.com/api/signin/github/callback" || f.gh.form.Get("client_id") != "app-id" {
		t.Fatalf("token request: accept=%q form=%v", f.gh.accept, f.gh.form)
	}
	// The fake only hands out a token when SHA-256 of the verifier equals the challenge from the authorize URL.
	if f.gh.tokenHits != 1 || f.gh.userHits != 1 || f.gh.mailHits != 1 {
		t.Fatalf("token/user/emails calls = %d/%d/%d, want 1/1/1", f.gh.tokenHits, f.gh.userHits, f.gh.mailHits)
	}
	if c := cookieNamed(rec, githubCookieName); c != nil {
		t.Fatal("the state cookie was left behind")
	}
	if strings.Contains(rec.Header().Get("Location")+rec.Body.String()+f.logs.String(), "gho_secret") {
		t.Fatal("the GitHub token leaked")
	}
}

func TestGitHubSignInKnowsReturningUserByIdNotLoginOrEmail(t *testing.T) {
	f := newGitHubFixture(t)
	if err := f.acc.LinkGitHub(f.op, access.GitHubIdentity{ID: 100, Login: "old-login"}); err != nil {
		t.Fatal(err)
	}
	f.gh.login = "new-login"
	f.gh.emails = []fakeGitHubEmail{{Email: "unrelated@example.com", Primary: true, Verified: true}}
	state, cookie := f.begin(t, false)
	rec := f.callback(t, goodCallback(state), cookie)
	wantRedirect(t, rec, "/")
	sc := cookieNamed(rec, CookieName)
	if sc == nil {
		t.Fatal("no session cookie")
	}
	if u, ok, _ := f.acc.User(sc.Value); !ok || u.Email != "op@example.com" || u.GitHubLogin != "new-login" {
		t.Fatalf("session user = %+v ok=%v", u, ok)
	}
	if len(mustAsking(t, f)) != 0 {
		t.Fatal("a returning user queued a request for access")
	}
}

func mustAsking(t *testing.T, f githubFixture) map[string]bool {
	t.Helper()
	st, err := f.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for e := range st.Asking {
		out[e] = true
	}
	return out
}

func TestGitHubSignInUnknownPersonFollowsAccessPolicy(t *testing.T) {
	f := newGitHubFixture(t)
	f.gh.id = 200
	f.gh.emails = []fakeGitHubEmail{
		{Email: "op@example.com", Primary: true, Verified: false},
		{Email: "stranger@example.com", Verified: true},
	}
	state, cookie := f.begin(t, false)
	rec := f.callback(t, goodCallback(state), cookie)
	wantRedirect(t, rec, "/signin?github=asked")
	sc := cookieNamed(rec, CookieName)
	if sc == nil {
		t.Fatal("no waiting session cookie")
	}
	if _, ok, _ := f.acc.User(sc.Value); ok {
		t.Fatal("an unknown person is signed in without approval")
	}
	if a, asked, _ := f.acc.Asked(sc.Value); !asked || a.Email != "stranger@example.com" {
		t.Fatalf("waiting = %+v asked=%v", a, asked)
	}
	st, _ := f.acc.Read()
	if _, ok := st.Asking["op@example.com"]; ok {
		t.Fatal("the unverified address of an existing account was used")
	}
	for _, u := range st.Users {
		if u.GitHubID == 200 || u.Email == "stranger@example.com" {
			t.Fatalf("account created or linked before approval: %+v", u)
		}
	}
}

func TestGitHubSignInIgnoresUnverifiedEmail(t *testing.T) {
	f := newGitHubFixture(t)
	f.gh.emails = []fakeGitHubEmail{{Email: "op@example.com", Primary: true, Verified: false}}
	state, cookie := f.begin(t, false)
	rec := f.callback(t, goodCallback(state), cookie)
	wantRedirect(t, rec, "/signin?github=no_email")
	if cookieNamed(rec, CookieName) != nil {
		t.Fatal("a session was issued for an unverified address")
	}
	if u := f.user(t, "op@example.com"); u.GitHubID != 0 {
		t.Fatalf("linked through an unverified address: %+v", u)
	}
	if len(mustAsking(t, f)) != 0 {
		t.Fatal("a request for access was queued")
	}
}

func TestGitHubCallbackRefusesStateMismatch(t *testing.T) {
	f := newGitHubFixture(t)
	f.gh.emails = []fakeGitHubEmail{{Email: "op@example.com", Primary: true, Verified: true}}
	state, cookie := f.begin(t, false)

	other := *cookie
	other.Value = "someone-elses-state"
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"cookie holds another state": f.callback(t, goodCallback(state), &other),
		"no cookie":                  f.callback(t, goodCallback(state)),
		"unknown state":              f.callback(t, goodCallback("forged"), &http.Cookie{Name: githubCookieName, Value: "forged"}),
		"no state":                   f.callback(t, url.Values{"code": {"good-code"}}, cookie),
	} {
		wantRedirect(t, rec, "/signin?github=state")
		if cookieNamed(rec, CookieName) != nil {
			t.Fatalf("%s: a session was issued", name)
		}
	}
	if f.gh.tokenHits != 0 {
		t.Fatal("the code was exchanged despite a bad state")
	}

	// The real flow still works once, and not twice.
	wantRedirect(t, f.callback(t, goodCallback(state), cookie), "/")
	wantRedirect(t, f.callback(t, goodCallback(state), cookie), "/signin?github=state")
}

func TestGitHubCallbackDeniedAndExchangeFailure(t *testing.T) {
	f := newGitHubFixture(t)
	state, cookie := f.begin(t, false)
	wantRedirect(t, f.callback(t, url.Values{"error": {"access_denied"}, "state": {state}}, cookie), "/signin?github=denied")
	if f.gh.tokenHits != 0 {
		t.Fatal("a denied authorization was exchanged")
	}

	state, cookie = f.begin(t, false)
	f.gh.mu.Lock()
	f.gh.challenge = "not-the-challenge"
	f.gh.mu.Unlock()
	rec := f.callback(t, goodCallback(state), cookie)
	wantRedirect(t, rec, "/signin?github=failed")
	if cookieNamed(rec, CookieName) != nil {
		t.Fatal("a failed exchange issued a session")
	}
}

func TestGitHubLinkNeedsSessionAndTiesTheAccount(t *testing.T) {
	f := newGitHubFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/api/signin/github?intent=link", nil)
	rec := httptest.NewRecorder()
	f.srv.githubStart(rec, req)
	wantRedirect(t, rec, "/signin?github=session")
	if cookieNamed(rec, githubCookieName) != nil {
		t.Fatal("a link flow started without a session")
	}

	session := f.signInOp(t)
	cross := httptest.NewRequest(http.MethodGet, "/api/signin/github?intent=link", nil)
	cross.AddCookie(session)
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	rec = httptest.NewRecorder()
	f.srv.githubStart(rec, cross)
	wantRedirect(t, rec, "/settings?tab=security&github=state")

	state, cookie := f.begin(t, true, session)
	rec = f.callback(t, goodCallback(state), cookie, session)
	wantRedirect(t, rec, "/settings?tab=security&github=linked")
	if u := f.user(t, "op@example.com"); u.GitHubID != 100 || u.GitHubLogin != "octo" {
		t.Fatalf("not linked: %+v", u)
	}
	if f.gh.mailHits != 0 {
		t.Fatal("linking read the email addresses")
	}
	if cookieNamed(rec, CookieName) != nil {
		t.Fatal("a link flow replaced the session")
	}
}

func TestGitHubLinkRefusesAccountLinkedElsewhere(t *testing.T) {
	f := newGitHubFixture(t)
	if _, _, err := f.acc.SignInGitHub(access.GitHubIdentity{ID: 100, Login: "octo", Emails: []string{"op@example.com"}}, access.AskOptions{}); err != nil {
		t.Fatal(err)
	}
	bob := f.withPassword(t, "bob@example.com")
	sid, _, err := f.acc.SignInPassword("bob@example.com", "bob-password-1")
	if err != nil {
		t.Fatal(err)
	}
	session := &http.Cookie{Name: CookieName, Value: sid}
	state, cookie := f.begin(t, true, session)
	wantRedirect(t, f.callback(t, goodCallback(state), cookie, session), "/settings?tab=security&github=claimed")
	if u := f.user(t, bob.Email); u.GitHubID != 0 {
		t.Fatalf("bob took op's GitHub account: %+v", u)
	}

	// A second GitHub account on an account that already has one.
	f.gh.id = 300
	opSession := f.signInOp(t)
	state, cookie = f.begin(t, true, opSession)
	wantRedirect(t, f.callback(t, goodCallback(state), cookie, opSession), "/settings?tab=security&github=other")
	if u := f.user(t, "op@example.com"); u.GitHubID != 100 {
		t.Fatalf("op's link changed: %+v", u)
	}
}

func TestGitHubLinkCallbackNeedsTheSameSession(t *testing.T) {
	f := newGitHubFixture(t)
	session := f.signInOp(t)
	state, cookie := f.begin(t, true, session)
	// The callback arrives without the session that started the link.
	wantRedirect(t, f.callback(t, goodCallback(state), cookie), "/signin?github=session")
	if f.gh.tokenHits != 0 {
		t.Fatal("the code was exchanged without the session")
	}
}

func (f githubFixture) withPassword(t *testing.T, email string) access.User {
	t.Helper()
	if err := f.acc.SetPasswordFromShell(email, "bob-password-1", false); err != nil {
		t.Fatal(err)
	}
	return f.user(t, email)
}

func TestDisconnectGitHubNeedsCSRFAndAnotherWayIn(t *testing.T) {
	f := newGitHubFixture(t)
	bob := f.withPassword(t, "bob@example.com")
	if err := f.acc.LinkGitHub(bob, access.GitHubIdentity{ID: 55, Login: "bob-gh"}); err != nil {
		t.Fatal(err)
	}
	sid, _, err := f.acc.SignInPassword(bob.Email, "bob-password-1")
	if err != nil {
		t.Fatal(err)
	}
	h := f.srv.signedIn(f.srv.disconnectGitHub)
	post := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/account/github/disconnect", nil)
		req.AddCookie(&http.Cookie{Name: CookieName, Value: sid})
		if token != "" {
			req.Header.Set("X-CSRF-Token", token)
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}
	if rec := post(""); rec.Code != http.StatusForbidden {
		t.Fatalf("no CSRF token: status %d", rec.Code)
	}
	if u := f.user(t, bob.Email); u.GitHubID != 55 {
		t.Fatal("disconnected without a CSRF token")
	}
	if rec := post(csrf(sid)); rec.Code != http.StatusOK {
		t.Fatalf("disconnect with a password: %d %s", rec.Code, rec.Body.String())
	}
	if u := f.user(t, bob.Email); u.GitHubID != 0 {
		t.Fatalf("still linked: %+v", u)
	}
}

func TestDisconnectGitHubRefusesLastWayIn(t *testing.T) {
	f := newGitHubFixture(t)
	sid, _, err := f.acc.AskAccess("lone@example.com", access.AskOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a, _, _ := f.acc.Asked(sid)
	if err := f.acc.Approve(f.op, "lone@example.com", a.Code); err != nil {
		t.Fatal(err)
	}
	lone := f.user(t, "lone@example.com")
	if err := f.acc.LinkGitHub(lone, access.GitHubIdentity{ID: 77, Login: "lone-gh"}); err != nil {
		t.Fatal(err)
	}
	v := viewer{User: f.user(t, "lone@example.com"), Session: sid, CSRF: csrf(sid)}

	rec := httptest.NewRecorder()
	f.srv.disconnectGitHub(rec, httptest.NewRequest(http.MethodPost, "/api/account/github/disconnect", nil), v)
	if rec.Code != http.StatusConflict || !strings.Contains(errorOf(t, rec), "only way") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if f.user(t, "lone@example.com").GitHubID != 77 {
		t.Fatal("the link was removed")
	}

	f.srv.Mail = func(to, subject, body string) error { return nil }
	rec = httptest.NewRecorder()
	f.srv.disconnectGitHub(rec, httptest.NewRequest(http.MethodPost, "/api/account/github/disconnect", nil), v)
	if rec.Code != http.StatusOK || f.user(t, "lone@example.com").GitHubID != 0 {
		t.Fatalf("with email links: status %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGitHubSignInIsOffWithoutBothCredentials(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if ui := GitHubOAuthFromEnv(get(map[string]string{"T12_GITHUB_CLIENT_ID": "id"})); ui != nil {
		t.Fatal("enabled with only a client id")
	}
	if ui := GitHubOAuthFromEnv(get(map[string]string{"T12_GITHUB_CLIENT_SECRET": "secret"})); ui != nil {
		t.Fatal("enabled with only a client secret")
	}
	if ui := GitHubOAuthFromEnv(get(map[string]string{"T12_GITHUB_CLIENT_ID": "id", "T12_GITHUB_CLIENT_SECRET": "secret"})); !ui.enabled() {
		t.Fatal("not enabled with both")
	}

	f := newGitHubFixture(t)
	sessionJSON := func() map[string]any {
		rec := httptest.NewRecorder()
		f.srv.session(rec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if sessionJSON()["github"] != true {
		t.Fatal("the session does not advertise GitHub sign-in")
	}
	f.srv.GitHub = nil
	if _, shown := sessionJSON()["github"]; shown {
		t.Fatal("the session advertises GitHub sign-in without credentials")
	}
	rec := httptest.NewRecorder()
	f.srv.githubStart(rec, httptest.NewRequest(http.MethodGet, "/api/signin/github", nil))
	wantRedirect(t, rec, "/signin?github=unavailable")
}
