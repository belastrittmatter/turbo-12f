package ui

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

func detailed(r *http.Request) bool { return r.URL.Query().Get("view") == "detailed" }

type accessView struct {
	Editor   bool `json:"editor"`
	Acceptor bool `json:"acceptor"`
	Run      bool `json:"run"`
	// Role is the viewer's role in the team that owns the conversation's project; the view follows from it.
	Role string `json:"role,omitempty"`
}

type sourceView struct {
	Ref    string `json:"ref"`
	URL    string `json:"url,omitempty"`
	Title  string `json:"title,omitempty"`
	State  string `json:"state,omitempty"`
	Author string `json:"author,omitempty"`
}

type pageBase struct {
	ID           string          `json:"id"`
	Project      string          `json:"project"`
	DraftProject string          `json:"draftProject,omitempty"`
	Repository   *repositoryView `json:"repository,omitempty"`
	Access       accessView      `json:"access"`
	Detailed     bool            `json:"detailed"`
	Title        string          `json:"title"`
	FullTitle    string          `json:"fullTitle"`
	Now          string          `json:"now"`
	State        string          `json:"state"`
	Source       *sourceView     `json:"source,omitempty"`
	Sources      []sourceView    `json:"sources,omitempty"`
	MaxIssues    int             `json:"maxIssues,omitempty"`
	// WaitPaused: the conversation waited on a person for longer than its project's limit (see rollup.WaitPaused). Now
	// says so; pages stop polling and nothing counts it as waiting on the person.
	WaitPaused bool `json:"waitPaused,omitempty"`
}

type jobView struct {
	Busy   bool   `json:"busy"`
	Failed string `json:"failed"`
}

func (s *Server) baseOf(a reqAccess, r *http.Request) pageBase {
	// What the page starts from is read side by side: the project, the log's status, the context state and the
	// person's own title do not depend on each other.
	var (
		cp        record.ConnectedProject
		cpOK      bool
		status    record.Status
		statusErr error
		stateSum  rolecontext.StateSummary
		stateErr  error
		meta      uistate.ConvMeta
		wg        sync.WaitGroup
	)
	if a.Project != "" {
		wg.Go(func() {
			var perr error
			if cp, cpOK, perr = s.Home.FindProjectByName(a.Project); perr != nil {
				cpOK = false
			}
		})
	}
	wg.Go(func() { status, statusErr = s.Home.LogStatus(a.ID) })
	wg.Go(func() { stateSum, stateErr = rolecontext.HomeSummary(s.Home, a.ID) })
	wg.Go(func() { meta = s.readConvMeta(a.ID) })
	wg.Wait()
	var prodDir, prodRepo, prodDefaultBranch string
	if cpOK {
		prodDir = cp.RepoDir
		prodRepo = cp.Repository
		prodDefaultBranch = cp.DefaultBranch
	}
	base := pageBase{
		ID:       a.ID,
		Project:  a.Project,
		Access:   accessView{Editor: a.Editor, Acceptor: a.Acceptor, Run: a.Run, Role: a.Role},
		Detailed: detailed(r),
	}
	if statusErr != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", a.ID, statusErr)
		base.MaxIssues = s.maxIssues(prodDir)
		return base
	}
	if stateErr != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", a.ID, stateErr)
	}
	base.State = status.State
	full, source, sources, repoView, boundDir := s.requestMeta(a.ID, prodRepo, prodDefaultBranch, plainLine(status.Title, fullTitleRunes), stateSum, stateErr)
	if prodDir == "" {
		prodDir = boundDir
	}
	base.Title = cmp.Or(plainLine(stateSum.DraftTitle, titleRunes), shortTitle(status.Title))
	base.FullTitle, base.Source, base.Sources, base.Repository = full, source, sources, repoView
	if meta.Title != "" {
		base.Title, base.FullTitle = meta.Title, meta.Title
	}
	base.MaxIssues = s.maxIssues(prodDir)
	events, err := s.Home.Events(a.ID)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", a.ID, err)
		return base
	}
	base.Now = rollup.NowFromEvents(events)
	if line := s.pauseOfLog(a.ID, a.Project, status.State, events); line != "" {
		base.Now, base.WaitPaused = line, true
	}
	if base.Project == "" {
		repoName, _ := rollup.RepoName(events)
		base.DraftProject = draftProjectName(repoName, stateSum.ChangeID, rollup.FirstInput(events), status.Title)
	}
	return base
}

var markdownMarks = strings.NewReplacer("#", "", "*", "", "`", "", ">", "", "~", "", "[", "", "]", "")

const titleRunes = 80

// title is the short title shown everywhere: the Context creator's title for the draft once it has one, else the
// first sentence of what the person wrote.
func (s *Server) title(id, raw string) string {
	drafted, err := rolecontext.DraftTitle(s.Home, id)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", id, err)
	}
	return cmp.Or(plainLine(drafted, titleRunes), shortTitle(raw))
}

func shortTitle(raw string) string {
	t := plainLine(raw, fullTitleRunes)
	n := 0
	for i, c := range t {
		if n >= 12 && strings.ContainsRune(".?!…", c) && strings.HasPrefix(t[i+utf8.RuneLen(c):], " ") {
			if c != '.' {
				i += utf8.RuneLen(c)
			}
			t = t[:i]
			break
		}
		n++
	}
	r := []rune(t)
	if len(r) <= titleRunes {
		return t
	}
	cut := string(r[:titleRunes-1])
	if i := strings.LastIndexByte(cut, ' '); i > titleRunes/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:-") + "…"
}

const fullTitleRunes = 600

func plainLine(text string, limit int) string {
	t := strings.Join(strings.Fields(markdownMarks.Replace(text)), " ")
	if r := []rune(t); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return t
}

func boundRepoOf(events []record.Event) string {
	repo := ""
	for _, ev := range events {
		if ev.Type == record.EvProjectBound {
			if r, _ := ev.Detail["repo"].(string); strings.TrimSpace(r) != "" {
				repo = strings.TrimSpace(r)
			}
		}
	}
	return repo
}

func (s *Server) requestMeta(id, projectRepoSlug, projectDefaultBranch, title string, sum rolecontext.StateSummary, serr error) (string, *sourceView, []sourceView, *repositoryView, string) {
	events, err := s.Home.Events(id)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", id, err)
		return title, nil, nil, nil, ""
	}
	repoView := repoOf(events)
	sources, updated := sourcesOf(events)
	boundDir := boundRepoOf(events)
	if repoView == nil || (!updated && len(sources) == 0) {
		if serr == nil {
			if repoView == nil && sum.Repository != "" {
				repoView = repositoryFromSlug(sum.Repository, sum.DefaultBranch)
			}
			if !updated && len(sources) == 0 && len(sum.Issues) > 0 {
				for _, iss := range sum.Issues {
					if sv := sourceFromAttached(iss); sv != nil {
						sources = append(sources, *sv)
					}
				}
			}
			if boundDir == "" {
				boundDir = sum.ProjectDir
			}
		}
	}
	var srcView *sourceView
	if len(sources) > 0 {
		first := sources[0]
		srcView = &first
	}
	if repoView == nil && projectRepoSlug != "" {
		repoView = repositoryFromSlug(projectRepoSlug, projectDefaultBranch)
	}
	return fullTitle(events, title), srcView, sources, repoView, boundDir
}

func sourcesFromDetails(raw []map[string]any) []sourceView {
	if len(raw) == 0 {
		return nil
	}
	out := make([]sourceView, 0, len(raw))
	for _, item := range raw {
		if sv := sourceFromDetail(item); sv != nil {
			out = append(out, *sv)
		}
	}
	return out
}

func sourcesOf(events []record.Event) ([]sourceView, bool) {
	var out []sourceView
	updated := false
	for i, ev := range events {
		if i == 0 && ev.Type == record.EvRequestOpened {
			out = sourcesFromAny(ev.Detail["sources"])
			if len(out) == 0 {
				if src, ok := ev.Detail["source"].(map[string]any); ok {
					if sv := sourceFromDetail(src); sv != nil {
						out = []sourceView{*sv}
					}
				}
			}
			continue
		}
		if ev.Type == record.EvInput {
			if raw, hasKey := ev.Detail["sources"]; hasKey {
				out = sourcesFromAny(raw)
				updated = true
			}
		}
	}
	return out, updated
}

func sourcesFromAny(raw any) []sourceView {
	switch v := raw.(type) {
	case []map[string]any:
		return sourcesFromDetails(v)
	case []any:
		out := make([]sourceView, 0, len(v))
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if sv := sourceFromDetail(m); sv != nil {
					out = append(out, *sv)
				}
			}
		}
		return out
	default:
		return nil
	}
}

func repoOf(events []record.Event) *repositoryView {
	if len(events) == 0 || events[0].Type != record.EvRequestOpened {
		return nil
	}
	raw, _ := events[0].Detail["repository"].(map[string]any)
	return repositoryFromDetail(raw)
}

func sanitizeSourceFields(ref, issueURL, title, state, author string) *sourceView {
	ref = strings.TrimSpace(ref)
	issueURL = strings.TrimSpace(issueURL)
	if ref == "" && issueURL == "" {
		return nil
	}
	if issueURL == "" {
		if parsed, err := ghissue.ParseRef(ref); err == nil {
			issueURL = parsed.HTMLURL()
		}
	} else if parsed, err := ghissue.ParseRef(issueURL); err != nil {
		issueURL = ""
	} else {
		issueURL = parsed.HTMLURL()
	}
	return &sourceView{
		Ref:    ref,
		URL:    issueURL,
		Title:  strings.TrimSpace(title),
		State:  strings.TrimSpace(state),
		Author: strings.TrimSpace(author),
	}
}

func sourceFromDetail(src map[string]any) *sourceView {
	if src == nil {
		return nil
	}
	ref, _ := src["ref"].(string)
	issueURL, _ := src["url"].(string)
	title, _ := src["title"].(string)
	state, _ := src["state"].(string)
	author, _ := src["author"].(string)
	return sanitizeSourceFields(ref, issueURL, title, state, author)
}

func sourceFromAttached(iss rolecontext.AttachedIssue) *sourceView {
	return sanitizeSourceFields(iss.Ref, iss.URL, iss.Title, iss.State, iss.Author)
}

func sourceTitleFromDetail(src map[string]any) string {
	if src == nil {
		return ""
	}
	issueTitle, _ := src["title"].(string)
	return plainLine(issueTitle, fullTitleRunes)
}

func fullTitle(events []record.Event, title string) string {
	if len(events) > 0 && events[0].Type == record.EvRequestOpened {
		src, _ := events[0].Detail["source"].(map[string]any)
		if t := sourceTitleFromDetail(src); t != "" {
			return t
		}
	}
	for _, e := range events {
		if e.Type != record.EvInput {
			continue
		}
		if text, _ := e.Detail["text"].(string); plainLine(text, fullTitleRunes) != "" {
			return plainLine(text, fullTitleRunes)
		}
	}
	return title
}

type imageView struct {
	Name     string `json:"name"`
	MIMEType string `json:"mimeType"`
	Bytes    int    `json:"bytes"`
	URL      string `json:"url"`
}

type message struct {
	From   string `json:"from"`
	Text   string `json:"text"`
	Turn   int    `json:"turn"`
	Writer string `json:"writer"`
	TS     int64  `json:"ts"`
	// Took is, for a factory message, the whole seconds from the person's message it answers to the reply; 0 when unknown.
	Took   int64       `json:"took,omitempty"`
	Images []imageView `json:"images,omitempty"`
	// Questions is the batch a factory message asked; Answers is what a person message answered to it, one per question.
	Questions []rolecontext.Question    `json:"questions,omitempty"`
	Answers   []rolecontext.GivenAnswer `json:"answers,omitempty"`
}

type gateView struct {
	Open   bool   `json:"open"`
	Reason string `json:"reason"`
}

type releaseActionsView struct {
	CanSignOff bool `json:"canSignOff"`
	CanHold    bool `json:"canHold"`
	CanRelease bool `json:"canRelease"`
}

type mustHaveStatusView struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Given   bool   `json:"given"`
	Summary string `json:"summary,omitempty"`
}

type mockUIScenarioView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Given    []string `json:"given,omitempty"`
	When     []string `json:"when,omitempty"`
	Then     []string `json:"then,omitempty"`
	ReadOnly bool     `json:"readonly,omitempty"`
	Error    bool     `json:"error,omitempty"`
}

type mockUIView struct {
	Title       string              `json:"title"`
	Summary     string              `json:"summary"`
	ProjectType string              `json:"projectType,omitempty"`
	Look        string              `json:"look,omitempty"`
	Design      string              `json:"design,omitempty"`
	Template    string              `json:"template"`
	Mood        string              `json:"mood,omitempty"`
	Brand       string              `json:"brand,omitempty"`
	Rev         int                 `json:"rev"`
	Designed    bool                `json:"designed"`
	Palette     []string            `json:"palette,omitempty"`
	Screens     []mockUIScreenView  `json:"screens"`
	Comments    []mockUICommentView `json:"comments"`
	Pending     int                 `json:"pending"`
	Approved    bool                `json:"approved"`
	ApprovedBy  string              `json:"approvedBy,omitempty"`
	ApprovedAt  int64               `json:"approvedAt,omitempty"`
	Tokens      map[string]string   `json:"tokens,omitempty"`
}

type mockUIScreenView struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Description  string               `json:"description,omitempty"`
	Capability   string               `json:"capability,omitempty"`
	Requirements []string             `json:"requirements,omitempty"`
	Scenarios    []mockUIScenarioView `json:"scenarios,omitempty"`
}

type githubManagedIssue = GitHubManagedIssueExport

type githubBoardView struct {
	Repo   string               `json:"repo"`
	URL    string               `json:"url"`
	Issues []githubManagedIssue `json:"issues"`
}

type conversationPage struct {
	pageBase
	jobView
	controlView
	Messages          []message              `json:"messages"`
	Pending           bool                   `json:"pending"`
	Gate              gateView               `json:"gate"`
	CanDecide         bool                   `json:"canDecide"`
	HasSuggestions    bool                   `json:"hasSuggestions"`
	Questions         []rolecontext.Question `json:"questions,omitempty"`
	MustHaves         []mustHaveStatusView   `json:"mustHaves,omitempty"`
	MockUI            *mockUIView            `json:"mockUI,omitempty"`
	Plan              *planView              `json:"plan,omitempty"`
	SuggestedRepoName string                 `json:"suggestedRepoName,omitempty"`
	RepoConfirmed     bool                   `json:"repoConfirmed,omitempty"`
	GitHubOwner       string                 `json:"githubOwner,omitempty"`
	GitHubBoard       *githubBoardView       `json:"githubBoard,omitempty"`
	Confirmed         string                 `json:"confirmed"`
	Plain             *string                `json:"plain"`
	ConfirmedPlain    *string                `json:"confirmedPlain,omitempty"`
	NeedsName         bool                   `json:"needsName"`
	Draft             *string                `json:"draft"`
	Bound             bool                   `json:"bound"`
	Building          bool                   `json:"building"`
	BuildFailed       string                 `json:"buildFailed,omitempty"`
	Preview           previewView            `json:"preview"`
	TrySite           *trySiteView           `json:"trySite,omitempty"`
	Lanes             []rollup.Lane          `json:"lanes"`
	Recent            []rollup.EventRow      `json:"recent"`
	Release           releaseState           `json:"release"`
	ReleaseActions    releaseActionsView     `json:"releaseActions"`
	Pairs             []Pair                 `json:"pairs,omitempty"`
	Activity          *liveActivity          `json:"activity,omitempty"`
}

func (s *Server) releaseActionsOf(a reqAccess, v viewer, bound bool, relState string) releaseActionsView {
	if !bound || !a.Acceptor || relState == "delivered" {
		return releaseActionsView{}
	}
	g, carried, b, err := s.gateOf(context.Background(), a.ID)
	if err != nil {
		return releaseActionsView{}
	}
	signoffs, err := release.LedgerOf(s.Home, b.Project.Name).SignOffs()
	if err != nil {
		return releaseActionsView{}
	}
	inRelease := slices.ContainsFunc(carried, func(c release.Carried) bool { return c.Request == a.ID })
	standing := g.States[a.ID]
	signedOff := strings.HasPrefix(standing, "signed off")
	lastSigner := len(signoffs) > 0 && signoffs[len(signoffs)-1].By == v.User.Email
	return releaseActionsView{
		CanSignOff: inRelease && !signedOff,
		CanHold:    inRelease && standing != "held back",
		CanRelease: g.Green && signedOff && lastSigner,
	}
}

func (s *Server) conversationPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	c, err := rolecontext.View(s.Home, a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	events, err := s.Home.Events(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	bound, err := s.bound(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	runJb := s.cloudJob(runJob(a.ID))
	rel := s.releaseStateOf(a.ID, events)
	needsName := c.ProjectDir == ""
	if needsName && s.Cloud != nil && c.Repository != "" {
		if _, found, _ := s.Home.FindProjectByRepo(c.Repository); found {
			needsName = false
		}
	}
	base := s.baseOf(a, r)
	suggestedName, repoConfirmed := s.resolvedDraftRepoName(a.ID)
	if suggestedName == "" && needsName {
		suggestedName = draftProjectName("", c.ChangeID, rollup.FirstInput(events), base.Title)
	}
	ghOwner := cmp.Or(rollup.RepoOwner(events), s.defaultRepoOwner(v))
	page := conversationPage{
		pageBase:          base,
		jobView:           jobView{Busy: s.actionBusy(a.ID), Failed: s.latestFailure(a.ID)},
		controlView:       s.controlOf(a.ID),
		Messages:          []message{},
		Pending:           c.Pending,
		Gate:              gateView{Open: c.Gate.Open, Reason: c.Gate.Reason},
		CanDecide:         c.CanDecide,
		HasSuggestions:    c.HasSuggestions,
		Questions:         openQuestionsOf(c),
		MustHaves:         mustHaveViewsOf(c.MustHaves),
		MockUI:            buildMockUIView(c, events),
		Plan:              planOf(c),
		SuggestedRepoName: suggestedName,
		RepoConfirmed:     repoConfirmed,
		GitHubOwner:       ghOwner,
		GitHubBoard:       buildGitHubBoardView(cmp.Or(baseRepoSlug(base.Repository), c.Repository), events),
		Confirmed:         c.Confirmed,
		NeedsName:         needsName,
		Bound:             bound,
		Building:          s.buildBusy(a.ID),
		BuildFailed:       runJb.failed,
		Preview:           s.previewOf(a),
		TrySite:           s.trySiteOf(a, bound),
		Lanes:             []rollup.Lane{},
		Recent:            []rollup.EventRow{},
		Release:           rel,
		ReleaseActions:    s.releaseActionsOf(a, v, bound, rel.State),
		Activity:          s.liveActivityOf(a.ID),
	}
	if prog, perr := s.progressOf(a.ID); perr == nil {
		page.Lanes = nonNil(prog.Lanes)
		page.Recent = nonNil(prog.Recent)
	}
	if pairs, perr := s.pairs(a.ID); perr == nil && len(pairs) > 0 {
		page.Pairs = pairs
	}
	if c.Plain != "" && !c.Gate.Open && c.Confirmed == "" {
		text := c.Plain
		page.Plain = &text
	}
	if c.Plain != "" && c.Confirmed != "" {
		text := c.Plain
		page.ConfirmedPlain = &text
	}
	if detailed(r) && c.Plain != "" {
		draft := record.RequestScope(a.ID) + "/" + rolecontext.DraftPrefix
		page.Draft = &draft
	}
	if page.Failed == "" && len(c.Messages) == 0 {
		for i := len(events) - 1; i >= 0; i-- {
			if events[i].Type == record.EvRequestBlocked {
				if reason, _ := events[i].Detail["reason"].(string); reason != "" {
					page.Failed = reason
				}
				break
			}
		}
	}
	writers, sent := map[int]string{}, map[int]int64{}
	for _, e := range events {
		if e.Type != record.EvInput {
			continue
		}
		turn, _ := e.Detail["turn"].(float64)
		by, _ := e.Detail["by"].(string)
		sent[int(turn)] = int64(e.TS)
		switch who := strings.TrimPrefix(by, "person:"); {
		case who == v.User.Email:
			writers[int(turn)] = "You"
		case by != "person" && who != "":
			writers[int(turn)] = who
		default:
			writers[int(turn)] = "The person"
		}
	}
	repliedAt, took := replyTimes(events)
	for _, m := range c.Messages {
		writer, ts, tookS := "The factory", repliedAt[m.Turn], took[m.Turn]
		if m.From == "person" {
			writer, ts, tookS = cmp.Or(writers[m.Turn], "The person"), sent[m.Turn], 0
		}
		var imgs []imageView
		for _, im := range m.Images {
			imgs = append(imgs, imageView{
				Name:     im.Name,
				MIMEType: im.MIMEType,
				Bytes:    im.Ref.Bytes,
				URL:      fmt.Sprintf("/api/c/%s/images/%s", a.ID, filepath.Base(im.Ref.Path)),
			})
		}
		page.Messages = append(page.Messages, message{From: m.From, Text: m.Text, Turn: m.Turn, Writer: writer, TS: ts, Took: tookS, Images: imgs, Questions: m.Questions, Answers: m.Answers})
	}
	writeJSON(w, http.StatusOK, page)
}

// replyTimes says, per conversation turn, when the factory's reply was written (the draft spec of that turn is recorded
// right after the reply is stored) and how many whole seconds it took from the person's message of that turn. A turn
// with no recorded input or no draft is left out, so the page shows neither time nor duration for it.
func replyTimes(events []record.Event) (repliedAt, took map[int]int64) {
	repliedAt, took = map[int]int64{}, map[int]int64{}
	asked := map[int]float64{}
	for _, e := range events {
		turn, ok := e.Detail["turn"].(float64)
		if !ok {
			continue
		}
		switch {
		case e.Type == record.EvInput:
			asked[int(turn)] = e.TS
		case e.Type == record.EvSpecWritten && e.Detail["draft"] == true:
			repliedAt[int(turn)] = int64(e.TS)
			if from, ok := asked[int(turn)]; ok && e.TS > from {
				took[int(turn)] = int64(math.Round(e.TS - from))
			}
		}
	}
	return repliedAt, took
}

type decisionView struct {
	ID            string   `json:"id"`
	Question      string   `json:"question"`
	Options       []string `json:"options"`
	Choice        string   `json:"choice"`
	Reason        string   `json:"reason"`
	By            string   `json:"by"`
	DecidedForYou bool     `json:"decidedForYou"`
	Changeable    bool     `json:"changeable"`
}

type decisionsPage struct {
	pageBase
	jobView
	Decisions []decisionView `json:"decisions"`
}

func (s *Server) decisionsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	ds, err := s.Home.Decisions(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !detailed(r) {
		ds = slices.DeleteFunc(ds, func(d record.Decision) bool { return !d.DecidedForYou })
	}
	jb := s.jobs.get(a.ID)
	page := decisionsPage{pageBase: s.baseOf(a, r), jobView: jobView{Busy: s.actionBusy(a.ID), Failed: jb.failed}, Decisions: []decisionView{}}
	for _, d := range ds {
		page.Decisions = append(page.Decisions, decisionView{ID: d.ID, Question: d.Question, Options: nonNil(d.Options),
			Choice: d.Choice, Reason: d.Reason, By: d.By, DecidedForYou: d.DecidedForYou, Changeable: d.Changeable})
	}
	writeJSON(w, http.StatusOK, page)
}

var requestImageRe = regexp.MustCompile(`^[A-Za-z0-9._-]+\.(png|webp|jpe?g|gif)$`)

func (s *Server) requestImage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !requestImageRe.MatchString(name) {
		notFound(w)
		return
	}
	c, err := rolecontext.View(s.Home, a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	var match *rolecontext.ImageAttachment
	for i := range c.Messages {
		for j := range c.Messages[i].Images {
			im := &c.Messages[i].Images[j]
			if filepath.Base(im.Ref.Path) == name {
				match = im
				break
			}
		}
		if match != nil {
			break
		}
	}
	if match == nil {
		notFound(w)
		return
	}
	data, err := s.Home.ReadBlob(a.ID, match.Ref)
	if err != nil {
		notFound(w)
		return
	}
	validated, err := imginput.ValidateBytes(match.Name, data)
	if err != nil {
		notFound(w)
		return
	}
	// The attachment's sha256 is its ETag, so a browser that has the picture is answered 304 without the bytes.
	w.Header().Set("ETag", `"`+match.Ref.SHA256+`"`)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", validated.MIMEType)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(validated.Data))
}

func openQuestionsOf(c rolecontext.Conversation) []rolecontext.Question {
	if len(c.Questions) == 0 {
		return nil
	}
	var out []rolecontext.Question
	for _, q := range c.Questions {
		if q.MustHave != rolecontext.OpenPoint && c.MustHaves.Get(q.MustHave).Given() {
			continue
		}
		out = append(out, q)
	}
	return out
}

func planOf(c rolecontext.Conversation) *planView {
	if c.Draft == nil || c.Plain == "" || c.Gate.Open || c.Confirmed != "" {
		return nil
	}
	return planViewOf(*c.Draft)
}

func mustHaveViewsOf(mh spec.MustHaves) []mustHaveStatusView {
	out := make([]mustHaveStatusView, 0, len(spec.MustHaveKeys))
	for _, key := range spec.MustHaveKeys {
		item := mh.Get(key)
		out = append(out, mustHaveStatusView{
			Key:     key,
			Label:   spec.MustHaveLabels[key],
			Given:   item.Given(),
			Summary: strings.TrimSpace(item.Text),
		})
	}
	return out
}

// buildMockUIView is the mock a conversation shows: the factory's template and palette when it chose one, or the
// dashboard drawn from the draft, with the pins people left and what the person approved.
func buildMockUIView(c rolecontext.Conversation, events []record.Event) *mockUIView {
	mv := mockUIBase(c, events)
	if mv == nil {
		return nil
	}
	mv.Comments = rolecontext.FoldMockComments(events)
	if mv.Comments == nil {
		mv.Comments = []mockUICommentView{}
	}
	mv.Pending = len(rolecontext.PendingMockComments(mv.Comments))
	mock, designed := mockSpecOf(c)
	if mock == nil {
		return mv
	}
	mv.Template, mv.Mood, mv.Brand, mv.Rev, mv.Designed = mock.Template, mock.Mood, mock.Brand, c.MockRev, designed
	mv.Palette = []string{mock.Theme.Background, mock.Theme.Primary, mock.Theme.Secondary, mock.Theme.Accent}
	if designed {
		byID := map[string]mockUIScreenView{}
		for _, sc := range mv.Screens {
			byID[sc.ID] = sc
		}
		mv.Screens = nil
		for _, ms := range mock.Screens {
			sc := byID[ms.ID]
			sc.ID, sc.Name, sc.Description = ms.ID, ms.Name, ms.Headline
			mv.Screens = append(mv.Screens, sc)
		}
	}
	return mv
}

func mockUIBase(c rolecontext.Conversation, events []record.Event) *mockUIView {
	if c.Draft == nil {
		return nil
	}
	mv := &mockUIView{
		Title:       c.Draft.Title,
		Summary:     c.Draft.Why,
		ProjectType: c.ProjectType,
		Look:        strings.TrimSpace(c.MustHaves.Look.Text),
		Design:      strings.TrimSpace(c.Draft.Design),
	}
	byID := map[string]int{}
	for _, term := range c.Draft.Glossary {
		if strings.TrimSpace(term.Screen) == "" {
			continue
		}
		id := strings.TrimSpace(term.Screen)
		if _, exists := byID[id]; exists {
			continue
		}
		byID[id] = len(mv.Screens)
		mv.Screens = append(mv.Screens, mockUIScreenView{
			ID:          id,
			Name:        strings.TrimSpace(term.Term),
			Description: strings.TrimSpace(term.Meaning),
		})
	}
	for _, cp := range c.Draft.Capabilities {
		if cp.Name == spec.QualityCapability {
			continue
		}
		var reqTitles []string
		var scViews []mockUIScenarioView
		for _, r := range cp.Requirements {
			reqTitles = append(reqTitles, fmt.Sprintf("%s: %s", r.ID, r.Title))
			for _, sc := range r.Scenarios {
				scViews = append(scViews, mockUIScenarioView{
					ID:       sc.ID,
					Name:     sc.Name,
					Given:    sc.Given,
					When:     sc.When,
					Then:     sc.Then,
					ReadOnly: sc.ReadOnly,
					Error:    sc.Error,
				})
			}
		}
		matchedIdx := -1
		haystack := strings.ToLower(cp.Name + " " + cp.Story + " " + strings.Join(reqTitles, " "))
		for idx, scr := range mv.Screens {
			if strings.Contains(haystack, strings.ToLower(scr.ID)) || strings.Contains(haystack, strings.ToLower(scr.Name)) {
				matchedIdx = idx
				break
			}
		}
		if matchedIdx < 0 && cp.Name != "layout" && len(mv.Screens) > 0 {
			matchedIdx = 0
		}
		if matchedIdx >= 0 {
			if mv.Screens[matchedIdx].Capability == "" {
				mv.Screens[matchedIdx].Capability = cp.Name
			}
			mv.Screens[matchedIdx].Requirements = append(mv.Screens[matchedIdx].Requirements, reqTitles...)
			mv.Screens[matchedIdx].Scenarios = append(mv.Screens[matchedIdx].Scenarios, scViews...)
		} else if cp.Name != "layout" {
			mv.Screens = append(mv.Screens, mockUIScreenView{
				ID:           cp.Name,
				Name:         strings.ReplaceAll(cp.Name, "-", " "),
				Description:  cp.Story,
				Capability:   cp.Name,
				Requirements: reqTitles,
				Scenarios:    scViews,
			})
		}
	}
	if len(mv.Screens) == 0 {
		mv.Screens = append(mv.Screens, mockUIScreenView{
			ID:          "home",
			Name:        "Home",
			Description: cmp.Or(c.MustHaves.Pages.Text, c.Draft.Why),
		})
	}
	for _, ev := range events {
		switch ev.Type {
		case record.EvInput:
			mv.Approved = false
			mv.ApprovedBy = ""
			mv.ApprovedAt = 0
		case "mock-ui-approved":
			mv.Approved = true
			mv.ApprovedBy, _ = ev.Detail["by"].(string)
			mv.ApprovedAt = int64(ev.TS)
			if rawTok, ok := ev.Detail["tokens"].(map[string]any); ok {
				mv.Tokens = make(map[string]string, len(rawTok))
				for k, v := range rawTok {
					if vs, ok := v.(string); ok {
						mv.Tokens[k] = vs
					}
				}
			}
		}
	}
	return mv
}

func baseRepoSlug(r *repositoryView) string {
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.Slug)
}

func buildGitHubBoardView(repoSlug string, events []record.Event) *githubBoardView {
	repo := strings.TrimSpace(repoSlug)
	repoURL := ""
	if repo != "" {
		repoURL = "https://github.com/" + repo
	}
	issues := []githubManagedIssue{}
	seen := map[string]bool{}
	for _, ev := range events {
		switch ev.Type {
		case "github-repo-linked":
			if r, _ := ev.Detail["repo"].(string); strings.TrimSpace(r) != "" {
				repo = strings.TrimSpace(r)
			}
			if u, _ := ev.Detail["url"].(string); strings.TrimSpace(u) != "" {
				repoURL = strings.TrimSpace(u)
			} else if repo != "" {
				repoURL = "https://github.com/" + repo
			}
		case "github-issue-synced":
			ref, _ := ev.Detail["ref"].(string)
			title, _ := ev.Detail["title"].(string)
			u, _ := ev.Detail["url"].(string)
			state, _ := ev.Detail["state"].(string)
			kind, _ := ev.Detail["kind"].(string)
			numFloat, _ := ev.Detail["number"].(float64)
			num := int(numFloat)
			if repo == "" {
				if r, _ := ev.Detail["repo"].(string); strings.TrimSpace(r) != "" {
					repo = strings.TrimSpace(r)
					repoURL = "https://github.com/" + repo
				}
			}
			key := cmp.Or(ref, title)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			issues = append(issues, githubManagedIssue{
				Number: num,
				Ref:    ref,
				Title:  title,
				URL:    u,
				State:  cmp.Or(state, "open"),
				Kind:   kind,
			})
		}
	}
	if repo == "" && len(issues) == 0 {
		return nil
	}
	return &githubBoardView{
		Repo:   repo,
		URL:    repoURL,
		Issues: issues,
	}
}
