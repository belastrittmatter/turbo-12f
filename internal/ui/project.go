package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

type projectCreatedView struct {
	Name          string `json:"name"`
	Repository    string `json:"repository,omitempty"`
	DefaultBranch string `json:"defaultBranch"`
	StagingBranch string `json:"stagingBranch"`
	Adopted       bool   `json:"adopted,omitempty"`
	Created       bool   `json:"created,omitempty"`
	ProjectType   string `json:"projectType"`
	Stack         string `json:"stack,omitempty"`
}

type projectRepoView struct {
	Slug          string `json:"slug,omitempty"`
	URL           string `json:"url,omitempty"`
	DefaultBranch string `json:"defaultBranch,omitempty"`
	StagingBranch string `json:"stagingBranch,omitempty"`
	ProjectType   string `json:"projectType,omitempty"`
	Stack         string `json:"stack,omitempty"`
	Healthy       bool   `json:"healthy"`
	Diagnostic    string `json:"diagnostic,omitempty"`
}

type projectActiveView struct {
	Conversations int `json:"conversations"`
	Building      int `json:"building"`
	NeedsYou      int `json:"needsYou"`
	Approvals     int `json:"approvals"`
}

type projectDeliveryRow struct {
	Request   string `json:"request"`
	Title     string `json:"title"`
	By        string `json:"by,omitempty"`
	At        int64  `json:"at"`
	Promotion string `json:"promotion,omitempty"`
}

type projectReleaseView struct {
	State          string               `json:"state"`
	Green          bool                 `json:"green"`
	Tree           string               `json:"tree,omitempty"`
	PrimaryRequest string               `json:"primaryRequest,omitempty"`
	CanSignOff     bool                 `json:"canSignOff"`
	CanHold        bool                 `json:"canHold"`
	CanRelease     bool                 `json:"canRelease"`
	Reasons        []string             `json:"reasons"`
	Requests       []gateRequest        `json:"requests"`
	Checks         []gateCheck          `json:"checks"`
	Delivered      []projectDeliveryRow `json:"delivered"`
}

type projectObserverView struct {
	On              bool              `json:"on"`
	Watching        bool              `json:"watching"`
	WatchingProject bool              `json:"watchingProject"`
	Conversations   []string          `json:"conversations"`
	Status          observer.State    `json:"status"`
	Current         *observer.Current `json:"current"`
	Recent          []observer.Entry  `json:"recent"`
}

type projectRequest struct {
	rollup.RequestSpend
	Now           string       `json:"now,omitempty"`
	Opener        string       `json:"opener,omitempty"`
	SnapshotCount int          `json:"snapshotCount,omitempty"`
	Building      bool         `json:"building"`
	Busy          bool         `json:"busy"`
	NeedsYou      bool         `json:"needsYou"`
	WaitPaused    bool         `json:"waitPaused,omitempty"`
	Source        *sourceView  `json:"source,omitempty"`
	Sources       []sourceView `json:"sources,omitempty"`
}

type projectPage struct {
	Project         string                   `json:"project"`
	Team            *projectTeamRef          `json:"team,omitempty"`
	Archived        bool                     `json:"archived,omitempty"`
	ArchivedAt      string                   `json:"archivedAt,omitempty"`
	Role            string                   `json:"role,omitempty"`
	CanStart        bool                     `json:"canStart"`
	CanManageAccess bool                     `json:"canManageAccess"`
	MemberCount     int                      `json:"memberCount"`
	Repository      projectRepoView          `json:"repository"`
	Active          projectActiveView        `json:"active"`
	Inbox           []InboxItem              `json:"inbox"`
	Approvals       []pendingApproval        `json:"approvals"`
	Preview         previewView              `json:"preview"`
	Release         projectReleaseView       `json:"release"`
	Observer        projectObserverView      `json:"observer"`
	Requests        []projectRequest         `json:"requests"`
	Started         int64                    `json:"started"`
	Updated         int64                    `json:"updated"`
	Elapsed         float64                  `json:"elapsed"`
	Waiting         float64                  `json:"waiting"`
	Spend           rollup.Spend             `json:"spend"`
	Models          []rollup.ModelUse        `json:"models"`
	TeamRoles       []rollup.TeamRoleStat    `json:"teamRoles"`
	Contributors    []rollup.ContributorStat `json:"contributors"`
	Milestones      []rollup.MilestoneStat   `json:"milestones"`
	Unreadable      int                      `json:"unreadable"`
	Released        int                      `json:"released"`
	TasksReady      int                      `json:"tasksReady"`
	TasksTotal      int                      `json:"tasksTotal"`
	CriteriaMet     int                      `json:"criteriaMet"`
	CriteriaTotal   int                      `json:"criteriaTotal"`
	Found           int                      `json:"found"`
	Escaped         int                      `json:"escaped"`
	CatchRate       *float64                 `json:"catchRate"`
	Questions       int                      `json:"questions"`
	AdvisorySlop    int                      `json:"advisorySlop"`
	CostNotReported int                      `json:"costNotReported"`
	Proposals       []rollup.ProposalRow     `json:"proposals"`
	ProposalErrors  []string                 `json:"proposalErrors,omitempty"`
}

func projectConnectErrStatus(err error) int {
	if errors.Is(err, devops.ErrProjectExists) {
		return http.StatusConflict
	}
	if errors.Is(err, devops.ErrBadInput) {
		return http.StatusBadRequest
	}
	var gerr *ghrepo.Error
	if errors.As(err, &gerr) {
		return githubErrorStatus(err)
	}
	return http.StatusInternalServerError
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read project form")
		return
	}
	if err := s.requireGitHub(v.User.Email); err != nil {
		deny(w, http.StatusConflict, err.Error())
		return
	}
	repo := strings.TrimSpace(r.PostFormValue("repo"))
	name := strings.TrimSpace(r.PostFormValue("name"))
	projectType := strings.TrimSpace(r.PostFormValue("type"))
	teamSlug := strings.TrimSpace(r.PostFormValue("team"))

	st, aerr := s.Access.Read()
	if aerr != nil {
		s.fail(w, aerr)
		return
	}
	if teamSlug != "" && !slices.ContainsFunc(st.TeamsToBuildIn(v.User), func(t access.WorkspaceTeam) bool { return t.Slug == teamSlug }) {
		deny(w, http.StatusForbidden, "you can start projects only in a team where you are an admin or developer")
		return
	}
	if name != "" {
		if terr := s.refuseTakenName(st, v.User, name); terr != nil {
			deny(w, http.StatusForbidden, terr.Error())
			return
		}
	}

	var res devops.ConnectResult
	var err error
	if repo != "" {
		ref, rerr := ghrepo.ParseRepoRef(repo)
		if rerr != nil {
			deny(w, http.StatusBadRequest, rerr.Error())
			return
		}
		if verr := devops.ValidateOptionalSlug(name); verr != nil {
			deny(w, http.StatusBadRequest, verr.Error())
			return
		}
		if verr := devops.ValidateProjectType(projectType); verr != nil {
			deny(w, http.StatusBadRequest, verr.Error())
			return
		}
		calls, cerr := s.githubAs(v)
		if cerr != nil {
			s.denyGitHub(w, cerr)
			return
		}
		meta, gerr := calls.repo(ref.Slug())
		if gerr != nil {
			deny(w, githubErrorStatus(gerr), gerr.Error())
			return
		}
		if cp, known, _ := s.Home.FindProjectByRepo(meta.FullName); known {
			if st.RoleIn(v.User, cp.Name) == "" {
				deny(w, http.StatusForbidden, "that repository is already a project; ask its team for access")
				return
			}
		}
		if s.Cloud != nil {
			res, err = s.Cloud.ConnectProject(s.Home, meta, name, projectType, v.User.Email)
		} else {
			res, err = devops.ConnectRepo(s.Home, devops.ConnectOptions{
				Ref:           ref,
				Meta:          meta,
				DefaultBranch: meta.DefaultBranch,
				SlugOverride:  name,
				ProjectType:   projectType,
				Actor:         v.User.Email,
				CloneOrSync:   s.CloneOrSyncRepo,
			})
		}
	} else if s.Cloud != nil {
		res, err = s.Cloud.InitProject(s.Home, name, projectType, v.User.Email)
	} else {
		res, err = devops.InitLocalProject(s.Home, devops.InitOptions{
			Slug:        name,
			ProjectType: projectType,
			Actor:       v.User.Email,
		})
	}
	if err != nil {
		status := projectConnectErrStatus(err)
		if status == http.StatusInternalServerError {
			s.fail(w, err)
			return
		}
		deny(w, status, err.Error())
		return
	}
	s.homeCache.deleteProject(s.Home.Dir, res.RepoDir)
	if terr := s.claimNewProject(v.User, res.Slug, teamSlug); terr != nil {
		fmt.Fprintf(s.Log, "t12 ui: put %s into a team for %s: %v\n", res.Slug, v.User.Email, terr)
		deny(w, http.StatusInternalServerError, "the project was created but could not be put into your team; ask a team owner to add it")
		return
	}
	okJSON(w, fields{"project": projectCreatedView{
		Name:          res.Slug,
		Repository:    res.Repository,
		DefaultBranch: res.DefaultBranch,
		StagingBranch: res.StagingBranch,
		Adopted:       res.Adopted,
		Created:       res.Created,
		ProjectType:   res.ProjectType,
		Stack:         res.Stack,
	}})
}

func checkProjectRepoDir(repoDir string, verifyGit bool) (bool, string) {
	if strings.TrimSpace(repoDir) == "" {
		return false, "No local repository directory is registered for this project."
	}
	info, err := os.Stat(repoDir)
	if errors.Is(err, os.ErrNotExist) {
		return false, "Local repository directory is missing or could not be reached."
	}
	if err != nil {
		return false, "Local repository directory is unreadable."
	}
	if !info.IsDir() {
		return false, "Registered repository path is not a directory."
	}
	var isGit bool
	if verifyGit {
		isGit = gitio.Exec.IsRepo(repoDir)
	} else {
		isGit = resolveGitDir(repoDir) != ""
	}
	if !isGit {
		return false, "Registered repository directory is not a valid Git repository."
	}
	return true, ""
}

func inspectProjectRepo(cp *record.ConnectedProject, repoDir string) projectRepoView {
	view := projectRepoView{}
	if cp != nil {
		view.Slug = cp.Repository
		view.DefaultBranch = cp.DefaultBranch
		view.StagingBranch = cp.StagingBranch
	}
	setURL := func() {
		if rv := repositoryFromSlug(view.Slug, view.DefaultBranch); rv != nil {
			view.URL = rv.URL
		}
	}
	setURL()
	if ok, diag := checkProjectRepoDir(repoDir, true); !ok {
		view.Diagnostic = diag
		return view
	}
	prod, _, err := project.LoadRepo(repoDir)
	if err != nil {
		view.Diagnostic = "Project configuration (.t12/config.json) is missing or invalid."
		return view
	}
	view.Healthy = true
	view.Slug = cmp.Or(prod.Repository, view.Slug)
	view.DefaultBranch = cmp.Or(prod.Branches.Main, view.DefaultBranch)
	view.StagingBranch = cmp.Or(prod.Branches.Staging, view.StagingBranch)
	view.ProjectType = prod.Type
	view.Stack = prod.Stack
	setURL()
	return view
}

func (s *Server) projectDeliveredRows(ids []string) []projectDeliveryRow {
	rows := []projectDeliveryRow{}
	for _, id := range ids {
		evs, err := s.Home.Events(id)
		if err != nil {
			continue
		}
		var title string
		if st, err := s.Home.LogStatus(id); err == nil {
			title = s.title(id, st.Title)
		} else {
			title = id
		}
		for i := len(evs) - 1; i >= 0; i-- {
			if evs[i].Type == record.EvDelivered {
				by, _ := evs[i].Detail["by"].(string)
				promo, _ := evs[i].Detail["promotion"].(string)
				rows = append(rows, projectDeliveryRow{
					Request:   id,
					Title:     title,
					By:        rollup.NormalizeActor(by),
					At:        int64(evs[i].TS),
					Promotion: promo,
				})
				break
			}
		}
	}
	slices.SortFunc(rows, func(a, b projectDeliveryRow) int {
		return cmp.Or(cmp.Compare(b.At, a.At), strings.Compare(b.Request, a.Request))
	})
	return rows
}

func (s *Server) primaryStagedRequest(ids []string, entries map[string]*homeReqEntry) string {
	descIDs := slices.Clone(ids)
	slices.SortFunc(descIDs, func(a, b string) int { return strings.Compare(b, a) })
	for _, id := range descIDs {
		var tasks []rollup.Task
		var delivered bool
		if e := entries[id]; e != nil {
			tasks = e.tasks
			delivered = e.delivered
		} else {
			var err error
			if tasks, err = rollup.Tasks(s.Home, id); err != nil {
				continue
			}
			if evs, err := s.Home.Events(id); err == nil {
				delivered = slices.ContainsFunc(evs, func(ev record.Event) bool { return ev.Type == record.EvDelivered })
			}
		}
		if !delivered && slices.ContainsFunc(tasks, func(t rollup.Task) bool { return t.State == rollup.StateOnTest }) {
			return id
		}
	}
	return ""
}

func (s *Server) projectReleaseState(v viewer, ids []string, entries map[string]*homeReqEntry, repoOK bool, diagnostic, name string) projectReleaseView {
	delivered := s.projectDeliveredRows(ids)
	if !repoOK {
		return projectReleaseView{
			State:     "unavailable",
			Reasons:   []string{cmp.Or(diagnostic, "Repository is unavailable.")},
			Requests:  []gateRequest{},
			Checks:    []gateCheck{},
			Delivered: delivered,
		}
	}
	descIDs := slices.Clone(ids)
	slices.SortFunc(descIDs, func(a, b string) int { return strings.Compare(b, a) })
	for _, id := range descIDs {
		var tasks []rollup.Task
		var reqDelivered bool
		if e := entries[id]; e != nil {
			tasks = e.tasks
			reqDelivered = e.delivered
		} else {
			var err error
			if tasks, err = rollup.Tasks(s.Home, id); err != nil {
				continue
			}
			if evs, err := s.Home.Events(id); err == nil {
				reqDelivered = slices.ContainsFunc(evs, func(ev record.Event) bool { return ev.Type == record.EvDelivered })
			}
		}
		if reqDelivered || !slices.ContainsFunc(tasks, func(t rollup.Task) bool { return t.State == rollup.StateOnTest }) {
			continue
		}
		g, carried, b, err := s.releaseGateFor(context.Background(), id)
		if err != nil {
			continue
		}
		state := "red"
		if g.Green {
			state = "green"
		}
		reqs := make([]gateRequest, 0, len(g.States))
		for _, rid := range slices.Sorted(maps.Keys(g.States)) {
			reqs = append(reqs, gateRequest{Request: rid, Standing: g.States[rid]})
		}
		prodName := cmp.Or(b.Project.Name, name)
		ledger := release.LedgerOf(s.Home, prodName)
		var checksOut []gateCheck
		if ledgerChecks, has, err := ledger.LoadChecks(g.Tree); err == nil && has {
			checksOut = make([]gateCheck, 0, len(ledgerChecks.Checks))
			for _, c := range ledgerChecks.Checks {
				checksOut = append(checksOut, gateCheck{Name: c.Name, Verdict: c.Verdict})
			}
		}
		signoffs, _ := ledger.SignOffs()
		lastSigner := len(signoffs) > 0 && signoffs[len(signoffs)-1].By == v.User.Email
		inRelease := slices.ContainsFunc(carried, func(c release.Carried) bool { return c.Request == id })
		standing := g.States[id]
		signedOff := strings.HasPrefix(standing, "signed off")
		a, aerr := s.accessTo(id, v)
		acceptor := aerr == nil && a.Caps.SignOff
		return projectReleaseView{
			State:          state,
			Green:          g.Green,
			Tree:           g.Tree,
			PrimaryRequest: id,
			CanSignOff:     acceptor && inRelease && !signedOff,
			CanHold:        acceptor && inRelease && standing != "held back",
			CanRelease:     acceptor && g.Green && signedOff && lastSigner && !s.buildBusy(id),
			Reasons:        nonNil(g.Reasons),
			Requests:       reqs,
			Checks:         nonNil(checksOut),
			Delivered:      delivered,
		}
	}
	return projectReleaseView{
		State:     "idle",
		Reasons:   []string{},
		Requests:  []gateRequest{},
		Checks:    []gateCheck{},
		Delivered: delivered,
	}
}

func (s *Server) projectObserverState(name string, idsSet map[string]bool) projectObserverView {
	set, _ := observer.ReadSetting(s.Home)
	watchingProject := set.WatchesProject(name)
	watchedConvs := []string{}
	if set.On {
		for _, id := range set.Conversations {
			if idsSet[id] {
				watchedConvs = append(watchedConvs, id)
			}
		}
	}
	watching := watchingProject || len(watchedConvs) > 0
	out := projectObserverView{
		On:              watching,
		Watching:        watching,
		WatchingProject: watchingProject,
		Conversations:   watchedConvs,
		Status:          observer.Off,
		Recent:          []observer.Entry{},
	}
	if loop := s.observerLoop(); loop != nil {
		out.Status, out.Current = loop.Status()
	}
	if !watching {
		out.Status = observer.Off
		out.Current = nil
	} else if out.Current != nil {
		if !idsSet[out.Current.Request] {
			out.Current = nil
			if out.Status == observer.Deciding {
				out.Status = observer.Watching
			}
		} else if out.Current.Project == "" {
			out.Current.Project = name
		}
	}
	if entries, err := s.observerEntries(); err == nil {
		for _, e := range slices.Backward(entries) {
			if len(out.Recent) == 10 {
				break
			}
			if !idsSet[e.Request] {
				continue
			}
			if e.Project == "" {
				e.Project = name
			}
			out.Recent = append(out.Recent, e)
		}
	}
	return out
}

func (s *Server) projectRollupPage(w http.ResponseWriter, r *http.Request, v viewer) {
	pc, ok := s.projectContext(w, r, v)
	if !ok {
		return
	}
	name, repoDir, st, ids, idsSet, cpPtr, repoView, entryMap := pc.name, pc.repoDir, pc.st, pc.ids, pc.idsSet, pc.cp, pc.repo, pc.entries

	roll := rollup.OfProject(s.Home, ids)
	inboxInputs := make([]inboxInput, 0, len(roll.Requests))
	openersByID := make(map[string]string, len(roll.Requests))
	asleep := map[string]string{}
	for _, row := range roll.Requests {
		e := entryMap[row.ID]
		opener, boundRepo, delivered := "", repoDir, false
		var tasks []rollup.Task
		title := s.title(row.ID, row.Title)
		if e != nil {
			opener, boundRepo, delivered, tasks = e.opener, e.boundRepo, e.delivered, e.tasks
		} else {
			opener, _ = access.Opener(s.Home, row.ID)
			tasks, _ = rollup.Tasks(s.Home, row.ID)
		}
		openersByID[row.ID] = rollup.NormalizeActor(opener)
		halted := func() bool { return s.controlOf(row.ID).halted() }
		inboxInputs = append(inboxInputs, inboxInput{
			row:       requestRow{ID: row.ID, Title: title, Project: name, Updated: row.Updated},
			opener:    opener,
			tasks:     tasks,
			boundRepo: boundRepo,
			delivered: delivered,
			active:    halted,
		})
		if line := s.staleLine(name, row.Updated); line != "" && rollup.WaitsOnPerson(row.State, tasks, false) && !halted() {
			asleep[row.ID] = line
		}
	}
	items, signOffs := s.inboxSplit(st, v, inboxInputs, gateInputs{})
	inboxItems := nonNil(items)
	for _, in := range inboxInputs {
		if signOffs[in.row.ID] {
			asleep[in.row.ID] = s.staleLine(name, in.row.Updated)
		}
	}
	needsYouSet := map[string]bool{}
	for _, it := range inboxItems {
		needsYouSet[it.Request] = true
	}

	pendingApprovals := []pendingApproval{}
	if allPending, err := approvals.Pending(s.Home); err == nil {
		rightOf := s.approvalRights(v)
		for _, ap := range allPending {
			if !idsSet[ap.Request] {
				continue
			}
			right, rerr := rightOf(ap)
			if rerr != nil || right == approvalHidden {
				continue
			}
			pendingApprovals = append(pendingApprovals, pendingApproval{ap, right == approvalDecidable})
		}
	}

	canManageAccess := st.CanManageProject(v.User, name)
	memberCount := len(st.ProjectMembers(name))
	canStart := st.CapsIn(v.User, name).Run && repoView.Healthy && !(cpPtr != nil && cpPtr.Archived)

	active := projectActiveView{
		NeedsYou:  len(inboxItems),
		Approvals: len(pendingApprovals),
	}
	priced := s.pricedSpend(ids)
	projectSpend := roll.Spend
	projectSpend.USD, projectSpend.EstimatedUSD = 0, 0
	costNotReported := 0
	reqRows := make([]projectRequest, 0, len(roll.Requests))
	for _, row := range roll.Requests {
		building := s.buildBusy(row.ID)
		busy := building || s.actionBusy(row.ID)
		if !strings.HasPrefix(row.State, "done") {
			active.Conversations++
		}
		if building {
			active.Building++
		}
		row.Title = s.title(row.ID, row.Title)
		var costSource string
		row.Spend, costSource = withPricedCost(row.Spend, priced, row.ID)
		projectSpend.USD += row.USD
		projectSpend.EstimatedUSD += row.EstimatedUSD
		if costSource == costUnreported {
			costNotReported++
		}
		pairs, _ := s.pairs(row.ID)
		pr := projectRequest{
			RequestSpend:  row,
			Opener:        openersByID[row.ID],
			SnapshotCount: len(pairs),
			Building:      building,
			Busy:          busy,
			NeedsYou:      needsYouSet[row.ID],
		}
		if e := entryMap[row.ID]; e != nil {
			pr.Now = e.now
			pr.Source = e.source
			pr.Sources = e.sources
		}
		if line := asleep[row.ID]; line != "" {
			pr.Now, pr.WaitPaused = line, true
		}
		reqRows = append(reqRows, pr)
	}

	var teamRef *projectTeamRef
	if wt, ok := st.TeamOfProject(name); ok && st.CanSeeTeam(v.User, wt.Slug) {
		teamRef = &projectTeamRef{Slug: wt.Slug, Name: wt.Name}
	}

	role := st.RoleIn(v.User, name)
	proposals := []rollup.ProposalRow{}
	var proposalErrors []string
	if v.User.Operator || (role != "" && role != access.TeamClient) {
		proposals, proposalErrors = rollup.ProjectProposals(s.Home, 30*24*time.Hour, time.Now(), ids, v.User.Operator)
	}

	page := projectPage{
		Project:  name,
		Team:     teamRef,
		Archived: cpPtr != nil && cpPtr.Archived,
		ArchivedAt: func() string {
			if cpPtr != nil {
				return cpPtr.ArchivedAt
			}
			return ""
		}(),
		Role:            role,
		CanStart:        canStart,
		CanManageAccess: canManageAccess,
		MemberCount:     memberCount,
		Repository:      repoView,
		Active:          active,
		Inbox:           inboxItems,
		Approvals:       pendingApprovals,
		Preview:         s.previewOfProject(name),
		Release:         s.projectReleaseState(v, ids, entryMap, repoView.Healthy, repoView.Diagnostic, name),
		Observer:        s.projectObserverState(name, idsSet),
		Requests:        reqRows,
		Started:         roll.Started,
		Updated:         roll.Updated,
		Elapsed:         roll.Elapsed,
		Waiting:         roll.Waiting,
		Spend:           projectSpend,
		CostNotReported: costNotReported,
		Models:          roll.Models,
		TeamRoles:       roll.TeamRoles,
		Contributors:    roll.Contributors,
		Milestones:      roll.Milestones,
		Unreadable:      len(roll.Unreadable),
		Released:        roll.Released,
		TasksReady:      roll.TasksReady,
		TasksTotal:      roll.TasksTotal,
		CriteriaMet:     roll.CriteriaMet,
		CriteriaTotal:   roll.CriteriaTotal,
		Found:           roll.Found,
		Escaped:         roll.Escaped,
		CatchRate:       roll.CatchRate,
		Questions:       roll.Questions,
		AdvisorySlop:    roll.AdvisorySlop,
		Proposals:       proposals,
		ProposalErrors:  proposalErrors,
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) projectReleaseAction(w http.ResponseWriter, r *http.Request, v viewer) {
	name, _, st, ok := s.projectWithState(w, r, v)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read release form")
		return
	}
	verb := strings.TrimSpace(r.PostFormValue("verb"))
	reqID := strings.TrimSpace(r.PostFormValue("request"))
	why := strings.TrimSpace(r.PostFormValue("why"))

	visible, _, err := access.VisibleWithWarnings(s.Home, st, v.User)
	if err != nil {
		s.fail(w, err)
		return
	}
	var ids []string
	idsSet := map[string]bool{}
	for id, p := range visible {
		if p == name {
			ids = append(ids, id)
			idsSet[id] = true
		}
	}
	entryMap := map[string]*homeReqEntry{}
	if entries, herr := s.homeEntries(); herr == nil {
		inv := s.buildProjectInventory(entries, nil)
		for _, e := range entries {
			if !idsSet[e.id] && inv.entryProject[e.id] == name && st.CanSee(v.User, name, e.opener) {
				ids = append(ids, e.id)
				idsSet[e.id] = true
			}
			if idsSet[e.id] {
				entryMap[e.id] = e
			}
		}
	}
	if reqID == "" {
		reqID = s.primaryStagedRequest(ids, entryMap)
		if reqID == "" {
			deny(w, http.StatusConflict, "no staged work is waiting to release for this project")
			return
		}
	} else if !idsSet[reqID] {
		deny(w, http.StatusBadRequest, "conversation does not belong to this project")
		return
	}
	s.writeActionResult(w, s.releaseRequest(v, reqID, verb, why))
}

type projectsView struct {
	Seen []string `json:"seen"`
}

func visibleProjects(st access.State, u access.User, projects map[string]string) (seen, editable []string) {
	seen, editable = []string{}, []string{}
	for name := range projects {
		if name == "" {
			continue
		}
		caps := st.CapsIn(u, name)
		if st.RoleIn(u, name) != "" {
			seen = append(seen, name)
		}
		if caps.Run {
			editable = append(editable, name)
		}
	}
	slices.Sort(seen)
	slices.Sort(editable)
	return seen, editable
}

func (s *Server) projectsPage(w http.ResponseWriter, r *http.Request, v viewer) {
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
	seen, _ := visibleProjects(st, v.User, projects)
	writeJSON(w, http.StatusOK, projectsView{Seen: seen})
}

func (s *Server) archiveProject(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	name := strings.TrimSpace(r.PathValue("project"))
	raw := strings.ToLower(strings.TrimSpace(r.PostFormValue("archived")))
	archived := raw == "1" || raw == "true"
	if raw != "1" && raw != "true" && raw != "0" && raw != "false" {
		deny(w, http.StatusBadRequest, "specify archived=1 or archived=0")
		return
	}
	active, archMap, err := s.allProjects()
	if err != nil {
		s.fail(w, err)
		return
	}
	repoDir := active[name]
	if repoDir == "" {
		if cp, ok := archMap[name]; ok {
			repoDir = cp.RepoDir
		} else if cp, found, _ := s.Home.FindProjectByName(name); found {
			repoDir = cp.RepoDir
		} else {
			notFound(w)
			return
		}
	}
	if _, err := s.Home.SetProjectArchived(name, repoDir, archived, v.User.Email); err != nil {
		s.fail(w, err)
		return
	}
	s.homeCache.deleteProject(s.Home.Dir, repoDir)
	notice := fmt.Sprintf("Archived %s.", name)
	if !archived {
		notice = fmt.Sprintf("Restored %s.", name)
	}
	okJSON(w, fields{"archived": archived, "notice": notice})
}

func isStrictSubpath(parent, child string) bool {
	absParent, err1 := filepath.Abs(parent)
	absChild, err2 := filepath.Abs(child)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absParent, absChild)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isManagedProjectDir(homeDir, name, candidate string) bool {
	if candidate == "" {
		return false
	}
	if isStrictSubpath(homeDir, candidate) {
		return true
	}
	absHome, err0 := filepath.Abs(homeDir)
	absCand, err1 := filepath.Abs(candidate)
	absExp, err2 := filepath.Abs(record.ProjectDir(homeDir, name))
	if err0 != nil || err1 != nil || err2 != nil || absCand == absHome || absCand != absExp {
		return false
	}
	return isStrictSubpath(filepath.Dir(absHome), absCand)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	name := strings.TrimSpace(r.PathValue("project"))
	confirmName := strings.TrimSpace(r.PostFormValue("confirmName"))
	if confirmName != name {
		deny(w, http.StatusBadRequest, fmt.Sprintf("type %q to confirm deletion", name))
		return
	}
	rawDelConvs := strings.ToLower(strings.TrimSpace(r.PostFormValue("deleteConversations")))
	deleteConvs := rawDelConvs == "1" || rawDelConvs == "true"

	active, archMap, err := s.allProjects()
	if err != nil {
		s.fail(w, err)
		return
	}
	repoDir := active[name]
	inActive := repoDir != ""
	cpArch, inArch := archMap[name]
	cpFound, hasRecord, _ := s.Home.FindProjectByName(name)
	if !inActive && !inArch && !hasRecord {
		notFound(w)
		return
	}
	if repoDir == "" {
		if inArch {
			repoDir = cpArch.RepoDir
		} else if hasRecord {
			repoDir = cpFound.RepoDir
		}
	}

	entries, err := s.homeEntries()
	if err != nil {
		s.fail(w, err)
		return
	}
	var matchingIDs []string
	cleanTargetDir := ""
	if repoDir != "" {
		cleanTargetDir = filepath.Clean(repoDir)
	}
	for _, e := range entries {
		matched := false
		if cleanTargetDir != "" && e.boundRepo != "" && filepath.Clean(e.boundRepo) == cleanTargetDir {
			matched = true
		} else if e.stateProject == name {
			matched = true
		} else if e.boundRepo != "" {
			if pName, ok := s.projectNameForRepo(e.boundRepo); ok && pName == name {
				matched = true
			}
		}
		if matched {
			if s.buildBusy(e.id) || s.actionBusy(e.id) {
				deny(w, http.StatusConflict, "stop active work on this project before deleting it")
				return
			}
			matchingIDs = append(matchingIDs, e.id)
		}
	}

	removedCP, _, err := s.Home.DeleteProject(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.Access.RemoveProjectTeam(v.User, name); err != nil {
		s.fail(w, err)
		return
	}
	if err := projectenv.Open(s.Home).DeleteProject(name); err != nil {
		s.fail(w, err)
		return
	}

	if set, oerr := observer.ReadSetting(s.Home); oerr == nil {
		changed := false
		if slices.Contains(set.Projects, name) {
			set.Projects = slices.DeleteFunc(set.Projects, func(p string) bool { return p == name })
			changed = true
		}
		if deleteConvs && len(matchingIDs) > 0 {
			convSet := make(map[string]struct{}, len(matchingIDs))
			for _, id := range matchingIDs {
				convSet[id] = struct{}{}
			}
			before := len(set.Conversations)
			set.Conversations = slices.DeleteFunc(set.Conversations, func(id string) bool {
				_, drop := convSet[id]
				return drop
			})
			if len(set.Conversations) != before {
				changed = true
			}
		}
		if changed {
			if !set.HasTargets() {
				set.On = false
			}
			_ = observer.WriteSetting(s.Home, set)
		}
	}

	dirToRemove := cmp.Or(removedCP.RepoDir, repoDir)
	if isManagedProjectDir(s.Home.Dir, name, dirToRemove) {
		if err := os.RemoveAll(dirToRemove); err != nil {
			s.fail(w, err)
			return
		}
	}
	if repoDir != "" {
		s.homeCache.deleteProject(s.Home.Dir, repoDir)
	}
	if removedCP.RepoDir != "" && removedCP.RepoDir != repoDir {
		s.homeCache.deleteProject(s.Home.Dir, removedCP.RepoDir)
	}

	if deleteConvs {
		for _, id := range matchingIDs {
			if !reqIDRe.MatchString(id) {
				continue
			}
			if err := s.Home.DeleteRequest(id); err != nil {
				s.fail(w, err)
				return
			}
			if reqDir := s.Home.RequestDir(id); isStrictSubpath(s.Home.Dir, reqDir) {
				_ = os.RemoveAll(reqDir)
			}
			s.homeCache.deleteRequest(s.Home.Dir, id)
		}
	}

	okJSON(w, fields{"notice": fmt.Sprintf("Deleted project %s.", name)})
}
