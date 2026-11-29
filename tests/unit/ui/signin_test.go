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

// A known address costs a database write that an unknown one does not, so the answer must come before that work
// and look the same either way; the mail follows for the known address only.
func TestSignInAnswersTheSameWhateverTheLinkCostsAndTheMailStillComes(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.operator()
	type mail struct{ to, body string }
	mailed := make(chan mail, 1)
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log,
		Mail: func(to, subject, body string) error { mailed <- mail{to, body}; return nil }}).Handler()

	known := a.post("/api/signin", url.Values{"email": {"lan@example.com"}}, "")
	unknown := a.post("/api/signin", url.Values{"email": {"nobody@example.com"}}, "")
	if known.Code != http.StatusOK || unknown.Code != http.StatusOK || known.Body.String() != unknown.Body.String() {
		t.Fatalf("sign-in answered %d %q for a known address and %d %q for an unknown one", known.Code, known.Body.String(), unknown.Code, unknown.Body.String())
	}
	select {
	case m := <-mailed:
		if m.to != "lan@example.com" || !strings.Contains(m.body, base+"/link?t=") {
			t.Fatalf("mail %+v: want the sign-in link for lan@example.com", m)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no mail after sign-in for a known address")
	}
}

func TestTheSessionEndpointSaysWhetherMailIsSetUp(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log,
		Mail: func(to, subject, body string) error { return nil }}).Handler()
	if s := decode[struct{ SignedIn, Mail bool }](t, a.get("/api/session", "")); s.SignedIn || !s.Mail {
		t.Fatalf("session with mail set up: %+v", s)
	}
}

func TestASignInLinkIsIssuedOncePerMinuteWhicheverProcessAsksAndAgainAfterwards(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.operator()
	other := access.Store{DB: a.acc.DB, Now: a.clk.now}

	if _, ok, err := a.acc.SignInLink("lan@example.com"); err != nil || !ok {
		t.Fatalf("first link: ok %v, %v", ok, err)
	}
	if _, ok, err := other.SignInLink("lan@example.com"); err != nil || ok {
		t.Fatalf("a second process asked within a minute: ok %v, %v; want no link", ok, err)
	}
	a.clk.t = a.clk.t.Add(access.SignInEvery - time.Second)
	if _, ok, _ := other.SignInLink("lan@example.com"); ok {
		t.Fatal("a link came before the minute was over")
	}
	a.clk.t = a.clk.t.Add(2 * time.Second)
	if _, ok, err := other.SignInLink("lan@example.com"); err != nil || !ok {
		t.Fatalf("after the minute: ok %v, %v; want a new link", ok, err)
	}
}
