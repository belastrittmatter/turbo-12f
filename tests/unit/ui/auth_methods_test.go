package ui_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

func TestPasswordSignInChangeAndOperatorReset(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	member := a.member(op, "baker@example.com", "bakery-blog", "editor")

	s := decode[struct {
		SignedIn, HasPassword bool
	}](t, a.get("/api/session", member))
	if !s.SignedIn || s.HasPassword {
		t.Fatalf("initial session: %+v, want signedIn=true hasPassword=false", s)
	}

	if rec := a.post("/api/account/password", url.Values{"password": {"short"}}, member); rec.Code != http.StatusBadRequest {
		t.Fatalf("weak password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/account/password", url.Values{"password": {"baker-pass-123"}}, member); rec.Code != http.StatusOK {
		t.Fatalf("set initial password: %d %s", rec.Code, rec.Body.String())
	}
	s = decode[struct {
		SignedIn, HasPassword bool
	}](t, a.get("/api/session", member))
	if !s.HasPassword {
		t.Fatalf("after setting password: %+v", s)
	}

	if rec := a.post("/api/account/password", url.Values{"current": {"wrong"}, "password": {"baker-pass-456"}}, member); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong current password: %d %s", rec.Code, rec.Body.String())
	}

	otherSessRec := a.post("/api/signin/password", url.Values{"email": {"baker@example.com"}, "password": {"baker-pass-123"}}, "")
	if otherSessRec.Code != http.StatusOK {
		t.Fatalf("second sign in: %d %s", otherSessRec.Code, otherSessRec.Body.String())
	}
	var otherSess string
	for _, c := range otherSessRec.Result().Cookies() {
		if c.Name == ui.CookieName && c.Value != "" {
			otherSess = c.Value
		}
	}

	if rec := a.post("/api/account/password", url.Values{"current": {"baker-pass-123"}, "password": {"baker-pass-456"}}, member); rec.Code != http.StatusOK {
		t.Fatalf("change password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.get("/api/home", member); rec.Code != http.StatusOK {
		t.Fatalf("caller session revoked on own password change: %d", rec.Code)
	}
	if rec := a.get("/api/home", otherSess); rec.Code != http.StatusUnauthorized {
		t.Fatalf("other session survived password change: %d", rec.Code)
	}

	if rec := a.post("/api/signin/password", url.Values{"email": {"baker@example.com"}, "password": {"baker-pass-123"}}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old password still worked: %d", rec.Code)
	}
	rec := a.post("/api/signin/password", url.Values{"email": {"baker@example.com"}, "password": {"baker-pass-456"}}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("password sign in: %d %s", rec.Code, rec.Body.String())
	}
	var newSess string
	for _, c := range rec.Result().Cookies() {
		if c.Name == ui.CookieName && c.Value != "" {
			newSess = c.Value
		}
	}
	if newSess == "" {
		t.Fatal("password sign in set no session cookie")
	}

	if rec := a.post("/api/access/password", url.Values{"email": {"lan@example.com"}, "password": {"hacked-1234"}}, member); rec.Code != http.StatusForbidden {
		t.Fatalf("member reset operator password: %d", rec.Code)
	}
	if rec := a.post("/api/access/password", url.Values{"email": {"baker@example.com"}, "password": {"reset-by-op-1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("operator reset password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.get("/api/home", newSess); rec.Code != http.StatusUnauthorized {
		t.Fatalf("target session survived operator password reset: %d", rec.Code)
	}
	if rec := a.post("/api/signin/password", url.Values{"email": {"baker@example.com"}, "password": {"reset-by-op-1"}}, ""); rec.Code != http.StatusOK {
		t.Fatalf("sign in after operator reset: %d %s", rec.Code, rec.Body.String())
	}

	accessBody := a.get("/api/access", op).Body.String()
	if strings.Contains(accessBody, "pbkdf2-sha256") || strings.Contains(accessBody, "password_hash") {
		t.Fatalf("/api/access leaked password hash: %s", accessBody)
	}
}

func TestPasswordRateLimitAndConcurrency(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	if rec := a.post("/api/account/password", url.Values{"password": {"lan-secret-123"}}, op); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}

	var wg sync.WaitGroup
	codes := make(chan int, 20)
	for range 20 {
		wg.Go(func() {
			rec := a.post("/api/signin/password", url.Values{"email": {"lan@example.com"}, "password": {"wrong-pass"}}, "")
			codes <- rec.Code
		})
	}
	wg.Wait()
	close(codes)
	unauth, limited := 0, 0
	for code := range codes {
		switch code {
		case http.StatusUnauthorized:
			unauth++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("unexpected concurrent sign-in status: %d", code)
		}
	}
	if unauth != 10 || limited != 10 {
		t.Fatalf("concurrent burst: unauth=%d limited=%d, want 10 and 10", unauth, limited)
	}
	rec := a.post("/api/signin/password", url.Values{"email": {"lan@example.com"}, "password": {"lan-secret-123"}}, "")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("after 10 failures: %d %s, want 429", rec.Code, rec.Body.String())
	}

	member := a.member(op, "rate@example.com", "bakery-blog", "viewer")
	if rec := a.post("/api/account/password", url.Values{"password": {"rate-secret-1"}}, member); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	for i := range 10 {
		rec := a.post("/api/account/password", url.Values{"current": {"wrong-current"}, "password": {"next-secret-2"}}, member)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("change attempt %d: %d %s, want 400", i+1, rec.Code, rec.Body.String())
		}
	}
	if rec := a.post("/api/account/password", url.Values{"current": {"rate-secret-1"}, "password": {"next-secret-2"}}, member); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("changeOwnPassword after 10 failures: %d %s, want 429", rec.Code, rec.Body.String())
	}
}

func TestInviteWithPasswordAllowsImmediateSignIn(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	rec := a.post("/api/access/invite", url.Values{
		"email": {"invited@example.com"}, "product": {"bakery-blog"}, "level": {"viewer"}, "password": {"initial-pw-99"},
	}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("invite with password: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/signin/password", url.Values{"email": {"invited@example.com"}, "password": {"initial-pw-99"}}, ""); rec.Code != http.StatusOK {
		t.Fatalf("sign in with invited password: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTailscaleAutoLoginAndSignOutOptOut(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.operator()

	reqWith := func(method, path, remote, tsUser string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, a.origin+path, nil)
		req.RemoteAddr = remote
		if tsUser != "" {
			req.Header.Set("Tailscale-User-Login", tsUser)
		}
		if method == http.MethodPost {
			req.Header.Set("Origin", a.origin)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		a.srv.ServeHTTP(rec, req)
		return rec
	}

	if s := decode[struct{ SignedIn, TailscaleAutoSignIn bool }](t, reqWith(http.MethodGet, "/api/session", "127.0.0.1:1234", "lan@example.com")); s.SignedIn || s.TailscaleAutoSignIn {
		t.Fatal("Tailscale header accepted when TrustTailscale=false")
	}

	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, TrustTailscale: true, Log: a.log, T12: "true"}).Handler()

	if s := decode[struct{ SignedIn, TailscaleAutoSignIn bool }](t, reqWith(http.MethodGet, "/api/session", "192.0.2.1:1234", "lan@example.com")); s.SignedIn || s.TailscaleAutoSignIn {
		t.Fatal("Tailscale header accepted from non-loopback RemoteAddr")
	}

	dupReq := httptest.NewRequest(http.MethodGet, a.origin+"/api/session", nil)
	dupReq.RemoteAddr = "127.0.0.1:1234"
	dupReq.Header.Add("Tailscale-User-Login", "lan@example.com")
	dupReq.Header.Add("Tailscale-User-Login", "other@example.com")
	dupRec := httptest.NewRecorder()
	a.srv.ServeHTTP(dupRec, dupReq)
	if s := decode[struct {
		Tailscale           string
		TailscaleAutoSignIn bool
	}](t, dupRec); s.Tailscale != "" || s.TailscaleAutoSignIn {
		t.Fatalf("duplicate Tailscale header accepted: %+v", s)
	}

	unk := decode[struct {
		SignedIn            bool
		Tailscale           string
		TailscaleAutoSignIn bool
	}](t, reqWith(http.MethodGet, "/api/session", "127.0.0.1:1234", "stranger@example.com"))
	if unk.SignedIn || unk.TailscaleAutoSignIn || unk.Tailscale != "stranger@example.com" {
		t.Fatalf("unknown tailscale user: %+v", unk)
	}
	if rec := reqWith(http.MethodPost, "/api/signin/tailscale", "127.0.0.1:1234", "stranger@example.com"); rec.Code != http.StatusForbidden {
		t.Fatalf("unknown tailscale signin: %d %s", rec.Code, rec.Body.String())
	}

	stBefore, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	sessionsBefore := len(stBefore.Sessions)

	rec := reqWith(http.MethodGet, "/api/session", "127.0.0.1:1234", "lan@example.com")
	s := decode[struct {
		SignedIn            bool
		Tailscale           string
		TailscaleAutoSignIn bool
	}](t, rec)
	if s.SignedIn || !s.TailscaleAutoSignIn || s.Tailscale != "lan@example.com" {
		t.Fatalf("tailscale session hint: %+v", s)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == ui.CookieName && c.Value != "" {
			t.Fatal("GET /api/session set a session cookie")
		}
	}
	stAfter, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(stAfter.Sessions) != sessionsBefore {
		t.Fatalf("GET /api/session created a session: before=%d after=%d", sessionsBefore, len(stAfter.Sessions))
	}

	postRec := reqWith(http.MethodPost, "/api/signin/tailscale", "127.0.0.1:1234", "lan@example.com")
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST /api/signin/tailscale: %d %s", postRec.Code, postRec.Body.String())
	}
	var sessCookie *http.Cookie
	for _, c := range postRec.Result().Cookies() {
		if c.Name == ui.CookieName && c.Value != "" {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatal("tailscale signin set no session cookie")
	}
	sessInfo := decode[struct {
		SignedIn, Operator bool
		Email, CSRF        string
	}](t, reqWith(http.MethodGet, "/api/session", "127.0.0.1:1234", "lan@example.com", sessCookie))
	if !sessInfo.SignedIn || !sessInfo.Operator || sessInfo.Email != "lan@example.com" || sessInfo.CSRF == "" {
		t.Fatalf("tailscale signed-in session: %+v", sessInfo)
	}

	outReq := httptest.NewRequest(http.MethodPost, a.origin+"/api/signout", nil)
	outReq.RemoteAddr = "127.0.0.1:1234"
	outReq.Header.Set("Origin", a.origin)
	outReq.Header.Set("X-CSRF-Token", sessInfo.CSRF)
	outReq.AddCookie(sessCookie)
	outRec := httptest.NewRecorder()
	a.srv.ServeHTTP(outRec, outReq)
	if outRec.Code != http.StatusOK {
		t.Fatalf("signout: %d %s", outRec.Code, outRec.Body.String())
	}
	var optOut *http.Cookie
	for _, c := range outRec.Result().Cookies() {
		if c.Name == ui.TailscaleOptOutCookie && c.Value == "1" {
			optOut = c
		}
	}
	if optOut == nil {
		t.Fatal("signout did not set TailscaleOptOutCookie")
	}

	afterOut := decode[struct {
		SignedIn            bool
		Tailscale           string
		TailscaleAutoSignIn bool
	}](t, reqWith(http.MethodGet, "/api/session", "127.0.0.1:1234", "lan@example.com", optOut))
	if afterOut.SignedIn || afterOut.TailscaleAutoSignIn || afterOut.Tailscale != "lan@example.com" {
		t.Fatalf("after signout: %+v, want signedIn=false tailscaleAutoSignIn=false tailscale=lan@example.com", afterOut)
	}

	back := reqWith(http.MethodPost, "/api/signin/tailscale", "127.0.0.1:1234", "lan@example.com", optOut)
	if back.Code != http.StatusOK {
		t.Fatalf("explicit tailscale signin: %d %s", back.Code, back.Body.String())
	}
	var cleared bool
	for _, c := range back.Result().Cookies() {
		if c.Name == ui.TailscaleOptOutCookie && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("explicit tailscale signin did not clear opt-out cookie")
	}
}

func TestTailscaleAccountAndAccessFlows(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, TrustTailscale: true, Log: a.log, T12: "true"}).Handler()
	op := a.operator()
	member := a.member(op, "baker@example.com", "bakery-blog", "viewer")

	reqTS := func(method, path, remote, tsUser string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		var body *strings.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		} else {
			body = strings.NewReader("")
		}
		r := httptest.NewRequest(method, a.origin+path, body)
		r.RemoteAddr = remote
		if method != http.MethodGet {
			r.Header.Set("Origin", a.origin)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if tsUser != "" {
			r.Header.Set("Tailscale-User-Login", tsUser)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		a.srv.ServeHTTP(rec, r)
		return rec
	}

	var sessCookie = &http.Cookie{Name: ui.CookieName, Value: member}
	ms := decode[struct {
		SignedIn         bool
		Email            string
		CurrentTailscale string
		CSRF             string
	}](t, reqTS(http.MethodGet, "/api/session", "127.0.0.1:1234", "baker-ts@github", nil, sessCookie))
	if !ms.SignedIn || ms.CurrentTailscale != "baker-ts@github" {
		t.Fatalf("signed-in session with unlinked tailscale = %+v", ms)
	}
	linkReq := httptest.NewRequest(http.MethodPost, a.origin+"/api/account/tailscale", strings.NewReader(""))
	linkReq.RemoteAddr = "127.0.0.1:1234"
	linkReq.Header.Set("Origin", a.origin)
	linkReq.Header.Set("X-CSRF-Token", ms.CSRF)
	linkReq.Header.Set("Tailscale-User-Login", "baker-ts@github")
	linkReq.AddCookie(sessCookie)
	linkRec := httptest.NewRecorder()
	a.srv.ServeHTTP(linkRec, linkReq)
	if linkRec.Code != http.StatusOK {
		t.Fatalf("self link tailscale: %d %s", linkRec.Code, linkRec.Body.String())
	}
	msAfter := decode[struct {
		Tailscale        string
		CurrentTailscale string
	}](t, reqTS(http.MethodGet, "/api/session", "127.0.0.1:1234", "baker-ts@github", nil, sessCookie))
	if msAfter.Tailscale != "baker-ts@github" || msAfter.CurrentTailscale != "" {
		t.Fatalf("after self link: %+v", msAfter)
	}

	if rec := a.post("/api/access/tailscale", url.Values{"email": {"lan@example.com"}, "login": {"baker-ts@github"}}, op); rec.Code != http.StatusConflict {
		t.Fatalf("claimed tailscale on /api/access/tailscale: %d %s, want 409", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/access/invite", url.Values{"email": {"dup@example.com"}, "product": {"bakery-blog"}, "level": {"viewer"}, "tailscale": {"baker-ts@github"}}, op); rec.Code != http.StatusConflict {
		t.Fatalf("claimed tailscale on /api/access/invite: %d %s, want 409", rec.Code, rec.Body.String())
	}

	if rec := a.post("/api/access/invite", url.Values{
		"email":     {"anh@example.com"},
		"product":   {"bakery-blog"},
		"level":     {"editor"},
		"tailscale": {"anh-ts@github"},
	}, op); rec.Code != http.StatusOK {
		t.Fatalf("invite with tailscale: %d %s", rec.Code, rec.Body.String())
	}
	anhHint := decode[struct {
		SignedIn            bool
		Tailscale           string
		TailscaleAutoSignIn bool
	}](t, reqTS(http.MethodGet, "/api/session", "127.0.0.1:1234", "anh-ts@github", nil))
	if anhHint.SignedIn || !anhHint.TailscaleAutoSignIn || anhHint.Tailscale != "anh-ts@github" {
		t.Fatalf("invited tailscale hint = %+v", anhHint)
	}
	if rec := reqTS(http.MethodPost, "/api/signin/tailscale", "127.0.0.1:1234", "anh-ts@github", nil); rec.Code != http.StatusOK {
		t.Fatalf("invited tailscale signin: %d %s", rec.Code, rec.Body.String())
	}

	askRec := reqTS(http.MethodPost, "/api/signup", "127.0.0.1:1234", "bela-ts@github", url.Values{"email": {"bela@example.com"}})
	if askRec.Code != http.StatusOK {
		t.Fatalf("signup over tailscale: %d %s", askRec.Code, askRec.Body.String())
	}
	var askCookie *http.Cookie
	for _, c := range askRec.Result().Cookies() {
		if c.Name == ui.CookieName {
			askCookie = c
		}
	}
	pendingSession := decode[struct {
		SignedIn            bool
		TailscaleAutoSignIn bool
		Pending             *struct{ Email, Code string }
	}](t, reqTS(http.MethodGet, "/api/session", "127.0.0.1:1234", "baker-ts@github", nil, askCookie))
	if pendingSession.SignedIn || pendingSession.TailscaleAutoSignIn || pendingSession.Pending == nil {
		t.Fatalf("pending session while signed out over Tailscale: %+v", pendingSession)
	}

	acc := decode[struct {
		Pending []struct {
			Email     string
			Code      string
			Tailscale string
		}
	}](t, a.get("/api/access", op))
	if len(acc.Pending) != 1 || acc.Pending[0].Tailscale != "bela-ts@github" {
		t.Fatalf("pending = %+v, want bela-ts@github", acc.Pending)
	}
	if rec := a.post("/api/access/approve", url.Values{"email": {"bela@example.com"}, "code": {acc.Pending[0].Code}}, op); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	belaHint := decode[struct {
		SignedIn            bool
		Tailscale           string
		TailscaleAutoSignIn bool
	}](t, reqTS(http.MethodGet, "/api/session", "127.0.0.1:1234", "bela-ts@github", nil))
	if belaHint.SignedIn || !belaHint.TailscaleAutoSignIn {
		t.Fatalf("approved tailscale hint = %+v", belaHint)
	}
	if rec := reqTS(http.MethodPost, "/api/signin/tailscale", "127.0.0.1:1234", "bela-ts@github", nil); rec.Code != http.StatusOK {
		t.Fatalf("approved tailscale signin: %d %s", rec.Code, rec.Body.String())
	}
}

func TestConfirmRejectsReservedProductNames(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	for _, slug := range []string{"home", "cache", "tmp", "src", "releases", "current"} {
		if rec := a.post("/api/r/"+bakeryReq+"/confirm", url.Values{"name": {slug}}, op); rec.Code != http.StatusConflict {
			t.Fatalf("confirm with reserved name %q: %d %s, want 409", slug, rec.Code, rec.Body.String())
		}
	}
}
