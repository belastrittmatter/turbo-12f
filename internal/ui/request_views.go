package ui

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func detailed(r *http.Request) bool { return r.URL.Query().Get("view") == "detailed" }

type accessView struct {
	Editor   bool `json:"editor"`
	Acceptor bool `json:"acceptor"`
	Run      bool `json:"run"`
}

type sourceView struct {
	Ref    string `json:"ref"`
	URL    string `json:"url,omitempty"`
	Title  string `json:"title,omitempty"`
	State  string `json:"state,omitempty"`
	Author string `json:"author,omitempty"`
}

type pageBase struct {
	ID         string          `json:"id"`
	Product    string          `json:"product"`
	Repository *repositoryView `json:"repository,omitempty"`
	Access     accessView      `json:"access"`
	Detailed   bool            `json:"detailed"`
	Title      string          `json:"title"`
	FullTitle  string          `json:"fullTitle"`
	Now        string          `json:"now"`
	State      string          `json:"state"`
	Source     *sourceView     `json:"source,omitempty"`
	Sources    []sourceView    `json:"sources,omitempty"`
	MaxIssues  int             `json:"maxIssues,omitempty"`
}

type jobView struct {
	Busy   bool   `json:"busy"`
	Failed string `json:"failed"`
}

func (s *Server) baseOf(a reqAccess, r *http.Request) pageBase {
	var prodDir, prodRepo, prodDefaultBranch string
	if a.Product != "" {
		if cp, ok, perr := s.Home.FindProductByName(a.Product); perr == nil && ok {
			prodDir = cp.RepoDir
			prodRepo = cp.Repository
			prodDefaultBranch = cp.DefaultBranch
		}
	}
	base := pageBase{
		ID:       a.ID,
		Product:  a.Product,
		Access:   accessView{Editor: a.Editor, Acceptor: a.Acceptor, Run: a.Run},
		Detailed: detailed(r),
	}
	status, err := s.Home.Status(a.ID)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", a.ID, err)
		base.MaxIssues = s.maxIssues(prodDir)
		return base
	}
	base.State = status.State
	full, source, sources, repoView, boundDir := s.requestMeta(a.ID, prodRepo, prodDefaultBranch, plainLine(status.Title, fullTitleRunes))
	if prodDir == "" {
		prodDir = boundDir
	}
	base.Title, base.FullTitle, base.Source, base.Sources, base.Repository = s.title(a.ID, status.Title), full, source, sources, repoView
	base.MaxIssues = s.maxIssues(prodDir)
	if base.Now, err = rollup.Now(s.Home, a.ID); err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", a.ID, err)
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
		if ev.Type == record.EvProductBound {
			if r, _ := ev.Detail["repo"].(string); strings.TrimSpace(r) != "" {
				repo = strings.TrimSpace(r)
			}
		}
	}
	return repo
}

func (s *Server) requestMeta(id, productRepoSlug, productDefaultBranch, title string) (string, *sourceView, []sourceView, *repositoryView, string) {
	events, err := s.Home.Events(id)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", id, err)
		return title, nil, nil, nil, ""
	}
	repoView := repoOf(events)
	sources, updated := sourcesOf(events)
	boundDir := boundRepoOf(events)
	if repoView == nil || (!updated && len(sources) == 0) {
		if sum, serr := rolecontext.HomeSummary(s.Home, id); serr == nil {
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
				boundDir = sum.ProductDir
			}
		}
	}
	var srcView *sourceView
	if len(sources) > 0 {
		first := sources[0]
		srcView = &first
	}
	if repoView == nil && productRepoSlug != "" {
		repoView = repositoryFromSlug(productRepoSlug, productDefaultBranch)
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
	From   string      `json:"from"`
	Text   string      `json:"text"`
	Turn   int         `json:"turn"`
	Writer string      `json:"writer"`
	TS     int64       `json:"ts"`
	Images []imageView `json:"images,omitempty"`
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

type conversationPage struct {
	pageBase
	jobView
	controlView
	Messages       []message          `json:"messages"`
	Pending        bool               `json:"pending"`
	Gate           gateView           `json:"gate"`
	CanDecide      bool               `json:"canDecide"`
	HasSuggestions bool               `json:"hasSuggestions"`
	Confirmed      string             `json:"confirmed"`
	Plain          *string            `json:"plain"`
	ConfirmedPlain *string            `json:"confirmedPlain,omitempty"`
	NeedsName      bool               `json:"needsName"`
	Draft          *string            `json:"draft"`
	Bound          bool               `json:"bound"`
	Building       bool               `json:"building"`
	BuildFailed    string             `json:"buildFailed,omitempty"`
	Preview        previewView        `json:"preview"`
	Lanes          []rollup.Lane      `json:"lanes"`
	Recent         []rollup.EventRow  `json:"recent"`
	Release        releaseState       `json:"release"`
	ReleaseActions releaseActionsView `json:"releaseActions"`
	Activity       *liveActivity      `json:"activity,omitempty"`
}

func (s *Server) releaseActionsOf(a reqAccess, v viewer, bound bool, relState string) releaseActionsView {
	if !bound || !a.Acceptor || relState == "delivered" {
		return releaseActionsView{}
	}
	g, carried, b, err := s.releaseGateFor(context.Background(), a.ID)
	if err != nil {
		return releaseActionsView{}
	}
	signoffs, err := release.LedgerOf(s.Home, b.Product.Name).SignOffs()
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
	jb := s.cloudJob(a.ID)
	runJb := s.cloudJob(runJob(a.ID))
	rel := s.releaseStateOf(a.ID, events)
	needsName := c.ProductDir == ""
	if needsName && s.Cloud != nil && c.Repository != "" {
		if _, found, _ := s.Home.FindProductByRepo(c.Repository); found {
			needsName = false
		}
	}
	page := conversationPage{
		pageBase:       s.baseOf(a, r),
		jobView:        jobView{Busy: s.actionBusy(a.ID), Failed: jb.failed},
		controlView:    s.controlOf(a.ID),
		Messages:       []message{},
		Pending:        c.Pending,
		Gate:           gateView{Open: c.Gate.Open, Reason: c.Gate.Reason},
		CanDecide:      c.CanDecide,
		HasSuggestions: c.HasSuggestions,
		Confirmed:      c.Confirmed,
		NeedsName:      needsName,
		Bound:          bound,
		Building:       s.buildBusy(a.ID),
		BuildFailed:    runJb.failed,
		Preview:        s.previewOf(a),
		Lanes:          []rollup.Lane{},
		Recent:         []rollup.EventRow{},
		Release:        rel,
		ReleaseActions: s.releaseActionsOf(a, v, bound, rel.State),
		Activity:       s.liveActivityOf(a.ID),
	}
	if prog, perr := rollup.ProgressOf(s.Home, a.ID); perr == nil {
		page.Lanes = nonNil(prog.Lanes)
		page.Recent = nonNil(prog.Recent)
	}
	if c.PlainPath != "" && !c.Gate.Open && c.Confirmed == "" {
		plain, err := os.ReadFile(c.PlainPath)
		if err != nil {
			s.fail(w, err)
			return
		}
		text := string(plain)
		page.Plain = &text
	}
	if c.PlainPath != "" && c.Confirmed != "" {
		if plain, err := os.ReadFile(c.PlainPath); err == nil {
			text := string(plain)
			page.ConfirmedPlain = &text
		}
	}
	if detailed(r) && c.PlainPath != "" {
		draft := filepath.Dir(c.PlainPath)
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
	for _, m := range c.Messages {
		writer, ts := "The factory", int64(0)
		if m.From == "person" {
			writer, ts = cmp.Or(writers[m.Turn], "The person"), sent[m.Turn]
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
		page.Messages = append(page.Messages, message{From: m.From, Text: m.Text, Turn: m.Turn, Writer: writer, TS: ts, Images: imgs})
	}
	writeJSON(w, http.StatusOK, page)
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
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", validated.MIMEType)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(validated.Data))
}
