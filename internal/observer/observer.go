package observer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const Every = 10 * time.Second

type Setting struct {
	On            bool     `json:"on"`
	By            string   `json:"by"`
	Since         string   `json:"since"`
	Projects      []string `json:"projects,omitempty"`
	Conversations []string `json:"conversations,omitempty"`
}

func normalizeTargetList(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	return out
}

func NormalizeTargets(projects, conversations []string) ([]string, []string) {
	return normalizeTargetList(projects), normalizeTargetList(conversations)
}

func (s Setting) HasTargets() bool {
	return len(s.Projects) > 0 || len(s.Conversations) > 0
}

func (s Setting) WatchesProject(project string) bool {
	return s.On && project != "" && slices.Contains(s.Projects, project)
}

func (s Setting) WatchesConversation(req string) bool {
	return s.On && req != "" && slices.Contains(s.Conversations, req)
}

func (s Setting) Watches(project, req string) bool {
	return s.WatchesConversation(req) || s.WatchesProject(project)
}

// The observer's state lives in the database: its setting and the item it is deciding are documents, its log is
// a plain log stream.
const (
	SettingKind  = "observer-setting"
	InflightKind = "observer-inflight"
	LogStream    = "observer"
)

func ReadSetting(h record.Home) (Setting, error) {
	doc, err := h.DB.GetDoc(context.Background(), SettingKind, "")
	if errors.Is(err, db.ErrNotFound) {
		return Setting{}, nil
	}
	if err != nil {
		return Setting{}, err
	}
	var s Setting
	if err := doc.Decode(&s); err != nil {
		return Setting{}, fmt.Errorf("the observer setting is unreadable: %w", err)
	}
	s.Projects, s.Conversations = NormalizeTargets(s.Projects, s.Conversations)
	return s, nil
}

func WriteSetting(h record.Home, s Setting) error {
	s.Projects, s.Conversations = NormalizeTargets(s.Projects, s.Conversations)
	_, err := h.DB.PutDoc(context.Background(), SettingKind, "", s, db.Any)
	return err
}

type Result string

const (
	Done    Result = "done"
	Failed  Result = "failed"
	Skipped Result = "skipped"
)

// UnmarshalJSON reads a log line written before the project rename, whose key was `product`. The log is
// append-only and is not rewritten.
func (e *Entry) UnmarshalJSON(data []byte) error {
	type plain Entry
	legacy := struct {
		*plain
		Product string `json:"product"`
	}{plain: (*plain)(e)}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	if e.Project == "" {
		e.Project = legacy.Product
	}
	return nil
}

type Entry struct {
	At        string   `json:"at"`
	Request   string   `json:"request"`
	Project   string   `json:"project,omitempty"`
	Kind      Kind     `json:"kind"`
	Item      string   `json:"item"`
	Options   []string `json:"options"`
	Chosen    Action   `json:"chosen"`
	Text      string   `json:"text"`
	Reason    string   `json:"reason"`
	Evidence  []string `json:"evidence"`
	Result    Result   `json:"result"`
	Error     string   `json:"error"`
	By        string   `json:"by"`
	For       string   `json:"for"`
	EnabledBy string   `json:"enabled_by"`
}

func (e Entry) key() string { return key(e.Kind, e.Request, e.Item) }

func ReadLog(h record.Home) ([]Entry, error) {
	lines, err := h.DB.ReadLog(context.Background(), LogStream, 0, 0)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, l := range lines {
		var e Entry
		if err := json.Unmarshal(l.Line, &e); err != nil {
			return nil, fmt.Errorf("the observer log line %d is unreadable: %w", l.ID, err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}

type Choice struct {
	Action   Action   `json:"action"`
	Text     string   `json:"text"`
	Options  []string `json:"options"`
	Reason   string   `json:"reason"`
	Evidence []string `json:"evidence"`
}

func Check(it Item, c Choice) string {
	spec, known := kinds[it.Kind]
	if !known {
		return fmt.Sprintf("%q is not an item kind", it.Kind)
	}
	if !slices.Contains(spec.actions, c.Action) {
		return fmt.Sprintf("action %q is not one of %s for a %s item", c.Action, joinActions(spec.actions), it.Kind)
	}
	text := strings.TrimSpace(c.Text)
	switch rule := actions[c.Action].text; {
	case rule == needsText && text == "":
		return fmt.Sprintf("action %s needs text", c.Action)
	case rule == noText && text != "":
		return fmt.Sprintf("action %s takes no text; leave text empty", c.Action)
	case c.Action == ActConfirm && it.NeedsName && text == "":
		return "the request has no project yet: give the project name as text"
	case c.Action == ActConfirm && !it.NeedsName && text != "":
		return "the request already has a project: leave text empty"
	}
	if len(c.Options) < 2 {
		return "options lists every option you considered, at least two"
	}
	if strings.TrimSpace(c.Reason) == "" {
		return "reason says why you chose this option"
	}
	if len(c.Evidence) == 0 {
		return "evidence lists the files you read for this decision"
	}
	for _, p := range c.Evidence {
		if _, err := os.Stat(p); err != nil {
			return fmt.Sprintf("evidence %q is not a file you can read: give full paths", p)
		}
	}
	return ""
}

func joinActions(as []Action) string {
	names := make([]string, len(as))
	for i, a := range as {
		names[i] = string(a)
	}
	return strings.Join(names, ", ")
}

type Decider func(Item) (Choice, error)

type State string

const (
	Off      State = "off"
	Watching State = "watching"
	Deciding State = "deciding"
)

type Current struct {
	Request string `json:"request"`
	Project string `json:"project,omitempty"`
	Kind    Kind   `json:"kind"`
	Item    string `json:"item"`
}

type Loop struct {
	Home   record.Home
	Act    func(by string, operator bool) (Actor, error)
	Decide Decider
	Log    io.Writer
	Stop   <-chan struct{}
	OnTick func()

	mu       sync.Mutex
	current  *Current
	ticking  bool
	draining bool
}

func (l *Loop) Status() (State, *Current) {
	l.mu.Lock()
	cur := l.current
	l.mu.Unlock()
	if cur != nil {
		c := *cur
		return Deciding, &c
	}
	s, err := ReadSetting(l.Home)
	if err != nil || !s.On || !s.HasTargets() {
		return Off, nil
	}
	return Watching, nil
}

func (l *Loop) Active() bool {
	l.mu.Lock()
	active := l.ticking || l.current != nil
	l.mu.Unlock()
	return active
}

func (l *Loop) TryDrain() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ticking || l.current != nil {
		return false
	}
	l.draining = true
	return true
}

func (l *Loop) CancelDrain() {
	l.mu.Lock()
	l.draining = false
	l.mu.Unlock()
}

func (l *Loop) Run(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := l.Tick(); err != nil {
			fmt.Fprintf(l.logOut(), "t12 ui: observer: %v\n", err)
		}
		if l.OnTick != nil {
			l.OnTick()
		}
		select {
		case <-l.Stop:
			return
		case <-t.C:
		}
	}
}

func (l *Loop) Tick() error {
	l.mu.Lock()
	draining := l.draining
	l.mu.Unlock()
	if draining {
		return nil
	}
	s, err := ReadSetting(l.Home)
	if err != nil || !s.On || !s.HasTargets() {
		return err
	}
	l.mu.Lock()
	if l.draining {
		l.mu.Unlock()
		return nil
	}
	l.ticking = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.ticking = false
		l.mu.Unlock()
	}()
	if err := l.recover(); err != nil {
		return err
	}
	op, err := l.Act(s.By, true)
	if err != nil {
		return err
	}
	it, act, ok, err := l.next(op, s)
	if err != nil || !ok {
		return err
	}
	return l.handle(act, it)
}

type inflight struct {
	Item   Item    `json:"item"`
	Choice *Choice `json:"choice"`
}

func (l *Loop) recover() error {
	var f inflight
	doc, err := l.Home.DB.GetDoc(context.Background(), InflightKind, "")
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := doc.Decode(&f); err != nil {
		return fmt.Errorf("the observer's in-flight record is unreadable: %w", err)
	}
	e := entryOf(f.Item, f.Choice)
	e.Result, e.Error = Failed, "the factory stopped before this finished; it is left to a person"
	return l.finish(e)
}

func (l *Loop) actorFor(op Actor, req string) (Actor, error) {
	opener, err := access.Opener(l.Home, req)
	if err != nil {
		return nil, err
	}
	acceptor, person := strings.CutPrefix(opener, "person:")
	if !person || acceptor == op.By() {
		return op, nil
	}
	return l.Act(acceptor, false)
}

func (l *Loop) next(op Actor, s Setting) (Item, Actor, bool, error) {
	if !s.HasTargets() {
		return Item{}, nil, false, nil
	}
	entries, err := ReadLog(l.Home)
	if err != nil {
		return Item{}, nil, false, err
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.key()] = true
	}
	reqs, err := l.Home.Requests()
	if err != nil {
		return Item{}, nil, false, err
	}
	pending, err := approvals.Pending(l.Home)
	if err != nil {
		return Item{}, nil, false, err
	}
	var best Item
	var bestAct Actor
	rank := len(Kinds)
	for _, req := range reqs {
		if !s.WatchesConversation(req) {
			if len(s.Projects) == 0 {
				continue
			}
			prod, _ := access.ProjectOf(l.Home, req)
			if !s.Watches(prod, req) {
				continue
			}
		}
		act, err := l.actorFor(op, req)
		var items []Item
		if err == nil {
			items, err = l.detect(act, req, pending, Kinds[:rank])
		}
		if err != nil {
			fmt.Fprintf(l.logOut(), "t12 ui: observer: request %s: %v\n", req, err)
			continue
		}
		for _, it := range items {
			if !s.Watches(it.Project, it.Request) {
				continue
			}
			if r := slices.Index(Kinds, it.Kind); r < rank && !seen[it.Key()] {
				best, bestAct, rank = it, act, r
			}
		}
	}
	if bestAct == nil {
		return Item{}, nil, false, nil
	}
	best.For, best.EnabledBy = bestAct.By(), op.By()
	return best, bestAct, true, nil
}

func (l *Loop) detect(act Actor, req string, pending []approvals.Approval, wanted []Kind) ([]Item, error) {
	rights, visible := act.Rights(req)
	if !visible {
		return nil, nil
	}
	busy := act.Busy(req)
	var sc *scan
	var out []Item
	for _, k := range wanted {
		spec := kinds[k]
		if !spec.may(rights) || spec.blockedBy(busy) {
			continue
		}
		if sc == nil {
			var err error
			if sc, err = newScan(l.Home, req, act.By(), pending); err != nil {
				return nil, err
			}
		}
		items, err := spec.detect(sc)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

func (l *Loop) still(act Actor, it Item) (bool, error) {
	pending, err := approvals.Pending(l.Home)
	if err != nil {
		return false, err
	}
	items, err := l.detect(act, it.Request, pending, []Kind{it.Kind})
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(items, func(x Item) bool { return x.Key() == it.Key() }), nil
}

func (l *Loop) attachUserProfile(it *Item) {
	acc := access.Open(l.Home.DB)
	candidates := []string{it.For}
	if it.EnabledBy != "" && it.EnabledBy != it.For {
		candidates = append(candidates, it.EnabledBy)
	}
	for _, email := range candidates {
		if strings.TrimSpace(email) == "" {
			continue
		}
		prof, ok, err := acc.ReadProfile(email)
		if err != nil {
			fmt.Fprintf(l.logOut(), "t12 ui: observer: profile for %s unreadable: %v\n", email, err)
			continue
		}
		if !ok || !prof.HasContent() {
			continue
		}
		it.UserProfile = prof.PromptSummary()
		it.UserProfileFor = email
		return
	}
}

func (l *Loop) handle(act Actor, it Item) error {
	l.mu.Lock()
	l.current = &Current{Request: it.Request, Project: it.Project, Kind: it.Kind, Item: it.Source}
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.current = nil
		l.mu.Unlock()
	}()
	l.attachUserProfile(&it)
	if err := l.mark(inflight{Item: it}); err != nil {
		return err
	}
	c, err := l.decide(it)
	if err != nil {
		e := entryOf(it, nil)
		e.Result, e.Error = Failed, err.Error()
		return l.finish(e)
	}
	if l.stopped() {
		return l.clearInflight()
	}
	if err := l.mark(inflight{Item: it, Choice: &c}); err != nil {
		return err
	}
	e := entryOf(it, &c)
	if _, err := l.Home.WriteDecision(record.Decision{Request: it.Request, Lane: it.Lane, Kind: "observer-" + string(it.Kind),
		Question: it.Question, Options: c.Options, Choice: chosen(c), Reason: fmt.Sprintf("%s (acted for %s; switched on by %s)", c.Reason, it.For, it.EnabledBy),
		By: "observer", DecidedForYou: true}); err != nil {
		e.Result, e.Error = Failed, "recording the decision: "+err.Error()
		return l.finish(e)
	}
	e.Result, e.Error = l.carryOut(act, it, c)
	return l.finish(e)
}

func (l *Loop) carryOut(act Actor, it Item, c Choice) (Result, string) {
	do := actions[c.Action].do
	if do == nil {
		return Skipped, ""
	}
	if s, err := ReadSetting(l.Home); err != nil || !s.On || s.By != it.EnabledBy || !s.Watches(it.Project, it.Request) {
		return Skipped, "the Observer was switched off or unscoped before it acted"
	}
	if ok, err := l.still(act, it); err != nil {
		return Failed, err.Error()
	} else if !ok {
		return Skipped, "a person or the factory dealt with it first"
	}
	if err := do(act, it, c); err != nil {
		return Failed, err.Error()
	}
	return Done, ""
}

func (l *Loop) stopped() bool {
	select {
	case <-l.Stop:
		return true
	default:
		return false
	}
}

func chosen(c Choice) string {
	if c.Text == "" {
		return string(c.Action)
	}
	return string(c.Action) + ": " + c.Text
}

func entryOf(it Item, c *Choice) Entry {
	e := Entry{At: time.Now().UTC().Format(time.RFC3339), Request: it.Request, Project: it.Project, Kind: it.Kind, Item: it.Source,
		Options: []string{}, Evidence: []string{}, By: "observer", For: it.For, EnabledBy: it.EnabledBy}
	if c != nil {
		e.Options, e.Chosen, e.Text, e.Reason, e.Evidence = c.Options, c.Action, c.Text, c.Reason, c.Evidence
	}
	return e
}

// decide stages the item's evidence as files, asks the decider, checks the choice and returns it with the evidence
// named as the files are called in the item (not as the scratch copies the decider read).
func (l *Loop) decide(it Item) (Choice, error) {
	staged, err := l.stage(it)
	if err != nil {
		return Choice{}, fmt.Errorf("staging the evidence: %w", err)
	}
	defer staged.remove()
	asked := it
	asked.Root, asked.Evidence = staged.root, staged.paths()
	c, err := l.Decide(asked)
	if err != nil {
		return Choice{}, err
	}
	if problem := Check(asked, c); problem != "" {
		return Choice{}, errors.New("the decision is not valid: " + problem)
	}
	c.Evidence = staged.names(c.Evidence)
	return c, nil
}

func (l *Loop) mark(f inflight) error {
	_, err := l.Home.DB.PutDoc(context.Background(), InflightKind, "", f, db.Any)
	return err
}

func (l *Loop) clearInflight() error {
	return l.Home.DB.DeleteDoc(context.Background(), InflightKind, "")
}

func (l *Loop) finish(e Entry) error {
	if _, err := l.Home.DB.AppendLog(context.Background(), LogStream, e); err != nil {
		return err
	}
	if err := l.clearInflight(); err != nil {
		return err
	}
	if e.Result == Failed {
		fmt.Fprintf(l.logOut(), "t12 ui: observer: %s %s %s: %s\n", e.Kind, e.Request, e.Item, e.Error)
	}
	return nil
}

func (l *Loop) logOut() io.Writer {
	if l.Log == nil {
		return io.Discard
	}
	return l.Log
}
