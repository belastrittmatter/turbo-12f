package ui

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

// Asking a team for access: anyone who is signed in may open a team they are not on and ask to join. The request
// carries a short check code; the team's admins see it next to the request, compare it with the person, and let
// them in with a role or turn them down.

type teamRequestView struct {
	Email   string `json:"email"`
	Name    string `json:"name,omitempty"`
	Handle  string `json:"handle,omitempty"`
	Code    string `json:"code"`
	Created int64  `json:"created"`
}

// teamAskPage is what a person who is not on a team sees when they open it.
type teamAskPage struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// State is "none" (nothing asked yet) or "asked" (waiting for an admin); a person on the team gets the team
	// page itself.
	State   string `json:"state"`
	Code    string `json:"code,omitempty"`
	Created int64  `json:"created,omitempty"`
}

func (s *Server) teamAskPageFor(st access.State, slug string, u access.User) (teamAskPage, bool) {
	wt, ok := st.Workspaces[slug]
	if !ok {
		return teamAskPage{}, false
	}
	out := teamAskPage{Slug: wt.Slug, Name: wt.Name, Description: wt.Description, State: "none"}
	if r, asked := st.TeamRequestOf(slug, u.Email); asked {
		out.State, out.Code, out.Created = "asked", r.Code, int64(r.Created)
	}
	return out, true
}

func (s *Server) teamRequestPage(w http.ResponseWriter, r *http.Request, v viewer) {
	slug := strings.TrimSpace(r.PathValue("team"))
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	if st.CanSeeTeam(v.User, slug) {
		deny(w, http.StatusConflict, "you are already on this team")
		return
	}
	page, ok := s.teamAskPageFor(st, slug, v.User)
	if !ok {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) requestTeamAccess(w http.ResponseWriter, r *http.Request, v viewer) {
	slug := strings.TrimSpace(r.PathValue("team"))
	req, err := s.Access.RequestTeamAccess(v.User, slug)
	if err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	s.mailTeamAdmins(slug, req)
	okJSON(w, fields{"notice": "Asked for access. Tell a team admin your check code.", "code": req.Code})
}

// mailTeamAdmins tells the team's owners by mail when this factory sends mail; the app shows the request either way.
func (s *Server) mailTeamAdmins(slug string, req access.TeamRequest) {
	if s.Mail == nil {
		return
	}
	st, err := s.Access.Read()
	if err != nil {
		return
	}
	wt := st.Workspaces[slug]
	for email, role := range wt.Members {
		if role != access.TeamOwner {
			continue
		}
		s.signIns.Go(func() {
			s.send(email, "Someone asks to join "+wt.Name, fmt.Sprintf("%s asks to join the team %s. Their check code is %s: confirm it with them, then approve or deny in the app:\n\n%s/t/%s/people\n",
				req.Email, wt.Name, req.Code, strings.TrimRight(s.BaseURL, "/"), wt.Slug))
		})
	}
}

func (s *Server) cancelTeamRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	slug := strings.TrimSpace(r.PathValue("team"))
	if err := s.Access.CancelTeamRequest(v.User, slug); err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	okJSON(w, fields{"notice": "Request withdrawn."})
}

func (s *Server) approveTeamRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	email := access.Normalize(r.PostFormValue("email"))
	role := strings.TrimSpace(r.PostFormValue("role"))
	if err := s.Access.ApproveTeamRequest(v.User, slug, email, r.PostFormValue("code"), role); err != nil {
		s.denyAccessErr(w, err, "only an Operator or team Owner can answer requests for access")
		return
	}
	if s.Mail != nil {
		s.signIns.Go(func() {
			s.send(email, "You are on the team", fmt.Sprintf("%s let you into the team %s as %s. Open it here:\n\n%s/t/%s\n", v.User.Email, slug, role, strings.TrimRight(s.BaseURL, "/"), slug))
		})
	}
	okJSON(w, fields{"notice": fmt.Sprintf("%s is now on team %s as %s.", email, slug, role)})
}

func (s *Server) denyTeamRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	email := access.Normalize(r.PostFormValue("email"))
	if err := s.Access.DenyTeamRequest(v.User, slug, email); err != nil {
		s.denyAccessErr(w, err, "only an Operator or team Owner can answer requests for access")
		return
	}
	okJSON(w, fields{"notice": fmt.Sprintf("%s is not let into team %s.", email, slug)})
}
