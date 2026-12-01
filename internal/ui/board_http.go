package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
)

type boardAutomationView struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Icon      string `json:"icon"`
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	LastRun   int64  `json:"lastRun,omitempty"`
	LastNote  string `json:"lastNote,omitempty"`
	UpdatedBy string `json:"updatedBy,omitempty"`
}

type boardGitHubView struct {
	Repository string `json:"repository"`
	Number     int    `json:"number"`
	URL        string `json:"url"`
}

type boardCardView struct {
	ID         string           `json:"id"`
	Number     int              `json:"number"`
	Title      string           `json:"title"`
	Excerpt    string           `json:"excerpt"`
	Column     string           `json:"column"`
	Confidence int              `json:"confidence"`
	Assignee   string           `json:"assignee"`
	Labels     []string         `json:"labels"`
	CreatedAt  int64            `json:"createdAt"`
	UpdatedAt  int64            `json:"updatedAt"`
	GitHub     *boardGitHubView `json:"github,omitempty"`
	RequestID  string           `json:"requestId,omitempty"`
	PRURL      string           `json:"prUrl,omitempty"`
	SyncError  string           `json:"syncError,omitempty"`
	CreatedBy  string           `json:"createdBy,omitempty"`
	// Mine: the viewer filed this card, or opened the conversation working on it.
	Mine bool          `json:"mine,omitempty"`
	Run  *boardRunView `json:"run,omitempty"`
	// Factory: the factory opened this issue itself; Lane names the lane of its plan it stands for. Ready: a person
	// handed the card to the factory and it has not collected it yet.
	Factory bool   `json:"factory,omitempty"`
	Lane    string `json:"lane,omitempty"`
	Ready   bool   `json:"ready,omitempty"`
}

type boardColumnView struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Automations []boardAutomationView `json:"automations"`
	Cards       []boardCardView       `json:"cards"`
}

type boardAssigneeView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type boardSyncView struct {
	Enabled      bool   `json:"enabled"`
	LastSyncedAt int64  `json:"lastSyncedAt,omitempty"`
	Error        string `json:"error,omitempty"`
	RetryAfter   int64  `json:"retryAfter,omitempty"`
}

type boardPage struct {
	Project       string `json:"project"`
	Repository    string `json:"repository"`
	RepositoryURL string `json:"repositoryUrl"`
	CanEdit       bool   `json:"canEdit"`
	// CanCreate: the viewer files tickets. Editors do, and so do the team's clients; a viewer only reads.
	CanCreate bool `json:"canCreate,omitempty"`
	// Role is the viewer's role in the team that owns the project, and View the layout that follows from it.
	Role              string              `json:"role,omitempty"`
	View              string              `json:"view,omitempty"`
	Viewer            string              `json:"viewer"`
	Total             int                 `json:"total"`
	Columns           []boardColumnView   `json:"columns"`
	Assignees         []boardAssigneeView `json:"assignees"`
	Labels            []string            `json:"labels"`
	Sync              boardSyncView       `json:"sync"`
	ConfidenceFormula string              `json:"confidenceFormula"`
}

type boardConversationView struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	State         string `json:"state"`
	Running       bool   `json:"running"`
	TasksDone     int    `json:"tasksDone"`
	TasksTotal    int    `json:"tasksTotal"`
	CriteriaMet   int    `json:"criteriaMet"`
	CriteriaTotal int    `json:"criteriaTotal"`
}

type boardCheckView struct {
	Name  string `json:"name"`
	State string `json:"state"`
	URL   string `json:"url,omitempty"`
}

type boardPullView struct {
	Number       int              `json:"number"`
	URL          string           `json:"url"`
	State        string           `json:"state"`
	Merged       bool             `json:"merged"`
	Draft        bool             `json:"draft"`
	ChecksPassed int              `json:"checksPassed"`
	ChecksTotal  int              `json:"checksTotal"`
	Checks       []boardCheckView `json:"checks"`
}

type boardPartView struct {
	Name   string  `json:"name"`
	Points float64 `json:"points"`
	Max    float64 `json:"max"`
	Note   string  `json:"note"`
}

type boardHistoryView struct {
	At      int64  `json:"at"`
	By      string `json:"by"`
	Action  string `json:"action"`
	Summary string `json:"summary"`
}

type boardImageView struct {
	Name  string `json:"name"`
	URL   string `json:"url"`
	Mime  string `json:"mimeType"`
	Bytes int    `json:"bytes"`
}

type boardCommentView struct {
	ID       string `json:"id"`
	By       string `json:"by"`
	At       int64  `json:"at"`
	Text     string `json:"text"`
	Mirrored bool   `json:"mirrored"`
}

type boardIssuePage struct {
	Project         string                 `json:"project"`
	CanEdit         bool                   `json:"canEdit"`
	CanCreate       bool                   `json:"canCreate,omitempty"`
	Card            boardCardView          `json:"card"`
	Body            string                 `json:"body"`
	Images          []boardImageView       `json:"images,omitempty"`
	Comments        []boardCommentView     `json:"comments,omitempty"`
	Conversation    *boardConversationView `json:"conversation,omitempty"`
	PullRequest     *boardPullView         `json:"pullRequest,omitempty"`
	ConfidenceParts []boardPartView        `json:"confidenceParts"`
	History         []boardHistoryView     `json:"history"`
}

type boardAccess struct {
	svc     *board.Service
	project board.Project
	st      access.State
	// canEdit: an Editor of the project, who runs the factory from the board. canCreate adds the team's clients,
	// who ask for work and comment but never start a run or change an automation.
	canEdit   bool
	canCreate bool
	role      string
	actor     board.Actor
}

// boardContext resolves the project the viewer may see and the board service steering the factory as the viewer.
func (s *Server) boardContext(w http.ResponseWriter, r *http.Request, v viewer) (boardAccess, bool) {
	name, _, st, ok := s.projectWithState(w, r, v)
	if !ok {
		return boardAccess{}, false
	}
	base := s.boardBase()
	if base == nil {
		deny(w, http.StatusServiceUnavailable, "the board needs the database, and this server was started without one")
		return boardAccess{}, false
	}
	level, _ := st.Level(v.User, name)
	canEdit := v.User.Operator || level == access.Editor
	return boardAccess{
		svc:       s.boardWithGitHub(base.With(boardFactory{s: s, v: v}), name, v.User.Email),
		project:   s.boardProject(name),
		st:        st,
		canEdit:   canEdit,
		canCreate: canEdit || level == access.Client,
		role:      st.RoleIn(v.User, name),
		actor:     board.Actor{Email: v.User.Email, CanRun: canEdit},
	}, true
}

func (s *Server) boardProject(name string) board.Project {
	repo := ""
	if cp, ok, _ := s.Home.FindProjectByName(name); ok {
		repo = cp.Repository
	}
	if repo == "" && s.Cloud != nil {
		if snap, ok := s.cloudSnapshotProjects()[name]; ok {
			repo = snap.Repository
		}
	}
	return board.Project{Name: name, Repository: strings.TrimSpace(repo)}
}

func (a boardAccess) editor(w http.ResponseWriter) bool {
	if !a.canEdit {
		deny(w, http.StatusForbidden, "only an Editor of this project changes its board")
		return false
	}
	return true
}

func (a boardAccess) creator(w http.ResponseWriter) bool {
	if !a.canCreate {
		deny(w, http.StatusForbidden, "only the project's team and its clients file tickets")
		return false
	}
	return true
}

func (s *Server) boardFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, board.ErrNotFound):
		notFound(w)
	case errors.Is(err, board.ErrInvalid):
		deny(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), board.ErrInvalid.Error()+": "))
	default:
		s.fail(w, err)
	}
}

func boardExcerpt(body string) string {
	flat := strings.Join(strings.Fields(body), " ")
	r := []rune(flat)
	if len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return flat
}

func boardCard(i board.Issue, me string) boardCardView {
	_, lane := board.FactoryMarker(i.Body)
	c := boardCardView{ID: i.ID, Number: i.Number, Title: i.Title, Excerpt: boardExcerpt(board.DisplayBody(i.Body)), Factory: i.Factory(), Lane: lane, Ready: i.Ready(), Column: string(i.Column), Confidence: i.Confidence,
		Assignee: i.Assignee, Labels: nonNil(i.Labels), CreatedAt: i.CreatedAt.Unix(), UpdatedAt: i.UpdatedAt.Unix(), RequestID: i.RequestID,
		PRURL: i.PRURL, SyncError: i.SyncError, CreatedBy: i.CreatedBy, Mine: me != "" && strings.EqualFold(i.CreatedBy, me)}
	if i.GitHub != nil {
		c.GitHub = &boardGitHubView{Repository: i.GitHub.Repository, Number: i.GitHub.Number, URL: i.GitHub.URL}
	}
	return c
}

func boardAutomation(a board.AutomationState) boardAutomationView {
	v := boardAutomationView{Key: a.Key, Label: a.Label, Icon: a.Icon, Enabled: a.Enabled, Available: a.Available, Reason: a.Reason, LastNote: a.LastNote, UpdatedBy: a.UpdatedBy}
	if !a.LastRun.IsZero() {
		v.LastRun = a.LastRun.Unix()
	}
	return v
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// boardAssignees lists who a card can go to: the project's people, the agents, and anyone a card already names.
func boardAssignees(st access.State, project string, cards []board.Issue) []boardAssigneeView {
	out := []boardAssigneeView{}
	seen := map[string]bool{}
	add := func(a boardAssigneeView) {
		if a.ID != "" && !seen[a.ID] {
			seen[a.ID] = true
			out = append(out, a)
		}
	}
	people := slices.Clone(st.Operators())
	for _, m := range st.ProjectMembers(project) {
		people = append(people, m.Email)
	}
	slices.Sort(people)
	for _, email := range people {
		add(boardAssigneeView{ID: email, Name: email, Kind: "person"})
	}
	add(boardAssigneeView{ID: board.ImplementAgent, Name: "Implement agent", Kind: "agent"})
	for _, c := range cards {
		switch {
		case strings.HasPrefix(c.Assignee, board.AgentPrefix):
			add(boardAssigneeView{ID: c.Assignee, Name: strings.TrimPrefix(c.Assignee, board.AgentPrefix) + " agent", Kind: "agent"})
		case board.GitHubLogin(c.Assignee) != "":
			add(boardAssigneeView{ID: c.Assignee, Name: board.GitHubLogin(c.Assignee) + " (GitHub)", Kind: "person"})
		default:
			add(boardAssigneeView{ID: c.Assignee, Name: c.Assignee, Kind: "person"})
		}
	}
	return out
}

func (s *Server) boardPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.boardContext(w, r, v)
	if !ok {
		return
	}
	view, err := a.svc.Board(r.Context(), a.project)
	if err != nil {
		s.boardFail(w, err)
		return
	}
	page := boardPage{Project: a.project.Name, Repository: a.project.Repository, CanEdit: a.canEdit, CanCreate: a.canCreate, Role: a.role, View: access.ViewOf(a.role),
		Viewer: v.User.Email, Labels: nonNil(view.Labels), Columns: []boardColumnView{}, ConfidenceFormula: board.Formula}
	if a.project.Repository != "" {
		page.RepositoryURL = "https://github.com/" + a.project.Repository
	}
	var all []board.Issue
	for _, col := range board.Columns {
		cv := boardColumnView{ID: string(col), Name: col.Name(), Automations: []boardAutomationView{}, Cards: []boardCardView{}}
		for _, au := range view.Automations {
			if au.Column == col {
				cv.Automations = append(cv.Automations, boardAutomation(au))
				if au.Key == board.AutoListen {
					page.Sync.Enabled = au.Enabled
				}
			}
		}
		for _, c := range view.Cards[col] {
			cv.Cards = append(cv.Cards, boardCard(c, v.User.Email))
			all = append(all, c)
		}
		page.Total += len(cv.Cards)
		page.Columns = append(page.Columns, cv)
	}
	page.Assignees = boardAssignees(a.st, a.project.Name, all)
	if !s.boardRuns(w, r, v, a, &page) {
		return
	}
	page.Sync.LastSyncedAt = 0
	if view.Sync.LastSyncedAt != nil {
		page.Sync.LastSyncedAt = view.Sync.LastSyncedAt.Unix()
	}
	page.Sync.Error = view.Sync.LastError
	page.Sync.RetryAfter = 0
	if view.Sync.RetryAfter.After(time.Now()) {
		page.Sync.RetryAfter = view.Sync.RetryAfter.Unix()
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) boardIssuePage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.boardContext(w, r, v)
	if !ok {
		return
	}
	d, err := a.svc.Detail(r.Context(), a.project, r.PathValue("issue"))
	if err != nil {
		s.boardFail(w, err)
		return
	}
	card := boardCard(d.Issue, v.User.Email)
	card.Confidence = d.Confidence
	page := boardIssuePage{Project: a.project.Name, CanEdit: a.canEdit, CanCreate: a.canCreate, Card: card, Body: board.DisplayBody(d.Issue.Body), Images: []boardImageView{},
		Comments: []boardCommentView{}, ConfidenceParts: []boardPartView{}, History: []boardHistoryView{}}
	if shots, err := a.svc.Store.Images(r.Context(), d.Issue.ID); err == nil {
		for i, im := range shots {
			page.Images = append(page.Images, boardImageView{Name: im.Name, Mime: im.MIME, Bytes: im.Bytes,
				URL: "/api/p/" + url.PathEscape(a.project.Name) + "/board/issues/" + url.PathEscape(d.Issue.ID) + "/images/" + strconv.Itoa(i)})
		}
	}
	if thread, err := a.svc.Store.Comments(r.Context(), d.Issue.ID); err == nil {
		for _, c := range thread {
			page.Comments = append(page.Comments, boardCommentView{ID: c.ID, By: c.By, At: c.At.Unix(), Text: c.Text, Mirrored: c.Mirrored})
		}
	}
	if d.Conversation != nil {
		c := d.Conversation
		page.Conversation = &boardConversationView{ID: d.Issue.RequestID, Title: c.Title, State: c.State, Running: c.Running, TasksDone: c.TasksDone,
			TasksTotal: c.Tasks, CriteriaMet: c.CriteriaMet, CriteriaTotal: c.CriteriaTotal}
	}
	if d.Pull != nil {
		pv := boardPullView{Number: d.Pull.Number, URL: d.Pull.URL, State: d.Pull.State, Merged: d.Pull.Merged, Draft: d.Pull.Draft, Checks: []boardCheckView{}}
		for _, c := range d.Checks {
			pv.Checks = append(pv.Checks, boardCheckView{Name: c.Name, State: c.State, URL: c.URL})
			pv.ChecksTotal++
			if c.State == "passed" {
				pv.ChecksPassed++
			}
		}
		page.PullRequest = &pv
	}
	for _, p := range d.Parts {
		page.ConfidenceParts = append(page.ConfidenceParts, boardPartView{Name: p.Name, Points: p.Points, Max: p.Max, Note: p.Note})
	}
	for _, h := range d.History {
		page.History = append(page.History, boardHistoryView{At: h.At.Unix(), By: h.By, Action: h.Action, Summary: h.Summary()})
	}
	writeJSON(w, http.StatusOK, page)
}

func splitLabels(raw string) []string {
	var out []string
	for _, l := range strings.Split(raw, ",") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func outcomeFields(o board.Outcome, me string) fields {
	return fields{"issue": boardCard(o.Issue, me), "notes": nonNil(o.Notes), "warnings": nonNil(o.Warnings)}
}

// boardCreate files a ticket: a card at the end of Backlog and, when the project has a repository, its GitHub issue.
// An Editor files tickets, and so does a team's client; a client's ticket waits for the team to start it. The form
// is multipart when it carries screenshots.
func (s *Server) boardCreate(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.boardContext(w, r, v)
	if !ok || !a.creator(w) {
		return
	}
	form, files, cleanup, err := parseRequestForm(w, r, "could not read the ticket")
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	if cleanup != nil {
		defer cleanup()
	}
	images, err := readUploadedImages(files)
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	in := board.CreateInput{
		Title:  form.Get("title"),
		Body:   form.Get("body"),
		Kind:   form.Get("kind"),
		Labels: splitLabels(form.Get("labels")),
		Images: images,
	}
	if a.canEdit {
		in.Assignee = form.Get("assignee")
	}
	out, err := a.svc.Create(r.Context(), a.project, a.actor, in)
	if err != nil {
		s.boardFail(w, err)
		return
	}
	okJSON(w, outcomeFields(out, v.User.Email))
}

// boardComment adds a comment to a card, for anyone who may file tickets.
func (s *Server) boardComment(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.boardContext(w, r, v)
	if !ok || !a.creator(w) {
		return
	}
	out, err := a.svc.Comment(r.Context(), a.project, a.actor, r.PathValue("issue"), r.PostFormValue("text"))
	if err != nil {
		s.boardFail(w, err)
		return
	}
	okJSON(w, outcomeFields(out, v.User.Email))
}

// boardImage serves one screenshot of a card to anyone who may see the project.
func (s *Server) boardImage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.boardContext(w, r, v)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		notFound(w)
		return
	}
	iss, err := a.svc.Issue(r.Context(), a.project, r.PathValue("issue"))
	if err != nil {
		s.boardFail(w, err)
		return
	}
	img, data, err := a.svc.Store.ImageData(r.Context(), iss.ID, n)
	if err != nil {
		s.boardFail(w, err)
		return
	}
	w.Header().Set("Content-Type", img.MIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("ETag", `"`+img.SHA+`"`)
	http.ServeContent(w, r, img.Name, time.Time{}, bytes.NewReader(data))
}

func readUploadedImages(files []*multipart.FileHeader) ([]imginput.Input, error) {
	if err := imginput.ValidateBatchCount(len(files)); err != nil {
		return nil, err
	}
	out := make([]imginput.Input, 0, len(files))
	for _, fh := range files {
		if fh.Size > imginput.MaxBytes {
			return nil, fmt.Errorf("%s exceeds 5 MiB limit (%d bytes)", fh.Filename, fh.Size)
		}
		f, err := fh.Open()
		if err != nil {
			return nil, fmt.Errorf("open image %q: %w", fh.Filename, err)
		}
		data, rerr := io.ReadAll(io.LimitReader(f, imginput.MaxBytes+1))
		_ = f.Close()
		if rerr != nil {
			return nil, fmt.Errorf("read image %q: %w", fh.Filename, rerr)
		}
		img, err := imginput.ValidateBytes(fh.Filename, data)
		if err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, nil
}

// boardUpdate changes one card: action=move (column, before), assign (assignee), ready (ready=0 takes the card back from
// the factory) or edit (title, body, labels, prUrl). Every action is an Editor's.
func (s *Server) boardUpdate(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.boardContext(w, r, v)
	if !ok || !a.editor(w) {
		return
	}
	id := r.PathValue("issue")
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read the form")
		return
	}
	field := func(name string) *string {
		if !r.PostForm.Has(name) {
			return nil
		}
		val := r.PostForm.Get(name)
		return &val
	}
	var (
		out board.Outcome
		err error
	)
	switch action := r.PostFormValue("action"); action {
	case "move":
		col, valid := board.ParseColumn(r.PostFormValue("column"))
		if !valid {
			deny(w, http.StatusBadRequest, "choose one of Backlog, Implement, Verify or Done")
			return
		}
		out, err = a.svc.Move(r.Context(), a.project, a.actor, id, col, strings.TrimSpace(r.PostFormValue("before")))
	case "ready":
		out, err = a.svc.MarkReady(r.Context(), a.project, a.actor, id, r.PostFormValue("ready") != "0")
	case "assign":
		out, err = a.svc.Update(r.Context(), a.project, a.actor, id, board.UpdateInput{Assignee: field("assignee")})
	case "edit":
		in := board.UpdateInput{Title: field("title"), Body: field("body"), Assignee: field("assignee"), PRURL: field("prUrl")}
		if raw := field("labels"); raw != nil {
			labels := splitLabels(*raw)
			in.Labels = &labels
		}
		out, err = a.svc.Update(r.Context(), a.project, a.actor, id, in)
	default:
		deny(w, http.StatusBadRequest, "action must be move, assign, ready or edit")
		return
	}
	if err != nil {
		s.boardFail(w, err)
		return
	}
	okJSON(w, outcomeFields(out, v.User.Email))
}

func (s *Server) boardSetAutomation(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.boardContext(w, r, v)
	if !ok || !a.editor(w) {
		return
	}
	key := strings.TrimSpace(r.PostFormValue("key"))
	if err := a.svc.SetAutomation(r.Context(), a.project, key, r.PostFormValue("enabled") == "1", v.User.Email); err != nil {
		s.boardFail(w, err)
		return
	}
	autos, err := a.svc.Automations(r.Context(), a.project)
	if err != nil {
		s.boardFail(w, err)
		return
	}
	for _, au := range autos {
		if au.Key == key {
			okJSON(w, fields{"automation": boardAutomation(au)})
			return
		}
	}
	notFound(w)
}

func (s *Server) boardSync(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.boardContext(w, r, v)
	if !ok {
		return
	}
	res, err := a.svc.Sync(r.Context(), a.project, a.actor)
	if err != nil {
		s.boardFail(w, err)
		return
	}
	okJSON(w, fields{"imported": res.Imported, "updated": res.Updated, "pushed": res.Pushed, "conflicts": res.Conflicts, "moved": res.Moved,
		"skipped": res.Skipped, "notes": nonNil(res.Notes), "warnings": nonNil(res.Warnings)})
}
