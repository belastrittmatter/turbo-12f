package board_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
)

const repo = "acme/bakery"

type stubGitHub struct {
	mu          sync.Mutex
	issues      map[int]board.GHIssue
	next        int
	creates     []board.IssueInput
	updates     map[int][]board.IssueInput
	lists       []board.ListQuery
	failCreate  error
	failUpdate  error
	failList    error
	etag        string
	pulls       map[int]board.GHPull
	checks      map[string]board.GHChecks
	comments    []board.GHComment
	listRemain  int
	lostCreates bool
	failComment error
	comments2   []string
	createdAt   time.Time
}

func (g *stubGitHub) createTime() time.Time {
	if !g.createdAt.IsZero() {
		return g.createdAt
	}
	return time.Now().UTC().Truncate(time.Second)
}

func newGitHub() *stubGitHub {
	return &stubGitHub{issues: map[int]board.GHIssue{}, next: 100, updates: map[int][]board.IssueInput{}, pulls: map[int]board.GHPull{}, checks: map[string]board.GHChecks{}}
}

func (g *stubGitHub) CreateIssue(_ context.Context, r string, in board.IssueInput) (board.GHIssue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r != repo {
		return board.GHIssue{}, fmt.Errorf("unexpected repo %s", r)
	}
	if g.failCreate != nil {
		return board.GHIssue{}, g.failCreate
	}
	g.next++
	iss := board.GHIssue{Number: g.next, NodeID: fmt.Sprintf("I_%d", g.next), Title: in.Title, Body: in.Body, State: "open", Labels: in.Labels,
		Assignees: in.Assignees, URL: fmt.Sprintf("https://github.com/%s/issues/%d", repo, g.next), UpdatedAt: g.createTime()}
	g.issues[iss.Number] = iss
	g.creates = append(g.creates, in)
	if g.lostCreates {
		return board.GHIssue{}, errors.New("connection reset after the issue was created")
	}
	return iss, nil
}

func (g *stubGitHub) UpdateIssue(_ context.Context, _ string, n int, in board.IssueInput) (board.GHIssue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failUpdate != nil {
		return board.GHIssue{}, g.failUpdate
	}
	iss := g.issues[n]
	iss.Title, iss.Body, iss.Labels = in.Title, in.Body, in.Labels
	if in.State != "" {
		iss.State = in.State
	}
	if in.Assignees != nil {
		iss.Assignees = in.Assignees
	}
	iss.UpdatedAt = time.Now().UTC().Truncate(time.Second).Add(time.Second)
	g.issues[n] = iss
	g.updates[n] = append(g.updates[n], in)
	return iss, nil
}

func (g *stubGitHub) ListChanged(_ context.Context, _ string, q board.ListQuery) (board.ListPage, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lists = append(g.lists, q)
	if g.failList != nil {
		return board.ListPage{}, g.failList
	}
	if q.ETag != "" && q.ETag == g.etag {
		return board.ListPage{NotModified: true}, nil
	}
	var out []board.GHIssue
	for _, iss := range g.issues {
		if q.Since.IsZero() || !iss.UpdatedAt.Before(q.Since) {
			out = append(out, iss)
		}
	}
	slices.SortFunc(out, func(a, b board.GHIssue) int { return a.UpdatedAt.Compare(b.UpdatedAt) })
	pg := board.ListPage{Issues: out, ETag: g.etag}
	if g.listRemain > 0 {
		pg.Rate = board.Rate{Known: true, Remaining: g.listRemain, Reset: time.Now().Add(30 * time.Minute)}
	}
	return pg, nil
}

func (g *stubGitHub) PullRequest(_ context.Context, _ string, n int) (board.GHPull, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	pr, ok := g.pulls[n]
	if !ok {
		return board.GHPull{}, errors.New("no such pull request")
	}
	return pr, nil
}

func (g *stubGitHub) Checks(_ context.Context, _ string, sha string) (board.GHChecks, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.checks[sha], nil
}

func (g *stubGitHub) CommentIssue(_ context.Context, _ string, n int, body string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failComment != nil {
		return g.failComment
	}
	g.comments2 = append(g.comments2, fmt.Sprintf("%d: %s", n, body))
	return nil
}

func (g *stubGitHub) PullComments(_ context.Context, _ string, _ int, since time.Time) ([]board.GHComment, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []board.GHComment
	for _, c := range g.comments {
		if c.At.After(since) {
			out = append(out, c)
		}
	}
	return out, nil
}

type stubFactory struct {
	mu      sync.Mutex
	started []board.Issue
	steered []string
	signals map[string]board.ConvSignals
	failErr error
}

func (f *stubFactory) Start(_ context.Context, a board.Actor, p board.Project, iss board.Issue) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failErr != nil {
		return "", f.failErr
	}
	f.started = append(f.started, iss)
	id := fmt.Sprintf("r-20261129-0000%02d-aa00", len(f.started))
	if f.signals == nil {
		f.signals = map[string]board.ConvSignals{}
	}
	f.signals[id] = board.ConvSignals{Title: iss.Title}
	return id, nil
}

func (f *stubFactory) Steer(_ context.Context, _ board.Actor, id, hint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steered = append(f.steered, id+": "+hint)
	return nil
}

func (f *stubFactory) Signals(_ context.Context, id string) (board.ConvSignals, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.signals[id]
	return s, ok, nil
}

type rig struct {
	svc *board.Service
	gh  *stubGitHub
	fac *stubFactory
	p   board.Project
	me  board.Actor
}

func newRig(t *testing.T, repository string) *rig {
	t.Helper()
	c := dbtest.New(t)
	gh, fac := newGitHub(), &stubFactory{}
	svc := board.NewService(c, gh).With(fac)
	svc.MinSyncInterval = 0
	return &rig{svc: svc, gh: gh, fac: fac, p: board.Project{Name: "bakery", Repository: repository}, me: board.Actor{Email: "lan@example.com", CanRun: true}}
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return c
}

func (r *rig) create(t *testing.T, title string) board.Issue {
	t.Helper()
	out, err := r.svc.Create(ctx(t), r.p, r.me, board.CreateInput{Title: title, Body: "details of " + title, Labels: []string{"bug"}})
	if err != nil {
		t.Fatal(err)
	}
	return out.Issue
}

func (r *rig) column(t *testing.T, col board.Column) []string {
	t.Helper()
	v, err := r.svc.Board(ctx(t), r.p)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, i := range v.Cards[col] {
		titles = append(titles, i.Title)
	}
	return titles
}

func (r *rig) set(t *testing.T, key string, on bool) {
	t.Helper()
	if err := r.svc.SetAutomation(ctx(t), r.p, key, on, "lan@example.com"); err != nil {
		t.Fatal(err)
	}
}

func TestCreateAppearsInBacklogAndOnGitHub(t *testing.T) {
	r := newRig(t, repo)
	out, err := r.svc.Create(ctx(t), r.p, r.me, board.CreateInput{Title: "  Add login  ", Body: "Users sign in with email.", Labels: []string{"feature", "feature", " "}, Assignee: "lan@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Warnings) != 0 {
		t.Fatalf("warnings: %v", out.Warnings)
	}
	iss := out.Issue
	if iss.Number != 1 || iss.Column != board.Backlog || iss.Title != "Add login" || !slices.Equal(iss.Labels, []string{"feature"}) {
		t.Fatalf("issue = %+v", iss)
	}
	if got := r.column(t, board.Backlog); !slices.Equal(got, []string{"Add login"}) {
		t.Fatalf("backlog = %v", got)
	}
	if len(r.gh.creates) != 1 {
		t.Fatalf("GitHub creates = %d", len(r.gh.creates))
	}
	sent := r.gh.creates[0]
	if sent.Title != "Add login" || !strings.HasPrefix(sent.Body, "Users sign in with email.") || !strings.Contains(sent.Body, "t12-board:"+iss.ID) || !slices.Equal(sent.Labels, []string{"feature"}) {
		t.Fatalf("sent = %+v", sent)
	}
	if iss.GitHub == nil || iss.GitHub.Repository != repo || iss.GitHub.Number != 101 || !strings.Contains(iss.GitHub.URL, "/issues/101") {
		t.Fatalf("link = %+v", iss.GitHub)
	}
	if iss.Dirty() || iss.SyncError != "" {
		t.Fatalf("a pushed card must be clean: %+v", iss)
	}
	if _, err := r.svc.Create(ctx(t), r.p, r.me, board.CreateInput{Title: " "}); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("empty title err = %v", err)
	}
}

func TestCreateWithoutRepositoryStaysLocal(t *testing.T) {
	r := newRig(t, "")
	iss := r.create(t, "Local only")
	if iss.GitHub != nil || len(r.gh.creates) != 0 {
		t.Fatalf("no repository, nothing to push: %+v", iss)
	}
	if err := r.svc.SetAutomation(ctx(t), r.p, board.AutoListen, true, "x"); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("listening without a repository must be refused: %v", err)
	}
	autos, err := r.svc.Automations(ctx(t), r.p)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range autos {
		if a.NeedsGitHub && (a.Available || a.Enabled || a.Reason == "") {
			t.Fatalf("%s must be unavailable without a repository: %+v", a.Key, a)
		}
	}
}

func TestFailedGitHubCreateKeepsTheCardAndSyncRetries(t *testing.T) {
	r := newRig(t, repo)
	r.gh.failCreate = errors.New("github is down")
	out, err := r.svc.Create(ctx(t), r.p, r.me, board.CreateInput{Title: "Offline create"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Warnings) == 0 || out.Issue.GitHub != nil || out.Issue.SyncError == "" {
		t.Fatalf("outcome = %+v", out)
	}
	r.gh.failCreate = nil
	res, err := r.svc.Sync(ctx(t), r.p, r.me)
	if err != nil || res.Pushed != 1 {
		t.Fatalf("sync = %+v %v", res, err)
	}
	iss, _ := r.svc.Issue(ctx(t), r.p, out.Issue.ID)
	if iss.GitHub == nil || iss.SyncError != "" {
		t.Fatalf("after retry: %+v", iss)
	}
}

func TestMoveToImplementStartsTheFactory(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Build checkout")
	out, err := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Implement, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.fac.started) != 1 || r.fac.started[0].ID != iss.ID {
		t.Fatalf("factory starts = %+v", r.fac.started)
	}
	if out.Issue.RequestID == "" || out.Issue.Column != board.Implement || out.Issue.Assignee != board.ImplementAgent {
		t.Fatalf("issue = %+v", out.Issue)
	}
	if text := board.StartText(r.fac.started[0]); !strings.HasPrefix(text, "Build checkout") || !strings.Contains(text, "details of Build checkout") {
		t.Fatalf("start text = %q", text)
	}
	if out.Issue.Dirty() {
		t.Fatal("a column move must not mark the card as changed on GitHub")
	}
	if len(r.gh.updates[101]) != 0 {
		t.Fatalf("moving to Implement pushed to GitHub: %v", r.gh.updates)
	}
}

func TestMoveToImplementRespectsTheAutomationAndPermission(t *testing.T) {
	r := newRig(t, repo)
	a, b := r.create(t, "A"), r.create(t, "B")
	r.set(t, board.AutoImplement, false)
	if _, err := r.svc.Move(ctx(t), r.p, r.me, a.ID, board.Implement, ""); err != nil || len(r.fac.started) != 0 {
		t.Fatalf("automation off must not start the factory: %v %v", err, r.fac.started)
	}
	r.set(t, board.AutoImplement, true)
	out, err := r.svc.Move(ctx(t), r.p, board.Actor{Email: "viewer@example.com"}, b.ID, board.Implement, "")
	if err != nil || len(r.fac.started) != 0 || len(out.Warnings) == 0 || out.Issue.Column != board.Implement {
		t.Fatalf("a person who cannot run the factory still moves the card: %+v %v", out, err)
	}
}

func TestMoveFailureOfFactoryKeepsTheMove(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Factory down")
	r.fac.failErr = errors.New("the factory is draining")
	out, err := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Implement, "")
	if err != nil || out.Issue.Column != board.Implement || len(out.Warnings) != 1 || out.Issue.RequestID != "" {
		t.Fatalf("out = %+v err = %v", out, err)
	}
}

func TestMoveOrdersCards(t *testing.T) {
	r := newRig(t, "")
	a, b, c := r.create(t, "A"), r.create(t, "B"), r.create(t, "C")
	if _, err := r.svc.Move(ctx(t), r.p, r.me, c.ID, board.Backlog, a.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.column(t, board.Backlog); !slices.Equal(got, []string{"C", "A", "B"}) {
		t.Fatalf("backlog = %v", got)
	}
	if _, err := r.svc.Move(ctx(t), r.p, r.me, a.ID, board.Backlog, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.column(t, board.Backlog); !slices.Equal(got, []string{"C", "B", "A"}) {
		t.Fatalf("backlog = %v", got)
	}
	if _, err := r.svc.Move(ctx(t), r.p, r.me, b.ID, board.Verify, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Move(ctx(t), r.p, r.me, a.ID, board.Verify, b.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.column(t, board.Verify); !slices.Equal(got, []string{"A", "B"}) {
		t.Fatalf("verify = %v", got)
	}
	if _, err := r.svc.Move(ctx(t), r.p, r.me, "nope", board.Done, ""); !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("missing card err = %v", err)
	}
}

func TestDoneClosesTheGitHubIssueAndReopenReopens(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Ship it")
	if _, err := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Done, ""); err != nil {
		t.Fatal(err)
	}
	if r.gh.issues[101].State != "closed" {
		t.Fatalf("GitHub state = %s", r.gh.issues[101].State)
	}
	if _, err := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Backlog, ""); err != nil {
		t.Fatal(err)
	}
	if r.gh.issues[101].State != "open" {
		t.Fatalf("GitHub state = %s", r.gh.issues[101].State)
	}
}

func TestEditPushesToGitHub(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Old title")
	title, labels, assignee := "New title", []string{"ux", "p1"}, "gh:octocat"
	out, err := r.svc.Update(ctx(t), r.p, r.me, iss.ID, board.UpdateInput{Title: &title, Labels: &labels, Assignee: &assignee})
	if err != nil || len(out.Warnings) != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	gh := r.gh.issues[101]
	if gh.Title != "New title" || !slices.Equal(gh.Labels, labels) || !slices.Equal(gh.Assignees, []string{"octocat"}) {
		t.Fatalf("GitHub = %+v", gh)
	}
	if out.Issue.Dirty() {
		t.Fatal("pushed edit must leave the card clean")
	}
	bad := "https://example.com/pull/3"
	if _, err := r.svc.Update(ctx(t), r.p, r.me, iss.ID, board.UpdateInput{PRURL: &bad}); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("foreign PR link err = %v", err)
	}
}

func TestSyncImportsListensAndPullsUpdates(t *testing.T) {
	r := newRig(t, repo)
	now := time.Now().UTC().Truncate(time.Second)
	r.gh.issues[7] = board.GHIssue{Number: 7, Title: "Reported on GitHub", Body: "It crashes.", State: "open", Labels: []string{"bug"}, Assignees: []string{"octocat"}, URL: "https://github.com/acme/bakery/issues/7", UpdatedAt: now.Add(-2 * time.Hour)}
	r.gh.issues[8] = board.GHIssue{Number: 8, Title: "Already closed", State: "closed", UpdatedAt: now.Add(-time.Hour)}
	res, err := r.svc.Sync(ctx(t), r.p, r.me)
	if err != nil || res.Imported != 1 {
		t.Fatalf("sync = %+v %v", res, err)
	}
	v, _ := r.svc.Board(ctx(t), r.p)
	if len(v.Cards[board.Backlog]) != 1 {
		t.Fatalf("backlog = %+v", v.Cards)
	}
	got := v.Cards[board.Backlog][0]
	if got.Title != "Reported on GitHub" || got.Assignee != "gh:octocat" || got.GitHub == nil || got.GitHub.Number != 7 || got.CreatedBy != "github" || got.Dirty() {
		t.Fatalf("imported = %+v", got)
	}
	if v.Sync.Since == nil || !v.Sync.Since.Equal(now.Add(-time.Hour)) {
		t.Fatalf("watermark = %v", v.Sync.Since)
	}

	upd := r.gh.issues[7]
	upd.Title, upd.UpdatedAt = "Renamed on GitHub", now
	r.gh.issues[7] = upd
	if res, err = r.svc.Sync(ctx(t), r.p, r.me); err != nil || res.Updated != 1 || res.Imported != 0 {
		t.Fatalf("second sync = %+v %v", res, err)
	}
	if first := r.gh.lists[len(r.gh.lists)-1]; first.Since.IsZero() {
		t.Fatalf("the second sync must resume from the watermark: %+v", first)
	}
	again, _ := r.svc.Issue(ctx(t), r.p, got.ID)
	if again.Title != "Renamed on GitHub" || again.Dirty() {
		t.Fatalf("pulled = %+v", again)
	}

	closed := r.gh.issues[7]
	closed.State, closed.UpdatedAt = "closed", now.Add(time.Minute)
	r.gh.issues[7] = closed
	if _, err = r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	if done := r.column(t, board.Done); !slices.Equal(done, []string{"Renamed on GitHub"}) {
		t.Fatalf("done = %v", done)
	}
}

func TestSyncSkipsListeningWhenOff(t *testing.T) {
	r := newRig(t, repo)
	r.gh.issues[7] = board.GHIssue{Number: 7, Title: "Reported", State: "open", UpdatedAt: time.Now().UTC().Add(-time.Hour)}
	r.set(t, board.AutoListen, false)
	if res, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil || res.Imported != 0 || len(r.gh.lists) != 0 {
		t.Fatalf("res = %+v lists = %d err = %v", res, len(r.gh.lists), err)
	}
}

func TestSyncUsesETagWhenNothingChanged(t *testing.T) {
	r := newRig(t, repo)
	r.gh.etag = `W/"abc"`
	r.gh.issues[7] = board.GHIssue{Number: 7, Title: "One", State: "open", UpdatedAt: time.Now().UTC().Add(-time.Hour).Truncate(time.Second)}
	for range 3 {
		if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
			t.Fatal(err)
		}
	}
	last := r.gh.lists[len(r.gh.lists)-1]
	if last.ETag != `W/"abc"` {
		t.Fatalf("a settled board must ask GitHub conditionally: %+v", last)
	}
	if v, _ := r.svc.Board(ctx(t), r.p); len(v.Cards[board.Backlog]) != 1 {
		t.Fatalf("cards = %+v", v.Cards)
	}
}

func TestConflictLastWriterWinsWithAudit(t *testing.T) {
	r := newRig(t, repo)
	r.gh.createdAt = time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	a, b := r.create(t, "Alpha"), r.create(t, "Beta")
	r.gh.failUpdate = errors.New("github is down")
	titleA, titleB := "Alpha edited on the board", "Beta edited on the board"
	if out, err := r.svc.Update(ctx(t), r.p, r.me, a.ID, board.UpdateInput{Title: &titleA}); err != nil || len(out.Warnings) == 0 {
		t.Fatalf("%+v %v", out, err)
	}
	if _, err := r.svc.Update(ctx(t), r.p, r.me, b.ID, board.UpdateInput{Title: &titleB}); err != nil {
		t.Fatal(err)
	}
	r.gh.failUpdate = errors.New("github is down")
	now := time.Now().UTC().Truncate(time.Second)

	ga := r.gh.issues[101]
	ga.Title, ga.UpdatedAt = "Alpha edited on GitHub", now.Add(time.Hour)
	r.gh.issues[101] = ga
	gb := r.gh.issues[102]
	gb.Title, gb.UpdatedAt = "Beta edited on GitHub", now.Add(-time.Hour)
	r.gh.issues[102] = gb

	res, err := r.svc.Sync(ctx(t), r.p, r.me)
	if err != nil || res.Conflicts != 2 {
		t.Fatalf("sync = %+v %v", res, err)
	}
	ia, _ := r.svc.Issue(ctx(t), r.p, a.ID)
	ib, _ := r.svc.Issue(ctx(t), r.p, b.ID)
	if ia.Title != "Alpha edited on GitHub" {
		t.Fatalf("GitHub edited later and must win: %q", ia.Title)
	}
	if ib.Title != "Beta edited on the board" {
		t.Fatalf("the board edited later and must win: %q", ib.Title)
	}
	for _, c := range []struct {
		id     string
		winner string
	}{{a.ID, "github"}, {b.ID, "board"}} {
		h, err := r.svc.Store.AuditOf(ctx(t), r.p.Name, c.id, 50)
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, e := range h {
			if e.Action == "sync-conflict" && e.Detail["winner"] == c.winner {
				found = true
				if !strings.Contains(e.Summary(), c.winner) {
					t.Fatalf("summary = %q", e.Summary())
				}
			}
		}
		if !found {
			t.Fatalf("no conflict entry with winner %s for %s: %+v", c.winner, c.id, h)
		}
	}
	r.gh.failUpdate = nil
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	if r.gh.issues[102].Title != "Beta edited on the board" {
		t.Fatalf("the winning board version must reach GitHub: %q", r.gh.issues[102].Title)
	}
}

func TestLostCreateAnswerIsAdoptedByMarkerNotDuplicated(t *testing.T) {
	r := newRig(t, repo)
	r.gh.lostCreates = true
	out, err := r.svc.Create(ctx(t), r.p, r.me, board.CreateInput{Title: "Lost answer"})
	if err != nil || out.Issue.GitHub != nil {
		t.Fatalf("%+v %v", out, err)
	}
	r.gh.lostCreates = false
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	iss, _ := r.svc.Issue(ctx(t), r.p, out.Issue.ID)
	if iss.GitHub == nil || iss.GitHub.Number != 101 {
		t.Fatalf("the card must adopt the GitHub issue that already exists: %+v", iss)
	}
	if len(r.gh.creates) != 1 {
		t.Fatalf("a second GitHub issue was created: %d", len(r.gh.creates))
	}
	v, _ := r.svc.Board(ctx(t), r.p)
	if n := len(v.Cards[board.Backlog]); n != 1 {
		t.Fatalf("backlog has %d cards", n)
	}
}

func TestRateLimitPausesTheListener(t *testing.T) {
	r := newRig(t, repo)
	r.gh.failList = &board.RateLimitError{RetryAfter: time.Now().Add(20 * time.Minute), Msg: "API rate limit exceeded"}
	res, err := r.svc.Sync(ctx(t), r.p, r.me)
	if err != nil || len(res.Warnings) == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	calls := len(r.gh.lists)
	res, err = r.svc.Sync(ctx(t), r.p, r.me)
	if err != nil || len(r.gh.lists) != calls || !strings.Contains(strings.Join(res.Warnings, " "), "rate limit") {
		t.Fatalf("a rate-limited project must not call GitHub again: calls %d→%d %+v", calls, len(r.gh.lists), res)
	}
	st, _ := r.svc.Store.Sync(ctx(t), r.p.Name)
	if !st.RetryAfter.After(time.Now()) {
		t.Fatalf("retry after not stored: %+v", st)
	}
}

func TestLowRemainingQuotaStopsPaging(t *testing.T) {
	r := newRig(t, repo)
	r.gh.listRemain = 3
	r.gh.issues[7] = board.GHIssue{Number: 7, Title: "One", State: "open", UpdatedAt: time.Now().UTC().Add(-time.Hour)}
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	st, _ := r.svc.Store.Sync(ctx(t), r.p.Name)
	if !st.RetryAfter.After(time.Now()) {
		t.Fatalf("the listener must wait for the window to reset: %+v", st)
	}
}

func TestVerifyAutomations(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Checkout")
	prURL := "https://github.com/acme/bakery/pull/5"
	out, err := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Implement, "")
	if err != nil {
		t.Fatal(err)
	}
	req := out.Issue.RequestID
	r.fac.signals[req] = board.ConvSignals{Title: "Checkout", Confirmed: true, Tasks: 2, CriteriaMet: 1, CriteriaTotal: 2, PRURL: prURL}
	r.gh.pulls[5] = board.GHPull{Number: 5, URL: prURL, State: "open", HeadSHA: "abc123"}
	r.gh.checks["abc123"] = board.GHChecks{Checks: []board.GHCheck{{Name: "build", State: "passed"}, {Name: "unit", State: "failed", URL: "https://ci/unit"}}}
	r.set(t, board.AutoChecks, true)
	r.set(t, board.AutoComments, true)

	res, err := r.svc.Sync(ctx(t), r.p, r.me)
	if err != nil || res.Moved != 1 {
		t.Fatalf("sync = %+v %v", res, err)
	}
	got, _ := r.svc.Issue(ctx(t), r.p, iss.ID)
	if got.Column != board.Verify || got.PRURL != prURL {
		t.Fatalf("a card whose pull request opened must move to Verify: %+v", got)
	}
	if len(r.fac.steered) != 1 || !strings.Contains(r.fac.steered[0], "unit") || !strings.Contains(r.fac.steered[0], "failing") {
		t.Fatalf("steered = %v", r.fac.steered)
	}
	// spec 1 + criteria 1 + checks 0.75 + review 0.5 = 3.25 → 3
	if got.Confidence != 3 {
		t.Fatalf("confidence = %d", got.Confidence)
	}

	if _, err = r.svc.Sync(ctx(t), r.p, r.me); err != nil || len(r.fac.steered) != 1 {
		t.Fatalf("the same failing commit must be handled once: %v %v", err, r.fac.steered)
	}

	r.gh.comments = []board.GHComment{{ID: 1, Author: "reviewer", Path: "cart.go", Body: "Handle the empty cart.", At: time.Now().Add(time.Minute)}}
	r.gh.pulls[5] = board.GHPull{Number: 5, URL: prURL, State: "open", HeadSHA: "abc123"}
	if _, err = r.svc.Sync(ctx(t), r.p, r.me); err != nil || len(r.fac.steered) != 2 || !strings.Contains(r.fac.steered[1], "Handle the empty cart.") {
		t.Fatalf("comments must be sent to the factory: %v %v", err, r.fac.steered)
	}
	if _, err = r.svc.Sync(ctx(t), r.p, r.me); err != nil || len(r.fac.steered) != 2 {
		t.Fatalf("a comment is handled once: %v %v", err, r.fac.steered)
	}

	r.gh.pulls[5] = board.GHPull{Number: 5, URL: prURL, State: "closed", Merged: true, HeadSHA: "abc123"}
	if res, err = r.svc.Sync(ctx(t), r.p, r.me); err != nil || res.Moved != 1 {
		t.Fatalf("sync = %+v %v", res, err)
	}
	got, _ = r.svc.Issue(ctx(t), r.p, iss.ID)
	if got.Column != board.Done || r.gh.issues[101].State != "closed" {
		t.Fatalf("a merged pull request closes the task and its issue: %+v / %s", got, r.gh.issues[101].State)
	}
}

func TestVerifyAutomationsStayOffByDefault(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Quiet")
	if _, err := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Verify, ""); err != nil {
		t.Fatal(err)
	}
	req := "r-20261129-000099-aa00"
	r.fac.signals = map[string]board.ConvSignals{req: {Confirmed: true, Tasks: 1}}
	if err := r.svc.Store.SetRequest(ctx(t), iss.ID, req); err != nil {
		t.Fatal(err)
	}
	prURL := "https://github.com/acme/bakery/pull/9"
	if err := r.svc.Store.SetPR(ctx(t), iss.ID, prURL); err != nil {
		t.Fatal(err)
	}
	r.gh.pulls[9] = board.GHPull{Number: 9, State: "open", HeadSHA: "f00"}
	r.gh.checks["f00"] = board.GHChecks{Checks: []board.GHCheck{{Name: "unit", State: "failed"}}}
	r.gh.comments = []board.GHComment{{Author: "x", Body: "nit", At: time.Now().Add(time.Hour)}}
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil || len(r.fac.steered) != 0 {
		t.Fatalf("disabled automations must not steer: %v %v", err, r.fac.steered)
	}
}

func TestAutomationToggleIsPersistedAndAudited(t *testing.T) {
	r := newRig(t, repo)
	autos, _ := r.svc.Automations(ctx(t), r.p)
	state := map[string]bool{}
	for _, a := range autos {
		state[a.Key] = a.Enabled
	}
	want := map[string]bool{board.AutoListen: true, board.AutoPlan: false, board.AutoImplement: true, board.AutoComments: false, board.AutoChecks: false, board.AutoClose: true}
	for k, v := range want {
		if state[k] != v {
			t.Fatalf("default of %s = %v", k, state[k])
		}
	}
	r.set(t, board.AutoPlan, true)
	autos, _ = r.svc.Automations(ctx(t), r.p)
	for _, a := range autos {
		if a.Key == board.AutoPlan && (!a.Enabled || a.UpdatedBy != "lan@example.com") {
			t.Fatalf("plan = %+v", a)
		}
	}
	if err := r.svc.SetAutomation(ctx(t), r.p, "bogus", true, "x"); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestPlanningAutomationStartsAConversationForNewIssues(t *testing.T) {
	r := newRig(t, repo)
	r.set(t, board.AutoPlan, true)
	iss := r.create(t, "Plan me")
	if len(r.fac.started) != 1 {
		t.Fatalf("planning must start a conversation: %v", r.fac.started)
	}
	got, _ := r.svc.Issue(ctx(t), r.p, iss.ID)
	if got.RequestID == "" || got.Column != board.Backlog {
		t.Fatalf("%+v", got)
	}
}

func TestDetailCollectsConversationPullRequestAndHistory(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Detail")
	out, _ := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Implement, "")
	req := out.Issue.RequestID
	prURL := "https://github.com/acme/bakery/pull/3"
	r.fac.signals[req] = board.ConvSignals{Confirmed: true, Tasks: 1, CriteriaMet: 2, CriteriaTotal: 2}
	if err := r.svc.Store.SetPR(ctx(t), iss.ID, prURL); err != nil {
		t.Fatal(err)
	}
	r.gh.pulls[3] = board.GHPull{Number: 3, URL: prURL, State: "open", HeadSHA: "s1"}
	r.gh.checks["s1"] = board.GHChecks{Checks: []board.GHCheck{{Name: "ci", State: "passed"}}}
	d, err := r.svc.Detail(ctx(t), r.p, iss.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Conversation == nil || d.Pull == nil || len(d.Checks) != 1 || d.Confidence != 5 || len(d.Parts) != 4 {
		t.Fatalf("detail = %+v", d)
	}
	var actions []string
	for _, h := range d.History {
		actions = append(actions, h.Action)
	}
	for _, want := range []string{"created", "moved", "conversation-started"} {
		if !slices.Contains(actions, want) {
			t.Fatalf("history %v lacks %s", actions, want)
		}
	}
}

func TestConfidenceFormula(t *testing.T) {
	cases := []struct {
		name string
		sig  board.Signals
		want int
	}{
		{"no conversation scores nothing", board.Signals{}, 0},
		{"conversation just started", board.Signals{Conversation: true}, 1},
		{"confirmed and planned", board.Signals{Conversation: true, Confirmed: true, Tasks: 3, AdvisoryFindings: 5}, 1},
		{"half the criteria", board.Signals{Conversation: true, Confirmed: true, Tasks: 3, CriteriaMet: 1, CriteriaTotal: 2, AdvisoryFindings: 5}, 2},
		{"everything", board.Signals{Conversation: true, Confirmed: true, Tasks: 3, CriteriaMet: 4, CriteriaTotal: 4, ChecksPassed: 3, ChecksTotal: 3}, 5},
		{"failing checks cost points", board.Signals{Conversation: true, Confirmed: true, Tasks: 3, CriteriaMet: 4, CriteriaTotal: 4, ChecksPassed: 0, ChecksTotal: 3}, 4},
		{"findings cost the review point", board.Signals{Conversation: true, Confirmed: true, Tasks: 1, CriteriaMet: 1, CriteriaTotal: 1, ChecksPassed: 1, ChecksTotal: 1, AdvisoryFindings: 9}, 5},
	}
	for _, c := range cases {
		got, parts := board.Score(c.sig)
		if got != c.want {
			t.Errorf("%s: score = %d, want %d (%+v)", c.name, got, c.want, parts)
		}
		var sum float64
		for _, p := range parts {
			if p.Points < 0 || p.Points > p.Max {
				t.Errorf("%s: part %+v out of range", c.name, p)
			}
			sum += p.Max
		}
		if sum != 5 {
			t.Errorf("maxima add up to %v, not 5", sum)
		}
	}
}

func TestMarkerRoundTrip(t *testing.T) {
	body := "Hello\n\n<!-- t12-board:bi_1 -->"
	if got := board.StripMarker(body); got != "Hello" {
		t.Fatalf("strip = %q", got)
	}
	if got := board.StripMarker("plain"); got != "plain" {
		t.Fatalf("strip = %q", got)
	}
}

func pngShot(t *testing.T, name string) imginput.Input {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	in, err := imginput.ValidateBytes(name, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestATicketCarriesItsKindAsLabelAndItsScreenshots(t *testing.T) {
	r := newRig(t, repo)
	out, err := r.svc.Create(ctx(t), r.p, r.me, board.CreateInput{Title: "Checkout button is hidden", Body: "On my phone.", Kind: "bug", Labels: []string{"mobile"}, Images: []imginput.Input{pngShot(t, "phone.png")}})
	if err != nil || len(out.Warnings) != 0 {
		t.Fatalf("create: %v %v", err, out.Warnings)
	}
	if !slices.Equal(out.Issue.Labels, []string{"bug", "mobile"}) {
		t.Fatalf("labels = %v", out.Issue.Labels)
	}
	if len(r.gh.creates) != 1 || !slices.Equal(r.gh.creates[0].Labels, []string{"bug", "mobile"}) {
		t.Fatalf("GitHub got %+v", r.gh.creates)
	}
	shots, err := r.svc.Store.Images(ctx(t), out.Issue.ID)
	if err != nil || len(shots) != 1 || shots[0].Name != "phone.png" || shots[0].MIME != "image/png" {
		t.Fatalf("screenshots = %+v %v", shots, err)
	}
	img, data, err := r.svc.Store.ImageData(ctx(t), out.Issue.ID, 0)
	if err != nil || img.Bytes != len(data) || len(data) == 0 {
		t.Fatalf("image data: %v %d", err, len(data))
	}
	if _, _, err := r.svc.Store.ImageData(ctx(t), out.Issue.ID, 1); !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("a screenshot that is not there: %v", err)
	}
	if _, err := r.svc.Create(ctx(t), r.p, r.me, board.CreateInput{Title: "x", Kind: "complaint"}); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("an unknown kind: %v", err)
	}
}

func TestAPersonWhoCannotRunTheFactoryFilesATicketTheFactoryDoesNotStart(t *testing.T) {
	r := newRig(t, repo)
	r.set(t, board.AutoPlan, true)
	client := board.Actor{Email: "kim@example.com"}
	out, err := r.svc.Create(ctx(t), r.p, client, board.CreateInput{Title: "Add a gift card option", Kind: "feedback"})
	if err != nil || len(out.Warnings) != 0 {
		t.Fatalf("create: %v %v", err, out.Warnings)
	}
	if len(r.fac.started) != 0 || out.Issue.RequestID != "" || out.Issue.Column != board.Backlog || out.Issue.CreatedBy != "kim@example.com" {
		t.Fatalf("a ticket filed by someone who only asks must wait in Backlog: %+v started=%v", out.Issue, r.fac.started)
	}
}

func TestCommentsAreKeptOnTheCardAndPostedToGitHub(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Talk about me")
	kim := board.Actor{Email: "kim@example.com"}
	if _, err := r.svc.Comment(ctx(t), r.p, kim, iss.ID, "   "); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("an empty comment: %v", err)
	}
	out, err := r.svc.Comment(ctx(t), r.p, kim, iss.ID, "It also happens on tablets.")
	if err != nil || len(out.Warnings) != 0 {
		t.Fatalf("comment: %v %v", err, out.Warnings)
	}
	if len(r.gh.comments2) != 1 || !strings.Contains(r.gh.comments2[0], "kim@example.com") || !strings.Contains(r.gh.comments2[0], "tablets") {
		t.Fatalf("GitHub got %v", r.gh.comments2)
	}
	r.gh.failComment = errors.New("boom")
	out, err = r.svc.Comment(ctx(t), r.p, kim, iss.ID, "Second thought.")
	if err != nil || len(out.Warnings) != 1 {
		t.Fatalf("a GitHub that refuses keeps the comment: %v %v", err, out.Warnings)
	}
	thread, err := r.svc.Store.Comments(ctx(t), iss.ID)
	if err != nil || len(thread) != 2 || !thread[0].Mirrored || thread[1].Mirrored || thread[1].Text != "Second thought." {
		t.Fatalf("thread = %+v %v", thread, err)
	}
	if _, err := r.svc.Comment(ctx(t), r.p, kim, "bi_missing", "Hello"); !errors.Is(err, board.ErrNotFound) {
		t.Fatalf("a missing card: %v", err)
	}
}

func factoryIssue(n int, state string, labels []string, at time.Time) board.GHIssue {
	return board.GHIssue{Number: n, Title: fmt.Sprintf("Lane %d", n), Body: "Build it.\n\n<!-- t12-kanban request:r-20261129-000001-aa00 lane:L1 -->", State: state,
		Labels: labels, URL: fmt.Sprintf("https://github.com/acme/bakery/issues/%d", n), UpdatedAt: at}
}

func TestAFactoryIssueLandsInTheColumnOfItsStatusLabelAndFollowsIt(t *testing.T) {
	r := newRig(t, repo)
	r.set(t, board.AutoPlan, true)
	now := time.Now().UTC().Truncate(time.Second)
	r.gh.issues[21] = factoryIssue(21, "open", []string{"feature", "status:in-qc", board.LabelFactory}, now.Add(-time.Hour))
	if res, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil || res.Imported != 1 {
		t.Fatalf("sync = %+v %v", res, err)
	}
	if got := r.column(t, board.Verify); !slices.Equal(got, []string{"Lane 21"}) {
		t.Fatalf("verify = %v", got)
	}
	iss, err := r.svc.Store.ByGitHub(ctx(t), repo, 21)
	if err != nil || iss.RequestID != "r-20261129-000001-aa00" || !iss.Factory() {
		t.Fatalf("a factory card links to its conversation: %+v %v", iss, err)
	}
	if len(r.fac.started) != 0 {
		t.Fatalf("the board must not plan a card the factory opened: %v", r.fac.started)
	}

	upd := r.gh.issues[21]
	upd.Labels, upd.UpdatedAt = []string{"feature", "status:in-progress", board.LabelFactory}, now
	r.gh.issues[21] = upd
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	if got := r.column(t, board.Implement); !slices.Equal(got, []string{"Lane 21"}) {
		t.Fatalf("implement = %v", got)
	}

	upd.Labels, upd.State, upd.UpdatedAt = []string{"feature", "status:done", board.LabelFactory}, "closed", now.Add(time.Minute)
	r.gh.issues[21] = upd
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	if got := r.column(t, board.Done); !slices.Equal(got, []string{"Lane 21"}) {
		t.Fatalf("done = %v", got)
	}
	if len(r.fac.started) != 0 || len(r.gh.updates[21]) != 0 {
		t.Fatalf("the board only reads a factory issue: started=%v updates=%v", r.fac.started, r.gh.updates[21])
	}
}

func TestEditingAFactoryCardKeepsTheFactorysMarker(t *testing.T) {
	r := newRig(t, repo)
	now := time.Now().UTC().Truncate(time.Second)
	r.gh.issues[22] = factoryIssue(22, "open", []string{board.LabelFactory}, now.Add(-time.Hour))
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	iss, _ := r.svc.Store.ByGitHub(ctx(t), repo, 22)
	body := board.DisplayBody(iss.Body)
	if strings.Contains(body, "t12-kanban") {
		t.Fatalf("people do not read the marker: %q", body)
	}
	body += "\n\nExtra context."
	if _, err := r.svc.Update(ctx(t), r.p, r.me, iss.ID, board.UpdateInput{Body: &body}); err != nil {
		t.Fatal(err)
	}
	pushed := r.gh.updates[22]
	if len(pushed) != 1 || !strings.Contains(pushed[0].Body, "<!-- t12-kanban request:r-20261129-000001-aa00 lane:L1 -->") || !strings.Contains(pushed[0].Body, "Extra context.") {
		t.Fatalf("the factory finds its issue by the marker, so an edit keeps it: %+v", pushed)
	}
}

func TestAReadyIssueIsCollectedOnceWhateverThePlanningToggleSays(t *testing.T) {
	r := newRig(t, repo)
	now := time.Now().UTC().Truncate(time.Second)
	r.gh.issues[31] = board.GHIssue{Number: 31, Title: "Hand-made", Body: "Please add a gift card.", State: "open", Labels: []string{"feature", board.LabelReady},
		URL: "https://github.com/acme/bakery/issues/31", UpdatedAt: now.Add(-time.Hour)}
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	if len(r.fac.started) != 1 {
		t.Fatalf("a ready card starts exactly one conversation: %v", r.fac.started)
	}
	iss, _ := r.svc.Store.ByGitHub(ctx(t), repo, 31)
	if iss.RequestID == "" || slices.Contains(iss.Labels, board.LabelReady) || iss.Column != board.Backlog {
		t.Fatalf("collected card = %+v", iss)
	}
	if remote := r.gh.issues[31]; slices.Contains(remote.Labels, board.LabelReady) || !slices.Contains(remote.Labels, "feature") {
		t.Fatalf("the label comes off GitHub too: %v", remote.Labels)
	}
	hist, _ := r.svc.Store.AuditOf(ctx(t), r.p.Name, iss.ID, 20)
	var collected bool
	for _, h := range hist {
		collected = collected || h.Action == "collected"
	}
	if !collected {
		t.Fatalf("history = %+v", hist)
	}
}

func TestAReadyIssueWaitsForSomeoneWhoMayRunTheFactory(t *testing.T) {
	r := newRig(t, repo)
	now := time.Now().UTC().Truncate(time.Second)
	r.gh.issues[32] = board.GHIssue{Number: 32, Title: "Hand-made", State: "open", Labels: []string{board.LabelReady}, URL: "https://github.com/acme/bakery/issues/32", UpdatedAt: now.Add(-time.Hour)}
	res, err := r.svc.Sync(ctx(t), r.p, board.Actor{Email: "kim@example.com"})
	if err != nil || len(r.fac.started) != 0 {
		t.Fatalf("sync = %+v %v started=%v", res, err, r.fac.started)
	}
	if !slices.ContainsFunc(res.Notes, func(n string) bool {
		return strings.Contains(n, "wait for an Editor") || strings.Contains(n, "waits for an Editor")
	}) {
		t.Fatalf("the sync says why it waits: %v", res.Notes)
	}
	iss, _ := r.svc.Store.ByGitHub(ctx(t), repo, 32)
	if !slices.Contains(iss.Labels, board.LabelReady) || iss.RequestID != "" {
		t.Fatalf("the card stays ready: %+v", iss)
	}
	if _, err := r.svc.Sync(ctx(t), r.p, r.me); err != nil {
		t.Fatal(err)
	}
	if len(r.fac.started) != 1 {
		t.Fatalf("an Editor's sync collects it: %v", r.fac.started)
	}
}

func TestMarkingACardReadyLabelsItOnGitHubAndHandsItToTheFactory(t *testing.T) {
	r := newRig(t, repo)
	iss := r.create(t, "Hand me over")
	client := board.Actor{Email: "kim@example.com"}
	if _, err := r.svc.MarkReady(ctx(t), r.p, client, iss.ID, true); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("only an Editor hands a task over: %v", err)
	}
	r.set(t, board.AutoReady, false)
	out, err := r.svc.MarkReady(ctx(t), r.p, r.me, iss.ID, true)
	if err != nil || !slices.Contains(out.Issue.Labels, board.LabelReady) || len(r.fac.started) != 0 {
		t.Fatalf("with collecting off the card stays ready: %+v %v", out, err)
	}
	if remote := r.gh.issues[out.Issue.GitHub.Number]; !slices.Contains(remote.Labels, board.LabelReady) {
		t.Fatalf("the label reaches GitHub: %v", remote.Labels)
	}
	r.set(t, board.AutoReady, true)
	if out, err = r.svc.MarkReady(ctx(t), r.p, r.me, iss.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(r.fac.started) != 1 || out.Issue.RequestID == "" || slices.Contains(out.Issue.Labels, board.LabelReady) {
		t.Fatalf("marking ready collects the card at once: %+v started=%v", out.Issue, r.fac.started)
	}
	if _, err := r.svc.MarkReady(ctx(t), r.p, r.me, iss.ID, true); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("a card with a conversation is not handed over twice: %v", err)
	}
}
