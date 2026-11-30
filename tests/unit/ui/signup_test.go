package ui_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type sessionPayload struct {
	SignedIn, Operator, Bootstrap, SignUp bool
	Email                                 string
}

// signUp posts the sign-up form and reports the session cookie it set, if any.
func (a *app) signUp(email string) (string, bool) {
	a.t.Helper()
	rec := a.post("/api/signup", url.Values{"email": {email}}, "")
	if rec.Code != http.StatusOK {
		a.t.Fatalf("sign up %s: %d %s", email, rec.Code, rec.Body.String())
	}
	signedIn := decode[struct{ SignedIn bool }](a.t, rec).SignedIn
	for _, c := range rec.Result().Cookies() {
		if c.Name == ui.CookieName && c.Value != "" && c.HttpOnly {
			return c.Value, signedIn
		}
	}
	return "", signedIn
}

// A factory that cannot mail and is not on the person's own machine cannot prove an email address, so it offers
// GitHub sign-up only; the page hides the email form.
func TestAFactoryThatCannotProveAnAddressRefusesEmailSignUp(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.operator()
	if s := decode[sessionPayload](t, a.get("/api/session", "")); s.SignUp || s.Bootstrap {
		t.Fatalf("session = %+v", s)
	}
	if rec := a.post("/api/signup", url.Values{"email": {"hoa@example.com"}}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("sign-up without a way to prove the address: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/signup", url.Values{"email": {"not an address"}}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("a bad address: %d", rec.Code)
	}
}

// With mail the address is proved before the account exists, and the page answers the same for an address that
// already has an account.
func TestSignUpWithMailMakesTheAccountWhenTheLinkIsUsed(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.operator()
	type mail struct{ to, subject, body string }
	mailed := make(chan mail, 4)
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log,
		Mail: func(to, subject, body string) error { mailed <- mail{to, subject, body}; return nil }}).Handler()
	if s := decode[sessionPayload](t, a.get("/api/session", "")); !s.SignUp {
		t.Fatalf("a factory that mails does not offer sign-up: %+v", s)
	}
	fresh := a.post("/api/signup", url.Values{"email": {"hoa@example.com"}, "password": {"hoa-secret-123"}}, "")
	known := a.post("/api/signup", url.Values{"email": {"lan@example.com"}}, "")
	if fresh.Code != http.StatusOK || fresh.Body.String() != known.Body.String() {
		t.Fatalf("sign-up answered %d %q for a new address and %d %q for a known one", fresh.Code, fresh.Body.String(), known.Code, known.Body.String())
	}
	got := map[string]mail{}
	for range 2 {
		select {
		case m := <-mailed:
			got[m.to] = m
		case <-time.After(10 * time.Second):
			t.Fatal("a mail is missing")
		}
	}
	m := linkRe.FindStringSubmatch(got["hoa@example.com"].body)
	if m == nil || !strings.Contains(got["hoa@example.com"].subject, "Confirm") || linkRe.FindStringSubmatch(got["lan@example.com"].body) == nil {
		t.Fatalf("mails: %+v", got)
	}
	if st, _ := a.acc.Read(); len(st.Users) != 1 {
		t.Fatalf("an account exists before its address was proved: %+v", st.Users)
	}
	hoa := a.signIn(m[1], "")
	if s := decode[sessionPayload](t, a.get("/api/session", hoa)); !s.SignedIn || s.Email != "hoa@example.com" || s.Operator {
		t.Fatalf("the new account's session: %+v", s)
	}
	if rec := a.post("/api/signin/password", url.Values{"email": {"hoa@example.com"}, "password": {"hoa-secret-123"}}, ""); rec.Code != http.StatusOK {
		t.Fatalf("the chosen password: %d %s", rec.Code, rec.Body.String())
	}
}

func TestOnALocalFactoryTheFirstPersonToSignUpBecomesTheOperatorAndOthersSignUpToo(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.origin = "http://127.0.0.1:8790"
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: a.origin, Log: a.log, T12: "true"}).Handler()
	if s := decode[sessionPayload](t, a.get("/api/session", "")); !s.Bootstrap || !s.SignUp {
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
	kim, signedIn := a.signUp("kim@example.com")
	if !signedIn {
		t.Fatal("a second person could not sign up")
	}
	if s := decode[sessionPayload](t, a.get("/api/session", kim)); !s.SignedIn || s.Operator || s.Email != "kim@example.com" {
		t.Fatalf("second person: %+v", s)
	}
}

func TestALocalFactoryReachedThroughAnotherHostDoesNotMakeTheFirstSignUpTheOperator(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.origin = "http://evil.test:8790"
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: "http://127.0.0.1:8790", Log: a.log, T12: "true"}).Handler()
	if s := decode[sessionPayload](t, a.get("/api/session", "")); s.Bootstrap || s.SignUp {
		t.Fatalf("a request through another host is offered local sign-up: %+v", s)
	}
	if rec := a.post("/api/signup", url.Values{"email": {"eve@example.com"}}, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("a sign-up through another host: %d", rec.Code)
	}
	st, err := a.acc.Read()
	if err != nil {
		t.Fatal(err)
	}
	if st.HasOperator() || len(st.Users) != 0 {
		t.Fatalf("a sign-up through another host made an account: %+v", st.Users)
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
