package access_test

import (
	"errors"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

func TestAnyoneSignsUpAndWaitsForNobody(t *testing.T) {
	t.Parallel()
	s, _, _ := twoOperators(t)
	res, err := s.SignUp(" Hoa@Example.com ", access.SignUpOptions{Local: true})
	if err != nil || res.SessionID == "" {
		t.Fatalf("sign-up: %+v %v", res, err)
	}
	u, ok, err := s.User(res.SessionID)
	if err != nil || !ok || u.Email != "hoa@example.com" || u.Operator {
		t.Fatalf("session user = %+v ok=%v err=%v", u, ok, err)
	}
	if _, err := s.SignUp("not an address", access.SignUpOptions{Local: true}); err == nil {
		t.Fatal("a bad address signed up")
	}
}

func TestTheFirstSignUpOnAFactoryWithoutOperatorMakesTheOperatorWhenAllowed(t *testing.T) {
	t.Parallel()
	s, _, _ := twoOperators(t)
	st, _ := s.Read()
	if !st.HasOperator() {
		t.Fatal("fixture has no operator")
	}
	res, err := s.SignUp("kim@example.com", access.SignUpOptions{FirstOperator: true, Local: true})
	if err != nil {
		t.Fatal(err)
	}
	if u, _, _ := s.User(res.SessionID); u.Operator {
		t.Fatal("a later first-operator sign-up became an Operator")
	}
}

func TestATeamAdminAnswersARequestForAccessWithItsCode(t *testing.T) {
	t.Parallel()
	s, lan, _ := twoOperators(t)
	ada, err := s.SignUp("ada@example.com", access.SignUpOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	adaUser, _, _ := s.User(ada.SessionID)
	if _, err := s.CreateTeam(adaUser, "bakery", "Bakery", ""); err != nil {
		t.Fatal(err)
	}
	kim, err := s.SignUp("kim@example.com", access.SignUpOptions{Local: true})
	if err != nil {
		t.Fatal(err)
	}
	kimUser, _, _ := s.User(kim.SessionID)
	req, err := s.RequestTeamAccess(kimUser, "bakery")
	if err != nil || len(req.Code) != 6 {
		t.Fatalf("request: %+v %v", req, err)
	}
	if err := s.ApproveTeamRequest(kimUser, "bakery", kimUser.Email, req.Code, access.TeamAdmin); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("the requester approved themselves: %v", err)
	}
	if err := s.ApproveTeamRequest(lan, "bakery", kimUser.Email, req.Code, access.TeamClient); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("an Operator outside the team answered: %v", err)
	}
	if err := s.ApproveTeamRequest(adaUser, "bakery", kimUser.Email, req.Code, access.TeamClient); err != nil {
		t.Fatalf("the team admin could not answer: %v", err)
	}
	st, _ := s.Read()
	if st.Workspaces["bakery"].Members[kimUser.Email] != access.TeamClient {
		t.Fatalf("members = %v", st.Workspaces["bakery"].Members)
	}
}
