package ui_test

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type fakeGitHub struct {
	mu       sync.Mutex
	creates  []board.IssueInput
	closed   map[int]bool
	listed   []board.GHIssue
	comments []string
}

func (g *fakeGitHub) CreateIssue(_ context.Context, repo string, in board.IssueInput) (board.GHIssue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.creates = append(g.creates, in)
	n := 40 + len(g.creates)
	return board.GHIssue{Number: n, NodeID: fmt.Sprintf("I_%d", n), Title: in.Title, Body: in.Body, State: "open", Labels: in.Labels,
		URL: fmt.Sprintf("https://github.com/%s/issues/%d", repo, n), UpdatedAt: time.Now().UTC().Truncate(time.Second)}, nil
}

func (g *fakeGitHub) UpdateIssue(_ context.Context, _ string, n int, in board.IssueInput) (board.GHIssue, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed == nil {
		g.closed = map[int]bool{}
	}
	g.closed[n] = in.State == "closed"
	return board.GHIssue{Number: n, Title: in.Title, State: in.State, UpdatedAt: time.Now().UTC().Truncate(time.Second).Add(time.Second)}, nil
}

func (g *fakeGitHub) ListChanged(context.Context, string, board.ListQuery) (board.ListPage, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return board.ListPage{Issues: g.listed}, nil
}

func (g *fakeGitHub) PullRequest(context.Context, string, int) (board.GHPull, error) {
	return board.GHPull{}, fmt.Errorf("no pull requests")
}

func (g *fakeGitHub) Checks(context.Context, string, string) (board.GHChecks, error) {
	return board.GHChecks{}, nil
}

func (g *fakeGitHub) CommentIssue(_ context.Context, _ string, n int, body string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.comments = append(g.comments, fmt.Sprintf("%d: %s", n, body))
	return nil
}

func (g *fakeGitHub) PullComments(context.Context, string, int, time.Time) ([]board.GHComment, error) {
	return nil, nil
}

type boardCard struct {
	ID         string   `json:"id"`
	Number     int      `json:"number"`
	Title      string   `json:"title"`
	Column     string   `json:"column"`
	Assignee   string   `json:"assignee"`
	Labels     []string `json:"labels"`
	RequestID  string   `json:"requestId"`
	Confidence int      `json:"confidence"`
	GitHub     *struct {
		Number int    `json:"number"`
		URL    string `json:"url"`
	} `json:"github"`
	CreatedBy string `json:"createdBy"`
	Mine      bool   `json:"mine"`
	Run       *struct {
		Stage   int    `json:"stage"`
		Words   string `json:"words"`
		Running bool   `json:"running"`
		Needs   string `json:"needs"`
	} `json:"run"`
}

type boardPayload struct {
	Project    string `json:"project"`
	Repository string `json:"repository"`
	CanEdit    bool   `json:"canEdit"`
	CanCreate  bool   `json:"canCreate"`
	View       string `json:"view"`
	Role       string `json:"role"`
	Total      int    `json:"total"`
	Columns    []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Automations []struct {
			Key     string `json:"key"`
			Label   string `json:"label"`
			Enabled bool   `json:"enabled"`
		} `json:"automations"`
		Cards []boardCard `json:"cards"`
	} `json:"columns"`
	Assignees []struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	} `json:"assignees"`
}

type createdPayload struct {
	Issue    boardCard `json:"issue"`
	Warnings []string  `json:"warnings"`
}

func (a *app) withBoard(t *testing.T, gh board.GitHub, read func(string) (ghissue.Issue, error)) {
	t.Helper()
	a.boardServer(t, gh, read, 0)
}

// boardServer registers bakery-blog on acme/bakery and serves it with the board over gh. every is the server's
// background board sync period (0 keeps the default of two minutes).
func (a *app) boardServer(t *testing.T, gh board.GitHub, read func(string) (ghissue.Issue, error), every time.Duration) *ui.Server {
	t.Helper()
	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	if err := a.home.RegisterProject(record.ConnectedProject{Name: "bakery-blog", RepoDir: repo, Repository: "acme/bakery", DefaultBranch: "main", StagingBranch: "staging"}); err != nil {
		t.Fatal(err)
	}
	svc := board.NewService(a.home.DB, gh)
	svc.MinSyncInterval = 0
	fake := filepath.Join(filepath.Dir(a.calls), "t12")
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: fake, ReadIssue: read, Board: svc, BoardSyncEvery: every}
	a.srv = srv.Handler()
	t.Cleanup(srv.Close)
	return srv
}

func TestBoardCreateAppearsInBacklogAndOnGitHubAndMoveStartsTheFactory(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "client")
	gh := &fakeGitHub{}
	a.withBoard(t, gh, func(ref string) (ghissue.Issue, error) {
		return ghissue.Issue{Ref: ref, Repo: "acme/bakery", Number: 41, Title: "Add wish list", Body: "Let readers save posts.", State: "open", Author: "lan"}, nil
	})
	path := "/api/p/bakery-blog/board"

	empty := decode[boardPayload](t, a.get(path, op))
	if empty.Project != "bakery-blog" || empty.Repository != "acme/bakery" || !empty.CanEdit || empty.Total != 0 || len(empty.Columns) != 4 {
		t.Fatalf("empty board: %+v", empty)
	}
	var names []string
	for _, c := range empty.Columns {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "Backlog,Implement,Verify,Done" {
		t.Fatalf("columns = %v", names)
	}
	var labels []string
	for _, c := range empty.Columns {
		for _, au := range c.Automations {
			labels = append(labels, c.ID+":"+au.Label)
		}
	}
	for _, want := range []string{"backlog:Listens to GitHub issues", "backlog:Plans new tasks", "implement:Runs the Implement agent",
		"verify:Addresses pull request comments", "verify:Fixes failing status checks", "done:Closes tasks when pull requests merge"} {
		found := false
		for _, l := range labels {
			found = found || l == want
		}
		if !found {
			t.Fatalf("automation %q missing from %v", want, labels)
		}
	}

	if rec := a.post(path+"/issues", url.Values{"title": {"Add wish list"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("a Viewer created an issue: %d", rec.Code)
	}
	if rec := a.post(path+"/issues", url.Values{"title": {"  "}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty title: %d %s", rec.Code, rec.Body.String())
	}
	rec := a.post(path+"/issues", url.Values{"title": {"Add wish list"}, "body": {"Let readers save posts."}, "labels": {"feature, ux"}, "assignee": {"lan@example.com"}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	created := decode[createdPayload](t, rec)
	if created.Issue.Column != "backlog" || created.Issue.GitHub == nil || created.Issue.GitHub.Number != 41 || len(created.Warnings) != 0 {
		t.Fatalf("created = %+v", created)
	}
	if len(gh.creates) != 1 || gh.creates[0].Title != "Add wish list" || strings.Join(gh.creates[0].Labels, ",") != "feature,ux" {
		t.Fatalf("GitHub received %+v", gh.creates)
	}
	page := decode[boardPayload](t, a.get(path, viewer))
	if page.Total != 1 || len(page.Columns[0].Cards) != 1 || page.Columns[0].Cards[0].Title != "Add wish list" || page.CanEdit {
		t.Fatalf("backlog = %+v", page)
	}

	id := created.Issue.ID
	if rec := a.post(path+"/issues/"+id, url.Values{"action": {"move"}, "column": {"implement"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("a Viewer moved a card: %d", rec.Code)
	}
	if rec := a.post(path+"/issues/"+id, url.Values{"action": {"move"}, "column": {"sideways"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad column: %d", rec.Code)
	}
	rec = a.post(path+"/issues/"+id, url.Values{"action": {"move"}, "column": {"implement"}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("move: %d %s", rec.Code, rec.Body.String())
	}
	moved := decode[createdPayload](t, rec)
	if moved.Issue.Column != "implement" || moved.Issue.RequestID == "" || moved.Issue.Assignee != "lan@example.com" || len(moved.Warnings) != 0 {
		t.Fatalf("moved = %+v", moved)
	}
	calls := a.callsAfter(1, op, "/api/home")
	if !strings.Contains(calls[0], "ask|") || !strings.Contains(calls[0], "|--issue|acme/bakery#41|") || !strings.Contains(calls[0], "|--id|"+moved.Issue.RequestID+"|") {
		t.Fatalf("the move must start the factory through the start path, got: %s", calls[0])
	}

	detail := decode[struct {
		Card struct {
			RequestID string `json:"requestId"`
		} `json:"card"`
		ConfidenceParts []struct {
			Name string `json:"name"`
		} `json:"confidenceParts"`
		History []struct {
			Summary string `json:"summary"`
		} `json:"history"`
	}](t, a.get(path+"/issues/"+id, op))
	if detail.Card.RequestID != moved.Issue.RequestID || len(detail.ConfidenceParts) != 4 || len(detail.History) < 3 {
		t.Fatalf("detail = %+v", detail)
	}

	if rec := a.post(path+"/issues/"+id, url.Values{"action": {"move"}, "column": {"done"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("done: %d %s", rec.Code, rec.Body.String())
	}
	if !gh.closed[41] {
		t.Fatalf("moving to Done must close the GitHub issue: %v", gh.closed)
	}
	if rec := a.post(path+"/automations", url.Values{"key": {"plan"}, "enabled": {"1"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("a Viewer toggled an automation: %d", rec.Code)
	}
	if rec := a.post(path+"/automations", url.Values{"key": {"plan"}, "enabled": {"1"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("toggle: %d %s", rec.Code, rec.Body.String())
	}
	page = decode[boardPayload](t, a.get(path, op))
	planOn := false
	for _, au := range page.Columns[0].Automations {
		if au.Key == "plan" {
			planOn = au.Enabled
		}
	}
	if !planOn {
		t.Fatalf("the plan automation must be on after the toggle: %+v", page.Columns[0].Automations)
	}
	if rec := a.get("/api/p/florist/board", viewer); rec.Code != http.StatusNotFound {
		t.Fatalf("a board of a project the viewer cannot see: %d", rec.Code)
	}
}

func TestBoardFollowsGitHubWebhooksWithoutASession(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	srv := a.boardServer(t, &fakeGitHub{}, nil, -1)
	body := func(repo string, n int, title string) []byte {
		return []byte(fmt.Sprintf(`{"action":"opened","repository":{"full_name":%q},"issue":{"number":%d,"node_id":"I_%d","title":%q,"body":"It crashes.","state":"open","html_url":"https://github.com/acme/bakery/issues/%d","updated_at":"2026-11-28T10:00:00Z","labels":[{"name":"bug"}],"assignees":[]}}`, repo, n, n, title, n))
	}

	res, err := srv.BoardEvent(context.Background(), "issues", body("acme/bakery", 7, "Reported on GitHub"))
	if err != nil || res.Imported != 1 || res.Ignored != "" {
		t.Fatalf("issues event: %+v %v", res, err)
	}
	page := decode[boardPayload](t, a.get("/api/p/bakery-blog/board", op))
	if page.Total != 1 || page.Columns[0].Cards[0].Title != "Reported on GitHub" || page.Columns[0].Cards[0].GitHub == nil || page.Columns[0].Cards[0].GitHub.Number != 7 {
		t.Fatalf("the webhook must put the issue in Backlog: %+v", page)
	}
	if res, err = srv.BoardEvent(context.Background(), "issues", body("acme/unknown", 1, "x")); err != nil || res.Ignored == "" {
		t.Fatalf("a repository no project owns is ignored: %+v %v", res, err)
	}
	if res, err = srv.BoardEvent(context.Background(), "push", []byte(`{}`)); err != nil || res.Ignored == "" {
		t.Fatalf("an event the board does not follow is ignored: %+v %v", res, err)
	}
}

func TestBoardSyncsInTheBackgroundOnASelfHostedServer(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	gh := &fakeGitHub{listed: []board.GHIssue{{Number: 12, Title: "Arrived while nobody watched", State: "open", URL: "https://github.com/acme/bakery/issues/12", UpdatedAt: time.Now().UTC().Add(-time.Hour).Truncate(time.Second)}}}
	a.boardServer(t, gh, nil, 50*time.Millisecond)

	deadline := time.Now().Add(20 * time.Second)
	for {
		page := decode[boardPayload](t, a.get("/api/p/bakery-blog/board", op))
		if page.Total == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the background loop never imported the GitHub issue")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A client asks for work: they file tickets and comment, and see the board, but they neither run the factory nor
// change how the board automates it. The server says no, whatever the page offers.
func TestBoardAClientOnlyLooksAndAPMFilesTicketsButNeverRunsTheFactory(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ada := a.member(op, "ada@example.com", "florist", "pm")
	kim := a.member(op, "kim@example.com", "florist", "pm")
	viewer := a.member(op, "vee@example.com", "florist", "pm")
	a.post("/api/teams", url.Values{"name": {"Bakery"}}, ada)
	if rec := a.post("/api/t/bakery/projects", url.Values{"project": {"bakery-blog"}}, ada); rec.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", rec.Code, rec.Body.String())
	}
	for _, member := range []struct{ email, role, session string }{{"kim@example.com", "client", kim}, {"vee@example.com", "pm", viewer}} {
		email, role := member.email, member.role
		if rec := a.post("/api/t/bakery/members/invite", url.Values{"email": {email}, "role": {role}}, ada); rec.Code != http.StatusOK {
			t.Fatalf("invite %s as %s: %d %s", email, role, rec.Code, rec.Body.String())
		}
		a.acceptTeamInvitation("bakery", email, ada, member.session)
	}
	gh := &fakeGitHub{}
	a.withBoard(t, gh, func(ref string) (ghissue.Issue, error) {
		return ghissue.Issue{Ref: ref, Repo: "acme/bakery", Number: 41, Title: "Gift card option", Body: "Customers ask for it.", State: "open", Author: "lan"}, nil
	})
	path := "/api/p/bakery-blog/board"

	// The plan automation would start a conversation for a card an Editor files; for a client it must not.
	if rec := a.post(path+"/automations", url.Values{"key": {"plan"}, "enabled": {"1"}}, ada); rec.Code != http.StatusOK {
		t.Fatalf("plan automation on: %d %s", rec.Code, rec.Body.String())
	}

	page := decode[boardPayload](t, a.get(path, kim))
	if page.CanEdit || page.CanCreate || page.View != "client" {
		t.Fatalf("a client's board: canEdit=%v canCreate=%v view=%q role=%q", page.CanEdit, page.CanCreate, page.View, page.Role)
	}
	if rec := a.post(path+"/issues", url.Values{"title": {"Nope"}}, kim); rec.Code != http.StatusForbidden {
		t.Fatalf("a client filed a ticket: %d", rec.Code)
	}
	if v := decode[boardPayload](t, a.get(path, viewer)); !v.CanCreate || v.CanEdit {
		t.Fatalf("a PM's board lets them file tickets but not run the factory: %+v", v)
	}

	shot := pngBytes(t, color.RGBA{R: 200, A: 255})
	rec := a.postMultipart(path+"/issues", map[string]string{"title": "Gift card option", "body": "Customers ask for it.", "kind": "feedback", "assignee": "lan@example.com"}, []uploadFile{{name: "idea.png", data: shot}}, viewer)
	if rec.Code != http.StatusOK {
		t.Fatalf("a PM's ticket: %d %s", rec.Code, rec.Body.String())
	}
	created := decode[createdPayload](t, rec)
	if created.Issue.Column != "backlog" || created.Issue.RequestID != "" || created.Issue.CreatedBy != "vee@example.com" || !created.Issue.Mine ||
		created.Issue.GitHub == nil || len(created.Warnings) != 0 || created.Issue.Assignee != "" {
		t.Fatalf("created = %+v", created)
	}
	if len(gh.creates) != 1 || gh.creates[0].Title != "Gift card option" || strings.Join(gh.creates[0].Labels, ",") != "feedback" {
		t.Fatalf("the ticket must become a GitHub issue labelled feedback: %+v", gh.creates)
	}
	if raw, _ := os.ReadFile(a.calls); len(raw) != 0 {
		t.Fatalf("a PM's ticket started the factory: %s", raw)
	}
	id := created.Issue.ID

	for name, form := range map[string]url.Values{
		"move":   {"action": {"move"}, "column": {"implement"}},
		"assign": {"action": {"assign"}, "assignee": {"agent:implement"}},
		"edit":   {"action": {"edit"}, "title": {"Rewritten"}},
	} {
		if rec := a.post(path+"/issues/"+id, form, viewer); rec.Code != http.StatusForbidden {
			t.Fatalf("a PM's %s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if rec := a.post(path+"/automations", url.Values{"key": {"implement"}, "enabled": {"0"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("a client changed an automation: %d", rec.Code)
	}
	if after := decode[boardPayload](t, a.get(path, ada)); after.Columns[0].Cards[0].Title != "Gift card option" || len(after.Columns[1].Cards) != 0 {
		t.Fatalf("a refused change must leave the board as it was: %+v", after.Columns)
	}

	if rec := a.post(path+"/issues/"+id+"/comments", url.Values{"text": {"Our shop opens in March."}}, viewer); rec.Code != http.StatusOK {
		t.Fatalf("a PM's comment: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post(path+"/issues/"+id+"/comments", url.Values{"text": {"Hello"}}, kim); rec.Code != http.StatusForbidden {
		t.Fatalf("a client commented: %d", rec.Code)
	}
	if rec := a.post(path+"/issues/"+id+"/comments", url.Values{"text": {"  "}}, viewer); rec.Code != http.StatusBadRequest {
		t.Fatalf("an empty comment: %d", rec.Code)
	}
	if len(gh.comments) != 1 || !strings.Contains(gh.comments[0], "March") {
		t.Fatalf("the comment must reach the GitHub issue: %v", gh.comments)
	}

	detail := decode[struct {
		CanEdit   bool `json:"canEdit"`
		CanCreate bool `json:"canCreate"`
		Images    []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"images"`
		Comments []struct {
			By   string `json:"by"`
			Text string `json:"text"`
		} `json:"comments"`
	}](t, a.get(path+"/issues/"+id, viewer))
	if detail.CanEdit || !detail.CanCreate || len(detail.Images) != 1 || detail.Images[0].Name != "idea.png" || len(detail.Comments) != 1 || detail.Comments[0].By != "vee@example.com" {
		t.Fatalf("detail = %+v", detail)
	}
	img := a.get(detail.Images[0].URL, viewer)
	if img.Code != http.StatusOK || img.Header().Get("Content-Type") != "image/png" || !bytes.Equal(img.Body.Bytes(), shot) || img.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("the screenshot: %d %q", img.Code, img.Header().Get("Content-Type"))
	}
	if rec := a.get(path+"/issues/"+id+"/images/7", viewer); rec.Code != http.StatusNotFound {
		t.Fatalf("a screenshot that is not there: %d", rec.Code)
	}

	// The team starts it: the card moves, the factory gets the screenshot, and the board then shows the run.
	moved := a.post(path+"/issues/"+id, url.Values{"action": {"move"}, "column": {"implement"}}, ada)
	if moved.Code != http.StatusOK {
		t.Fatalf("the team starts the ticket: %d %s", moved.Code, moved.Body.String())
	}
	started := decode[createdPayload](t, moved)
	if started.Issue.RequestID == "" {
		t.Fatalf("moving to Implement must start a conversation: %+v", started)
	}
	if calls := a.callsAfter(0, op, "/api/home"); len(calls) != 1 || !strings.Contains(calls[0], "--image") {
		t.Fatalf("the ticket's screenshot must go to the factory with the start: %v", calls)
	}
	// The fake t12 writes no record, so the conversation the start path named is opened here as the real one would be.
	a.openedOnBakery(t, started.Issue.RequestID, "lan@example.com")
	team := decode[boardPayload](t, a.get(path, ada))
	card := team.Columns[1].Cards[0]
	if card.Run == nil || card.Run.Words == "" || card.RequestID != started.Issue.RequestID {
		t.Fatalf("an Editor's card must show its run: %+v", card)
	}
	if card.Run.Stage != 0 || card.Run.Needs != "reply" || card.Run.Running {
		t.Fatalf("a conversation still being agreed asks the team for a reply: %+v", card.Run)
	}
	// The client follows a ticket's run in their own words, but nothing is asked of them in a conversation the team opened.
	if mine := decode[boardPayload](t, a.get(path, kim)).Columns[1].Cards[0]; mine.Mine || mine.Run == nil || mine.Run.Needs != "" || mine.Run.Words != "The team is working out the details" {
		t.Fatalf("the client's view of a started ticket: %+v", mine)
	}
}
