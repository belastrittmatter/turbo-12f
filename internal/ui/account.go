package ui

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

type accountTeamView struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Icon        string `json:"icon,omitempty"`
	Role        string `json:"role"`
	MemberCount int    `json:"memberCount"`
	CanManage   bool   `json:"canManage"`
}

type accountProjectView struct {
	Name string          `json:"name"`
	Role string          `json:"role"`
	Via  string          `json:"via"`
	Team *projectTeamRef `json:"team,omitempty"`
}

type accountSettingsPage struct {
	Email            string               `json:"email"`
	Handle           string               `json:"handle,omitempty"`
	Avatar           string               `json:"avatar,omitempty"`
	DisplayName      string               `json:"displayName,omitempty"`
	Created          int64                `json:"created"`
	Operator         bool                 `json:"operator"`
	HasPassword      bool                 `json:"hasPassword"`
	Tailscale        string               `json:"tailscale,omitempty"`
	CurrentTailscale string               `json:"currentTailscale,omitempty"`
	GitHubEnabled    bool                 `json:"githubEnabled,omitempty"`
	GitHubLogin      string               `json:"githubLogin,omitempty"`
	GitHubLinked     int64                `json:"githubLinked,omitempty"`
	OtherSessions    int                  `json:"otherSessions"`
	Teams            []accountTeamView    `json:"teams"`
	Projects         []accountProjectView `json:"projects"`
	DeleteBlockers   []string             `json:"deleteBlockers"`
}

func (s *Server) accountSettingsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	entries, err := s.homeEntries()
	if err != nil {
		s.fail(w, err)
		return
	}
	connected, err := s.Home.ConnectedProjects()
	if err != nil {
		s.fail(w, err)
		return
	}
	inv := s.buildProjectInventory(entries, connected)
	email := v.User.Email

	teams := []accountTeamView{}
	for _, wt := range st.Workspaces {
		role := wt.Members[email]
		if role == "" {
			continue
		}
		teams = append(teams, accountTeamView{
			Slug:        wt.Slug,
			Name:        wt.Name,
			Icon:        wt.Icon,
			Role:        role,
			MemberCount: len(wt.Members),
			CanManage:   st.CanManageTeam(v.User, wt.Slug),
		})
	}
	slices.SortFunc(teams, func(a, b accountTeamView) int { return strings.Compare(a.Slug, b.Slug) })

	seen, _ := visibleProjects(st, v.User, inv.active)
	slices.Sort(seen)
	projects := make([]accountProjectView, 0, len(seen))
	for _, name := range seen {
		role := st.RoleIn(v.User, name)
		p := accountProjectView{Name: name, Role: role, Via: "direct"}
		if wt, ok := st.TeamOfProject(name); ok {
			p.Team = &projectTeamRef{Slug: wt.Slug, Name: wt.Name}
		}
		_, inTeam := st.TeamOfProject(name)
		switch {
		case st.Teams[name][email] == role:
			p.Via = "direct"
		case inTeam:
			p.Via = "team"
		default:
			p.Via = "operator"
		}
		projects = append(projects, p)
	}

	blockers := st.DeleteBlockers(email)
	if blockers == nil {
		blockers = []string{}
	}
	otherSessions, err := s.Access.OtherSessions(email, v.Session)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := accountSettingsPage{
		Email:          email,
		Handle:         v.User.Handle,
		Avatar:         v.User.Avatar,
		Created:        int64(v.User.Created),
		Operator:       v.User.Operator,
		HasPassword:    v.User.HasPassword(),
		Tailscale:      v.User.Tailscale,
		GitHubEnabled:  s.GitHub.enabled(),
		GitHubLogin:    v.User.GitHubLogin,
		GitHubLinked:   int64(v.User.GitHubLinked),
		OtherSessions:  otherSessions,
		Teams:          teams,
		Projects:       projects,
		DeleteBlockers: blockers,
	}
	if prof, _, perr := s.readProfile("account settings", email); perr == nil {
		out.DisplayName = prof.DisplayName
	}
	if tsLogin, hasTS := s.tailscaleLogin(r); hasTS && tsLogin != email && tsLogin != v.User.Tailscale {
		out.CurrentTailscale = tsLogin
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) saveAccountGeneral(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	name := strings.TrimSpace(r.PostFormValue("displayName"))
	handle := access.NormalizeHandle(r.PostFormValue("handle"))
	if utf8.RuneCountInString(name) > access.MaxShortFieldLen {
		deny(w, http.StatusBadRequest, fmt.Sprintf("keep your name under %d characters", access.MaxShortFieldLen))
		return
	}
	prof, _, err := s.Access.ReadProfile(v.User.Email)
	if err != nil {
		deny(w, http.StatusConflict, "Your saved profile could not be read, so your name was not changed. Open the Observer profile to replace it.")
		return
	}
	if err := s.Access.SetHandle(v.User, handle); err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	if prof.DisplayName != name {
		prof.DisplayName = name
		if _, err := s.Access.SaveProfile(v.User.Email, prof, false); err != nil {
			s.denyAccessErr(w, err, "")
			return
		}
	}
	okJSON(w, fields{"notice": "Account details saved.", "displayName": name, "handle": handle})
}

func (s *Server) signOutOtherSessions(w http.ResponseWriter, _ *http.Request, v viewer) {
	ended, err := s.Access.SignOutOthers(v.User, v.Session)
	if err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	notice := "No other sessions were signed in."
	switch {
	case ended == 1:
		notice = "Signed out 1 other session."
	case ended > 1:
		notice = fmt.Sprintf("Signed out %d other sessions.", ended)
	}
	okJSON(w, fields{"notice": notice, "ended": ended})
}

func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	expected := v.User.Email
	if v.User.Handle != "" {
		expected = v.User.Handle
	}
	typed := strings.ToLower(strings.TrimSpace(r.PostFormValue("confirm")))
	if v.User.Handle != "" {
		typed = access.NormalizeHandle(typed)
	}
	if typed != expected {
		deny(w, http.StatusBadRequest, fmt.Sprintf("type %s to confirm deleting your account", expected))
		return
	}
	if err := s.Access.DeleteAccount(v.User); err != nil {
		if errors.Is(err, access.ErrBadInput) {
			deny(w, http.StatusConflict, err.Error())
			return
		}
		s.denyAccessErr(w, err, "")
		return
	}
	if s.TrustTailscale {
		s.setTailscaleOptOut(w, true)
	}
	s.setCookie(w, "")
	okJSON(w, fields{"notice": "Your account was deleted."})
}
