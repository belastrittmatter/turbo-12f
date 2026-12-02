package access

import (
	"errors"
	"testing"
)

func teamState() (State, map[string]User) {
	people := map[string]User{}
	members := map[string]string{}
	for _, role := range TeamRoles() {
		email := role + "@example.com"
		people[role] = User{Email: email}
		members[email] = role
	}
	people["operator"] = User{Email: "operator@example.com", Operator: true}
	people["stranger"] = User{Email: "stranger@example.com"}
	st := State{
		Teams: map[string]map[string]string{},
		Workspaces: map[string]WorkspaceTeam{
			"studio": {Slug: "studio", Name: "Studio", Members: members, Projects: []string{"loaf"}},
		},
	}
	return st, people
}

func TestTheRoleMatrixDecidesRunSignOffNotesAndManageInATeamsProject(t *testing.T) {
	st, people := teamState()
	for _, c := range []struct {
		who                                 string
		run, answer, notes, signOff, manage bool
	}{
		{TeamAdmin, true, true, true, true, true},
		{TeamPM, false, true, true, true, false},
		{TeamBA, false, true, true, true, false},
		{TeamDeveloper, true, true, true, false, false},
		{TeamClient, false, false, false, false, false},
		{"operator", false, false, false, false, false},
		{"stranger", false, false, false, false, false},
	} {
		got := st.CapsIn(people[c.who], "loaf")
		want := Caps{Run: c.run, Answer: c.answer, Notes: c.notes, SignOff: c.signOff, Manage: c.manage}
		if got != want {
			t.Errorf("%s in loaf: %+v, want %+v", c.who, got, want)
		}
		if team := st.TeamCaps(people[c.who], "studio"); team != want {
			t.Errorf("%s in the team: %+v, want %+v", c.who, team, want)
		}
		if st.CanManageTeam(people[c.who], "studio") != c.manage || st.CanManageProject(people[c.who], "loaf") != c.manage {
			t.Errorf("%s: manage = %v/%v, want %v", c.who, st.CanManageTeam(people[c.who], "studio"), st.CanManageProject(people[c.who], "loaf"), c.manage)
		}
	}
}

func TestTheOperatorFlagSeesNothingInATeamWithoutMembership(t *testing.T) {
	st, people := teamState()
	op := people["operator"]
	if st.RoleIn(op, "loaf") != "" || st.CanSeeTeam(op, "studio") || st.CanSee(op, "loaf", "") {
		t.Fatal("an Operator who is not on the team saw its project")
	}
	if got := st.VisibleTeams(op); len(got) != 0 {
		t.Fatalf("an Operator sees teams %v", got)
	}
	if _, inherited := st.ProjectInheritedMembers("loaf"); len(inherited) != len(teamRoles) {
		t.Fatalf("people of the project = %d, want the %d members only", len(inherited), len(teamRoles))
	}
}

func TestAnOperatorAdministersAProjectNobodyOwns(t *testing.T) {
	st, people := teamState()
	if got := st.RoleIn(people["operator"], "unclaimed"); got != TeamAdmin {
		t.Fatalf("an Operator on a project in no team: %q, want admin", got)
	}
	if got := st.RoleIn(people[TeamAdmin], "unclaimed"); got != "" {
		t.Fatalf("a team admin on a project in no team: %q", got)
	}
	st.Teams["unclaimed"] = map[string]string{people["stranger"].Email: TeamPM}
	if got := st.RoleIn(people["operator"], "unclaimed"); got != "" {
		t.Fatalf("a project with its own people is not the Operator's: %q", got)
	}
}

func TestAProjectRoleAddsToTheTeamRoleAndTheBestOneWins(t *testing.T) {
	st, people := teamState()
	pm := people[TeamPM]
	st.Teams["loaf"] = map[string]string{pm.Email: TeamDeveloper, people["stranger"].Email: TeamClient}
	if got := st.RoleIn(pm, "loaf"); got != TeamDeveloper {
		t.Fatalf("pm granted developer on the project: %q", got)
	}
	if got := st.RoleIn(people["stranger"], "loaf"); got != TeamClient {
		t.Fatalf("a client granted on the project alone: %q", got)
	}
	if got := st.RoleIn(people[TeamAdmin], "loaf"); got != TeamAdmin {
		t.Fatalf("admin: %q", got)
	}
}

func TestOnlyAnAdminManagesMembersRolesAndTheTeam(t *testing.T) {
	s, ada, kim, lee := teamWithAdmin(t)
	for role, who := range map[string]User{TeamPM: kim, TeamDeveloper: lee} {
		if _, _, err := s.InviteTeamMember(ada, "bakery", who.Email, role, InviteOptions{}); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
	}
	for _, who := range []User{kim, lee} {
		if _, _, err := s.InviteTeamMember(who, "bakery", "new@example.com", TeamClient, InviteOptions{AllowCreate: true}); !errors.Is(err, ErrDenied) {
			t.Errorf("%s invited: %v", who.Email, err)
		}
		if err := s.SetTeamMemberRole(who, "bakery", ada.Email, TeamClient); !errors.Is(err, ErrDenied) {
			t.Errorf("%s changed a role: %v", who.Email, err)
		}
		if err := s.RemoveTeamMember(who, "bakery", ada.Email); !errors.Is(err, ErrDenied) {
			t.Errorf("%s removed a member: %v", who.Email, err)
		}
		if _, err := s.UpdateTeam(who, "bakery", "Mine", ""); !errors.Is(err, ErrDenied) {
			t.Errorf("%s renamed the team: %v", who.Email, err)
		}
		if err := s.DeleteTeam(who, "bakery"); !errors.Is(err, ErrDenied) {
			t.Errorf("%s deleted the team: %v", who.Email, err)
		}
	}
	op := userOf(t, s, "op@example.com")
	if err := s.SetTeamMemberRole(op, "bakery", kim.Email, TeamAdmin); !errors.Is(err, ErrDenied) {
		t.Fatalf("an Operator outside the team changed a role: %v", err)
	}
	if err := s.DeleteTeam(op, "bakery"); !errors.Is(err, ErrDenied) {
		t.Fatalf("an Operator outside the team deleted it: %v", err)
	}
	if err := s.SetTeamMemberRole(ada, "bakery", kim.Email, TeamBA); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, s).Workspaces["bakery"].Members[kim.Email]; got != TeamBA {
		t.Fatalf("role = %q", got)
	}
	if err := s.SetTeamMemberRole(ada, "bakery", ada.Email, TeamPM); err == nil {
		t.Fatal("the last admin stepped down")
	}
	if err := s.SetTeamMemberRole(ada, "bakery", kim.Email, "owner"); err == nil {
		t.Fatal("an old role name was accepted")
	}
}

func TestTheOldRolesAndLevelsMapToTheNewOnes(t *testing.T) {
	for old, want := range map[string]string{
		"owner": TeamAdmin, "member": TeamDeveloper, "editor": TeamDeveloper, "viewer": TeamPM, "client": TeamClient,
		TeamAdmin: TeamAdmin, TeamPM: TeamPM, TeamBA: TeamBA, TeamDeveloper: TeamDeveloper,
	} {
		if got := LegacyRole(old); got != want {
			t.Errorf("%s -> %s, want %s", old, got, want)
		}
	}
}
