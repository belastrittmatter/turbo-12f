package access

import (
	"errors"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func TestAnyoneCanSignUpOnTheFactorysOwnMachine(t *testing.T) {
	s, _ := newAccountStore(t)
	res, err := s.SignUp(" Kim@Example.com ", SignUpOptions{Password: "kim-secret-123", Local: true})
	if err != nil || res.SessionID == "" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	u, ok, err := s.User(res.SessionID)
	if err != nil || !ok || u.Email != "kim@example.com" || u.Operator || !u.NeedsOnboarding || !u.HasPassword() {
		t.Fatalf("new account = %+v ok=%v err=%v", u, ok, err)
	}
	if _, _, err := s.SignInPassword("kim@example.com", "kim-secret-123"); err != nil {
		t.Fatalf("password sign-in: %v", err)
	}
	if _, err := s.SignUp("kim@example.com", SignUpOptions{Password: "attacker-pass-9", Local: true}); err == nil {
		t.Fatal("signing up again with an existing address succeeded")
	}
	if _, _, err := s.SignInPassword("kim@example.com", "attacker-pass-9"); err == nil {
		t.Fatal("a second sign-up replaced the password")
	}
}

func TestSignUpWithoutMailOffMachineIsRefused(t *testing.T) {
	s, _ := newAccountStore(t)
	if _, err := s.SignUp("kim@example.com", SignUpOptions{}); !errors.Is(err, ErrNoMail) {
		t.Fatalf("err = %v, want ErrNoMail", err)
	}
	if _, err := s.SignUp("not an address", SignUpOptions{Local: true}); !errors.Is(err, ErrBadEmail) {
		t.Fatalf("err = %v, want ErrBadEmail", err)
	}
	if _, err := s.SignUp("kim@example.com", SignUpOptions{Local: true, Password: "short"}); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("err = %v, want ErrWeakPassword", err)
	}
}

func TestSignUpWithMailCreatesTheAccountOnlyWhenTheLinkIsUsed(t *testing.T) {
	s, _ := newAccountStore(t)
	res, err := s.SignUp("kim@example.com", SignUpOptions{Password: "kim-secret-123", Mail: true})
	if err != nil || res.Link == "" || res.SessionID != "" || res.Existing {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	st := mustRead(t, s)
	if _, ok := st.user("kim@example.com"); ok {
		t.Fatal("an account exists before the address was proved")
	}
	if _, _, err := s.SignInPassword("kim@example.com", "kim-secret-123"); err == nil {
		t.Fatal("the password worked before the address was proved")
	}
	// Asking again at once is answered the same but mails nothing more.
	if again, err := s.SignUp("kim@example.com", SignUpOptions{Mail: true}); err != nil || again.Link != "" || again.Existing {
		t.Fatalf("second sign-up = %+v err = %v", again, err)
	}
	sid, u, err := s.Redeem(res.Link, "", "")
	if err != nil || sid == "" || u.Email != "kim@example.com" || !u.NeedsOnboarding || u.Operator {
		t.Fatalf("redeem: sid=%q u=%+v err=%v", sid, u, err)
	}
	if _, _, err := s.SignInPassword("kim@example.com", "kim-secret-123"); err != nil {
		t.Fatalf("the chosen password does not work: %v", err)
	}
	if _, _, err := s.Redeem(res.Link, "", ""); !errors.Is(err, ErrLink) {
		t.Fatalf("a verify link worked twice: %v", err)
	}
}

func TestSignUpWithMailForAnExistingAddressChangesNothing(t *testing.T) {
	s, op := newAccountStore(t)
	res, err := s.SignUp(op.Email, SignUpOptions{Password: "attacker-pass-9", Mail: true})
	if err != nil || !res.Existing || res.Link != "" || res.SessionID != "" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if _, _, err := s.SignInPassword(op.Email, "attacker-pass-9"); err == nil {
		t.Fatal("a sign-up replaced the account's password")
	}
}

func TestFirstOperatorSignUpOnlyWhenThereIsNone(t *testing.T) {
	s := Open(dbtest.New(t))
	first, err := s.SignUp("op@example.com", SignUpOptions{FirstOperator: true})
	if err != nil || first.SessionID == "" {
		t.Fatalf("first = %+v err = %v", first, err)
	}
	if u, _, _ := s.User(first.SessionID); !u.Operator {
		t.Fatalf("first sign-up is not the Operator: %+v", u)
	}
	second, err := s.SignUp("kim@example.com", SignUpOptions{FirstOperator: true, Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if u, _, _ := s.User(second.SessionID); u.Operator {
		t.Fatalf("a later sign-up became an Operator: %+v", u)
	}
}
