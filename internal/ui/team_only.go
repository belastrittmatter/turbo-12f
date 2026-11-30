package ui

import (
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

// teamOnlyMessage is what a client reads where the page is for the team running the project. The web app matches it
// to show the calm "this page is for the team" state instead of an error.
const teamOnlyMessage = "This page is for the team running the project."

// teamOnly refuses a viewer whose role in the team that owns the project is client: CI, logs, analytics, variables,
// storage, usage, settings and the access list are the factory's own pages. Overview, board, conversations and
// deployments stay open to clients, so they are not wrapped.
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
