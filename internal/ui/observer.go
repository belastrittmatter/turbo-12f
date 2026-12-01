package ui

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

type Observer struct {
	Session func(omprpc.Spec) omprpc.Outcome
	Every   time.Duration
	OnTick  func()

	once   sync.Once
	loopMu sync.Mutex
	loop   *observer.Loop
	stop   chan struct{}
	done   sync.WaitGroup
	shut   sync.Once
}

const observerLogShown = 50

// observerLog is the observer's log as this process has read it. The log only grows, so a poll asks the database for
// the lines after the last one it has (usually none) instead of the whole log every few seconds.
type observerLog struct {
	mu      sync.Mutex
	lastID  int64
	entries []observer.Entry
}

func (s *Server) observerEntries() ([]observer.Entry, error) {
	c := s.Home.DB.Memo("observer-log", func() any { return &observerLog{} }).(*observerLog)
	c.mu.Lock()
	defer c.mu.Unlock()
	lines, err := s.Home.DB.ReadLog(s.ctx(), observer.LogStream, c.lastID, 0)
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		var e observer.Entry
		if err := json.Unmarshal(l.Line, &e); err != nil {
			return nil, fmt.Errorf("the observer log line %d is unreadable: %w", l.ID, err)
		}
		c.entries = append(c.entries, e)
		c.lastID = l.ID
	}
	return c.entries[:len(c.entries):len(c.entries)], nil
}

func (s *Server) observerLoop() *observer.Loop {
	s.Observer.loopMu.Lock()
	loop := s.Observer.loop
	s.Observer.loopMu.Unlock()
	return loop
}

func (s *Server) startObserver() {
	if s.Cloud != nil {
		return
	}
	s.Observer.once.Do(func() {
		stop := make(chan struct{})
		loop := &observer.Loop{Home: s.Home, Act: s.observerActor, Decide: s.observerDecide, Log: s.Log, Stop: stop, OnTick: s.Observer.OnTick}
		s.jobs.mu.Lock()
		if s.drain.phase != phaseServing {
			loop.TryDrain()
		}
		s.Observer.loopMu.Lock()
		s.Observer.stop = stop
		s.Observer.loop = loop
		s.Observer.loopMu.Unlock()
		s.jobs.mu.Unlock()
		s.Observer.done.Go(func() { loop.Run(cmp.Or(s.Observer.Every, observer.Every)) })
	})
}

func (s *Server) stopObserver() {
	s.Observer.once.Do(func() {})
	s.Observer.shut.Do(func() {
		if s.Observer.stop != nil {
			close(s.Observer.stop)
		}
	})
	s.Observer.done.Wait()
}

func (s *Server) observerDecide(it observer.Item) (observer.Choice, error) {
	rm, _, err := s.agentSetting()
	if err != nil {
		return observer.Choice{}, err
	}
	if b, berr := release.BoundOf(s.Home, it.Request); berr == nil && b.Repo != "" {
		if cfg, cerr := project.StagingConfig(b.Repo); cerr == nil && cfg.Preferences.Roles.Observer != (project.RoleModel{}) {
			rm = cfg.Preferences.Roles.For("observer")
		}
	}
	o := readonlysession.Options{Harness: rm.Harness, Model: rm.Model, Thinking: rm.Thinking, Session: s.Observer.Session}
	return observer.SessionDecider(s.Home, o)(it)
}

func (s *Server) observerActor(by string, operator bool) (observer.Actor, error) {
	st, err := s.Access.Read()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(st.Users, func(u access.User) bool { return u.Email == by })
	switch {
	case operator && (i < 0 || !st.Users[i].Operator):
		return nil, fmt.Errorf("%s, who switched the Observer on, is no longer an Operator; switch it on again", by)
	case i < 0:
		return nil, fmt.Errorf("%s, who accepts the conversation, is not a user of this factory", by)
	}
	return observerHands{s: s, v: viewer{User: st.Users[i]}}, nil
}

type observerHands struct {
	s *Server
	v viewer
}

func (h observerHands) By() string { return h.v.User.Email }

func (h observerHands) Rights(req string) (observer.Rights, bool) {
	a, err := h.s.accessTo(req, h.v)
	if err != nil {
		if !errors.Is(err, errNoRequest) && h.s.Log != nil {
			fmt.Fprintf(h.s.Log, "t12 ui: %v\n", err)
		}
		return observer.Rights{}, false
	}
	return observer.Rights{Editor: a.Editor, Acceptor: a.Acceptor, Run: a.Run}, true
}

func (h observerHands) Busy(req string) observer.Busy {
	return observer.Busy{Action: h.s.actionBusy(req), Build: h.s.buildBusy(req)}
}

func (h observerHands) Answer(req, text string) error {
	return h.finished(req, h.s.answerRequest(h.v, req, text, false, true))
}

func (h observerHands) DecideForMe(req string) error {
	return h.finished(req, h.s.answerRequest(h.v, req, "", true, true))
}

func (h observerHands) Confirm(req, name string) error {
	return h.finished(req, h.s.confirmRequest(h.v, req, name, false))
}

func (h observerHands) finished(req string, err error) error {
	if err != nil {
		return err
	}
	if failed := h.s.waitJob(req); failed != "" {
		return errors.New(failed)
	}
	return nil
}

func (h observerHands) Approve(req, lane, sendBack string) error {
	if err := h.s.approveRequestLane(h.v, req, lane, sendBack, true); err != nil {
		return err
	}
	if failed := h.s.waitJob(req); failed != "" {
		return errors.New(failed)
	}
	if h.s.buildBusy(req) {
		return nil
	}
	return h.s.buildRequest(h.v, req, "", true)
}

func (h observerHands) Retry(req, hint string) error {
	return h.s.buildRequest(h.v, req, hint, true)
}

func (h observerHands) Build(req string) error {
	return h.s.buildRequest(h.v, req, "", true)
}

func (h observerHands) SignOff(req string) error {
	return h.s.releaseRequest(h.v, req, "signoff", "")
}

func (h observerHands) Hold(req, why string) error {
	return h.s.releaseRequest(h.v, req, "hold", why)
}

func (h observerHands) Release(req string) error {
	return h.s.releaseRequest(h.v, req, "merge", "")
}

func (h observerHands) Command(id string, allow bool, reason string) error {
	a, err := approvals.Get(h.s.Home, id)
	if err != nil {
		return err
	}
	if right, err := h.s.approvalRight(a.Request, h.v); err != nil {
		return err
	} else if right != approvalDecidable {
		return fmt.Errorf("%s may not decide this command", h.By())
	}
	verdict := approvals.Deny
	if allow {
		verdict = approvals.Allow
	}
	return approvals.Decide(h.s.Home, id, approvals.Decision{Decision: verdict, By: "observer", Reason: reason, Observer: true})
}

func (s *Server) waitJob(id string) string {
	s.jobs.mu.Lock()
	jb := s.jobs.byID[id]
	s.jobs.mu.Unlock()
	if jb == nil {
		return ""
	}
	select {
	case <-jb.ended:
		return s.jobs.get(id).failed
	case <-s.Observer.stop:
		return "the factory stopped before the job ended"
	}
}

type observerConversationOption struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project string `json:"project,omitempty"`
	State   string `json:"state"`
	Done    bool   `json:"done"`
}

type observerView struct {
	On                     bool                         `json:"on"`
	By                     string                       `json:"by"`
	Since                  string                       `json:"since"`
	Status                 observer.State               `json:"status"`
	Projects               []string                     `json:"projects"`
	Conversations          []string                     `json:"conversations"`
	AvailableProjects      []string                     `json:"availableProjects"`
	AvailableConversations []observerConversationOption `json:"availableConversations"`
	Current                *observer.Current            `json:"current"`
	Log                    []observer.Entry             `json:"log"`
	ProfileReady           bool                         `json:"profileReady"`
}

func filterAllowedTargets(targets []string, allowed func(string) bool) []string {
	out := []string{}
	for _, target := range targets {
		if allowed(target) {
			out = append(out, target)
		}
	}
	return out
}

func (s *Server) observerPage(w http.ResponseWriter, r *http.Request, v viewer) {
	// What the page starts from is read side by side; what depends on it follows.
	var (
		set       observer.Setting
		entries   []observer.Entry
		st        access.State
		convs     []uistate.Conversation
		connected []record.ConnectedProject
		ready     bool
		errs      [5]error
		wg        sync.WaitGroup
	)
	wg.Go(func() { set, errs[0] = observer.ReadSetting(s.Home) })
	wg.Go(func() { entries, errs[1] = s.observerEntries() })
	wg.Go(func() { st, errs[2] = s.Access.Read() })
	wg.Go(func() { convs, errs[3] = s.state().Conversations(s.ctx()) })
	wg.Go(func() { connected, errs[4] = s.Home.ConnectedProjects() })
	wg.Go(func() { _, ready, _ = s.readProfile("observer profile", v.User.Email) })
	wg.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		s.fail(w, err)
		return
	}
	homeEnts, err := s.entriesOf(convs)
	if err != nil {
		s.fail(w, err)
		return
	}
	inv := s.buildProjectInventory(homeEnts, connected)
	projectsMap := inv.active
	// Who may see which conversation is what the home page decides from the same summaries.
	visible := make(map[string]string, len(convs))
	listed := make(map[string]bool, len(homeEnts))
	for _, e := range homeEnts {
		listed[e.id] = true
		if st.CanSee(v.User, inv.entryProject[e.id], e.opener) {
			visible[e.id] = inv.entryProject[e.id]
		}
	}
	if v.User.Operator {
		for _, c := range convs {
			if !listed[c.ID] {
				visible[c.ID] = ""
			}
		}
	}
	seenProjects, _ := visibleProjects(st, v.User, projectsMap)
	seenSet := make(map[string]struct{}, len(seenProjects))
	for _, p := range seenProjects {
		seenSet[p] = struct{}{}
	}
	entryByID := map[string]*homeReqEntry{}
	for _, e := range homeEnts {
		entryByID[e.id] = e
	}
	availConvs := make([]observerConversationOption, 0, len(visible))
	for id, prod := range visible {
		opt := observerConversationOption{
			ID:      id,
			Title:   id,
			Project: prod,
		}
		if e := entryByID[id]; e != nil {
			if e.title != "" {
				opt.Title = e.title
			}
			opt.State = e.state
			opt.Done = strings.HasPrefix(e.state, "done")
		}
		availConvs = append(availConvs, opt)
	}
	slices.SortFunc(availConvs, func(a, b observerConversationOption) int {
		return strings.Compare(b.ID, a.ID)
	})
	effectiveOn := set.On && set.HasTargets()
	activeProjects := []string{}
	activeConversations := []string{}
	if effectiveOn {
		activeProjects = filterAllowedTargets(set.Projects, func(p string) bool {
			_, ok := seenSet[p]
			return ok
		})
		activeConversations = filterAllowedTargets(set.Conversations, func(id string) bool {
			_, ok := visible[id]
			return ok
		})
	}
	projectFilter := strings.TrimSpace(r.URL.Query().Get("project"))
	profileReady := ready
	page := observerView{
		On:                     effectiveOn,
		By:                     set.By,
		Since:                  set.Since,
		Status:                 observer.Off,
		Projects:               activeProjects,
		Conversations:          activeConversations,
		AvailableProjects:      seenProjects,
		AvailableConversations: availConvs,
		Log:                    []observer.Entry{},
		ProfileReady:           profileReady,
	}
	if loop := s.observerLoop(); loop != nil {
		page.Status, page.Current = loop.Status()
	}
	if page.Status == observer.Watching && !effectiveOn {
		page.Status = observer.Off
	}
	if page.Current != nil {
		prod, ok := visible[page.Current.Request]
		if !ok {
			page.Current = nil
		} else {
			if page.Current.Project == "" {
				page.Current.Project = prod
			}
			if projectFilter != "" && page.Current.Project != projectFilter {
				page.Current = nil
				if page.Status == observer.Deciding {
					if effectiveOn {
						page.Status = observer.Watching
					} else {
						page.Status = observer.Off
					}
				}
			}
		}
	}
	for _, e := range slices.Backward(entries) {
		if len(page.Log) == observerLogShown {
			break
		}
		prod, ok := visible[e.Request]
		if !ok {
			continue
		}
		if e.Project == "" {
			e.Project = prod
		}
		if projectFilter != "" && e.Project != projectFilter {
			continue
		}
		page.Log = append(page.Log, e)
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) setObserver(w http.ResponseWriter, r *http.Request, v viewer) {
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read observer form")
		return
	}
	var on bool
	switch r.PostFormValue("on") {
	case "true":
		on = true
	case "false":
	default:
		deny(w, http.StatusBadRequest, "say on=true or on=false")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if !on {
		set := observer.Setting{On: false, By: v.User.Email, Since: now}
		if err := observer.WriteSetting(s.Home, set); err != nil {
			s.fail(w, err)
			return
		}
		okJSON(w, fields{
			"on":            set.On,
			"by":            set.By,
			"since":         set.Since,
			"projects":      []string{},
			"conversations": []string{},
		})
		return
	}
	rawProjects := append(slices.Clone(r.PostForm["projects"]), r.PostForm["project"]...)
	rawConversations := append(slices.Clone(r.PostForm["conversations"]), r.PostForm["conversation"]...)
	projects, conversations := observer.NormalizeTargets(rawProjects, rawConversations)
	if len(projects) == 0 && len(conversations) == 0 {
		deny(w, http.StatusBadRequest, "choose at least one project or conversation to observe")
		return
	}
	knownProjects, err := s.projects()
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, p := range projects {
		if _, ok := knownProjects[p]; !ok {
			deny(w, http.StatusBadRequest, fmt.Sprintf("unknown project %q", p))
			return
		}
	}
	reqs, err := s.Home.Requests()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.fail(w, err)
		return
	}
	knownReqs := make(map[string]struct{}, len(reqs))
	for _, id := range reqs {
		knownReqs[id] = struct{}{}
	}
	for _, id := range conversations {
		if _, ok := knownReqs[id]; !ok {
			deny(w, http.StatusBadRequest, fmt.Sprintf("unknown conversation %q", id))
			return
		}
	}
	set := observer.Setting{
		On:            true,
		By:            v.User.Email,
		Since:         now,
		Projects:      projects,
		Conversations: conversations,
	}
	if err := observer.WriteSetting(s.Home, set); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w, fields{
		"on":            set.On,
		"by":            set.By,
		"since":         set.Since,
		"projects":      nonNil(set.Projects),
		"conversations": nonNil(set.Conversations),
	})
}
