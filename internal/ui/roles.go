package ui

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func lacks(role, does, needs string) string {
	if role == "" {
		return fmt.Sprintf("You can't %s here.", does)
	}
	return fmt.Sprintf("Your role (%s) can't %s. Ask an admin for %s.", access.RoleLabel(role), does, needs)
}

func (a reqAccess) cannot(does, needs string) string { return lacks(a.Role, does, needs) }

// mayWrite is why a person may not write into a conversation, or "" when they may: running the factory takes the
// Run permission; answering what the factory itself asked takes only the Answer permission.
func (s *Server) mayWrite(a reqAccess) string {
	if a.Caps.Run {
		return ""
	}
	if a.Caps.Answer {
		if c, err := rolecontext.View(s.Home, a.ID); err == nil && len(c.Questions) > 0 {
			return ""
		}
	}
	return a.cannot("send to the factory", "Developer")
}

// projectAdmin lets through only a person who manages the project's team: archiving and deleting a project are its
// admin's, never the Operator flag's.
func (s *Server) projectAdmin(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request, v viewer) {
		name := strings.TrimSpace(r.PathValue("project"))
		st, err := s.Access.Read()
		if err != nil {
			s.fail(w, err)
			return
		}
		role := st.RoleIn(v.User, name)
		if role == "" {
			notFound(w)
			return
		}
		if !st.CanManageProject(v.User, name) {
			deny(w, http.StatusForbidden, lacks(role, "archive or delete this project", "Admin"))
			return
		}
		next(w, r, v)
	}
}
