package access

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func TestWorkspaceTeamInheritanceAndManagement(t *testing.T) {
	s := Open(dbtest.New(t))
	if _, err := s.SignUp("op@example.com", SignUpOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	var op User
	for _, u := range st.Users {
		if u.Operator {
			op = u
		}
	}

	wt, err := s.CreateTeam(op, "", "Platform Core", "Core internal platform apps")
	if err != nil {
		t.Fatal(err)
	}
	if wt.Slug != "platform-core" {
		t.Fatalf("slug = %q, want platform-core", wt.Slug)
	}

	if _, _, err := s.InviteTeamMember(op, "platform-core", "dev@example.com", TeamDeveloper, InviteOptions{Password: "dev-pass-1234"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InviteTeamMember(op, "platform-core", "viewer@example.com", TeamPM, InviteOptions{Password: "view-pass-1234"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InviteTeamMember(op, "platform-core", "lead@example.com", TeamAdmin, InviteOptions{Password: "lead-pass-1234"}); err != nil {
		t.Fatal(err)
	}

	if err := s.AssignProjectToTeam(op, "billing-api", "platform-core"); err != nil {
		t.Fatal(err)
	}

	st, err = s.Read()
	if err != nil {
		t.Fatal(err)
	}
	dev := User{Email: "dev@example.com"}
	viewOnly := User{Email: "viewer@example.com"}
	lead := User{Email: "lead@example.com"}

	if role := st.RoleIn(dev, "billing-api"); role != TeamDeveloper {
		t.Fatalf("dev inherited role = %q, want developer", role)
	}
	if st.CanManageProject(dev, "billing-api") {
		t.Fatalf("a developer must not manage team project billing-api")
	}
	if role := st.RoleIn(viewOnly, "billing-api"); role != TeamPM {
		t.Fatalf("pm inherited role = %q, want pm", role)
	}
	if st.CanManageProject(viewOnly, "billing-api") {
		t.Fatalf("team pm should not manage project")
	}
	if !st.CanManageProject(lead, "billing-api") {
		t.Fatalf("a team admin manages the team's project")
	}
	if !st.CanManageTeam(lead, "platform-core") {
		t.Fatalf("lead (team owner) should manage team")
	}

	if err := s.SetProjectMemberLevel(op, "billing-api", "viewer@example.com", TeamDeveloper); err != nil {
		if _, _, serr := s.ShareProject(op, "billing-api", "viewer@example.com", TeamDeveloper); serr != nil {
			t.Fatal(serr)
		}
	}
	st, err = s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if role := st.RoleIn(viewOnly, "billing-api"); role != TeamDeveloper {
		t.Fatalf("pm after project override = %q, want developer", role)
	}

	if err := s.RemoveTeamMember(lead, "platform-core", "op@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTeamMember(lead, "platform-core", "lead@example.com"); err == nil {
		t.Fatalf("expected error removing last team owner")
	}
}
