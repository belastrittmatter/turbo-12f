package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

// state is what the UI remembers (conversation titles and pins, the agent setting, user preferences) in the database.
func (s *Server) state() uistate.Store { return uistate.Open(s.Home.DB) }

func (s *Server) ctx() context.Context { return context.Background() }

func (s *Server) denyAccessErr(w http.ResponseWriter, err error, deniedMsg string) {
	switch {
	case errors.Is(err, access.ErrDenied):
		if deniedMsg == "" || err != access.ErrDenied {
			deniedMsg = err.Error()
		}
		deny(w, http.StatusForbidden, deniedMsg)
	case errors.Is(err, access.ErrAsked), errors.Is(err, access.ErrTailscaleClaimed),
		errors.Is(err, access.ErrLastSignIn), errors.Is(err, access.ErrGitHubClaimed), errors.Is(err, access.ErrGitHubOther):
		deny(w, http.StatusConflict, err.Error())
	case errors.Is(err, access.ErrFull),
		errors.Is(err, access.ErrLink),
		errors.Is(err, access.ErrWeakPassword),
		errors.Is(err, access.ErrLongPassword),
		errors.Is(err, access.ErrBadEmail),
		errors.Is(err, access.ErrBadTailscale),
		errors.Is(err, access.ErrNoAccount),
		errors.Is(err, access.ErrBadInput):
		deny(w, http.StatusBadRequest, err.Error())
	default:
		s.fail(w, err)
	}
}

type accessUser struct {
	Email       string `json:"email"`
	Operator    bool   `json:"operator"`
	HasPassword bool   `json:"hasPassword"`
	Tailscale   string `json:"tailscale,omitempty"`
}

type teamMember struct {
	Email string `json:"email"`
	Level string `json:"level"`
}

type team struct {
	Project string       `json:"project"`
	Members []teamMember `json:"members"`
}

type knownContact struct {
	Email     string `json:"email"`
	Handle    string `json:"handle,omitempty"`
	Tailscale string `json:"tailscale,omitempty"`
	Operator  bool   `json:"operator,omitempty"`
	Source    string `json:"source,omitempty"`
}

type accessPage struct {
	Users         []accessUser    `json:"users"`
	Teams         []team          `json:"teams"`
	Pending       []access.Asking `json:"pending"`
	Projects      []string        `json:"projects"`
	KnownContacts []knownContact  `json:"knownContacts,omitempty"`
}

func (s *Server) collectKnownContacts(st access.State) []knownContact {
	byEmail := map[string]knownContact{}
	merge := func(email, tailscale, source string, operator bool) {
		email = access.Normalize(email)
		if email == "" {
			return
		}
		tailscale = access.Normalize(tailscale)
		cur, exists := byEmail[email]
		if !exists {
			byEmail[email] = knownContact{
				Email:     email,
				Tailscale: tailscale,
				Operator:  operator,
				Source:    source,
			}
			return
		}
		if cur.Tailscale == "" && tailscale != "" {
			cur.Tailscale = tailscale
		}
		if operator {
			cur.Operator = true
		}
		byEmail[email] = cur
	}
	for _, u := range st.Users {
		src := "member"
		if u.Operator {
			src = "operator"
		}
		merge(u.Email, u.Tailscale, src, u.Operator)
		if u.Handle != "" {
			c := byEmail[u.Email]
			c.Handle = u.Handle
			byEmail[u.Email] = c
		}
	}
	for email, p := range st.Asking {
		merge(email, p.Tailscale, "pending", false)
	}
	for _, ms := range st.Teams {
		for email := range ms {
			merge(email, "", "team", false)
		}
	}
	for _, emails := range st.Testers {
		for _, email := range emails {
			merge(email, "", "tester", false)
		}
	}
	if entries, err := s.homeEntries(); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.opener, "person:") {
				merge(strings.TrimPrefix(e.opener, "person:"), "", "history", false)
			}
		}
	}
	out := make([]knownContact, 0, len(byEmail))
	for _, c := range byEmail {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b knownContact) int { return strings.Compare(a.Email, b.Email) })
	return out
}

var discoverProjects = (*Server).projects

func (s *Server) accessPage(w http.ResponseWriter, r *http.Request, v viewer) {
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	seen := map[string]struct{}{}
	teams := []team{}
	for p, ms := range st.Teams {
		if p != "" {
			seen[p] = struct{}{}
		}
		t := team{Project: p, Members: []teamMember{}}
		for e, l := range ms {
			t.Members = append(t.Members, teamMember{e, l})
		}
		slices.SortFunc(t.Members, func(a, b teamMember) int { return strings.Compare(a.Email, b.Email) })
		teams = append(teams, t)
	}
	slices.SortFunc(teams, func(a, b team) int { return strings.Compare(a.Project, b.Project) })
	discovered, err := discoverProjects(s)
	if err != nil && s.Log != nil {
		fmt.Fprintf(s.Log, "t12 ui: access projects: %v\n", err)
	}
	for p := range discovered {
		if p != "" {
			seen[p] = struct{}{}
		}
	}
	projects := make([]string, 0, len(seen))
	for p := range seen {
		projects = append(projects, p)
	}
	slices.Sort(projects)
	users := []accessUser{}
	for _, u := range st.Users {
		users = append(users, accessUser{Email: u.Email, Operator: u.Operator, HasPassword: u.HasPassword(), Tailscale: u.Tailscale})
	}
	slices.SortFunc(users, func(a, b accessUser) int { return strings.Compare(a.Email, b.Email) })
	writeJSON(w, http.StatusOK, accessPage{
		Users:         users,
		Teams:         teams,
		Pending:       s.Access.Waiting(st),
		Projects:      projects,
		KnownContacts: s.collectKnownContacts(st),
	})
}

type projectInheritedMemberView struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	Level string `json:"level"`
}

type projectAccessPage struct {
	Project       string                       `json:"project"`
	Team          *projectTeamRef              `json:"team,omitempty"`
	CanManage     bool                         `json:"canManage"`
	Mail          bool                         `json:"mail"`
	Operators     []string                     `json:"operators"`
	Members       []teamMember                 `json:"members"`
	TeamMembers   []projectInheritedMemberView `json:"teamMembers,omitempty"`
	KnownUsers    []string                     `json:"knownUsers,omitempty"`
	KnownContacts []knownContact               `json:"knownContacts,omitempty"`
}

func (s *Server) projectAccessPage(w http.ResponseWriter, r *http.Request, v viewer) {
	name, _, st, ok := s.projectWithState(w, r, v)
	if !ok {
		return
	}
	operators := st.Operators()
	rawMembers := st.ProjectMembers(name)
	members := make([]teamMember, 0, len(rawMembers))
	for _, m := range rawMembers {
		members = append(members, teamMember{Email: m.Email, Level: m.Level})
	}
	var teamRef *projectTeamRef
	var teamMembers []projectInheritedMemberView
	if wt, inherited := st.ProjectInheritedMembers(name); wt != nil {
		teamRef = &projectTeamRef{Slug: wt.Slug, Name: wt.Name}
		for _, m := range inherited {
			teamMembers = append(teamMembers, projectInheritedMemberView{Email: m.Email, Role: m.Role, Level: m.Level})
		}
	}
	isOp := st.IsOperator(v.User.Email)
	canManage := st.CanManageProject(v.User, name)
	var knownUsers []string
	var knownContacts []knownContact
	if isOp {
		teamMap := st.Teams[name]
		for _, u := range st.Users {
			if u.Operator {
				continue
			}
			if _, onTeam := teamMap[u.Email]; onTeam {
				continue
			}
			knownUsers = append(knownUsers, u.Email)
		}
		slices.Sort(knownUsers)
		for _, c := range s.collectKnownContacts(st) {
			if c.Operator {
				continue
			}
			knownContacts = append(knownContacts, c)
		}
	}
	writeJSON(w, http.StatusOK, projectAccessPage{
		Project:       name,
		Team:          teamRef,
		CanManage:     canManage,
		Mail:          s.Mail != nil,
		Operators:     operators,
		Members:       members,
		TeamMembers:   teamMembers,
		KnownUsers:    knownUsers,
		KnownContacts: knownContacts,
	})
}

func (s *Server) authorizeProjectShare(w http.ResponseWriter, r *http.Request, v viewer) (string, bool) {
	name := strings.TrimSpace(r.PathValue("project"))
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return "", false
	}
	if !st.CanManageProject(v.User, name) {
		deny(w, http.StatusForbidden, "only an Operator or project Editor can manage project access")
		return "", false
	}
	projects, archived, err := s.allProjects()
	if err != nil {
		s.fail(w, err)
		return "", false
	}
	_, inActive := projects[name]
	_, inArchived := archived[name]
	if !inActive && !inArchived {
		deny(w, http.StatusBadRequest, fmt.Sprintf("unknown project %q", name))
		return "", false
	}
	return name, true
}

func (s *Server) projectShareInvite(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	name, ok := s.authorizeProjectShare(w, r, v)
	if !ok {
		return
	}
	email := access.Normalize(r.PostFormValue("email"))
	level := strings.TrimSpace(r.PostFormValue("level"))
	var opts access.InviteOptions
	if v.User.Operator {
		opts.Password = r.PostFormValue("password")
		opts.Tailscale = r.PostFormValue("tailscale")
	}
	link, prevLevel, err := s.Access.ShareProjectWithOptions(v.User, name, email, level, opts)
	if err != nil {
		s.denyAccessErr(w, err, "only an Operator or project Editor can manage project access")
		return
	}
	res := fields{
		"updated": prevLevel != "",
		"email":   email,
		"level":   level,
	}
	var notice string
	if link != "" {
		inviteURL := s.linkURL(link)
		s.send(email, "You are invited to the factory", fmt.Sprintf("%s added you to %s as %s. Open this link within 15 minutes to sign in:\n\n%s\n",
			v.User.Email, name, level, inviteURL))
		notice = fmt.Sprintf("Invited %s to %s as %s.", email, name, level)
		if s.Mail == nil && v.User.Operator {
			res["inviteLink"] = inviteURL
		}
	} else {
		if s.Mail != nil {
			if merr := s.Mail(email, "Your access in the factory was updated", fmt.Sprintf("%s gave you %s access to %s. Sign in at:\n\n%s\n",
				v.User.Email, level, name, strings.TrimRight(s.BaseURL, "/"))); merr != nil && s.Log != nil {
				fmt.Fprintf(s.Log, "t12 ui: mail to %s failed: %v\n", email, merr)
			}
		}
		switch {
		case prevLevel == "":
			notice = fmt.Sprintf("Added %s to %s as %s. They can sign in with their existing account.", email, name, level)
		case prevLevel == level:
			notice = fmt.Sprintf("%s already has %s access to %s.", email, level, name)
		default:
			notice = fmt.Sprintf("Updated %s on %s from %s to %s.", email, name, prevLevel, level)
		}
	}
	res["notice"] = notice
	okJSON(w, res)
}

func (s *Server) projectSetLevel(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	name, ok := s.authorizeProjectShare(w, r, v)
	if !ok {
		return
	}
	email := access.Normalize(r.PostFormValue("email"))
	level := strings.TrimSpace(r.PostFormValue("level"))
	if err := s.Access.SetProjectMemberLevel(v.User, name, email, level); err != nil {
		s.denyAccessErr(w, err, "only an Operator or project Editor can manage project access")
		return
	}
	notice := fmt.Sprintf("%s is now %s on %s.", email, level, name)
	if level == "" {
		notice = fmt.Sprintf("Removed %s from %s.", email, name)
	}
	okJSON(w, fields{"notice": notice})
}

func (s *Server) acted(w http.ResponseWriter, err error, notice string) {
	if err != nil {
		s.denyAccessErr(w, err, "only an Operator can do that")
		return
	}
	okJSON(w, fields{"notice": notice})
}

func (s *Server) invite(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	email, project, level, pw, ts := access.Normalize(r.PostFormValue("email")), strings.TrimSpace(r.PostFormValue("project")), strings.TrimSpace(r.PostFormValue("level")), r.PostFormValue("password"), r.PostFormValue("tailscale")
	link, err := s.Access.Invite(v.User, project, email, level, access.InviteOptions{Password: pw, Tailscale: ts})
	if err == nil {
		s.send(email, "You are invited to the factory", fmt.Sprintf("%s added you to the %s team as %s. Open this link within 15 minutes to sign in:\n\n%s\n",
			v.User.Email, project, level, s.linkURL(link)))
	}
	s.acted(w, err, fmt.Sprintf("Invited %s to %s as %s.", email, project, level))
}

func (s *Server) setUserPassword(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	email := access.Normalize(r.PostFormValue("email"))
	err := s.Access.SetUserPassword(v.User, email, r.PostFormValue("password"))
	if err == nil {
		s.clearPasswordFails(email)
	}
	s.acted(w, err, "Password updated for "+email+".")
}

func (s *Server) setUserTailscale(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	email, login := access.Normalize(r.PostFormValue("email")), access.Normalize(r.PostFormValue("login"))
	err := s.Access.SetTailscale(v.User, email, login)
	notice := fmt.Sprintf("Tailscale login for %s updated.", email)
	if login == "" {
		notice = fmt.Sprintf("Tailscale login cleared for %s.", email)
	}
	s.acted(w, err, notice)
}

func (s *Server) setLevel(w http.ResponseWriter, r *http.Request, v viewer) {
	email, project, level := access.Normalize(r.PostFormValue("email")), r.PostFormValue("project"), r.PostFormValue("level")
	err := s.Access.SetLevel(v.User, project, email, level)
	notice := fmt.Sprintf("%s is now %s on %s.", email, level, project)
	if level == "" {
		notice = fmt.Sprintf("%s is off the %s team.", email, project)
	}
	s.acted(w, err, notice)
}

func (s *Server) setOperator(w http.ResponseWriter, r *http.Request, v viewer) {
	email, on := access.Normalize(r.PostFormValue("email")), r.PostFormValue("operator") == "1"
	err := s.Access.SetOperator(v.User, email, on)
	notice := email + " is now an Operator."
	if !on {
		notice = email + " is a Member again."
	}
	s.acted(w, err, notice)
}

func (s *Server) transfer(w http.ResponseWriter, r *http.Request, v viewer) {
	email := access.Normalize(r.PostFormValue("email"))
	err := s.Access.Transfer(v.User, email)
	s.acted(w, err, "You handed the Operator role to "+email+".")
}

func (s *Server) approveAccess(w http.ResponseWriter, r *http.Request, v viewer) {
	email := access.Normalize(r.PostFormValue("email"))
	err := s.Access.Approve(v.User, email, r.PostFormValue("code"))
	s.acted(w, err, email+" can come in now. Invite them to a project to give them a level.")
}

func (s *Server) denyAccess(w http.ResponseWriter, r *http.Request, v viewer) {
	email := access.Normalize(r.PostFormValue("email"))
	err := s.Access.Deny(v.User, email)
	s.acted(w, err, email+" is not let in.")
}

func (s *Server) denyAllAccess(w http.ResponseWriter, r *http.Request, v viewer) {
	err := s.Access.DenyAll(v.User)
	s.acted(w, err, "Nobody waiting is let in.")
}
