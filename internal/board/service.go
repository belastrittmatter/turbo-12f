package board

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
)

// Service is the board. It holds no state of its own: every call reads and writes Postgres, so any process (the
// Vercel function, the cloud worker) can serve it.
type Service struct {
	Store *Store
	// GitHub is nil when the process has no GitHub access; the board then works locally and says so.
	GitHub GitHub
	// Factory is nil until the UI wires it; automations that need it are then skipped with a warning.
	Factory Factory
	// MinSyncInterval stops a burst of sync requests from becoming a burst of GitHub calls.
	MinSyncInterval time.Duration
	// MaxPages bounds one sync's pull; the watermark carries the rest to the next sync.
	MaxPages int
	Now      func() time.Time
	NewID    func() string
}

// NewService builds the board over the database client.
func NewService(c *db.Client, gh GitHub) *Service {
	return &Service{Store: NewStore(c), GitHub: gh, MinSyncInterval: 15 * time.Second, MaxPages: 5}
}

// With returns a copy of the service that steers the factory through f.
func (s *Service) With(f Factory) *Service {
	c := *s
	c.Factory = f
	return &c
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC().Truncate(time.Microsecond)
	}
	return time.Now().UTC().Truncate(time.Microsecond)
}

func (s *Service) newID() string {
	if s.NewID != nil {
		return s.NewID()
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "bi_" + hex.EncodeToString(b[:])
}

func (s *Service) audit(ctx context.Context, p Project, a Audit) {
	if a.At.IsZero() {
		a.At = s.now()
	}
	_ = s.Store.Record(ctx, p.Name, a)
}

func (s *Service) ghOn(p Project) bool {
	return s.GitHub != nil && strings.TrimSpace(p.Repository) != ""
}

// Outcome is what a change did: the card as it is now, what else happened because of it, and what went wrong
// on the way without undoing the change itself.
type Outcome struct {
	Issue    Issue
	Notes    []string
	Warnings []string
}

// View is the whole board.
type View struct {
	Cards       map[Column][]Issue
	Automations []AutomationState
	Sync        SyncState
	Labels      []string
}

// Board reads every card, the automations and the sync state.
func (s *Service) Board(ctx context.Context, p Project) (View, error) {
	issues, err := s.Store.List(ctx, p.Name)
	if err != nil {
		return View{}, err
	}
	autos, err := s.Automations(ctx, p)
	if err != nil {
		return View{}, err
	}
	st, err := s.Store.Sync(ctx, p.Name)
	if err != nil {
		return View{}, err
	}
	v := View{Cards: map[Column][]Issue{}, Automations: autos, Sync: st, Labels: []string{}}
	seen := map[string]bool{}
	for _, c := range Columns {
		v.Cards[c] = []Issue{}
	}
	for _, i := range issues {
		v.Cards[i.Column] = append(v.Cards[i.Column], i)
		for _, l := range i.Labels {
			if !seen[l] {
				seen[l] = true
				v.Labels = append(v.Labels, l)
			}
		}
	}
	slices.Sort(v.Labels)
	return v, nil
}

// Issue reads one card.
func (s *Service) Issue(ctx context.Context, p Project, id string) (Issue, error) {
	return s.Store.Get(ctx, p.Name, id)
}

// Kinds of ticket a person files. The kind becomes the card's first label, so it is also the issue's label on GitHub.
const (
	KindFeedback = "feedback"
	KindBug      = "bug"
	KindFeature  = "feature"
)

// Kinds lists the kinds of ticket, in the order a form offers them.
var Kinds = []string{KindFeedback, KindBug, KindFeature}

// CreateInput is a new card. Kind is one of Kinds, or empty for a card with no kind; Images are screenshots kept
// with the card and handed to the factory when it starts work on it.
type CreateInput struct {
	Title    string
	Body     string
	Kind     string
	Labels   []string
	Assignee string
	Images   []imginput.Input
}

const (
	maxTitle  = 256
	maxBody   = 60000
	maxLabels = 20
	maxLabel  = 50
)

func cleanLabels(in []string) ([]string, error) {
	out := []string{}
	for _, l := range in {
		l = strings.TrimSpace(l)
		if l == "" || slices.Contains(out, l) {
			continue
		}
		if len([]rune(l)) > maxLabel || strings.ContainsAny(l, ",\n\r") {
			return nil, invalid("label %q is too long or contains a comma", l)
		}
		out = append(out, l)
	}
	if len(out) > maxLabels {
		return nil, invalid("a card carries at most %d labels", maxLabels)
	}
	return out, nil
}

func cleanAssignee(a string) (string, error) {
	a = strings.TrimSpace(a)
	if len(a) > 200 || strings.ContainsAny(a, "\n\r") {
		return "", invalid("that assignee is not valid")
	}
	return a, nil
}

// Create adds a card to the end of Backlog, creates its GitHub issue when the project has a repository, and
// lets the planning automation pick it up.
func (s *Service) Create(ctx context.Context, p Project, actor Actor, in CreateInput) (Outcome, error) {
	title := strings.TrimSpace(in.Title)
	switch {
	case title == "":
		return Outcome{}, invalid("give the issue a title")
	case len([]rune(title)) > maxTitle:
		return Outcome{}, invalid("the title is longer than %d characters", maxTitle)
	case len(in.Body) > maxBody:
		return Outcome{}, invalid("the description is too long")
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != "" && !slices.Contains(Kinds, kind) {
		return Outcome{}, invalid("a ticket is feedback, a bug or a feature")
	}
	if err := imginput.ValidateBatchCount(len(in.Images)); err != nil {
		return Outcome{}, invalid("%v", err)
	}
	if kind != "" {
		in.Labels = append([]string{kind}, in.Labels...)
	}
	labels, err := cleanLabels(in.Labels)
	if err != nil {
		return Outcome{}, err
	}
	assignee, err := cleanAssignee(in.Assignee)
	if err != nil {
		return Outcome{}, err
	}
	now := s.now()
	iss, err := s.Store.Insert(ctx, NewIssue{ID: s.newID(), Project: p.Name, Title: title, Body: strings.TrimSpace(in.Body),
		Column: Backlog, Assignee: assignee, Labels: labels, CreatedBy: actor.Email, Now: now})
	if err != nil {
		return Outcome{}, err
	}
	s.audit(ctx, p, Audit{At: now, By: actor.Email, Action: "created", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"title": iss.Title}})
	out := Outcome{Issue: iss}
	if len(in.Images) > 0 {
		if _, err := s.Store.AddImages(ctx, iss.ID, in.Images); err != nil {
			out.Warnings = append(out.Warnings, "The ticket is saved, but its screenshots were not: "+err.Error())
		}
	}
	if err := s.push(ctx, p, &out); err != nil {
		out.Warnings = append(out.Warnings, "The issue is saved on the board, but GitHub did not take it yet: "+err.Error())
	}
	// Planning starts a conversation, which is the factory running: a person who only asks for work leaves it to the team.
	if actor.CanRun && s.enabled(ctx, p, AutoPlan) {
		s.plan(ctx, p, actor, &out)
	}
	return s.refresh(ctx, p, out)
}

func (s *Service) refresh(ctx context.Context, p Project, out Outcome) (Outcome, error) {
	iss, err := s.Store.Get(ctx, p.Name, out.Issue.ID)
	if err != nil {
		return out, err
	}
	out.Issue = iss
	return out, nil
}

func (s *Service) plan(ctx context.Context, p Project, actor Actor, out *Outcome) {
	switch {
	case s.Factory == nil:
		out.Warnings = append(out.Warnings, "Planning needs the factory, which is not connected to the board.")
		return
	case !actor.CanRun:
		out.Warnings = append(out.Warnings, "Only an Editor of the project can have the factory plan a task.")
		return
	}
	note, err := s.startConversation(ctx, p, actor, &out.Issue, "plan")
	if err != nil {
		out.Warnings = append(out.Warnings, "The factory could not start planning: "+err.Error())
		return
	}
	out.Notes = append(out.Notes, note)
	s.noteRun(ctx, p, AutoPlan, fmt.Sprintf("Started planning #%d", out.Issue.Number))
}

func (s *Service) startConversation(ctx context.Context, p Project, actor Actor, iss *Issue, why string) (string, error) {
	id, err := s.Factory.Start(ctx, actor, p, *iss)
	if err != nil {
		return "", err
	}
	if err := s.Store.SetRequest(ctx, iss.ID, id); err != nil {
		return "", err
	}
	iss.RequestID = id
	if iss.Assignee == "" {
		if err := s.Store.SetAssignee(ctx, iss.ID, ImplementAgent); err == nil {
			iss.Assignee = ImplementAgent
		}
	}
	s.audit(ctx, p, Audit{By: actor.Email, Action: "conversation-started", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"request": id, "for": why}})
	return fmt.Sprintf("Started a conversation for #%d.", iss.Number), nil
}

// Move puts a card in a column, before another card of that column ("" = at the end), and runs what the move
// triggers: the Implement agent when the card enters Implement, closing the GitHub issue when it enters Done.
func (s *Service) Move(ctx context.Context, p Project, actor Actor, id string, to Column, before string) (Outcome, error) {
	if _, ok := ParseColumn(string(to)); !ok {
		return Outcome{}, invalid("no column %q", to)
	}
	iss, err := s.Store.Get(ctx, p.Name, id)
	if err != nil {
		return Outcome{}, err
	}
	if before == id {
		before = ""
	}
	cards, err := s.Store.columnCards(ctx, p.Name, to, id)
	if err != nil {
		return Outcome{}, err
	}
	pos, renumber := positionBefore(cards, before)
	if renumber {
		ids := make([]string, len(cards))
		for i, c := range cards {
			ids[i] = c.id
		}
		if err := s.Store.Renumber(ctx, ids); err != nil {
			return Outcome{}, err
		}
		if cards, err = s.Store.columnCards(ctx, p.Name, to, id); err != nil {
			return Outcome{}, err
		}
		pos, _ = positionBefore(cards, before)
	}
	now := s.now()
	closed, wasClosed := to == Done, iss.Column == Done
	quiet := !iss.Dirty() && closed == wasClosed
	if err := s.Store.Place(ctx, id, to, pos, closed, now, quiet); err != nil {
		return Outcome{}, err
	}
	from := iss.Column
	action := "moved"
	if from == to {
		action = "reordered"
	}
	s.audit(ctx, p, Audit{At: now, By: actor.Email, Action: action, Issue: id, Number: iss.Number, Detail: map[string]any{"from": string(from), "to": string(to)}})
	out, err := s.refresh(ctx, p, Outcome{Issue: iss})
	if err != nil {
		return out, err
	}
	if !quiet {
		if err := s.push(ctx, p, &out); err != nil {
			out.Warnings = append(out.Warnings, "The move is saved, but GitHub did not take it yet: "+err.Error())
		}
	}
	if from != to && to == Implement && s.enabled(ctx, p, AutoImplement) {
		s.runImplement(ctx, p, actor, &out)
	}
	return s.refresh(ctx, p, out)
}

func (s *Service) runImplement(ctx context.Context, p Project, actor Actor, out *Outcome) {
	switch {
	case s.Factory == nil:
		out.Warnings = append(out.Warnings, "The Implement agent needs the factory, which is not connected to the board.")
		return
	case !actor.CanRun:
		out.Warnings = append(out.Warnings, "Only an Editor of the project can run the Implement agent; the card moved without starting it.")
		return
	}
	iss := &out.Issue
	if iss.RequestID == "" {
		note, err := s.startConversation(ctx, p, actor, iss, "implement")
		if err != nil {
			out.Warnings = append(out.Warnings, "The Implement agent could not start: "+err.Error())
			return
		}
		out.Notes = append(out.Notes, note)
		s.noteRun(ctx, p, AutoImplement, fmt.Sprintf("Started a conversation for #%d", iss.Number))
		return
	}
	sig, ok, err := s.Factory.Signals(ctx, iss.RequestID)
	switch {
	case err != nil:
		out.Warnings = append(out.Warnings, "Could not read the card's conversation: "+err.Error())
	case !ok:
		out.Warnings = append(out.Warnings, "The conversation of this card no longer exists.")
	case !sig.Confirmed:
		out.Notes = append(out.Notes, "The conversation is waiting for you to confirm the spec before the Implement agent can build.")
	case sig.Running:
		out.Notes = append(out.Notes, "The factory is already working on this card.")
	default:
		if err := s.Factory.Steer(ctx, actor, iss.RequestID, "Implement this card: "+iss.Title); err != nil {
			out.Warnings = append(out.Warnings, "The Implement agent could not start the build: "+err.Error())
			return
		}
		if iss.Assignee == "" {
			if s.Store.SetAssignee(ctx, iss.ID, ImplementAgent) == nil {
				iss.Assignee = ImplementAgent
			}
		}
		s.audit(ctx, p, Audit{By: actor.Email, Action: "build-started", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"request": iss.RequestID}})
		out.Notes = append(out.Notes, "The Implement agent started building.")
		s.noteRun(ctx, p, AutoImplement, fmt.Sprintf("Started the build for #%d", iss.Number))
	}
}

// UpdateInput changes a card's content; nil fields stay as they are.
type UpdateInput struct {
	Title    *string
	Body     *string
	Labels   *[]string
	Assignee *string
	PRURL    *string
}

var pullURLRe = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)/pull/([0-9]+)(?:[/?#].*)?$`)

// parsePR reads a pull request URL of the project's repository.
func parsePR(raw, repo string) (int, bool) {
	m := pullURLRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil || !strings.EqualFold(m[1], repo) {
		return 0, false
	}
	n, err := strconv.Atoi(m[2])
	return n, err == nil && n > 0
}

// Update edits a card (last writer wins) and pushes the change to GitHub.
func (s *Service) Update(ctx context.Context, p Project, actor Actor, id string, in UpdateInput) (Outcome, error) {
	iss, err := s.Store.Get(ctx, p.Name, id)
	if err != nil {
		return Outcome{}, err
	}
	c := Content{Title: iss.Title, Body: iss.Body, Labels: iss.Labels, Assignee: iss.Assignee, PRURL: iss.PRURL}
	var changed []string
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		switch {
		case t == "":
			return Outcome{}, invalid("a title cannot be empty")
		case len([]rune(t)) > maxTitle:
			return Outcome{}, invalid("the title is longer than %d characters", maxTitle)
		}
		if t != c.Title {
			c.Title = t
			changed = append(changed, "title")
		}
	}
	if in.Body != nil {
		b := keepMarker(c.Body, strings.TrimSpace(*in.Body))
		if len(b) > maxBody {
			return Outcome{}, invalid("the description is too long")
		}
		if b != c.Body {
			c.Body = b
			changed = append(changed, "description")
		}
	}
	if in.Labels != nil {
		l, err := cleanLabels(*in.Labels)
		if err != nil {
			return Outcome{}, err
		}
		if !slices.Equal(l, c.Labels) {
			c.Labels = l
			changed = append(changed, "labels")
		}
	}
	if in.Assignee != nil {
		a, err := cleanAssignee(*in.Assignee)
		if err != nil {
			return Outcome{}, err
		}
		if a != c.Assignee {
			c.Assignee = a
			changed = append(changed, "assignee")
		}
	}
	if in.PRURL != nil {
		u := strings.TrimSpace(*in.PRURL)
		if u != "" {
			if _, ok := parsePR(u, p.Repository); !ok {
				return Outcome{}, invalid("a pull request link looks like https://github.com/%s/pull/123", cmpOr(p.Repository, "owner/name"))
			}
		}
		if u != c.PRURL {
			c.PRURL = u
			changed = append(changed, "pull request")
		}
	}
	out := Outcome{Issue: iss}
	if len(changed) == 0 {
		return out, nil
	}
	now := s.now()
	if err := s.Store.SetContent(ctx, id, c, now); err != nil {
		return Outcome{}, err
	}
	s.audit(ctx, p, Audit{At: now, By: actor.Email, Action: "edited", Issue: id, Number: iss.Number, Detail: map[string]any{"fields": changed}})
	if out, err = s.refresh(ctx, p, out); err != nil {
		return out, err
	}
	if err := s.push(ctx, p, &out); err != nil {
		out.Warnings = append(out.Warnings, "The change is saved, but GitHub did not take it yet: "+err.Error())
	}
	return s.refresh(ctx, p, out)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func ghInput(iss Issue) IssueInput {
	in := IssueInput{Title: iss.Title, Body: withMarker(iss.Body, iss.ID), Labels: iss.Labels, State: "open"}
	if iss.Column == Done {
		in.State = "closed"
	}
	if login := GitHubLogin(iss.Assignee); login != "" {
		in.Assignees = []string{login}
	}
	return in
}

// push sends the card to GitHub when it is new there or holds a local change. It is a no-op for a project without
// a repository and for a card that is clean.
func (s *Service) push(ctx context.Context, p Project, out *Outcome) error {
	iss := out.Issue
	if !s.ghOn(p) || (iss.GitHub != nil && !iss.Dirty()) {
		return nil
	}
	if st, err := s.Store.Sync(ctx, p.Name); err == nil && st.RetryAfter.After(s.now()) {
		return fmt.Errorf("GitHub asked us to wait until %s", st.RetryAfter.UTC().Format("15:04 MST"))
	}
	t0 := s.now()
	in := ghInput(iss)
	var (
		remote GHIssue
		err    error
	)
	if iss.GitHub == nil {
		create := in
		create.State = ""
		if remote, err = s.GitHub.CreateIssue(ctx, p.Repository, create); err == nil {
			err = s.Store.Link(ctx, iss.ID, GitHubLink{Repository: p.Repository, Number: remote.Number, URL: remote.URL, NodeID: remote.NodeID, UpdatedAt: remote.UpdatedAt, SyncedAt: t0})
			if err == nil && in.State == "closed" {
				if remote, err = s.GitHub.UpdateIssue(ctx, p.Repository, remote.Number, IssueInput{Title: in.Title, Body: in.Body, State: "closed"}); err == nil {
					err = s.Store.MarkSynced(ctx, iss.ID, remote.UpdatedAt, t0)
				}
			}
		}
		if err == nil {
			s.audit(ctx, p, Audit{By: "board", Action: "pushed-created", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"github": remote.Number}})
		}
	} else {
		if remote, err = s.GitHub.UpdateIssue(ctx, p.Repository, iss.GitHub.Number, in); err == nil {
			err = s.Store.MarkSynced(ctx, iss.ID, remote.UpdatedAt, t0)
		}
		if err == nil {
			s.audit(ctx, p, Audit{By: "board", Action: "pushed", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"github": iss.GitHub.Number}})
		}
	}
	if err != nil {
		s.failPush(ctx, p, iss, err)
		return err
	}
	return nil
}

func (s *Service) failPush(ctx context.Context, p Project, iss Issue, err error) {
	var rl *RateLimitError
	if errors.As(err, &rl) {
		s.backoff(ctx, p, rl.RetryAfter, err.Error())
	}
	_ = s.Store.SetSyncError(ctx, iss.ID, err.Error())
	s.audit(ctx, p, Audit{By: "board", Action: "push-failed", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"error": err.Error()}})
}

func (s *Service) backoff(ctx context.Context, p Project, until time.Time, msg string) {
	st, err := s.Store.Sync(ctx, p.Name)
	if err != nil {
		return
	}
	st.RetryAfter, st.LastError = until, msg
	_ = s.Store.SaveSync(ctx, st)
}
