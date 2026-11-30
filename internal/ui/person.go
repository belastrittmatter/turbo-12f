package ui

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

// A person's page: /u/<handle> in the web app, GET /api/people/<handle> here. Any signed-in person may open it. It
// shows what the person chose to say (bio, pinned projects) and, of their teams and projects, only what the viewer
// may see anyway.

// meHandle stands for the viewer in /api/people/{handle} and /u/{handle}.
const meHandle = "me"

type personTeam struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
	Role string `json:"role"`
}

type pinnedProject struct {
	Name       string `json:"name"`
	Repository string `json:"repository,omitempty"`
	Team       string `json:"team,omitempty"`
}

type personLimits struct {
	Bio    int `json:"bio"`
	Pinned int `json:"pinned"`
}

type personProfile struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
	// Email is told to the person, to Operators and to people who share a team with them.
	Email    string          `json:"email,omitempty"`
	Avatar   string          `json:"avatar,omitempty"`
	Bio      string          `json:"bio"`
	Joined   string          `json:"joined,omitempty"`
	Self     bool            `json:"self"`
	Teams    []personTeam    `json:"teams"`
	Pinned   []pinnedProject `json:"pinned"`
	Pinnable []string        `json:"pinnable,omitempty"`
	Limits   personLimits    `json:"limits"`
}

func userOf(st access.State, email string) (access.User, bool) {
	for _, u := range st.Users {
		if u.Email == email {
			return u, true
		}
	}
	return access.User{}, false
}

// subjectOf finds the account a /u/<handle> address names; "me" is the viewer.
func subjectOf(st access.State, v viewer, handle string) (access.User, bool) {
	handle = access.NormalizeHandle(handle)
	if handle == meHandle {
		return userOf(st, v.User.Email)
	}
	email, ok := st.HandleOwner(handle)
	if !ok {
		return access.User{}, false
	}
	return userOf(st, email)
}

// sharesTeam reports whether two people are members (not just invitees) of one team.
func sharesTeam(st access.State, a, b string) bool {
	for _, wt := range st.Workspaces {
		if _, pa := wt.Invites[a]; wt.Members[a] != "" && !pa && wt.Members[b] != "" {
			if _, pb := wt.Invites[b]; !pb {
				return true
			}
		}
	}
	return false
}

func displayNameOf(prof access.UserProfile, subject access.User, self bool) string {
	if name := strings.TrimSpace(prof.DisplayName); name != "" {
		return name
	}
	if subject.Handle != "" {
		return subject.Handle
	}
	if self {
		local, _, _ := strings.Cut(subject.Email, "@")
		return local
	}
	return "Someone"
}

func (s *Server) personPage(w http.ResponseWriter, r *http.Request, v viewer) {
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	subject, ok := subjectOf(st, v, r.PathValue("handle"))
	if !ok {
		notFound(w)
		return
	}
	self := subject.Email == v.User.Email
	prof, _, err := s.Access.ReadProfile(subject.Email)
	if err != nil {
		prof = access.UserProfile{}
	}
	pub, err := s.Access.ReadPublicProfile(subject.Email)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := personProfile{
		Handle: subject.Handle,
		Name:   displayNameOf(prof, subject, self),
		Avatar: subject.Avatar,
		Bio:    pub.Bio,
		Self:   self,
		Teams:  []personTeam{},
		Pinned: []pinnedProject{},
		Limits: personLimits{Bio: access.MaxBioRunes, Pinned: access.MaxPinned},
	}
	if subject.Created > 0 {
		out.Joined = time.Unix(int64(subject.Created), 0).UTC().Format(time.DateOnly)
	}
	if self || v.User.Operator || sharesTeam(st, v.User.Email, subject.Email) {
		out.Email = subject.Email
	}
	for _, wt := range st.VisibleTeams(v.User) {
		if _, pending := wt.Invites[subject.Email]; wt.Members[subject.Email] != "" && !pending {
			out.Teams = append(out.Teams, personTeam{Slug: wt.Slug, Name: wt.Name, Icon: wt.Icon, Role: wt.Members[subject.Email]})
		}
	}
	projects, err := s.projects()
	if err != nil {
		s.fail(w, err)
		return
	}
	repos := map[string]string{}
	if connected, err := s.Home.ConnectedProjects(); err == nil {
		for _, cp := range connected {
			repos[cp.Name] = cp.Repository
		}
	}
	pinnable, _ := visibleProjects(st, subject, projects)
	for _, name := range pub.Pinned {
		// Only what the owner can still open, and the viewer may open too.
		if _, active := projects[name]; !active || !slices.Contains(pinnable, name) {
			continue
		}
		if _, seen := st.Level(v.User, name); !seen {
			continue
		}
		p := pinnedProject{Name: name, Repository: repos[name]}
		if wt, owned := st.TeamOfProject(name); owned && st.CanSeeTeam(v.User, wt.Slug) {
			p.Team = wt.Name
		}
		out.Pinned = append(out.Pinned, p)
	}
	if self {
		out.Pinnable = pinnable
	}
	writeJSON(w, http.StatusOK, out)
}

func parseActivityYear(r *http.Request, now time.Time) (int, bool) {
	// No year, or 0, is the last 52 weeks.
	raw := strings.TrimSpace(r.URL.Query().Get("year"))
	if raw == "" {
		return 0, true
	}
	year, err := strconv.Atoi(raw)
	return year, err == nil && (year == 0 || (year >= 2000 && year <= now.UTC().Year()+1))
}

// personActivityPage is the heat map and feed of one person, as the viewer may see them.
func (s *Server) personActivityPage(w http.ResponseWriter, r *http.Request, v viewer) {
	now := time.Now()
	year, ok := parseActivityYear(r, now)
	if !ok {
		deny(w, http.StatusBadRequest, "choose a year since 2000")
		return
	}
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	subject, found := subjectOf(st, v, r.PathValue("handle"))
	if !found {
		notFound(w)
		return
	}
	page, err := s.activityOf(s.ctx(), seenBy(st, v.User, subject.Email == v.User.Email), activityIdents(st, subject), year, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	page.Handle = subject.Handle
	writeJSON(w, http.StatusOK, page)
}

// teamActivityPage is the heat map of a team: what its members did in the team's own projects that the viewer may
// see. It has no feed: the people behind it are on the team's page.
func (s *Server) teamActivityPage(w http.ResponseWriter, r *http.Request, v viewer) {
	now := time.Now()
	year, ok := parseActivityYear(r, now)
	if !ok {
		deny(w, http.StatusBadRequest, "choose a year since 2000")
		return
	}
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	wt, found := st.Workspaces[slug]
	if !found || !st.CanSeeTeam(v.User, slug) {
		notFound(w)
		return
	}
	var idents []string
	for email := range wt.Members {
		if _, pending := wt.Invites[email]; pending {
			continue
		}
		if u, ok := userOf(st, email); ok {
			for _, id := range activityIdents(st, u) {
				if !slices.Contains(idents, id) {
					idents = append(idents, id)
				}
			}
		}
	}
	slices.Sort(idents)
	inTeam := seenBy(st, v.User, false)
	seen := func(project, opener string) bool {
		return slices.Contains(wt.Projects, project) && inTeam(project, opener)
	}
	page, err := s.activityOf(s.ctx(), seen, idents, year, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	page.Feed, page.FeedHasMore = []activityItem{}, false
	writeJSON(w, http.StatusOK, page)
}

// savePublicProfile saves the viewer's bio and pinned projects.
func (s *Server) savePublicProfile(w http.ResponseWriter, r *http.Request, v viewer) {
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read the form")
		return
	}
	clean, err := access.CleanPublicProfile(access.PublicProfile{Bio: r.PostFormValue("bio"), Pinned: r.PostForm["pinned"]})
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	projects, err := s.projects()
	if err != nil {
		s.fail(w, err)
		return
	}
	pinnable, _ := visibleProjects(st, v.User, projects)
	for _, name := range clean.Pinned {
		if !slices.Contains(pinnable, name) {
			deny(w, http.StatusBadRequest, "you can only pin projects you can open: "+name)
			return
		}
	}
	if err := s.Access.SavePublicProfile(v.User.Email, clean); err != nil {
		if errors.Is(err, access.ErrBadInput) {
			deny(w, http.StatusBadRequest, err.Error())
			return
		}
		s.fail(w, err)
		return
	}
	okJSON(w, fields{"notice": "Profile saved.", "bio": clean.Bio, "pinned": append([]string{}, clean.Pinned...)})
}
