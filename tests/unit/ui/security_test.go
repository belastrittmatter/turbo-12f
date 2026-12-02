package ui_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

func (a *app) signInAs(t *testing.T, email string) string {
	t.Helper()
	link, ok, err := a.acc.SignInLink(email)
	if err != nil || !ok {
		t.Fatalf("link for %s: %v %v", email, ok, err)
	}
	return a.signIn(link, "")
}

func TestAPostFromAnotherSiteOrWithoutTheTokenIsRefused(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	form := url.Values{"email": {"x@example.com"}, "project": {"bakery-blog"}, "level": {"developer"}}
	const path = "/api/access/invite"
	token := a.csrf(op)
	wrongToken := "0" + token[1:]
	if strings.HasPrefix(token, "0") {
		wrongToken = "1" + token[1:]
	}
	for name, header := range map[string]map[string]string{
		"cross-site":                 {"Origin": "http://evil.test", "X-CSRF-Token": token},
		"without Origin":             {"X-CSRF-Token": token},
		"without the token":          {"Origin": base},
		"with a wrong token":         {"Origin": base, "X-CSRF-Token": wrongToken},
		"with the token in the form": {"Origin": base},
	} {
		f := form
		if strings.Contains(name, "in the form") {
			f = url.Values{"csrf": {token}, "email": {"x@example.com"}, "project": {"bakery-blog"}, "level": {"developer"}}
		}
		rec := a.raw(http.MethodPost, path, f, op, header)
		if rec.Code != http.StatusForbidden || decode[errorBody](t, rec).Error == "" {
			t.Errorf("POST %s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	st, _ := a.acc.Read()
	if len(st.Users) != 1 {
		t.Fatalf("a refused POST still invited: %+v", st.Users)
	}
	if rec := a.raw(http.MethodPost, path, form, "", map[string]string{"Origin": base}); rec.Code != http.StatusUnauthorized {
		t.Errorf("POST without a session: %d", rec.Code)
	}
}

func TestSecurityHeadersAndHowTheAppIsServed(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	rec := a.get("/api/home", op)
	for header, want := range map[string]string{"Referrer-Policy": "same-origin", "X-Frame-Options": "DENY", "X-Content-Type-Options": "nosniff"} {
		if rec.Header().Get(header) != want {
			t.Errorf("%s = %q", header, rec.Header().Get(header))
		}
	}
	// A polled page is revalidated by the browser (private, no-cache + ETag) and never shared; everything else, and every refusal, is not kept.
	if cc := rec.Header().Get("Cache-Control"); cc != "private, no-cache" || strings.Contains(cc, "public") || rec.Header().Get("ETag") == "" || !strings.Contains(rec.Header().Get("Vary"), "Cookie") {
		t.Errorf("polled page: Cache-Control %q, ETag %q, Vary %q", cc, rec.Header().Get("ETag"), rec.Header().Get("Vary"))
	}
	if refused := a.get("/api/home", ""); refused.Code != http.StatusUnauthorized || refused.Header().Get("Cache-Control") != "no-store" || refused.Header().Get("ETag") != "" {
		t.Errorf("signed-out polled page: %d, Cache-Control %q, ETag %q", refused.Code, refused.Header().Get("Cache-Control"), refused.Header().Get("ETag"))
	}
	if other := a.get("/api/people", op); other.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("a page that is not versioned: Cache-Control %q", other.Header().Get("Cache-Control"))
	}
	const csp = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' blob:; connect-src 'self'; form-action 'self'; frame-src 'self' https:; frame-ancestors 'none'; base-uri 'none'"
	if got := rec.Header().Get("Content-Security-Policy"); got != csp {
		t.Errorf("CSP %q", got)
	}

	if rec := a.get("/api/nothing-here", op); rec.Code != http.StatusNotFound || decode[errorBody](t, rec).Error == "" {
		t.Errorf("an unknown API path: %d %s", rec.Code, rec.Body.String())
	}
	// The built app is embedded when the tests are compiled: with it, every client route is its index.html;
	// without it, they all say how to build it.
	root := a.get("/", "")
	switch root.Code {
	case http.StatusOK:
		if !strings.HasPrefix(root.Header().Get("Content-Type"), "text/html") || root.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("index.html: %q, %q", root.Header().Get("Content-Type"), root.Header().Get("Cache-Control"))
		}
	case http.StatusServiceUnavailable:
		if !strings.Contains(root.Body.String(), "The UI is not built: run factory/scripts/build-ui.sh") {
			t.Errorf("the unbuilt answer: %q", root.Body.String())
		}
	default:
		t.Errorf("GET /: %d", root.Code)
	}
	for _, route := range []string{"/signin", "/link?t=x", "/r/" + bakeryReq + "/release", "/p/bakery-blog/preferences", "/access"} {
		if got := a.get(route, ""); got.Code != root.Code || got.Body.String() != root.Body.String() {
			t.Errorf("%s: %d, not the app's entry page (%d)", route, got.Code, root.Code)
		}
	}
	if rec := a.get("/assets/missing.js", ""); rec.Code != http.StatusNotFound {
		t.Errorf("a missing asset: %d", rec.Code)
	}
}

func TestSignInLinksExpireAndTheAnswerDoesNotTellWhoHasAnAccount(t *testing.T) {
	a := newApp(t)
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log}
	a.srv = srv.Handler()
	op := a.operator()
	known := a.post("/api/signin", url.Values{"email": {"lan@example.com"}}, "")
	unknown := a.post("/api/signin", url.Values{"email": {"nobody@example.com"}}, "")
	if known.Code != http.StatusOK || known.Body.String() != unknown.Body.String() || !decode[struct{ Sent bool }](t, known).Sent {
		t.Fatalf("the sign-in answers differ: %q and %q", known.Body.String(), unknown.Body.String())
	}
	srv.Idle()
	m := linkRe.FindStringSubmatch(a.log.String())
	if m == nil || strings.Contains(a.log.String(), "nobody@example.com") {
		t.Fatalf("log %q: a link for the known address only", a.log.String())
	}
	a.post("/api/signin", url.Values{"email": {"lan@example.com"}}, "")
	srv.Idle()
	if n := len(linkRe.FindAllString(a.log.String(), -1)); n != 1 {
		t.Fatalf("a second request within a minute made %d links in all, want 1", n)
	}
	a.clk.t = a.clk.t.Add(access.LinkTTL + time.Minute)
	if rec := a.post("/api/link", url.Values{"t": {m[1]}}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("an expired link: %d", rec.Code)
	}
	if rec := a.get("/api/home", op); rec.Code != http.StatusOK {
		t.Fatalf("a day-old session: %d", rec.Code)
	}
	a.clk.t = a.clk.t.Add(access.SessionTTL)
	if rec := a.get("/api/home", op); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a session past 30 days: %d", rec.Code)
	}
	if s := decode[struct{ SignedIn bool }](t, a.get("/api/session", op)); s.SignedIn {
		t.Fatal("the session endpoint still signs in a session past 30 days")
	}
}

func TestSigningOutEndsTheSession(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	rec := a.post("/api/signout", nil, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("sign out: %d %s", rec.Code, rec.Body.String())
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		cleared = cleared || (c.Name == ui.CookieName && c.Value == "" && c.MaxAge < 0)
	}
	if !cleared {
		t.Error("the cookie is not cleared")
	}
	if rec := a.get("/api/home", op); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the old session after sign out: %d", rec.Code)
	}
}

func TestTheLastOperatorCanOnlyHandOverTheRole(t *testing.T) {
	a := newApp(t)
	boot, _ := a.acc.Bootstrap()
	a.signIn(boot, "lan@example.com")
	st, _ := a.acc.Read()
	lan := operatorOf(st)
	if err := a.acc.SetOperator(lan, "lan@example.com", false); err == nil {
		t.Fatal("the last Operator stepped down")
	}
	if _, err := a.acc.Invite(lan, "bakery-blog", "minh@example.com", access.TeamDeveloper, access.InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := a.acc.Transfer(lan, "minh@example.com"); err != nil {
		t.Fatal(err)
	}
	st, _ = a.acc.Read()
	ops := map[string]bool{}
	for _, u := range st.Users {
		ops[u.Email] = u.Operator
	}
	if ops["lan@example.com"] || !ops["minh@example.com"] {
		t.Fatalf("after the hand-over: %v", ops)
	}
	if _, err := a.acc.Invite(lan, "florist", "x@example.com", access.TeamPM, access.InviteOptions{}); err == nil {
		t.Fatal("a former Operator still invites")
	}
	entries, err := a.acc.ReadLog()
	if err != nil {
		t.Fatal(err)
	}
	handedOver := false
	for _, e := range entries {
		handedOver = handedOver || (e["action"] == "transfer-operator" && e["by"] == "lan@example.com")
	}
	if !handedOver {
		t.Fatalf("the access log lacks the hand-over: %v", entries)
	}
	res, err := a.acc.DB.Query(t.Context(), `SELECT token FROM auth_tokens UNION ALL SELECT id FROM sessions`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range res.Len() {
		var stored string
		if err := res.Row(i).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored == boot {
			t.Fatal("the database stores a link token itself, not its hash")
		}
	}
}
