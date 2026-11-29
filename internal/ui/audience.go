package ui

import (
	"net/http"

	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

// saveAudience remembers which view of the overviews the signed-in user chose. The browser keeps a copy in
// localStorage so the page paints with it before the session arrives; this is the copy that follows the user.
func (s *Server) saveAudience(w http.ResponseWriter, r *http.Request, v viewer) {
	view, ok := uistate.ParseAudience(r.PostFormValue("view"))
	if !ok {
		deny(w, http.StatusBadRequest, "choose the client view or the factory view")
		return
	}
	if err := s.state().SetAudience(s.ctx(), v.User.Email, view); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w, fields{"view": string(view)})
}
