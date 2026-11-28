package ui

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

type productTeamRef struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type teamSummaryView struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Description  string   `json:"description,omitempty"`
	Role         string   `json:"role"`
	CanManage    bool     `json:"canManage"`
	MemberCount  int      `json:"memberCount"`
	ProductCount int      `json:"productCount"`
	Products     []string `json:"products"`
}

type teamsPage struct {
	CanCreate          bool              `json:"canCreate"`
	Teams              []teamSummaryView `json:"teams"`
	UnassignedProducts []string          `json:"unassignedProducts"`
}

type teamMemberView struct {
	Email    string `json:"email"`
	Role     string `json:"role"`
	Operator bool   `json:"operator"`
}

type teamProductRow struct {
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
	Created           int64                    `json:"created"`
	CreatedBy         string                   `json:"createdBy,omitempty"`
	Role              string                   `json:"role"`
	CanManage         bool                     `json:"canManage"`
	Mail              bool                     `json:"mail"`
	Members           []teamMemberView         `json:"members"`
	Products          []teamProductRow         `json:"products"`
	AvailableProducts []string                 `json:"availableProducts"`
	TeamRoles         []rollup.TeamRoleStat    `json:"teamRoles"`
	Contributors      []rollup.ContributorStat `json:"contributors"`
	Spend             rollup.Spend             `json:"spend"`
	TotalRequests     int                      `json:"totalRequests"`
	Released          int                      `json:"released"`
	CriteriaMet       int                      `json:"criteriaMet"`
	CriteriaTotal     int                      `json:"criteriaTotal"`
	KnownContacts     []knownContact           `json:"knownContacts,omitempty"`
}

func (s *Server) teamSummariesForViewer(st access.State, v viewer, inv productInventory) ([]teamSummaryView, map[string]string, []string) {
	visibleProdSet := map[string]bool{}
	seenProds, _ := visibleProducts(st, v.User, inv.active)
	for _, p := range seenProds {
		visibleProdSet[p] = true
	}
	teams := st.VisibleTeams(v.User)
	summaries := make([]teamSummaryView, 0, len(teams))
	prodToTeam := map[string]string{}

	for _, wt := range teams {
		prods := make([]string, 0, len(wt.Products))
		for _, p := range wt.Products {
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
		if v.User.Operator && role == "" {
			role = "operator"
		}
		summaries = append(summaries, teamSummaryView{
			Slug:         wt.Slug,
			Name:         wt.Name,
			Description:  wt.Description,
			Role:         cmp.Or(role, access.TeamViewer),
			CanManage:    st.CanManageTeam(v.User, wt.Slug),
			MemberCount:  len(wt.Members),
			ProductCount: len(prods),
			Products:     prods,
		})
	}
	unassigned := make([]string, 0, len(seenProds))
	for _, p := range seenProds {
		if prodToTeam[p] == "" {
			unassigned = append(unassigned, p)
		}
	}
	slices.Sort(unassigned)
	return summaries, prodToTeam, unassigned
}

func (s *Server) teamsPage(w http.ResponseWriter, r *http.Request, v viewer) {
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
	connected, err := s.Home.ConnectedProducts()
	if err != nil {
		s.fail(w, err)
		return
	}
	inv := s.buildProductInventory(entries, connected)
	summaries, _, unassigned := s.teamSummariesForViewer(st, v, inv)
	writeJSON(w, http.StatusOK, teamsPage{
		CanCreate:          st.IsOperator(v.User.Email),
		Teams:              summaries,
		UnassignedProducts: unassigned,
	})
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
		s.denyAccessErr(w, err, "only an Operator can create teams")
		return
	}
	okJSON(w, fields{
		"notice": fmt.Sprintf("Created team %s.", wt.Name),
		"team": teamSummaryView{
			Slug:        wt.Slug,
			Name:        wt.Name,
			Description: wt.Description,
			Role:        access.TeamOwner,
			CanManage:   true,
			MemberCount: len(wt.Members),
			Products:    []string{},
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
	connected, err := s.Home.ConnectedProducts()
	if err != nil {
		s.fail(w, err)
		return
	}
	inv := s.buildProductInventory(entries, connected)
	canManage := st.CanManageTeam(v.User, slug)

	teamProdSet := map[string]bool{}
	for _, p := range wt.Products {
		if _, isArch := inv.archived[p]; isArch {
			continue
		}
		if _, exists := inv.active[p]; exists {
			teamProdSet[p] = true
		}
	}

	seenProds, _ := visibleProducts(st, v.User, inv.active)
	available := make([]string, 0)
	if canManage {
		for _, p := range seenProds {
			if !teamProdSet[p] && st.CanManageProduct(v.User, p) {
				available = append(available, p)
			}
		}
		slices.Sort(available)
	}

	prodIDs := map[string][]string{}
	var allTeamReqIDs []string
	for _, e := range entries {
		pName := inv.entryProduct[e.id]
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

	productRows := make([]teamProductRow, 0, len(prodNames))
	var totalSpend rollup.Spend
	var totalReqs, totalReleased, totalCMet, totalCTotal int
	var allReports []record.RoleReport

	for _, pName := range prodNames {
		ids := prodIDs[pName]
		roll := rollup.OfProduct(s.Home, ids)
		for _, id := range ids {
			if reps, rerr := s.Home.Reports(id); rerr == nil {
				allReports = append(allReports, reps...)
			}
		}
		healthy, diag := productFSHealth(inv.active[pName])
		if s.Cloud != nil {
			var cpPtr *record.ConnectedProduct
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
		productRows = append(productRows, teamProductRow{
			Name:          pName,
			Repository:    inv.productRepos[pName],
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

	members := make([]teamMemberView, 0, len(wt.Members))
	for email, role := range wt.Members {
		members = append(members, teamMemberView{
			Email:    email,
			Role:     role,
			Operator: st.IsOperator(email),
		})
	}
	slices.SortFunc(members, func(a, b teamMemberView) int { return strings.Compare(a.Email, b.Email) })

	viewerRole := wt.Members[v.User.Email]
	if v.User.Operator && viewerRole == "" {
		viewerRole = "operator"
	}

	var knownContacts []knownContact
	if canManage {
		knownContacts = s.collectKnownContacts(st)
	}

	writeJSON(w, http.StatusOK, teamDetailPage{
		Slug:              wt.Slug,
		Name:              wt.Name,
		Description:       wt.Description,
		Created:           int64(wt.Created),
		CreatedBy:         wt.CreatedBy,
		Role:              cmp.Or(viewerRole, access.TeamViewer),
		CanManage:         canManage,
		Mail:              s.Mail != nil,
		Members:           members,
		Products:          productRows,
		AvailableProducts: available,
		TeamRoles:         rollup.AggregateTeamRoles(allReports),
		Contributors:      rollup.AggregateContributors(s.Home, allTeamReqIDs),
		Spend:             totalSpend,
		TotalRequests:     totalReqs,
		Released:          totalReleased,
		CriteriaMet:       totalCMet,
		CriteriaTotal:     totalCTotal,
		KnownContacts:     knownContacts,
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
		s.denyAccessErr(w, err, "only an Operator or team Owner can update a team")
		return
	}
	okJSON(w, fields{"notice": fmt.Sprintf("Updated team %s.", wt.Name)})
}

func (s *Server) deleteTeam(w http.ResponseWriter, r *http.Request, v viewer) {
	slug := strings.TrimSpace(r.PathValue("team"))
	if err := s.Access.DeleteTeam(v.User, slug); err != nil {
		s.denyAccessErr(w, err, "only an Operator or team Owner can delete a team")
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
	email := access.Normalize(r.PostFormValue("email"))
	role := cmp.Or(strings.TrimSpace(r.PostFormValue("role")), access.TeamMember)
	var opts access.InviteOptions
	if v.User.Operator {
		opts.Password = r.PostFormValue("password")
		opts.Tailscale = r.PostFormValue("tailscale")
	}
	link, prevRole, err := s.Access.InviteTeamMember(v.User, slug, email, role, opts)
	if err != nil {
		s.denyAccessErr(w, err, "only an Operator or team Owner can invite team members")
		return
	}
	res := fields{
		"email":   email,
		"role":    role,
		"updated": prevRole != "",
	}
	var notice string
	if link != "" {
		inviteURL := s.linkURL(link)
		s.send(email, "You are invited to a factory team", fmt.Sprintf("%s invited you to team %s as %s. Open this link within 15 minutes to sign in:\n\n%s\n",
			v.User.Email, slug, role, inviteURL))
		notice = fmt.Sprintf("Invited %s to team %s as %s.", email, slug, role)
		if s.Mail == nil && v.User.Operator {
			res["inviteLink"] = inviteURL
		}
	} else {
		notice = fmt.Sprintf("Added %s to team %s as %s.", email, slug, role)
		if prevRole != "" && prevRole != role {
			notice = fmt.Sprintf("Updated %s on team %s from %s to %s.", email, slug, prevRole, role)
		}
	}
	res["notice"] = notice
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
		s.denyAccessErr(w, err, "only an Operator or team Owner can change team roles")
		return
	}
	notice := fmt.Sprintf("%s is now %s on team %s.", email, role, slug)
	if role == "" {
		notice = fmt.Sprintf("Removed %s from team %s.", email, slug)
	}
	okJSON(w, fields{"notice": notice})
}

func (s *Server) assignTeamProduct(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	slug := strings.TrimSpace(r.PathValue("team"))
	product := strings.TrimSpace(r.PostFormValue("product"))
	action := cmp.Or(strings.TrimSpace(r.PostFormValue("action")), "add")
	targetTeam := slug
	if action == "remove" {
		targetTeam = ""
	}
	products, archived, err := s.allProducts()
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, ok := products[product]; !ok {
		if _, isArch := archived[product]; !isArch {
			deny(w, http.StatusBadRequest, fmt.Sprintf("unknown product %q", product))
			return
		}
	}
	if err := s.Access.AssignProductToTeam(v.User, product, targetTeam); err != nil {
		s.denyAccessErr(w, err, "only an Operator or team Owner can assign products to this team")
		return
	}
	notice := fmt.Sprintf("Added %s to team %s.", product, slug)
	if targetTeam == "" {
		notice = fmt.Sprintf("Removed %s from team %s.", product, slug)
	}
	okJSON(w, fields{"notice": notice})
}
