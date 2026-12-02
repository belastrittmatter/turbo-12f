package access_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func seedInviteTesterHome(t *testing.T, openers map[string]string) record.Home {
	t.Helper()
	h, err := record.Open(dbtest.New(t), filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	for id, opener := range openers {
		if _, err := h.Create(id, map[string]any{"title": "Comments", "opened_by": opener}); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func TestOperatorInvitesTestersOnUnclaimedRequestsOnlyWhileStillOperator(t *testing.T) {
	t.Parallel()
	s, staleLan, minh := twoOperators(t)

	const (
		cliReq   = "r-20261122-100000-0001"
		otherReq = "r-20261122-100000-0002"
		ownReq   = "r-20261122-100000-0003"
		blankReq = "r-20261122-100000-0004"
	)
	h := seedInviteTesterHome(t, map[string]string{
		cliReq:   "person",
		otherReq: "person:ed@example.com",
		ownReq:   "person:lan@example.com",
		blankReq: "",
	})

	ed := access.User{Email: "ed@example.com"}
	if !access.IsAcceptor(minh, "person") || !access.IsAcceptor(minh, "") || access.IsAcceptor(minh, "person:ed@example.com") {
		t.Fatal("IsAcceptor operator rules disagree with spec")
	}
	if !access.IsAcceptor(ed, "person:ed@example.com") || access.IsAcceptor(ed, "person") || access.IsAcceptor(ed, "person:lan@example.com") || access.IsAcceptor(access.User{}, "person:") {
		t.Fatal("IsAcceptor member rules disagree with spec")
	}

	link, err := s.InviteTester(h, minh, cliReq, "tess@example.com")
	if err != nil || link == "" {
		t.Fatalf("Operator inviting tester on CLI request: link=%q err=%v", link, err)
	}
	if _, err := s.InviteTester(h, minh, blankReq, "tess@example.com"); err != nil {
		t.Fatalf("Operator inviting tester on opener-less request: %v", err)
	}
	if _, err := s.InviteTester(h, minh, otherReq, "tess@example.com"); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("Operator invited tester on another person's request: got %v, want ErrDenied", err)
	}
	if _, err := s.InviteTester(h, ed, cliReq, "tess@example.com"); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("non-Operator invited tester on CLI request: got %v, want ErrDenied", err)
	}

	if err := s.SetOperator(minh, "lan@example.com", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InviteTester(h, staleLan, cliReq, "bob@example.com"); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("demoted Operator copy invited tester on CLI request: got %v, want ErrDenied", err)
	}
	if _, err := s.InviteTester(h, staleLan, ownReq, "bob@example.com"); err != nil {
		t.Fatalf("demoted Operator still invites tester on their own request: %v", err)
	}

	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.Testers[cliReq], []string{"tess@example.com"}) || !slices.Equal(st.Testers[ownReq], []string{"bob@example.com"}) {
		t.Fatalf("persisted testers = %+v", st.Testers)
	}
}

func TestInviteTesterEnforcesProjectTeamPermissions(t *testing.T) {
	t.Parallel()
	s, staleLan, minh := twoOperators(t)

	repoDir := filepath.Join(t.TempDir(), "bakery-blog")
	if err := os.MkdirAll(filepath.Join(repoDir, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".t12", "config.json"), []byte(`{"name":"bakery-blog"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	const (
		edReq    = "r-20261122-100000-0010"
		lanReq   = "r-20261122-100000-0011"
		ghostReq = "r-20261122-100000-0012"
	)
	h := seedInviteTesterHome(t, map[string]string{
		edReq:    "person:ed@example.com",
		lanReq:   "person:lan@example.com",
		ghostReq: "person:ghost@example.com",
	})
	for _, id := range []string{edReq, lanReq, ghostReq} {
		if _, err := h.Append(id, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repoDir}}); err != nil {
			t.Fatal(err)
		}
	}

	edLink, err := s.Invite(minh, "bakery-blog", "ed@example.com", access.TeamDeveloper, access.InviteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Redeem(edLink, "", ""); err != nil {
		t.Fatal(err)
	}
	ed := access.User{Email: "ed@example.com"}

	if link, err := s.InviteTester(h, ed, edReq, "tess@example.com"); err != nil || link == "" {
		t.Fatalf("project Editor inviting tester on own request: link=%q err=%v", link, err)
	}
	if err := s.SetLevel(minh, "bakery-blog", "ed@example.com", access.TeamClient); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InviteTester(h, ed, edReq, "tess@example.com"); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("downgraded client invited tester: got %v, want ErrDenied", err)
	}
	if err := s.SetLevel(minh, "bakery-blog", "ed@example.com", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InviteTester(h, ed, edReq, "tess@example.com"); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("removed member invited tester: got %v, want ErrDenied", err)
	}

	if err := s.SetOperator(minh, "lan@example.com", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InviteTester(h, staleLan, lanReq, "bob@example.com"); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("demoted Operator without Editor grant invited tester: got %v, want ErrDenied", err)
	}
	if _, err := s.InviteTester(h, access.User{Email: "ghost@example.com"}, ghostReq, "bob@example.com"); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("nonexistent user invited tester: got %v, want ErrDenied", err)
	}
}
