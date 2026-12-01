package ui

import (
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

// claimNewProject makes a project the person just started belong to one of their teams (a personal one when they have
// none), so it is theirs and their team's from the first minute: nobody has to grant access afterwards. An Operator is
// no exception: a project always belongs to a team.
func (s *Server) claimNewProject(u access.User, name, team string) error {
	if _, err := s.Access.ClaimProject(u, name, team); err != nil {
		return err
	}
	return nil
}

// refuseTakenName stops a person from starting a project under the name of one they cannot see.
func (s *Server) refuseTakenName(st access.State, u access.User, name string) error {
	if u.Operator {
		return nil
	}
	if _, granted := st.Level(u, name); granted {
		return nil
	}
	if _, taken, err := s.Home.FindProjectByName(name); err == nil && taken {
		return forbid(fmt.Sprintf("a project called %s already exists; choose another name", name))
	}
	return nil
}
