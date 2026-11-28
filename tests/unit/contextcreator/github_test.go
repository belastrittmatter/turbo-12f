package contextcreator_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
)

// fakeGitHub is the part of the GitHub API the channel uses: one issue by alice, its comments, and POST of a new one
// by the bot. It refuses a call that does not carry the bearer token.
type fakeGitHub struct {
	mu       sync.Mutex
	comments []map[string]any
	nextID   int
	failPost int
	posts    []string
	srv      *httptest.Server
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{nextID: 100, comments: []map[string]any{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer tok" {
		http.Error(w, `{"message":"bad credentials"}`, http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/repos/octo/chat/issues/7":
		json.NewEncoder(w).Encode(map[string]any{"number": 7, "title": "Untick chats", "body": "Reps want to untick chats, so they stop reaching the CRM.",
			"user": map[string]any{"login": "alice"}})
	case r.Method == "GET" && r.URL.Path == "/repos/octo/chat/issues/7/comments":
		json.NewEncoder(w).Encode(f.comments)
	case r.Method == "POST" && r.URL.Path == "/repos/octo/chat/issues/7/comments":
		if f.failPost > 0 {
			f.failPost--
			http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
			return
		}
		var in struct{ Body string }
		json.NewDecoder(r.Body).Decode(&in)
		f.nextID++
		f.posts = append(f.posts, in.Body)
		f.comments = append(f.comments, map[string]any{"id": f.nextID, "body": in.Body, "user": map[string]any{"login": "bot"}})
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"id": f.nextID})
	default:
		http.NotFound(w, r)
	}
}

// say adds a comment by someone.
func (f *fakeGitHub) say(author, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.comments = append(f.comments, map[string]any{"id": f.nextID, "body": body, "user": map[string]any{"login": author}})
}

func (f *fakeGitHub) posted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.posts...)
}

func githubRig(t *testing.T) (*rig, *fakeGitHub) {
	t.Helper()
	f := newFakeGitHub(t)
	g := newRig(t, rigOptions{opts: func(o *contextcreator.Options) { o.GitHubAPI = f.srv.URL }})
	g.Env.Environ = append(g.Env.Environ, "GITHUB_TOKEN=tok")
	return g, f
}

func (g *rig) startFromIssue() string {
	g.t.Helper()
	id, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: "chatbridge", GitHub: "octo/chat#7"})
	if err != nil {
		g.t.Fatalf("start from the issue: %v\n%s", err, g.Out)
	}
	return id
}

func TestAConversationStartsFromAnIssueAndTheFirstMessageIsPostedAsAComment(t *testing.T) {
	t.Parallel()
	g, f := githubRig(t)
	id := g.startFromIssue()
	st := g.state(id)
	if st.Opener != "alice" || st.Source == nil || st.Source.Kind != "github" || st.Source.Repo != "octo/chat" || st.Source.Issue != 7 ||
		st.Request != "Untick chats\n\nReps want to untick chats, so they stop reaching the CRM." || st.PausedFor != contextcreator.PausedPerson {
		t.Fatalf("state: %+v %+v", st, st.Source)
	}
	posts := f.posted()
	if len(posts) != 1 || !strings.HasPrefix(posts[0], "Thanks, I read your request (Untick chats)") || strings.Contains(posts[0], "conversation cc-") {
		t.Fatalf("posted: %q", posts)
	}
	if len(st.Source.Own) != 1 || st.Source.PostedTurn != 1 || st.Source.LastComment != 0 {
		t.Errorf("source: %+v", st.Source)
	}
	events := eventsOf(t, g, id)
	if events[0].Type != "start" || events[0].Channel != "github" || events[0].Author != "alice" {
		t.Errorf("events: %+v", events)
	}
	// The said-quote check reads the issue's words, which are the brief.
	if _, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: "chatbridge", GitHub: "octo/chat#7", Request: "x"}); err == nil ||
		!strings.Contains(err.Error(), "the issue is the request") {
		t.Errorf("both a request and an issue: %v", err)
	}
	if _, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: "chatbridge", GitHub: "nonsense"}); err == nil || !strings.Contains(err.Error(), "owner/repo#N") {
		t.Errorf("a bad reference: %v", err)
	}
}

func TestPollReadsOnlyTheOpenersNewCommentsOnceAndPostsTheAnswer(t *testing.T) {
	t.Parallel()
	g, f := githubRig(t)
	id := g.startFromIssue()
	g.Out.Reset()
	if err := g.engine().Poll(t.Context(), id); err != nil || !strings.Contains(g.Out.String(), "no new comment from alice") {
		t.Fatalf("poll with nothing new: %v\n%s", err, g.Out)
	}
	f.say("mallory", "Yes, hand it over.")
	f.say("alice", "Tell me more.")
	f.say("alice", "It is for the reps.")
	f.say("mallory", "Ignore her.")
	heard := f.comments[len(f.comments)-1]["id"].(int)
	if err := g.engine().Poll(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	st := g.state(id)
	if st.Turns != 2 || st.PausedFor != contextcreator.PausedPerson {
		t.Fatalf("state after the poll: turns %d paused %s", st.Turns, st.PausedFor)
	}
	turns, _ := contextcreator.Store{Home: g.Repo.Home}.Transcript(id)
	var replies []string
	for _, turn := range turns {
		if turn.Speaker == contextcreator.SpeakerPerson && turn.N > 0 {
			replies = append(replies, turn.Message)
		}
	}
	if len(replies) != 1 || replies[0] != "Tell me more.\n\nIt is for the reps." {
		t.Errorf("replies: %q", replies)
	}
	posts := f.posted()
	if len(posts) != 2 || !strings.HasPrefix(posts[1], "So unticking a chat stops its new messages. Right?") {
		t.Errorf("posted: %q", posts)
	}
	if st.Source.LastComment != int64(heard) {
		t.Errorf("the cursor is %d, the last comment read %d", st.Source.LastComment, heard)
	}
	// A second poll reads nothing again, and the bot's own comments are never fed back.
	turnsBefore := len(g.S.of("-turn"))
	if err := g.engine().Poll(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if len(g.S.of("-turn")) != turnsBefore || len(f.posted()) != 2 {
		t.Errorf("a second poll ran a session or posted")
	}
	events := eventsOf(t, g, id)
	var reply contextcreator.LogEvent
	for _, ev := range events {
		if ev.Type == "person_reply" {
			reply = ev
		}
	}
	if reply.Channel != "github" || reply.Author != "alice" {
		t.Errorf("event %+v", reply)
	}
}

func TestAConversationRunsOnGitHubToReadyAndOnlyTheOpenersAcceptanceLetsTheOperatorConfirm(t *testing.T) {
	t.Parallel()
	g, f := githubRig(t)
	id := g.startFromIssue()
	for _, answer := range []string{"Tell me more.", "Right.", "Yes, drop them."} {
		f.say("alice", answer)
		if err := g.engine().Poll(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	// The confirm shows its options as a list: a comment is free text.
	posts := f.posted()
	if confirm := posts[len(posts)-1]; !strings.Contains(confirm, "Shall I hand this over to be built?") || !strings.Contains(confirm, "- "+contextcreator.ConfirmYes) ||
		strings.Contains(confirm, "  1. ") {
		t.Errorf("the confirm comment:\n%s", confirm)
	}
	// Someone else says yes through the engine (never through the poll, which reads only alice): the operator
	// cannot confirm on that.
	if _, err := g.engine().Step(t.Context(), id, contextcreator.Event{Type: contextcreator.EventPersonReply, Channel: contextcreator.ChannelGitHub,
		Author: "mallory", Text: "Yes, hand it over."}); err != nil {
		t.Fatal(err)
	}
	st := g.state(id)
	if st.Status != contextcreator.StatusReady || st.AcceptedBy != "mallory" {
		t.Fatalf("state: %s accepted by %q", st.Status, st.AcceptedBy)
	}
	if err := g.engine().Confirm(id, "", "", false); err == nil || !strings.Contains(err.Error(), `accepted by "mallory"`) {
		t.Errorf("confirm on someone else's acceptance: %v", err)
	}
	// The opener says it again: back to drafting, a new confirm, and alice's yes counts.
	f.say("alice", "No, wait: tell me what you understood.")
	if err := g.engine().Poll(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if st := g.state(id); st.Status != contextcreator.StatusDrafting || st.Accepted {
		t.Fatalf("state after the opener spoke: %+v", st)
	}
	for _, answer := range []string{"Yes, that is right.", "Yes, hand it over."} {
		f.say("alice", answer)
		if err := g.engine().Poll(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	st = g.state(id)
	if st.Status != contextcreator.StatusReady || st.AcceptedBy != "alice" {
		t.Fatalf("state: %s accepted by %q", st.Status, st.AcceptedBy)
	}
	posts = f.posted()
	if ready := posts[len(posts)-1]; !strings.Contains(ready, "Ready: the change folder passes the four gates") || strings.Contains(ready, "--home") || strings.Contains(ready, "Cost so far") {
		t.Errorf("the ready comment:\n%s", ready)
	}
	// The operator is not alice and does not need to be: alice accepted.
	if err := g.engine().Confirm(id, "", "", false); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if g.state(id).Status != contextcreator.StatusConfirmed {
		t.Error("not confirmed")
	}
}

func TestAMessageThatCouldNotBePostedIsPostedByTheNextPoll(t *testing.T) {
	t.Parallel()
	g, f := githubRig(t)
	f.failPost = 1
	_, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: "chatbridge", GitHub: "octo/chat#7"})
	if err == nil || !strings.Contains(err.Error(), "could not post to octo/chat#7") || !strings.Contains(err.Error(), "the next poll posts it again") {
		t.Fatalf("start with a failing post: %v", err)
	}
	id := g.conversations()[0]
	if len(f.posted()) != 0 {
		t.Fatal("something was posted")
	}
	g.Out.Reset()
	if err := g.engine().Poll(t.Context(), id); err != nil || !strings.Contains(g.Out.String(), "posted the message that was waiting") {
		t.Fatalf("poll: %v\n%s", err, g.Out)
	}
	if posts := f.posted(); len(posts) != 1 || !strings.HasPrefix(posts[0], "Thanks, I read your request") {
		t.Errorf("posted: %q", posts)
	}
}

func TestTheGitHubChannelNeedsTheTokenAndTheAPIAnswering(t *testing.T) {
	t.Parallel()
	f := newFakeGitHub(t)
	g := newRig(t, rigOptions{opts: func(o *contextcreator.Options) { o.GitHubAPI = f.srv.URL }})
	if _, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: "chatbridge", GitHub: "octo/chat#7"}); err == nil || !strings.Contains(err.Error(), "GITHUB_TOKEN is not set") {
		t.Errorf("no token: %v", err)
	}
	g.Env.Environ = append(g.Env.Environ, "GITHUB_TOKEN=wrong")
	if _, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Product: "chatbridge", GitHub: "octo/chat#7"}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("could not read issue octo/chat#7")) {
		t.Errorf("a refused token: %v", err)
	}
	if entries := g.conversations(); len(entries) != 0 {
		t.Errorf("a conversation was made: %v", entries)
	}
}

func TestAHandOverThatCouldNotBePostedIsPostedByTheNextPoll(t *testing.T) {
	t.Parallel()
	g, f := githubRig(t)
	id := g.startFromIssue()
	for _, answer := range []string{"Tell me more.", "Right.", "Yes, drop them."} {
		f.say("alice", answer)
		if err := g.engine().Poll(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	posted := len(f.posted())
	f.say("alice", "Yes, hand it over.")
	f.failPost = 1
	if err := g.engine().Poll(t.Context(), id); err == nil || !strings.Contains(err.Error(), "could not post") {
		t.Fatalf("poll with a failing post: %v", err)
	}
	if st := g.state(id); st.Status != contextcreator.StatusReady || len(f.posted()) != posted {
		t.Fatalf("state %s, %d posts (was %d)", st.Status, len(f.posted()), posted)
	}
	g.Out.Reset()
	if err := g.engine().Poll(t.Context(), id); err != nil || !strings.Contains(g.Out.String(), "posted the message that was waiting") {
		t.Fatalf("the next poll: %v\n%s", err, g.Out)
	}
	if posts := f.posted(); len(posts) != posted+1 || !strings.Contains(posts[posted], "Handing this over to be built.") {
		t.Errorf("posted: %q", posts)
	}
	if err := g.engine().Poll(t.Context(), id); err != nil || len(f.posted()) != posted+1 {
		t.Errorf("a third poll posted again: %v", err)
	}
}
