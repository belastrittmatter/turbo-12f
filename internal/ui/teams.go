package ui

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

type projectTeamRef struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	MemberCount int    `json:"memberCount,omitempty"`
}

type teamSummaryView struct {
	Slug         string      `json:"slug"`
	Name         string      `json:"name"`
	Description  string      `json:"description,omitempty"`
	Icon         string      `json:"icon,omitempty"`
	Role         string      `json:"role"`
	Caps         access.Caps `json:"caps"`
	CanManage    bool        `json:"canManage"`
	MemberCount  int         `json:"memberCount"`
	ProjectCount int         `json:"projectCount"`
	Projects     []string    `json:"projects"`
}

type teamInviteView struct {
	Email     string `json:"email"`
	Role      string `json:"role"`
	By        string `json:"by"`
	Created   int64  `json:"created"`
	Invite    string `json:"invite"`
	CanCancel bool   `json:"canCancel"`
}

type teamMemberView struct {
	Email  string `json:"email"`
	Name   string `json:"name,omitempty"`
	Handle string `json:"handle,omitempty"`
	Role   string `json:"role"`
}

type teamProjectRow struct {
	Name          string       `json:"name"`
	Repository    string       `json:"repository,omitempty"`
	Healthy       bool         `json:"healthy"`
	Diagnostic    string       `json:"diagnostic,omitempty"`
	Requests      int          `json:"requests"`
	Active        int          `json:"active"`
	Released      int          `json:"released"`
	CriteriaMet   int          `json:"criteriaMet"`
	CriteriaTotal int          `json:"criteriaTotal"`
	Spend         rollup.Spend `json:"spend"`
}

type teamDetailPage struct {
	Slug              string                   `json:"slug"`
	Name              string                   `json:"name"`
	Description       string                   `json:"description,omitempty"`
	Icon              string                   `json:"icon,omitempty"`
	Created           int64                    `json:"created"`
	CreatedBy         string                   `json:"createdBy,omitempty"`
	Role              string                   `json:"role"`
	Caps              access.Caps              `json:"caps"`
	CanManage         bool                     `json:"canManage"`
	Mail              bool                     `json:"mail"`
	Members           []teamMemberView         `json:"members"`
	Invites           []teamInviteView         `json:"invites,omitempty"`
	Projects          []teamProjectRow         `json:"projects"`
	AvailableProjects []string                 `json:"availableProjects"`
	TeamRoles         []rollup.TeamRoleStat    `json:"teamRoles"`
	Contributors      []rollup.ContributorStat `json:"contributors"`
	Spend             rollup.Spend             `json:"spend"`
	TotalRequests     int                      `json:"totalRequests"`
	Released          int                      `json:"released"`
	CriteriaMet       int                      `json:"criteriaMet"`
	CriteriaTotal     int                      `json:"criteriaTotal"`
	KnownContacts     []knownContact           `json:"knownContacts,omitempty"`
	Requests          []teamRequestView        `json:"requests,omitempty"`
}

func (s *Server) teamSummariesForViewer(st access.State, v viewer, inv projectInventory) ([]teamSummaryView, map[string]string) {
	visibleProdSet := map[string]bool{}
	seenProds, _ := visibleProjects(st, v.User, inv.active)
	for _, p := range seenProds {
		visibleProdSet[p] = true
	}
	teams := st.VisibleTeams(v.User)
	summaries := make([]teamSummaryView, 0, len(teams))
	prodToTeam := map[string]string{}

	for _, wt := range teams {
		prods := make([]string, 0, len(wt.Projects))
		for _, p := range wt.Projects {
			if _, isArch := inv.archived[p]; isArch {
				continue
			}
			if _, exists := inv.active[p]; !exists && !visibleProdSet[p] {
				continue
			}
			prods = append(prods, p)
			prodToTeam[p] = wt.Slug
		}
		slices.Sort(prods)
		role := wt.Members[v.User.Email]
		summaries = append(summaries, teamSummaryView{
			Slug:         wt.Slug,
			Name:         wt.Name,
			Description:  wt.Description,
			Icon:         wt.Icon,
			Role:         role,
			Caps:         access.CapsOf(role),
			CanManage:    st.CanManageTeam(v.User, wt.Slug),
			MemberCount:  len(wt.Members),
			ProjectCount: len(prods),
			Projects:     prods,
		})
	}
	return summaries, prodToTeam
}

func (s *Server) createTeam(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read team form")
		return
	}
	slug := strings.TrimSpace(r.PostFormValue("slug"))
	name := strings.TrimSpace(r.PostFormValue("name"))
	desc := strings.TrimSpace(r.PostFormValue("description"))
	wt, err := s.Access.CreateTeam(v.User, slug, name, desc)
	if err != nil {
		s.denyAccessErr(w, err, "sign in with an existing account to create a team")
		return
	}
	okJSON(w, fields{
		"notice": fmt.Sprintf("Created team %s.", wt.Name),
		"team": teamSummaryView{
			Slug:        wt.Slug,
			Name:        wt.Name,
			Description: wt.Description,
			Role:        access.TeamAdmin,
			Caps:        access.CapsOf(access.TeamAdmin),
			CanManage:   true,
			MemberCount: len(wt.Members),
			Projects:    []string{},
		},
	})
}

func (s *Server) teamDetailPage(w http.ResponseWriter, r *http.Request, v viewer) {
	slug := strings.TrimSpace(r.PathValue("team"))
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	wt, ok := st.Workspaces[slug]
	if !ok || !st.CanSeeTeam(v.User, slug) {
		notFound(w)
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
	canManage := st.CanManageTeam(v.User, slug)

	teamProdSet := map[string]bool{}
	for _, p := range wt.Projects {
		if _, isArch := inv.archived[p]; isArch {
			continue
		}
		if _, exists := inv.active[p]; exists {
			teamProdSet[p] = true
		}
	}

	seenProds, _ := visibleProjects(st, v.User, inv.active)
	available := make([]string, 0)
	if canManage {
		for _, p := range seenProds {
			if !teamProdSet[p] && st.CanManageProject(v.User, p) {
				available = append(available, p)
			}
		}
		slices.Sort(available)
	}

	prodIDs := map[string][]string{}
	var allTeamReqIDs []string
	for _, e := range entries {
		pName := inv.entryProject[e.id]
		if !teamProdSet[pName] {
			continue
		}
		if !st.CanSee(v.User, pName, e.opener) {
			continue
		}
		prodIDs[pName] = append(prodIDs[pName], e.id)
		allTeamReqIDs = append(allTeamReqIDs, e.id)
	}

	prodNames := make([]string, 0, len(teamProdSet))
	for p := range teamProdSet {
		prodNames = append(prodNames, p)
	}
	slices.Sort(prodNames)

	projectRows := make([]teamProjectRow, 0, len(prodNames))
	var totalSpend rollup.Spend
	var totalReqs, totalReleased, totalCMet, totalCTotal int
	var allReports []record.RoleReport

	for _, pName := range prodNames {
		ids := prodIDs[pName]
		roll := rollup.OfProject(s.Home, ids)
		allReports = append(allReports, rollup.PricedReports(s.Home, ids)...)
		healthy, diag := projectFSHealth(inv.active[pName])
		if s.Cloud != nil {
			var cpPtr *record.ConnectedProject
			if cp, found := inv.connectedByName[pName]; found {
				cpPtr = &cp
			}
			healthy, diag = s.cloudRequestHealth(cpPtr)
		}
		activeCount := 0
		for _, req := range roll.Requests {
			if !strings.HasPrefix(req.State, "done") {
				activeCount++
			}
		}
		projectRows = append(projectRows, teamProjectRow{
			Name:          pName,
			Repository:    inv.projectRepos[pName],
			Healthy:       healthy,
			Diagnostic:    diag,
			Requests:      len(roll.Requests),
			Active:        activeCount,
			Released:      roll.Released,
			CriteriaMet:   roll.CriteriaMet,
			CriteriaTotal: roll.CriteriaTotal,
			Spend:         roll.Spend,
		})
		totalReqs += len(roll.Requests)
		totalReleased += roll.Released
		totalCMet += roll.CriteriaMet
		totalCTotal += roll.CriteriaTotal
		totalSpend.Tokens += roll.Spend.Tokens
		totalSpend.USD += roll.Spend.USD
		totalSpend.EstimatedUSD += roll.Spend.EstimatedUSD
		totalSpend.Seconds += roll.Spend.Seconds
	}

	handles := make(map[string]string, len(st.Users))
	for _, u := range st.Users {
		handles[u.Email] = u.Handle
	}
	members := make([]teamMemberView, 0, len(wt.Members))
	for email, role := range wt.Members {
		m := teamMemberView{
			Email:  email,
			Handle: handles[email],
			Role:   role,
		}
		if prof, found, perr := s.Access.ReadProfile(email); perr == nil && found {
			m.Name = prof.DisplayName
		}
		members = append(members, m)
	}
	slices.SortFunc(members, func(a, b teamMemberView) int { return strings.Compare(a.Email, b.Email) })
	var invites []teamInviteView
	for email, inv := range wt.Invites {
		sent := inv.By == v.User.Email
		if canManage || sent {
			invites = append(invites, teamInviteView{Email: email, Role: inv.Role, By: inv.By, Created: int64(inv.Created), Invite: inv.ID, CanCancel: sent})
		}
	}
	slices.SortFunc(invites, func(a, b teamInviteView) int { return strings.Compare(a.Email, b.Email) })

	viewerRole := wt.Members[v.User.Email]

	var knownContacts []knownContact
	var requests []teamRequestView
	if canManage {
		knownContacts = s.collectKnownContacts(st)
		for _, req := range st.TeamRequests(slug) {
			rv := teamRequestView{Email: req.Email, Code: req.Code, Created: int64(req.Created)}
			if i := slices.IndexFunc(st.Users, func(u access.User) bool { return u.Email == req.Email }); i >= 0 {
				rv.Handle = st.Users[i].Handle
			}
			if prof, found, perr := s.Access.ReadProfile(req.Email); perr == nil && found {
				rv.Name = prof.DisplayName
			}
			requests = append(requests, rv)
		}
	}
	writeJSON(w, http.StatusOK, teamDetailPage{
		Slug:              wt.Slug,
		Name:              wt.Name,
		Description:       wt.Description,
		Icon:              wt.Icon,
		Created:           int64(wt.Created),
		CreatedBy:         wt.CreatedBy,
		Role:              viewerRole,
		Caps:              access.CapsOf(viewerRole),
		CanManage:         canManage,
		Mail:              s.Mail != nil,
		Members:           members,
		Invites:           invites,
		Projects:          projectRows,
		AvailableProjects: available,
		TeamRoles:         rollup.AggregateTeamRoles(allReports),
		Contributors:      rollup.AggregateContributors(s.Home, allTeamReqIDs),
		Spend:             totalSpend,
		TotalRequests:     totalReqs,
		Released:          totalReleased,
		CriteriaMet:       totalCMet,
		CriteriaTotal:     totalCTotal,
		KnownContacts:     knownContacts,
		Requests:          requests,
	})
}

func (s *Server) updateTeam(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read team form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	name := strings.TrimSpace(r.PostFormValue("name"))
	desc := strings.TrimSpace(r.PostFormValue("description"))
	wt, err := s.Access.UpdateTeam(v.User, slug, name, desc)
	if err != nil {
		s.denyAccessErr(w, err, "only a team admin can update a team")
		return
	}
	okJSON(w, fields{"notice": fmt.Sprintf("Updated team %s.", wt.Name)})
}

func (s *Server) deleteTeam(w http.ResponseWriter, r *http.Request, v viewer) {
	slug := strings.TrimSpace(r.PathValue("team"))
	if err := s.Access.DeleteTeam(v.User, slug); err != nil {
		s.denyAccessErr(w, err, "only a team admin can delete a team")
		return
	}
	okJSON(w, fields{"notice": fmt.Sprintf("Deleted team %s.", slug)})
}

func (s *Server) inviteTeamMember(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	email, err := resolveInvitee(st, r.PostFormValue("email"))
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	role := cmp.Or(strings.TrimSpace(r.PostFormValue("role")), access.TeamDeveloper)
	opts := access.InviteOptions{AllowCreate: s.Mail != nil}
	if v.User.Operator {
		opts.Password = r.PostFormValue("password")
		opts.Tailscale = r.PostFormValue("tailscale")
	}
	link, invite, err := s.Access.InviteTeamMember(v.User, slug, email, role, opts)
	if err != nil {
		s.denyAccessErr(w, err, "only a team admin can invite team members")
		return
	}
	res := fields{"email": email, "role": role, "invite": invite.ID, "notice": fmt.Sprintf("Invitation sent to %s.", email)}
	if link != "" {
		inviteURL := s.linkURL(link)
		s.send(email, "You are invited to a factory team", fmt.Sprintf("%s invited you to team %s as %s. Sign in with this link within 15 minutes, then accept or decline in Notifications:\n\n%s\n",
			v.User.Email, slug, access.RoleLabel(role), inviteURL))
		if s.Mail == nil && v.User.Operator {
			res["inviteLink"] = inviteURL
		}
	}
	okJSON(w, res)
}

func (s *Server) setTeamMemberRole(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	email := access.Normalize(r.PostFormValue("email"))
	role := strings.TrimSpace(r.PostFormValue("role"))
	if err := s.Access.SetTeamMemberRole(v.User, slug, email, role); err != nil {
		s.denyAccessErr(w, err, "only a team admin can change team roles")
		return
	}
	notice := fmt.Sprintf("%s is now %s on team %s.", email, role, slug)
	okJSON(w, fields{"notice": notice})
}

func (s *Server) removeTeamMember(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	email := access.Normalize(r.PostFormValue("email"))
	if err := s.Access.RemoveTeamMember(v.User, slug, email); err != nil {
		s.denyAccessErr(w, err, "only a team admin can remove team members")
		return
	}
	okJSON(w, fields{"notice": fmt.Sprintf("Removed %s from team %s.", email, slug)})
}

func (s *Server) revokeTeamInvite(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	email := access.Normalize(r.PostFormValue("email"))
	if err := s.Access.RevokeTeamInvite(v.User, slug, email, r.PostFormValue("invite")); err != nil {
		s.denyAccessErr(w, err, "only the sender can cancel this invitation")
		return
	}
	okJSON(w, fields{"notice": fmt.Sprintf("Cancelled the invitation for %s.", email)})
}

func (s *Server) respondTeamInvite(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	action := r.PostFormValue("action")
	if action != "accept" && action != "decline" {
		deny(w, http.StatusBadRequest, "choose accept or decline")
		return
	}
	if err := s.Access.RespondToTeamInvite(v.User, r.PathValue("team"), r.PostFormValue("invite"), action == "accept"); err != nil {
		s.denyAccessErr(w, err, "only the recipient can answer this invitation")
		return
	}
	okJSON(w)
}

func resolveInvitee(st access.State, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("enter an email address or @handle")
	}
	if strings.Contains(raw, "@") && !strings.HasPrefix(raw, "@") {
		return access.Normalize(raw), nil
	}
	email, ok := st.HandleOwner(raw)
	if !ok {
		return "", fmt.Errorf("nobody has the handle @%s; invite them by email address instead", access.NormalizeHandle(raw))
	}
	return email, nil
}

func (s *Server) assignTeamProject(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	project := strings.TrimSpace(r.PostFormValue("project"))
	action := cmp.Or(strings.TrimSpace(r.PostFormValue("action")), "add")
	targetTeam := slug
	if action == "remove" {
		targetTeam = ""
	}
	projects, archived, err := s.allProjects()
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, ok := projects[project]; !ok {
		if _, isArch := archived[project]; !isArch {
			deny(w, http.StatusBadRequest, fmt.Sprintf("unknown project %q", project))
			return
		}
	}
	if err := s.Access.AssignProjectToTeam(v.User, project, targetTeam); err != nil {
		s.denyAccessErr(w, err, "only a team admin can assign projects to this team")
		return
	}
	notice := fmt.Sprintf("Added %s to team %s.", project, slug)
	if targetTeam == "" {
		notice = fmt.Sprintf("Removed %s from team %s.", project, slug)
	}
	okJSON(w, fields{"notice": notice})
}
