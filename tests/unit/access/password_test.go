package access_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

func TestHashAndVerifyPassword(t *testing.T) {
	t.Parallel()
	if err := access.ValidatePassword("short"); !errors.Is(err, access.ErrWeakPassword) {
		t.Fatalf("short password: %v, want ErrWeakPassword", err)
	}
	if err := access.ValidatePassword(strings.Repeat("x", access.MaxPasswordBytes+1)); !errors.Is(err, access.ErrLongPassword) {
		t.Fatalf("long password: %v, want ErrLongPassword", err)
	}
	h, err := access.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "pbkdf2-sha256$") {
		t.Fatalf("unexpected hash format %q", h)
	}
	if !access.VerifyPassword(h, "correct horse battery") {
		t.Fatal("VerifyPassword returned false for matching password")
	}
	if access.VerifyPassword(h, "wrong password") {
		t.Fatal("VerifyPassword returned true for wrong password")
	}
	if access.VerifyPassword("", "anything") || access.VerifyPassword("pbkdf2-sha256$0$abc$def", "anything") {
		t.Fatal("VerifyPassword accepted empty or malformed hash")
	}
}

func TestSignInPasswordAndChangePassword(t *testing.T) {
	t.Parallel()
	s, lan, minh := twoOperators(t)
	if _, _, err := s.SignInPassword(lan.Email, "any-password"); !errors.Is(err, access.ErrCredentials) {
		t.Fatalf("user without password: %v, want ErrCredentials", err)
	}
	if _, _, err := s.SignInPassword("unknown@example.com", "any-password"); !errors.Is(err, access.ErrCredentials) {
		t.Fatalf("unknown user: %v, want ErrCredentials", err)
	}

	if err := s.ChangeOwnPassword(lan, "", "", "first-secret-123"); err != nil {
		t.Fatalf("set initial password: %v", err)
	}
	sess, u, err := s.SignInPassword(" LAN@Example.com ", "first-secret-123")
	if err != nil || sess == "" || u.Email != lan.Email || !u.HasPassword() {
		t.Fatalf("SignInPassword: sess=%q u=%+v err=%v", sess, u, err)
	}
	if _, _, err := s.SignInPassword(lan.Email, "wrong-secret"); !errors.Is(err, access.ErrCredentials) {
		t.Fatalf("wrong password: %v, want ErrCredentials", err)
	}

	if err := s.ChangeOwnPassword(lan, "", "wrong-secret", "second-secret-456"); !errors.Is(err, access.ErrCredentials) {
		t.Fatalf("change password with wrong current: %v, want ErrCredentials", err)
	}
	if err := s.ChangeOwnPassword(lan, "", "first-secret-123", "second-secret-456"); err != nil {
		t.Fatalf("change password: %v", err)
	}
	if _, _, err := s.SignInPassword(lan.Email, "first-secret-123"); !errors.Is(err, access.ErrCredentials) {
		t.Fatal("old password still accepted")
	}
	if _, _, err := s.SignInPassword(lan.Email, "second-secret-456"); err != nil {
		t.Fatalf("new password rejected: %v", err)
	}

	if err := s.SetOperator(lan, minh.Email, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUserPassword(minh, lan.Email, "hijacked-123"); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("demoted operator SetUserPassword: %v, want ErrDenied", err)
	}
	if err := s.SetUserPassword(lan, minh.Email, "member-secret-99"); err != nil {
		t.Fatalf("operator SetUserPassword: %v", err)
	}
	if _, _, err := s.SignInPassword(minh.Email, "member-secret-99"); err != nil {
		t.Fatalf("member SignInPassword: %v", err)
	}
}

func TestAskAccessWithPasswordDoesNotOverwriteExistingPassword(t *testing.T) {
	t.Parallel()
	s, lan, minh := twoOperators(t)
	if err := s.SetUserPassword(lan, minh.Email, "minh-original-pw"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AskAccess("hoa@example.com", access.AskOptions{Password: "hoa-secret-123"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AskAccess(minh.Email, access.AskOptions{Password: "attacker-pw-999"}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range s.Waiting(st) {
		if err := s.Approve(lan, w.Email, w.Code); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.SignInPassword("hoa@example.com", "hoa-secret-123"); err != nil {
		t.Fatalf("new user password lost after approve: %v", err)
	}
	if _, _, err := s.SignInPassword(minh.Email, "minh-original-pw"); err != nil {
		t.Fatalf("existing user password overwritten on approve: %v", err)
	}
	if _, _, err := s.SignInPassword(minh.Email, "attacker-pw-999"); !errors.Is(err, access.ErrCredentials) {
		t.Fatal("existing user accepted asking password")
	}
}

func TestRedeemWithPasswordSetsPasswordOnBootstrapAndInvite(t *testing.T) {
	t.Parallel()
	s := access.Store{Dir: filepath.Join(t.TempDir(), "access")}
	boot, err := s.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	_, lan, err := s.Redeem(boot, "lan@example.com", "boot-secret-123")
	if err != nil || !lan.Operator || !lan.HasPassword() {
		t.Fatalf("bootstrap redeem: u=%+v err=%v", lan, err)
	}
	if _, _, err := s.SignInPassword("lan@example.com", "boot-secret-123"); err != nil {
		t.Fatalf("sign in after bootstrap password: %v", err)
	}

	inv, err := s.Invite(lan, "bakery-blog", "baker@example.com", access.Editor, access.InviteOptions{Password: "invite-pw-123"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SignInPassword("baker@example.com", "invite-pw-123"); err != nil {
		t.Fatalf("invited user could not sign in with invite password: %v", err)
	}
	_, baker, err := s.Redeem(inv, "", "chosen-pw-456")
	if err != nil || !baker.HasPassword() {
		t.Fatalf("invite redeem with password: %+v %v", baker, err)
	}
	if _, _, err := s.SignInPassword("baker@example.com", "chosen-pw-456"); err != nil {
		t.Fatalf("redeemed password failed: %v", err)
	}
}

func TestSignInTailscaleAndShellHelpers(t *testing.T) {
	t.Parallel()
	s := access.Store{Dir: filepath.Join(t.TempDir(), "access")}
	if err := s.SetPasswordFromShell("lan@example.com", "shell-pw-1234", true); err != nil {
		t.Fatal(err)
	}
	sess, u, ok, err := s.SignInTailscale("LAN@Example.com")
	if err != nil || !ok || sess == "" || u.Email != "lan@example.com" || !u.Operator {
		t.Fatalf("tailscale by email: sess=%q u=%+v ok=%v err=%v", sess, u, ok, err)
	}
	if _, _, ok, err := s.SignInTailscale("stranger@example.com"); err != nil || ok {
		t.Fatalf("unknown tailscale user signed in: ok=%v err=%v", ok, err)
	}
	if _, _, ok, err := s.SignInTailscale("bad login"); err != nil || ok {
		t.Fatalf("invalid tailscale login signed in: ok=%v err=%v", ok, err)
	}

	if err := s.SetTailscaleFromShell("lan@example.com", "huy@github"); err != nil {
		t.Fatal(err)
	}
	sess2, u2, ok, err := s.SignInTailscale("Huy@GitHub")
	if err != nil || !ok || sess2 == "" || u2.Email != "lan@example.com" {
		t.Fatalf("tailscale by alias: sess=%q u=%+v ok=%v err=%v", sess2, u2, ok, err)
	}
}

func TestTailscaleLinkingFlows(t *testing.T) {
	t.Parallel()
	s := access.Store{Dir: filepath.Join(t.TempDir(), "access")}
	opSess, signedIn, err := s.AskAccess("op@example.com", access.AskOptions{Tailscale: "op-ts@github", FirstOperator: true})
	if err != nil || !signedIn || opSess == "" {
		t.Fatalf("first operator ask with tailscale: signedIn=%v err=%v", signedIn, err)
	}
	op, ok, err := s.User(opSess)
	if err != nil || !ok || op.Tailscale != "op-ts@github" {
		t.Fatalf("operator user = %+v, want tailscale op-ts@github", op)
	}

	if _, err := s.Invite(op, "demo", "alice@example.com", access.Editor, access.InviteOptions{Tailscale: "alice-ts@github"}); err != nil {
		t.Fatalf("invite with credentials: %v", err)
	}
	if _, u, ok, err := s.SignInTailscale("alice-ts@github"); err != nil || !ok || u.Email != "alice@example.com" {
		t.Fatalf("tailscale sign in for invited user: u=%+v ok=%v err=%v", u, ok, err)
	}

	if _, _, err := s.AskAccess("bela@example.com", access.AskOptions{Password: "secret-1234", Tailscale: "bela-ts@github"}); err != nil {
		t.Fatalf("ask with tailscale: %v", err)
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	waiting := s.Waiting(st)
	if len(waiting) != 1 || waiting[0].Tailscale != "bela-ts@github" {
		t.Fatalf("waiting = %+v, want bela-ts@github", waiting)
	}
	if err := s.Approve(op, "bela@example.com", waiting[0].Code); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, u, ok, err := s.SignInTailscale("bela-ts@github"); err != nil || !ok || u.Email != "bela@example.com" {
		t.Fatalf("tailscale sign in after approve: u=%+v ok=%v err=%v", u, ok, err)
	}

	if _, _, err := s.AskAccess("bela@example.com", access.AskOptions{Tailscale: "other-ts@github"}); err != nil {
		t.Fatalf("re-ask: %v", err)
	}
	st, err = s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(op, "bela@example.com", s.Waiting(st)[0].Code); err != nil {
		t.Fatalf("re-approve: %v", err)
	}
	if _, _, ok, err := s.SignInTailscale("other-ts@github"); err != nil || ok {
		t.Fatalf("re-approve overwrote existing tailscale mapping: ok=%v err=%v", ok, err)
	}

	if _, err := s.Invite(op, "demo", "carol@example.com", access.Viewer, access.InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkOwnTailscale(access.User{Email: "carol@example.com"}, "bela-ts@github"); !errors.Is(err, access.ErrTailscaleClaimed) {
		t.Fatalf("expected ErrTailscaleClaimed, got %v", err)
	}
	if err := s.LinkOwnTailscale(access.User{Email: "carol@example.com"}, "carol-ts@github"); err != nil {
		t.Fatalf("self link tailscale: %v", err)
	}
	if _, u, ok, err := s.SignInTailscale("carol-ts@github"); err != nil || !ok || u.Email != "carol@example.com" {
		t.Fatalf("tailscale sign in after self link: u=%+v ok=%v err=%v", u, ok, err)
	}
}

func TestTailscaleNamespaceDisjointnessAndSessionRevocation(t *testing.T) {
	t.Parallel()
	s, lan, minh := twoOperators(t)
	if err := s.SetTailscale(lan, lan.Email, "alice@example.com"); err != nil {
		t.Fatalf("SetTailscale: %v", err)
	}
	if _, err := s.Invite(lan, "demo", "alice@example.com", access.Viewer, access.InviteOptions{}); !errors.Is(err, access.ErrTailscaleClaimed) {
		t.Fatalf("invite email colliding with Tailscale alias: got %v, want ErrTailscaleClaimed", err)
	}
	if _, _, err := s.AskAccess("alice@example.com", access.AskOptions{}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(lan, "alice@example.com", s.Waiting(st)[0].Code); !errors.Is(err, access.ErrTailscaleClaimed) {
		t.Fatalf("approve email colliding with Tailscale alias: got %v, want ErrTailscaleClaimed", err)
	}
	if err := s.SetPasswordFromShell("alice@example.com", "secret-1234", false); !errors.Is(err, access.ErrTailscaleClaimed) {
		t.Fatalf("SetPasswordFromShell collision: got %v, want ErrTailscaleClaimed", err)
	}

	if err := s.SetUserPassword(lan, minh.Email, "initial-pw-123"); err != nil {
		t.Fatal(err)
	}
	keepSess, _, err := s.SignInPassword(minh.Email, "initial-pw-123")
	if err != nil {
		t.Fatal(err)
	}
	dropSess, _, err := s.SignInPassword(minh.Email, "initial-pw-123")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeOwnPassword(minh, keepSess, "initial-pw-123", "updated-pw-456"); err != nil {
		t.Fatalf("ChangeOwnPassword: %v", err)
	}
	if _, ok, err := s.User(keepSess); err != nil || !ok {
		t.Fatalf("caller session revoked: ok=%v err=%v", ok, err)
	}
	if _, ok, err := s.User(dropSess); err != nil || ok {
		t.Fatalf("other session survived password change: ok=%v err=%v", ok, err)
	}

	if err := s.SetUserPassword(lan, minh.Email, "operator-reset-789"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.User(keepSess); err != nil || ok {
		t.Fatalf("session survived SetUserPassword: ok=%v err=%v", ok, err)
	}

	if _, _, err := s.AskAccess("dana@example.com", access.AskOptions{}); err != nil {
		t.Fatal(err)
	}
	inv, err := s.Invite(lan, "demo", "dana@example.com", access.Editor, access.InviteOptions{Password: "invite-pw-123", Tailscale: "dana-ts@github"})
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Waiting(st)) != 1 {
		t.Fatalf("expected only stale alice pending entry, got %+v", s.Waiting(st))
	}
	if _, err := s.Invite(lan, "demo", "dana@example.com", access.Viewer, access.InviteOptions{Password: "overwrite-pw-123"}); !errors.Is(err, access.ErrBadInput) {
		t.Fatalf("expected ErrBadInput overwriting existing password on invite, got %v", err)
	}
	if _, err := s.Invite(lan, "demo", "dana@example.com", access.Viewer, access.InviteOptions{Tailscale: "other-dana@github"}); !errors.Is(err, access.ErrBadInput) {
		t.Fatalf("expected ErrBadInput overwriting existing Tailscale on invite, got %v", err)
	}
	preRedeemSess, _, err := s.SignInPassword("dana@example.com", "invite-pw-123")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Redeem(inv, "", "redeem-pw-456"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.User(preRedeemSess); err != nil || ok {
		t.Fatalf("pre-redeem session survived password change: ok=%v err=%v", ok, err)
	}
	if _, _, err := s.Redeem("bogus-token", "", "short"); !errors.Is(err, access.ErrLink) {
		t.Fatalf("bogus token with short password: got %v, want ErrLink", err)
	}
}
