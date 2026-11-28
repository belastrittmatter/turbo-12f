package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

// A known address costs the access lock and a disk write that an unknown one does not, so the answer must come
// before that work: with the lock held elsewhere the answer still comes at once, and the mail follows when the
// lock is free.
func TestSignInAnswersAtOnceWhateverTheLinkCostsAndTheMailStillComes(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.operator()
	type mail struct{ to, body string }
	mailed := make(chan mail, 1)
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log,
		Mail: func(to, subject, body string) error { mailed <- mail{to, body}; return nil }}).Handler()

	lock, err := os.OpenFile(filepath.Join(a.acc.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}

	answered := make(chan int, 1)
	go func() {
		answered <- a.post("/api/signin", url.Values{"email": {"lan@example.com"}}, "").Code
	}()
	select {
	case code := <-answered:
		if code != http.StatusOK {
			t.Fatalf("sign-in answered %d", code)
		}
	case <-time.After(2 * time.Second):
		_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
		t.Fatal("the sign-in waited for the access lock: a known address answers slower than an unknown one")
	}

	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-mailed:
		if m.to != "lan@example.com" || !strings.Contains(m.body, base+"/link?t=") {
			t.Fatalf("mail %+v: want the sign-in link for lan@example.com", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no mail after the lock was free")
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
	other := access.Store{Dir: a.acc.Dir, Now: a.clk.now}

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
