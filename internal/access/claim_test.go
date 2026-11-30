package access

import (
	"errors"
	"testing"
)

func TestAPersonWithNoTeamStartsAProjectInAPersonalTeam(t *testing.T) {
	s, op := newAccountStore(t)
	kim := addPasswordless(t, s, op, "kim@example.com")
	wt, err := s.ClaimProject(kim, "kims-shop", "")
	if err != nil || wt.Name != "kim's workspace" || wt.Members[kim.Email] != TeamOwner {
		t.Fatalf("claim = %+v err = %v", wt, err)
	}
	st := mustRead(t, s)
	if lvl, ok := st.Level(kim, "kims-shop"); !ok || lvl != Editor || st.RoleIn(kim, "kims-shop") != TeamOwner {
		t.Fatalf("kim on their project: level %q %v role %q", lvl, ok, st.RoleIn(kim, "kims-shop"))
	}
	// The next project goes to the same team, and asking again is harmless.
	if again, err := s.ClaimProject(kim, "kims-blog", ""); err != nil || again.Slug != wt.Slug {
		t.Fatalf("second claim = %+v err = %v", again, err)
	}
	if _, err := s.ClaimProject(kim, "kims-shop", ""); err != nil {
		t.Fatalf("claiming again: %v", err)
	}
	if got := len(mustRead(t, s).Workspaces); got != 1 {
		t.Fatalf("%d teams, want one personal team", got)
	}
}

func TestAProjectGoesOnlyIntoATeamTheirBuilderIsOnAndNeverStealsAnotherTeamsProject(t *testing.T) {
	s, ada, kim, lee := teamWithAdmin(t)
	if _, err := s.ClaimProject(kim, "x", "bakery"); !errors.Is(err, ErrDenied) {
		t.Fatalf("a stranger put a project into someone's team: %v", err)
	}
	if _, _, err := s.InviteTeamMember(ada, "bakery", kim.Email, TeamViewer, InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimProject(kim, "x", "bakery"); !errors.Is(err, ErrDenied) {
		t.Fatalf("a viewer put a project into the team: %v", err)
	}
	if _, _, err := s.InviteTeamMember(ada, "bakery", kim.Email, TeamMember, InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	if wt, err := s.ClaimProject(kim, "bread", "bakery"); err != nil || wt.Slug != "bakery" {
		t.Fatalf("a member claims for their team: %+v %v", wt, err)
	}
	// "loaf" belongs to bakery already; someone outside it cannot take the name into their own team.
	if _, err := s.ClaimProject(lee, "loaf", ""); !errors.Is(err, ErrDenied) {
		t.Fatalf("lee took bakery's project: %v", err)
	}
	if lvl, ok := mustRead(t, s).Level(lee, "loaf"); ok {
		t.Fatalf("lee got level %q on bakery's project", lvl)
	}
}
