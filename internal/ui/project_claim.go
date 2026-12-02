package ui

import (
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

func (s *Server) claimNewProject(u access.User, name, team string) error {
	if _, err := s.Access.ClaimProject(u, name, team); err != nil {
		return err
	}
	return nil
}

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
