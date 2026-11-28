package ui_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type sessionPayload struct {
	SignedIn, Operator, Bootstrap bool
	Email                         string
	Pending                       *struct{ Email, Code string }
}

func (a *app) signUp(email string) (string, bool) {
	a.t.Helper()
	rec := a.post("/api/signup", url.Values{"email": {email}}, "")
	if rec.Code != http.StatusOK {
		a.t.Fatalf("sign up %s: %d %s", email, rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == ui.CookieName && c.Value != "" && c.HttpOnly {
			return c.Value, decode[struct{ SignedIn bool }](a.t, rec).SignedIn
		}
	}
	a.t.Fatalf("sign up %s set no session cookie", email)
	return "", false
}

func TestSomeoneAsksForAccessAndAnOperatorLetsThemInWithTheCode(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	if s := decode[sessionPayload](t, a.get("/api/session", "")); s.Bootstrap {
		t.Fatal("a factory that is not local offers to make the visitor the Operator")
	}
	hoa, signedIn := a.signUp("hoa@example.com")
	if signedIn {
		t.Fatal("asking for access signed in")
	}
	s := decode[sessionPayload](t, a.get("/api/session", hoa))
	if s.SignedIn || s.Pending == nil || s.Pending.Email != "hoa@example.com" || len(s.Pending.Code) != 6 {
		t.Fatalf("waiting session: %+v", s)
	}
	if rec := a.get("/api/home", hoa); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a waiting session opened the home page: %d", rec.Code)
	}
	page := decode[struct {
		Pending []struct {
			Email, Code string
			Created     float64
		}
	}](t, a.get("/api/access", op))
	if len(page.Pending) != 1 || page.Pending[0].Email != "hoa@example.com" || page.Pending[0].Code != s.Pending.Code || page.Pending[0].Created == 0 {
		t.Fatalf("the Operator sees %+v", page.Pending)
	}
	if rec := a.post("/api/access/approve", url.Values{"email": {"hoa@example.com"}, "code": {"ZZZZZZ"}}, op); rec.Code != http.StatusConflict {
		t.Fatalf("approve with a wrong code: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/access/approve", url.Values{"email": {"hoa@example.com"}, "code": {s.Pending.Code}}, op); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	if s := decode[sessionPayload](t, a.get("/api/session", hoa)); !s.SignedIn || s.Email != "hoa@example.com" || s.Operator {
		t.Fatalf("approved session: %+v", s)
	}

	kim, _ := a.signUp("kim@example.com")
	if rec := a.post("/api/access/approve", url.Values{"email": {"kim@example.com"}, "code": {"ABCDEF"}}, hoa); rec.Code != http.StatusForbidden {
		t.Fatalf("a Member approved: %d", rec.Code)
	}
	if rec := a.post("/api/access/deny", url.Values{"email": {"kim@example.com"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("deny: %d %s", rec.Code, rec.Body.String())
	}
	if s := decode[sessionPayload](t, a.get("/api/session", kim)); s.SignedIn || s.Pending != nil {
		t.Fatalf("denied session: %+v", s)
	}

	lin, _ := a.signUp("lin@example.com")
	if rec := a.raw(http.MethodPost, "/api/signup/cancel", nil, lin, map[string]string{"Origin": base}); rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d", rec.Code)
	}
	if s := decode[sessionPayload](t, a.get("/api/session", lin)); s.Pending != nil {
		t.Fatalf("a withdrawn ask still waits: %+v", s)
	}
	if rec := a.post("/api/signup", url.Values{"email": {"not an address"}}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("a bad address: %d", rec.Code)
	}
}

func TestOnALocalFactoryTheFirstPersonToSignUpBecomesTheOperator(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.origin = "http://127.0.0.1:8790"
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: a.origin, Log: a.log, T12: "true"}).Handler()
	if s := decode[sessionPayload](t, a.get("/api/session", "")); !s.Bootstrap {
		t.Fatalf("a local factory without an Operator: %+v", s)
	}
	lan, signedIn := a.signUp("lan@example.com")
	if !signedIn {
		t.Fatal("the first person to sign up was not signed in")
	}
	if s := decode[sessionPayload](t, a.get("/api/session", lan)); !s.SignedIn || !s.Operator {
		t.Fatalf("first person: %+v", s)
	}
	if s := decode[sessionPayload](t, a.get("/api/session", "")); s.Bootstrap {
		t.Fatal("the factory still offers the Operator role")
	}
	if _, signedIn := a.signUp("kim@example.com"); signedIn {
		t.Fatal("a second person signed in without approval")
	}
}

func TestALocalFactoryReachedThroughAnotherHostDoesNotMakeTheFirstSignUpTheOperator(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.origin = "http://evil.test:8790"
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: "http://127.0.0.1:8790", Log: a.log, T12: "true"}).Handler()
	if s := decode[sessionPayload](t, a.get("/api/session", "")); s.Bootstrap {
		t.Fatal("a request through another host is offered the Operator role")
	}
	if _, signedIn := a.signUp("eve@example.com"); signedIn {
		t.Fatal("a sign-up through another host was signed in")
	}
	st, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	if st.HasOperator() {
		t.Fatalf("a sign-up through another host made an Operator: %+v", st.Users)
	}
}

func TestTheAccessPageMarksExistingAccountsAndAnOperatorDeniesEveryone(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	member := a.member(op, "minh@example.com", "bakery-blog", "viewer")
	a.signUp("hoa@example.com")
	a.signUp("minh@example.com")
	a.signUp("lan@example.com")
	page := decode[struct {
		Pending []struct {
			Email              string
			Existing, Operator bool
		}
	}](t, a.get("/api/access", op))
	got := map[string][2]bool{}
	for _, p := range page.Pending {
		got[p.Email] = [2]bool{p.Existing, p.Operator}
	}
	want := map[string][2]bool{"hoa@example.com": {false, false}, "minh@example.com": {true, false}, "lan@example.com": {true, true}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("existing/operator: %v, want %v", got, want)
	}
	if rec := a.post("/api/access/deny-all", nil, member); rec.Code != http.StatusForbidden {
		t.Fatalf("a Member denied all: %d", rec.Code)
	}
	if rec := a.raw(http.MethodPost, "/api/access/deny-all", nil, op, map[string]string{"Origin": base}); rec.Code != http.StatusForbidden {
		t.Fatalf("deny all without the CSRF token: %d", rec.Code)
	}
	if rec := a.post("/api/access/deny-all", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("deny all: %d %s", rec.Code, rec.Body.String())
	}
	if p := decode[struct{ Pending []struct{ Email string } }](t, a.get("/api/access", op)); len(p.Pending) != 0 {
		t.Fatalf("still waiting after deny all: %+v", p.Pending)
	}
}

func TestOnlyLoopbackAddressesAreLocal(t *testing.T) {
	t.Parallel()
	for base, want := range map[string]bool{
		"http://127.0.0.1:8790":        true,
		"http://localhost:8790":        true,
		"http://[::1]:8790":            true,
		"https://factory.example.com":  false,
		"http://192.168.1.20:8790":     false,
		"http://localhost.example.com": false,
	} {
		if got := ui.Local(base); got != want {
			t.Errorf("Local(%q) = %v, want %v", base, got, want)
		}
	}
}
