package access

import (
	"errors"
	"testing"
)

// teamWithAdmin is a team owned by ada, with a project, and two other accounts that are not on it.
func teamWithAdmin(t *testing.T) (s Store, ada, kim, lee User) {
	t.Helper()
	s, op := newAccountStore(t)
	ada = addPasswordless(t, s, op, "ada@example.com")
	kim = addPasswordless(t, s, op, "kim@example.com")
	lee = addPasswordless(t, s, op, "lee@example.com")
	if _, err := s.CreateTeam(ada, "bakery", "Bakery", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AssignProjectToTeam(op, "loaf", "bakery"); err != nil {
		t.Fatal(err)
	}
	return s, ada, kim, lee
}

func TestAskingATeamForAccessGivesACodeOnlyItsAdminsAnswer(t *testing.T) {
	s, ada, kim, lee := teamWithAdmin(t)
	req, err := s.RequestTeamAccess(kim, "bakery")
	if err != nil || len(req.Code) != 6 || req.Email != kim.Email {
		t.Fatalf("req = %+v err = %v", req, err)
	}
	st := mustRead(t, s)
	if got := st.RequestsToAnswer(ada); len(got) != 1 || got[0].Code != req.Code {
		t.Fatalf("the admin does not see the request with its code: %+v", got)
	}
	if got := st.RequestsToAnswer(lee); len(got) != 0 {
		t.Fatalf("a stranger sees the request: %+v", got)
	}
	if _, ok := st.Level(kim, "loaf"); ok {
		t.Fatal("asking gave access")
	}
	if err := s.ApproveTeamRequest(lee, "bakery", kim.Email, req.Code, TeamMember); !errors.Is(err, ErrDenied) {
		t.Fatalf("a non-admin approved: %v", err)
	}
	if err := s.ApproveTeamRequest(ada, "bakery", kim.Email, "AAAAAA", TeamMember); !errors.Is(err, ErrAsked) {
		t.Fatalf("a wrong code approved: %v", err)
	}
	if err := s.ApproveTeamRequest(ada, "bakery", kim.Email, " "+req.Code[:3]+req.Code[3:]+" ", TeamClient); err != nil {
		t.Fatalf("approve: %v", err)
	}
	st = mustRead(t, s)
	if st.Workspaces["bakery"].Members[kim.Email] != TeamClient || len(st.RequestsToAnswer(ada)) != 0 {
		t.Fatalf("after approval: %+v requests=%v", st.Workspaces["bakery"].Members, st.Requests)
	}
	if lvl, ok := st.Level(kim, "loaf"); !ok || lvl != Client {
		t.Fatalf("level = %q %v, want client", lvl, ok)
	}
	if _, err := s.RequestTeamAccess(kim, "bakery"); err == nil {
		t.Fatal("a member asked to join again")
	}
}

func TestTeamRequestCanBeDeniedCancelledAndReplaced(t *testing.T) {
	s, ada, kim, lee := teamWithAdmin(t)
	first, err := s.RequestTeamAccess(kim, "bakery")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.RequestTeamAccess(kim, "bakery")
	if err != nil || len(mustRead(t, s).TeamRequests("bakery")) != 1 {
		t.Fatalf("a second ask made a second row: %v", err)
	}
	if first.Code != second.Code {
		if err := s.ApproveTeamRequest(ada, "bakery", kim.Email, first.Code, TeamViewer); !errors.Is(err, ErrAsked) {
			t.Fatalf("the replaced code still approved: %v", err)
		}
	}
	if err := s.DenyTeamRequest(ada, "bakery", kim.Email); err != nil {
		t.Fatal(err)
	}
	st := mustRead(t, s)
	if len(st.TeamRequests("bakery")) != 0 || st.Workspaces["bakery"].Members[kim.Email] != "" {
		t.Fatalf("deny left %+v", st.Requests)
	}
	if _, err := s.RequestTeamAccess(lee, "bakery"); err != nil {
		t.Fatal(err)
	}
	if err := s.CancelTeamRequest(lee, "bakery"); err != nil || len(mustRead(t, s).TeamRequests("bakery")) != 0 {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := s.RequestTeamAccess(lee, "no-such-team"); err == nil {
		t.Fatal("asked for a team that does not exist")
	}
}

func TestTeamRequestsAreBounded(t *testing.T) {
	s, _, kim, _ := teamWithAdmin(t)
	for i := range MaxPersonRequests {
		slug := "t" + string(rune('a'+i))
		if _, err := s.CreateTeam(kim, slug, slug, ""); err != nil {
			t.Fatal(err)
		}
	}
	// kim owns those teams; another account hits the per-person cap asking each.
	stranger := addPasswordless(t, s, User{}, "stranger@example.com")
	for i := range MaxPersonRequests {
		if _, err := s.RequestTeamAccess(stranger, "t"+string(rune('a'+i))); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if _, err := s.RequestTeamAccess(stranger, "bakery"); !errors.Is(err, ErrTooManyAsks) {
		t.Fatalf("err = %v, want ErrTooManyAsks", err)
	}
}

func TestDeletingTheAccountOrTheTeamDropsItsRequests(t *testing.T) {
	s, ada, kim, _ := teamWithAdmin(t)
	if _, err := s.RequestTeamAccess(kim, "bakery"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccount(kim); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, s).TeamRequests("bakery"); len(got) != 0 {
		t.Fatalf("requests of a deleted account stayed: %+v", got)
	}
	lee := userOf(t, s, "lee@example.com")
	if _, err := s.RequestTeamAccess(lee, "bakery"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTeam(ada, "bakery"); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, s).Requests; len(got) != 0 {
		t.Fatalf("requests of a deleted team stayed: %+v", got)
	}
}

func TestTheViewOfAProjectFollowsTheViewersRoleInTheOwningTeam(t *testing.T) {
	s, ada, kim, lee := teamWithAdmin(t)
	op := userOf(t, s, "op@example.com")
	for email, role := range map[string]string{kim.Email: TeamClient, lee.Email: TeamViewer} {
		if _, _, err := s.InviteTeamMember(ada, "bakery", email, role, InviteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	st := mustRead(t, s)
	for _, c := range []struct {
		who         User
		role, view  string
		level       string
		canStart    bool
		canManageIt bool
	}{
		{op, RoleOperator, ViewFactory, Editor, true, true},
		{ada, TeamOwner, ViewFactory, Editor, true, true},
		{lee, TeamViewer, ViewFactory, Viewer, false, false},
		{kim, TeamClient, ViewClient, Client, true, false},
	} {
		role := st.RoleIn(c.who, "loaf")
		lvl, _ := st.Level(c.who, "loaf")
		if role != c.role || ViewOf(role) != c.view || lvl != c.level || CanStart(lvl) != c.canStart || st.CanManageProject(c.who, "loaf") != c.canManageIt {
			t.Errorf("%s: role=%q view=%q level=%q start=%v manage=%v", c.who.Email, role, ViewOf(role), lvl, CanStart(lvl), st.CanManageProject(c.who, "loaf"))
		}
	}
	// The same person reads another team's project by their role there.
	if _, err := s.CreateTeam(kim, "studio", "Studio", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AssignProjectToTeam(op, "poster", "studio"); err != nil {
		t.Fatal(err)
	}
	st = mustRead(t, s)
	if got := st.RoleIn(kim, "poster"); got != TeamOwner || ViewOf(got) != ViewFactory {
		t.Fatalf("kim in her own team: %q", got)
	}
	if got := st.RoleIn(kim, "loaf"); ViewOf(got) != ViewClient {
		t.Fatalf("kim in the bakery team: %q", got)
	}
	if got := st.RoleIn(lee, "unowned"); got != "" {
		t.Fatalf("role in a project nobody gave: %q", got)
	}
}

func TestOnlyAnOwnerPicksTheClientRole(t *testing.T) {
	s, ada, kim, lee := teamWithAdmin(t)
	if _, _, err := s.InviteTeamMember(lee, "bakery", kim.Email, TeamClient, InviteOptions{}); !errors.Is(err, ErrDenied) {
		t.Fatalf("a stranger invited: %v", err)
	}
	if _, _, err := s.InviteTeamMember(ada, "bakery", kim.Email, "boss", InviteOptions{}); err == nil {
		t.Fatal("an unknown role was accepted")
	}
	if _, _, err := s.InviteTeamMember(ada, "bakery", kim.Email, TeamClient, InviteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTeamMemberRole(ada, "bakery", kim.Email, TeamMember); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, s).Workspaces["bakery"].Members[kim.Email]; got != TeamMember {
		t.Fatalf("role = %q", got)
	}
}
