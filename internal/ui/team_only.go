package ui

import (
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

const teamOnlyMessage = "This page is for the team running the project."

func (s *Server) teamOnly(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request, v viewer) {
		name := strings.TrimSpace(r.PathValue("project"))
		st, err := s.Access.Read()
		if err != nil {
			s.fail(w, err)
			return
		}
		if st.RoleIn(v.User, name) == access.TeamClient {
			deny(w, http.StatusForbidden, teamOnlyMessage)
			return
		}
		next(w, r, v)
	}
}
