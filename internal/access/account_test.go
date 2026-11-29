package access

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func newAccountStore(t *testing.T) (Store, User) {
	t.Helper()
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Open(home)
	if _, _, err := s.AskAccess("op@example.com", AskOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	return s, userOf(t, s, "op@example.com")
}

func userOf(t *testing.T, s Store, email string) User {
	t.Helper()
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	i, ok := st.user(email)
	if !ok {
		t.Fatalf("no account for %s", email)
	}
	return st.Users[i]
}

func TestAnyAccountCreatesTeamAndBecomesOwner(t *testing.T) {
	s, op := newAccountStore(t)
	seed, err := s.CreateTeam(op, "", "Seed", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InviteTeamMember(op, seed.Slug, "dana@example.com", TeamMember, InviteOptions{Password: "dana-pass-1234"}); err != nil {
		t.Fatal(err)
	}
	danaUser := userOf(t, s, "dana@example.com")
	first, err := s.CreateTeam(danaUser, "", "Studio", "Our studio")
	if err != nil {
		t.Fatalf("non-operator CreateTeam: %v", err)
	}
	second, err := s.CreateTeam(danaUser, "", "Studio", "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Slug != "studio" || second.Slug != "studio-2" {
		t.Fatalf("slugs = %q, %q; want studio, studio-2", first.Slug, second.Slug)
	}
	if _, err := s.CreateTeam(danaUser, "studio", "Again", ""); !errors.Is(err, ErrBadInput) {
		t.Fatalf("explicit duplicate slug: %v, want ErrBadInput", err)
	}
	if _, err := s.CreateTeam(User{Email: "ghost@example.com"}, "", "Ghost", ""); !errors.Is(err, ErrDenied) {
		t.Fatalf("unknown account CreateTeam: %v, want ErrDenied", err)
	}
	st, _ := s.Read()
	if st.Workspaces["studio"].Members["dana@example.com"] != TeamOwner {
		t.Fatalf("creator is not owner: %+v", st.Workspaces["studio"].Members)
	}
}

func TestOwnerInvitesNewAddressOnlyWhenAllowed(t *testing.T) {
	s, op := newAccountStore(t)
	wt, _ := s.CreateTeam(op, "", "Core", "")
	if _, _, err := s.InviteTeamMember(op, wt.Slug, "lead@example.com", TeamOwner, InviteOptions{Password: "lead-pass-1234"}); err != nil {
		t.Fatal(err)
	}
	lead := userOf(t, s, "lead@example.com")
	if _, _, err := s.InviteTeamMember(lead, wt.Slug, "new@example.com", TeamMember, InviteOptions{}); !errors.Is(err, ErrDenied) {
		t.Fatalf("owner invite of new address without mail: %v, want ErrDenied", err)
	}
	link, _, err := s.InviteTeamMember(lead, wt.Slug, "new@example.com", TeamMember, InviteOptions{AllowCreate: true})
	if err != nil || link == "" {
		t.Fatalf("owner invite with AllowCreate: link=%q err=%v", link, err)
	}
	st, _ := s.Read()
	if inv, pending := st.Workspaces[wt.Slug].Invites["new@example.com"]; !pending || inv.By != "lead@example.com" {
		t.Fatalf("invite not recorded as pending: %+v", st.Workspaces[wt.Slug].Invites)
	}
	if _, _, err := s.Redeem(link, "", ""); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Read()
	if _, pending := st.Workspaces[wt.Slug].Invites["new@example.com"]; pending {
		t.Fatalf("pending invite survived first sign-in: %+v", st.Workspaces[wt.Slug].Invites)
	}
	if _, pending := st.Workspaces[wt.Slug].Invites["lead@example.com"]; !pending {
		t.Fatal("someone else's invite was cleared by an unrelated sign-in")
	}
	if st.Workspaces[wt.Slug].Members["new@example.com"] != TeamMember {
		t.Fatal("accepted invitee lost membership")
	}
}

func TestRevokeTeamInviteDropsPendingAccount(t *testing.T) {
	s, op := newAccountStore(t)
	wt, _ := s.CreateTeam(op, "", "Core", "")
	link, _, err := s.InviteTeamMember(op, wt.Slug, "ghost@example.com", TeamMember, InviteOptions{})
	if err != nil || link == "" {
		t.Fatalf("invite: %q %v", link, err)
	}
	if err := s.RevokeTeamInvite(op, wt.Slug, "op@example.com"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("revoking a non-pending member: %v, want ErrBadInput", err)
	}
	if err := s.RevokeTeamInvite(op, wt.Slug, "ghost@example.com"); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Read()
	if _, on := st.Workspaces[wt.Slug].Members["ghost@example.com"]; on {
		t.Fatal("revoked invitee is still a member")
	}
	if _, found := st.user("ghost@example.com"); found {
		t.Fatal("never-signed-in invitee account survived revocation")
	}
	if _, _, err := s.Redeem(link, "", ""); !errors.Is(err, ErrLink) {
		t.Fatalf("revoked invite link redeemed: %v, want ErrLink", err)
	}
}

func TestRemoveTeamMemberKeepsLastOwner(t *testing.T) {
	s, op := newAccountStore(t)
	wt, _ := s.CreateTeam(op, "", "Core", "")
	for _, e := range []string{"a@example.com", "b@example.com"} {
		if _, _, err := s.InviteTeamMember(op, wt.Slug, e, TeamMember, InviteOptions{Password: "member-pass-123"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetTeamMemberRole(op, wt.Slug, "a@example.com", TeamOwner); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTeamMemberRole(op, wt.Slug, "b@example.com", ""); !errors.Is(err, ErrBadInput) {
		t.Fatalf("empty role: %v, want ErrBadInput", err)
	}
	owner := userOf(t, s, "a@example.com")
	if err := s.RemoveTeamMember(owner, wt.Slug, "b@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTeamMember(owner, wt.Slug, "b@example.com"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("removing a non-member: %v, want ErrBadInput", err)
	}
	// op, the creator, is a second owner: removing it is fine, after which a is the last owner.
	if err := s.RemoveTeamMember(owner, wt.Slug, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTeamMember(owner, wt.Slug, "a@example.com"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("removing the last owner: %v, want ErrBadInput", err)
	}
	if err := s.RemoveTeamMember(User{Email: "b@example.com"}, wt.Slug, "a@example.com"); !errors.Is(err, ErrDenied) {
		t.Fatalf("non-manager removal: %v, want ErrDenied", err)
	}
}

func TestDeleteAccountRemovesMembershipsAndRefusesLastOwner(t *testing.T) {
	s, op := newAccountStore(t)
	wt, _ := s.CreateTeam(op, "", "Core", "")
	for _, e := range []string{"lead@example.com", "dev@example.com"} {
		if _, _, err := s.InviteTeamMember(op, wt.Slug, e, TeamMember, InviteOptions{Password: "member-pass-123"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetTeamMemberRole(op, wt.Slug, "lead@example.com", TeamOwner); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTeamMember(op, wt.Slug, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	lead := userOf(t, s, "lead@example.com")
	if _, err := s.SaveProfile(lead.Email, UserProfile{DisplayName: "Lead"}, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ShareProject(op, "billing", "dev@example.com", Viewer); err != nil {
		t.Fatal(err)
	}

	st, _ := s.Read()
	blockers := st.DeleteBlockers(lead.Email)
	if len(blockers) != 1 || !strings.Contains(blockers[0], "only owner of team Core") || !strings.Contains(blockers[0], "1 other member") {
		t.Fatalf("blockers = %q", blockers)
	}
	err := s.DeleteAccount(lead)
	if !errors.Is(err, ErrBadInput) || !strings.Contains(err.Error(), "only owner of team Core") {
		t.Fatalf("last-owner delete: %v, want ErrBadInput naming the team", err)
	}
	if st := mustRead(t, s); !slices.ContainsFunc(st.Users, func(u User) bool { return u.Email == "lead@example.com" }) {
		t.Fatal("refused delete still removed the account")
	}

	if err := s.SetTeamMemberRole(lead, wt.Slug, "dev@example.com", TeamOwner); err != nil {
		t.Fatal(err)
	}
	devID, _, err := s.SignInPassword("dev@example.com", "member-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	dev := userOf(t, s, "dev@example.com")
	// dev shares ownership with lead, so it may delete itself.
	if err := s.DeleteAccount(dev); err != nil {
		t.Fatalf("delete with another owner present: %v", err)
	}
	st = mustRead(t, s)
	if _, found := st.user("dev@example.com"); found {
		t.Fatal("account survived deletion")
	}
	if _, on := st.Workspaces[wt.Slug].Members["dev@example.com"]; on {
		t.Fatal("team membership survived deletion")
	}
	if _, on := st.Teams["billing"]["dev@example.com"]; on {
		t.Fatal("project membership survived deletion")
	}
	if _, ok, _ := s.User(devID); ok {
		t.Fatal("session survived deletion")
	}

	if err := s.DeleteAccount(lead); err != nil {
		t.Fatalf("sole remaining member should delete: %v", err)
	}
	st = mustRead(t, s)
	if _, found := st.Workspaces[wt.Slug]; found {
		t.Fatal("a team with no members left should be deleted")
	}
	if _, err := os.Stat(s.ProfilePath("lead@example.com")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("profile file survived deletion: %v", err)
	}
}

func TestDeleteAccountRefusesLastOperator(t *testing.T) {
	s, op := newAccountStore(t)
	err := s.DeleteAccount(op)
	if !errors.Is(err, ErrBadInput) || !strings.Contains(err.Error(), "only Operator") {
		t.Fatalf("last operator delete: %v", err)
	}
}

func mustRead(t *testing.T, s Store) State {
	t.Helper()
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestHandlesAreUniqueAndLookedUp(t *testing.T) {
	s, op := newAccountStore(t)
	wt, _ := s.CreateTeam(op, "", "Core", "")
	if _, _, err := s.InviteTeamMember(op, wt.Slug, "dev@example.com", TeamMember, InviteOptions{Password: "member-pass-123"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHandle(op, "@Ada"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHandle(userOf(t, s, "dev@example.com"), "ada"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("duplicate handle: %v, want ErrBadInput", err)
	}
	if err := s.SetHandle(op, "x"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("short handle: %v, want ErrBadInput", err)
	}
	if email, ok := mustRead(t, s).HandleOwner("@ADA"); !ok || email != "op@example.com" {
		t.Fatalf("HandleOwner = %q, %v", email, ok)
	}
	if err := s.SetHandle(op, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := mustRead(t, s).HandleOwner("ada"); ok {
		t.Fatal("cleared handle still resolves")
	}
}

func TestSignOutOthersKeepsCurrent(t *testing.T) {
	s, op := newAccountStore(t)
	keep, _, err := s.SignInPassword("op@example.com", "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.SignInPassword("op@example.com", "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	if n := s.OtherSessions(mustRead(t, s), op.Email, keep); n < 2 {
		t.Fatalf("other sessions = %d, want at least 2", n)
	}
	ended, err := s.SignOutOthers(op, keep)
	if err != nil || ended < 2 {
		t.Fatalf("ended = %d err=%v", ended, err)
	}
	if _, ok, _ := s.User(keep); !ok {
		t.Fatal("current session was ended")
	}
	if _, ok, _ := s.User(other); ok {
		t.Fatal("other session survived")
	}
}
