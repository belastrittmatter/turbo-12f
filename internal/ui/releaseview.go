package ui

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

// pairRe finds the two screen shots a ui-check finding names. A name ends at its image extension: the unpredicted
// finding goes on with a full stop after the second name, which a bare character class would swallow.
var pairRe = regexp.MustCompile(`before (evidence/[A-Za-z0-9._-]+\.(?:png|webp|jpe?g)), after (evidence/[A-Za-z0-9._-]+\.(?:png|webp|jpe?g))`)

// screenRe reads the screen and size every ui-check finding opens with: "home at 375x812 ...".
var screenRe = regexp.MustCompile(`^(\S+) at ([0-9]+)x([0-9]+)\b`)

type Pair struct {
	What      string `json:"what"`
	Before    string `json:"before"`
	After     string `json:"after"`
	Predicted bool   `json:"predicted"`
	Screen    string `json:"screen"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// pairOf reads a ui-check finding that names a before and an after screen shot.
func pairOf(f record.Finding) (Pair, bool) {
	m := pairRe.FindStringSubmatch(f.Message)
	if m == nil || (f.Rule != "ui-predicted" && f.Rule != "ui-unpredicted") {
		return Pair{}, false
	}
	what, _, _ := strings.Cut(f.Message, ": before evidence/")
	what, _, _ = strings.Cut(what, " changed, as the plan predicted")
	p := Pair{What: what, Before: path.Base(m[1]), After: path.Base(m[2]), Predicted: f.Rule == "ui-predicted", Screen: what}
	if sm := screenRe.FindStringSubmatch(what); sm != nil {
		p.Screen = sm[1]
		p.Width, _ = strconv.Atoi(sm[2])
		p.Height, _ = strconv.Atoi(sm[3])
	}
	return p, true
}

// pairs are the before and after pictures of the conversation's UI checks; they come from the role reports, so they are
// kept as a stored value while the log has not moved (see rollup.Stamped).
func (s *Server) pairs(req string) ([]Pair, error) {
	if !s.summaryOn() {
		return s.pairsOf(req)
	}
	return rollup.Stamped(s.Home, "pairs", req, s.summaryBuild(), "", func() ([]Pair, error) { return s.pairsOf(req) })
}

func (s *Server) pairsOf(req string) ([]Pair, error) {
	reports, err := s.Home.Reports(req)
	if err != nil {
		return nil, err
	}
	seen := map[string]int{}
	var out []Pair
	for _, r := range reports {
		if r.Role != "ui-check" {
			continue
		}
		for _, f := range r.Findings {
			p, ok := pairOf(f)
			if !ok {
				continue
			}
			what := p.What
			if i, ok := seen[what]; ok {
				out[i] = p
				continue
			}
			seen[what] = len(out)
			out = append(out, p)
		}
	}
	return out, nil
}

type gateRequest struct {
	Request  string `json:"request"`
	Standing string `json:"standing"`
}

type gateCheck struct {
	Name    string `json:"name"`
	Verdict string `json:"verdict"`
}

type gateInfo struct {
	Green      bool          `json:"green"`
	Tree       string        `json:"tree"`
	Reasons    []string      `json:"reasons"`
	Requests   []gateRequest `json:"requests"`
	Checks     []gateCheck   `json:"checks"`
	Production string        `json:"production"`
}

type releasePage struct {
	pageBase
	jobView
	Delivered  string              `json:"delivered"`
	NotYet     string              `json:"notYet"`
	GateInfo   *gateInfo           `json:"gateInfo"`
	NeedsOK    []rollup.Task       `json:"needsOk"`
	Pairs      []Pair              `json:"pairs"`
	Review     *rollup.ReviewBrief `json:"review,omitempty"`
	Standing   string              `json:"standing"`
	InRelease  bool                `json:"inRelease"`
	CanSignOff bool                `json:"canSignOff"`
	CanHold    bool                `json:"canHold"`
	CanRelease bool                `json:"canRelease"`
}

func (s *Server) releasePage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	jb := s.cloudJob(a.ID)
	page := releasePage{pageBase: s.baseOf(a, r), jobView: jobView{Busy: s.actionBusy(a.ID), Failed: jb.failed}, NeedsOK: []rollup.Task{}, Pairs: []Pair{}}
	if brief, err := rollup.BriefOf(s.Home, a.ID); err == nil {
		page.Review = &brief
	}
	events, err := s.Home.Events(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, e := range events {
		if e.Type == record.EvDelivered {
			by, _ := e.Detail["by"].(string)
			promo, _ := e.Detail["promotion"].(string)
			at := time.UnixMicro(int64(e.TS * 1e6)).Local().Format("2 Jan 2006")
			page.Delivered = fmt.Sprintf("Released by %s on %s (production: %s).", by, at, promo)
		}
	}
	g, carried, b, err := s.releaseGateFor(r.Context(), a.ID)
	if err != nil {
		page.NotYet = err.Error()
		writeJSON(w, http.StatusOK, page)
		return
	}
	ledger := release.LedgerOf(s.Home, b.Project.Name)
	checks, has, err := ledger.LoadChecks(g.Tree)
	if err != nil {
		s.fail(w, err)
		return
	}
	signoffs, err := ledger.SignOffs()
	if err != nil {
		s.fail(w, err)
		return
	}
	inRelease := slices.ContainsFunc(carried, func(c release.Carried) bool { return c.Request == a.ID })
	standing := g.States[a.ID]
	signedOff := strings.HasPrefix(standing, "signed off")
	lastSigner := len(signoffs) > 0 && signoffs[len(signoffs)-1].By == v.User.Email
	tasks, err := rollup.Tasks(s.Home, a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	var needsOK []rollup.Task
	for _, t := range tasks {
		if t.State == rollup.StateYourOK {
			needsOK = append(needsOK, t)
		}
	}
	pairs, err := s.pairs(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	page.GateInfo = &gateInfo{Green: g.Green, Tree: g.Tree, Reasons: nonNil(g.Reasons), Requests: []gateRequest{}, Checks: []gateCheck{}, Production: s.productionNote(v)}
	for _, id := range slices.Sorted(maps.Keys(g.States)) {
		page.GateInfo.Requests = append(page.GateInfo.Requests, gateRequest{Request: id, Standing: g.States[id]})
	}
	if has {
		for _, c := range checks.Checks {
			page.GateInfo.Checks = append(page.GateInfo.Checks, gateCheck{Name: c.Name, Verdict: c.Verdict})
		}
	}
	page.InRelease, page.Standing = inRelease, standing
	page.CanSignOff = a.Acceptor && inRelease && !signedOff
	page.CanHold = a.Acceptor && inRelease && standing != "held back"
	page.CanRelease = a.Acceptor && g.Green && signedOff && lastSigner
	page.NeedsOK = nonNil(needsOK)
	if pairs != nil {
		page.Pairs = pairs
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) releaseAction(verb string) handler {
	return func(w http.ResponseWriter, r *http.Request, v viewer) {
		s.writeActionResult(w, s.releaseRequest(v, r.PathValue("id"), verb, r.PostFormValue("why")))
	}
}

func (s *Server) approveLane(w http.ResponseWriter, r *http.Request, v viewer) {
	s.writeActionResult(w, s.approveRequestLane(v, r.PathValue("id"), r.PostFormValue("lane"), r.PostFormValue("sendBack"), false))
}

var evidenceRe = regexp.MustCompile(`^[A-Za-z0-9._-]+\.(png|webp|jpe?g)$`)

func (s *Server) evidence(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !evidenceRe.MatchString(name) {
		notFound(w)
		return
	}
	// A screenshot is fetched again on every visit to sign-off, and its bytes come out of the database (as hex, twice
	// their size). Its sha256 is its ETag: the browser keeps it, and asking again costs one small query.
	scope, file := record.RequestScope(a.ID), "evidence/"+name
	sum, err := s.Home.FileSum(scope, file)
	if err != nil {
		notFound(w)
		return
	}
	etag := `"` + sum + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, max-age=86400")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	data, err := s.Home.ReadFile(scope, file)
	if err != nil {
		notFound(w)
		return
	}
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

type InboxItem struct {
	Request string `json:"request"`
	Title   string `json:"title"`
	What    string `json:"what"`
	Kind    string `json:"kind"`
	Lane    string `json:"lane"`
}

const (
	inboxPart    = "part"
	inboxSignOff = "signoff"
)

type gateEntry struct {
	gate    release.GateResult
	carried []release.Carried
	err     error
}

type inboxInput struct {
	row       requestRow
	opener    string
	tasks     []rollup.Task
	boundRepo string
	delivered bool
	// active says whether somebody is acting on the conversation (a job runs, or a person paused or stopped one): it
	// does not pause then. It is asked only of a conversation that waits and whose last event is old.
	active func() bool
}

// gateInputs say which gates a page may keep: the stamps its gates are valid for (see gateCache). The zero value keeps none.
type gateInputs struct {
	ledger, convs string
	list          []uistate.Conversation
	saved         map[string]json.RawMessage
}

// prefillGates computes, side by side, the release gate of every project the inbox will ask about, so the requests
// are not made one after the other; a gate whose stamp has not changed is not computed at all.
func (s *Server) prefillGates(st access.State, v viewer, items []inboxInput, gates map[string]gateEntry, gi gateInputs) {
	type job struct{ key, req, stamp string }
	var jobs []job
	seen := map[string]bool{}
	for _, in := range items {
		if in.delivered || !canAcceptConversation(st, v.User, in.row.Project, in.opener) ||
			!slices.ContainsFunc(in.tasks, func(t rollup.Task) bool { return t.State == rollup.StateOnTest }) {
			continue
		}
		key := cmp.Or(in.boundRepo, "req:"+in.row.ID)
		if seen[key] {
			continue
		}
		seen[key] = true
		stamp := s.gateStamp(gi.ledger, gi.convs, in.boundRepo)
		if stamp != "" {
			if e, ok := s.gates.get(key, stamp); ok {
				gates[key] = e
				continue
			}
			if e, ok := s.savedGate(gi.saved, key, stamp); ok {
				s.gates.put(key, stamp, e)
				gates[key] = e
				continue
			}
		}
		jobs = append(jobs, job{key, in.row.ID, stamp})
	}
	if len(jobs) > 0 && len(gi.list) > 0 {
		// A gate reads every conversation's log; the one stored under this stamp must not be built from less.
		ids, atLeast := make([]string, len(gi.list)), make(map[string]int64, len(gi.list))
		for i, c := range gi.list {
			ids[i], atLeast[c.ID] = c.ID, c.Stamp.Seq
		}
		_ = s.Home.PrimeEvents(ids, atLeast)
	}
	results := make([]gateEntry, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Go(func() {
			g, carried, _, err := s.releaseGateFor(context.Background(), j.req)
			results[i] = gateEntry{gate: g, carried: carried, err: err}
		})
	}
	wg.Wait()
	for i, j := range jobs {
		gates[j.key] = results[i]
		if j.stamp != "" && results[i].err == nil {
			s.gates.put(j.key, j.stamp, results[i])
			s.saveGate(j.key, j.stamp, results[i])
		}
	}
}

func (s *Server) inboxFromEntries(st access.State, v viewer, items []inboxInput, gi gateInputs) []InboxItem {
	out, _ := s.inboxSplit(st, v, items, gi)
	return out
}

// inboxSplit is the inbox of items without the conversations that are paused (see rollup.WaitPaused), which it lists
// apart: they wait on the person as before, but nobody is told.
func (s *Server) inboxSplit(st access.State, v viewer, items []inboxInput, gi gateInputs) (out []InboxItem, paused map[string]bool) {
	gates := map[string]gateEntry{}
	s.prefillGates(st, v, items, gates, gi)
	paused = map[string]bool{}
	for _, in := range items {
		more, err := s.inboxFor(st, v, in.row, in.opener, in.tasks, in.boundRepo, in.delivered, gates)
		if err != nil {
			fmt.Fprintf(s.Log, "t12 ui: inbox of %s, request %s: %v\n", v.User.Email, in.row.ID, err)
			continue
		}
		if len(more) > 0 && s.staleLine(in.row.Project, in.row.Updated) != "" && (in.active == nil || !in.active()) {
			paused[in.row.ID] = true
			continue
		}
		out = append(out, more...)
	}
	return out, paused
}

func canAcceptConversation(st access.State, u access.User, project, opener string) bool {
	if project != "" {
		level, granted := st.Level(u, project)
		return u.Operator || (granted && level == access.Editor) || (granted && level == access.Client && opener == "person:"+u.Email)
	}
	return opener == "person:"+u.Email || (u.Operator && !strings.HasPrefix(opener, "person:"))
}

func (s *Server) inboxOf(st access.State, v viewer, row requestRow, gates map[string]gateEntry) ([]InboxItem, error) {
	opener, err := access.Opener(s.Home, row.ID)
	if err != nil {
		return nil, err
	}
	if !canAcceptConversation(st, v.User, row.Project, opener) {
		return nil, nil
	}
	tasks, err := rollup.Tasks(s.Home, row.ID)
	if err != nil {
		return nil, err
	}
	events, err := s.Home.Events(row.ID)
	if err != nil {
		return nil, err
	}
	var boundRepo string
	delivered := false
	for _, e := range events {
		switch e.Type {
		case record.EvProjectBound:
			boundRepo, _ = e.Detail["repo"].(string)
		case record.EvDelivered:
			delivered = true
		}
	}
	items, err := s.inboxFor(st, v, row, opener, tasks, boundRepo, delivered, gates)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	// A conversation nobody answered for longer than its limit is paused: it is not in anyone's inbox, nor mailed.
	if line := s.staleLine(row.Project, row.Updated); line != "" && !s.controlOf(row.ID).halted() {
		return nil, nil
	}
	return items, nil
}

func (s *Server) inboxFor(st access.State, v viewer, row requestRow, opener string, tasks []rollup.Task, boundRepo string, delivered bool, gates map[string]gateEntry) ([]InboxItem, error) {
	if !canAcceptConversation(st, v.User, row.Project, opener) {
		return nil, nil
	}
	var out []InboxItem
	for _, t := range tasks {
		if t.State == rollup.StateYourOK {
			out = append(out, InboxItem{Request: row.ID, Title: row.Title, What: "\u201c" + t.Title + "\u201d waits for your OK", Kind: inboxPart, Lane: t.Lane})
		}
	}
	if delivered || !slices.ContainsFunc(tasks, func(t rollup.Task) bool { return t.State == rollup.StateOnTest }) {
		return out, nil
	}
	key := cmp.Or(boundRepo, "req:"+row.ID)
	ge, ok := gates[key]
	if !ok {
		g, carried, _, err := s.releaseGateFor(context.Background(), row.ID)
		ge = gateEntry{gate: g, carried: carried, err: err}
		gates[key] = ge
	}
	if ge.err != nil {
		return nil, ge.err
	}
	if signOffPending(ge, row.ID) {
		out = append(out, InboxItem{Request: row.ID, Title: row.Title, What: "It is on the test site: try it, then sign off", Kind: inboxSignOff})
	}
	return out, nil
}

// signOffPending is whether the release gate holds conversation id for a person's sign-off.
func signOffPending(ge gateEntry, id string) bool {
	return slices.ContainsFunc(ge.carried, func(c release.Carried) bool { return c.Request == id }) &&
		!strings.HasPrefix(ge.gate.States[id], "signed off") && ge.gate.States[id] != "held back"
}
