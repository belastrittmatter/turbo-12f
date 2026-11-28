package access

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestWorkspaceTeamInheritanceAndManagement(t *testing.T) {
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Open(home)
	if _, _, err := s.AskAccess("op@example.com", AskOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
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

	if _, _, err := s.InviteTeamMember(op, "platform-core", "dev@example.com", TeamMember, InviteOptions{Password: "dev-pass-1234"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InviteTeamMember(op, "platform-core", "viewer@example.com", TeamViewer, InviteOptions{Password: "view-pass-1234"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InviteTeamMember(op, "platform-core", "lead@example.com", TeamOwner, InviteOptions{Password: "lead-pass-1234"}); err != nil {
		t.Fatal(err)
	}

	if err := s.AssignProductToTeam(op, "billing-api", "platform-core"); err != nil {
		t.Fatal(err)
	}

	st, err = s.Read()
	if err != nil {
		t.Fatal(err)
	}
	dev := User{Email: "dev@example.com"}
	viewOnly := User{Email: "viewer@example.com"}
	lead := User{Email: "lead@example.com"}

	if lvl, ok := st.Level(dev, "billing-api"); !ok || lvl != Editor {
		t.Fatalf("dev inherited level = (%q, %v), want (editor, true)", lvl, ok)
	}
	if !st.CanManageProduct(dev, "billing-api") {
		t.Fatalf("dev should manage team product billing-api")
	}
	if lvl, ok := st.Level(viewOnly, "billing-api"); !ok || lvl != Viewer {
		t.Fatalf("viewer inherited level = (%q, %v), want (viewer, true)", lvl, ok)
	}
	if st.CanManageProduct(viewOnly, "billing-api") {
		t.Fatalf("team viewer should not manage product")
	}
	if !st.CanManageTeam(lead, "platform-core") {
		t.Fatalf("lead (team owner) should manage team")
	}

	// Product-level Editor override upgrades a Team Viewer on that specific product.
	if err := s.SetProductMemberLevel(op, "billing-api", "viewer@example.com", Editor); err != nil {
		// viewer wasn't directly in st.Teams yet; ShareProduct adds them directly
		if _, _, serr := s.ShareProduct(op, "billing-api", "viewer@example.com", Editor); serr != nil {
			t.Fatal(serr)
		}
	}
	st, err = s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if lvl, ok := st.Level(viewOnly, "billing-api"); !ok || lvl != Editor {
		t.Fatalf("viewer after product override = (%q, %v), want (editor, true)", lvl, ok)
	}

	// Lead cannot remove the last owner when non-operator.
	if err := s.SetTeamMemberRole(lead, "platform-core", "op@example.com", ""); err != nil {
		t.Fatal(err) // lead is still an owner
	}
	if err := s.SetTeamMemberRole(lead, "platform-core", "lead@example.com", ""); err == nil {
		t.Fatalf("expected error removing last team owner")
	}
}
