package access

import (
	"errors"
	"testing"
	"time"
)

// addPasswordless makes an account with no password, no Tailscale login, by signing up on the factory's own machine.
func addPasswordless(t *testing.T, s Store, _ User, email string) User {
	t.Helper()
	if _, err := s.SignUp(email, SignUpOptions{Local: true}); err != nil {
		t.Fatal(err)
	}
	return userOf(t, s, email)
}

func TestSignInGitHubLinksByVerifiedEmailThenKnowsTheIdNotTheLogin(t *testing.T) {
	s, op := newAccountStore(t)
	sid, err := s.SignInGitHub(GitHubIdentity{ID: 42, Login: "op-gh", Emails: []string{"Other@example.com", " OP@example.com "}}, SignUpOptions{})
	if err != nil {
		t.Fatalf("first sign-in: %v", err)
	}
	if u, ok, err := s.User(sid); err != nil || !ok || u.Email != op.Email {
		t.Fatalf("session user = %+v ok=%v err=%v", u, ok, err)
	}
	u := userOf(t, s, op.Email)
	if u.GitHubID != 42 || u.GitHubLogin != "op-gh" || u.GitHubLinked == 0 {
		t.Fatalf("not linked: %+v", u)
	}

	// Renamed on GitHub and the address is gone: the id still finds the account.
	sid, err = s.SignInGitHub(GitHubIdentity{ID: 42, Login: "renamed", Emails: []string{"elsewhere@example.com"}}, SignUpOptions{})
	if err != nil {
		t.Fatalf("returning sign-in: %v", err)
	}
	if got, _, _ := s.User(sid); got.Email != op.Email {
		t.Fatalf("returning user = %s", got.Email)
	}
	if got := userOf(t, s, op.Email); got.GitHubID != 42 || got.GitHubLogin != "renamed" {
		t.Fatalf("login not refreshed: %+v", got)
	}
}

func TestSignInGitHubCreatesTheAccountOfAnUnknownPerson(t *testing.T) {
	s, _ := newAccountStore(t)
	sid, err := s.SignInGitHub(GitHubIdentity{ID: 7, Login: "newbie", Emails: []string{"New@example.com", "second@example.com"}}, SignUpOptions{})
	if err != nil || sid == "" {
		t.Fatalf("sid=%q err=%v", sid, err)
	}
	u, ok, err := s.User(sid)
	if err != nil || !ok || u.Email != "new@example.com" {
		t.Fatalf("session user = %+v ok=%v err=%v", u, ok, err)
	}
	if u.Operator || u.GitHubID != 7 || u.GitHubLogin != "newbie" || !u.NeedsOnboarding || u.HasPassword() {
		t.Fatalf("new account = %+v", u)
	}
	st := mustRead(t, s)
	if _, ok := st.user("second@example.com"); ok {
		t.Fatal("an account was made for the second address too")
	}
	again, err := s.SignInGitHub(GitHubIdentity{ID: 7, Login: "newbie", Emails: []string{"gone@example.com"}}, SignUpOptions{})
	if err != nil || again == "" {
		t.Fatalf("second sign-in: %v", err)
	}
	if got, _, _ := s.User(again); got.Email != "new@example.com" {
		t.Fatalf("second sign-in reached %s", got.Email)
	}
}

func TestSignInGitHubWithoutUsableEmailIsRefused(t *testing.T) {
	s, _ := newAccountStore(t)
	for _, emails := range [][]string{nil, {"12345+someone@users.noreply.github.com"}} {
		if _, err := s.SignInGitHub(GitHubIdentity{ID: 8, Login: "x", Emails: emails}, SignUpOptions{}); !errors.Is(err, ErrGitHubNoEmail) {
			t.Fatalf("emails %v: err = %v, want ErrGitHubNoEmail", emails, err)
		}
	}
	if len(mustRead(t, s).Users) != 1 {
		t.Fatal("an account was made without an address")
	}
}

func TestSignInGitHubRefusesAddressOfAccountLinkedToAnotherGitHub(t *testing.T) {
	s, op := newAccountStore(t)
	if err := s.LinkGitHub(op, GitHubIdentity{ID: 1, Login: "owner"}); err != nil {
		t.Fatal(err)
	}
	sid, err := s.SignInGitHub(GitHubIdentity{ID: 2, Login: "impostor", Emails: []string{op.Email}}, SignUpOptions{})
	if !errors.Is(err, ErrGitHubOther) || sid != "" {
		t.Fatalf("sid=%q err=%v, want ErrGitHubOther", sid, err)
	}
	if got := userOf(t, s, op.Email); got.GitHubID != 1 {
		t.Fatalf("link changed to %d", got.GitHubID)
	}
}

func TestLinkAndUnlinkGitHubRules(t *testing.T) {
	s, op := newAccountStore(t)
	bob := addPasswordless(t, s, op, "bob@example.com")

	if err := s.LinkGitHub(bob, GitHubIdentity{ID: 10, Login: "bob-gh"}); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkGitHub(op, GitHubIdentity{ID: 10, Login: "bob-gh"}); !errors.Is(err, ErrGitHubClaimed) {
		t.Fatalf("link to another account's GitHub id: %v", err)
	}
	if err := s.LinkGitHub(bob, GitHubIdentity{ID: 11, Login: "other"}); !errors.Is(err, ErrGitHubOther) {
		t.Fatalf("second GitHub account on one account: %v", err)
	}
	if err := s.LinkGitHub(bob, GitHubIdentity{ID: 10, Login: "bob-renamed"}); err != nil {
		t.Fatalf("linking the same GitHub account again: %v", err)
	}
	if got := userOf(t, s, bob.Email); got.GitHubLogin != "bob-renamed" {
		t.Fatalf("login = %q", got.GitHubLogin)
	}

	// Bob has no password and no Tailscale login: without mail, GitHub is his only way in.
	if err := s.UnlinkGitHub(bob, false); !errors.Is(err, ErrLastSignIn) {
		t.Fatalf("unlink last way in: %v", err)
	}
	if got := userOf(t, s, bob.Email); got.GitHubID != 10 {
		t.Fatal("refused unlink still removed the link")
	}
	if err := s.UnlinkGitHub(bob, true); err != nil {
		t.Fatalf("unlink with email links available: %v", err)
	}
	if got := userOf(t, s, bob.Email); got.GitHubID != 0 || got.GitHubLogin != "" || got.GitHubLinked != 0 {
		t.Fatalf("still linked: %+v", got)
	}

	// An account with a password can always unlink; the id is free for someone else afterwards.
	if err := s.LinkGitHub(op, GitHubIdentity{ID: 10, Login: "bob-gh"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UnlinkGitHub(op, false); err != nil {
		t.Fatalf("unlink with a password: %v", err)
	}
	if err := s.UnlinkGitHub(op, false); err != nil {
		t.Fatalf("unlinking twice: %v", err)
	}
}

func TestGitHubStateIsSingleUseAndExpires(t *testing.T) {
	s, op := newAccountStore(t)
	state, verifier, err := s.BeginGitHub(GitHubIntentLink, op.Email)
	if err != nil || state == "" || verifier == "" {
		t.Fatalf("BeginGitHub: %q %q %v", state, verifier, err)
	}
	if _, ok, _ := s.TakeGitHub(state + "x"); ok {
		t.Fatal("a different state was accepted")
	}
	g, ok, err := s.TakeGitHub(state)
	if err != nil || !ok || g.Intent != GitHubIntentLink || g.Email != op.Email || g.Verifier != verifier {
		t.Fatalf("TakeGitHub = %+v ok=%v err=%v", g, ok, err)
	}
	if _, ok, _ := s.TakeGitHub(state); ok {
		t.Fatal("a state worked twice")
	}

	state, _, err = s.BeginGitHub(GitHubIntentSignIn, "")
	if err != nil {
		t.Fatal(err)
	}
	late := s
	late.Now = func() time.Time { return time.Now().Add(GitHubStateTTL + time.Minute) }
	if _, ok, _ := late.TakeGitHub(state); ok {
		t.Fatal("an expired state was accepted")
	}
	if _, _, err := s.BeginGitHub("bogus", ""); !errors.Is(err, ErrBadInput) {
		t.Fatalf("bad intent: %v", err)
	}
}

func TestGitHubStateIsNotASignInLink(t *testing.T) {
	s, op := newAccountStore(t)
	state, _, err := s.BeginGitHub(GitHubIntentLink, op.Email)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Redeem(state, "", ""); !errors.Is(err, ErrLink) {
		t.Fatalf("the GitHub state redeemed as a sign-in link: %v", err)
	}
}
