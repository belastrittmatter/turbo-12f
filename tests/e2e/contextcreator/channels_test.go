package contextcreator

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A small GitHub: one issue by alice and its comments. It refuses a call without the bearer token.
type github struct {
	mu       sync.Mutex
	comments []map[string]any
	next     int
}

func (g *github) say(author, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.next++
	g.comments = append(g.comments, map[string]any{"id": g.next, "body": body, "user": map[string]any{"login": author}})
}

func (g *github) bodies(author string) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for _, c := range g.comments {
		if c["user"].(map[string]any)["login"] == author {
			out = append(out, c["body"].(string))
		}
	}
	return out
}

func newGitHub(t *testing.T) (*github, string) {
	t.Helper()
	g := &github{next: 100, comments: []map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "{}", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/repos/octo/chat/issues/7":
			json.NewEncoder(w).Encode(map[string]any{"number": 7, "title": "Untick chats", "body": "Reps want to untick chats, so they stop reaching the CRM.",
				"user": map[string]any{"login": "alice"}})
		case r.Method == "GET" && r.URL.Path == "/repos/octo/chat/issues/7/comments":
			json.NewEncoder(w).Encode(g.comments)
		case r.Method == "POST" && r.URL.Path == "/repos/octo/chat/issues/7/comments":
			var in struct{ Body string }
			json.NewDecoder(r.Body).Decode(&in)
			g.next++
			g.comments = append(g.comments, map[string]any{"id": g.next, "body": in.Body, "user": map[string]any{"login": "bot"}})
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{"id": g.next})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return g, srv.URL
}

// The GitHub channel with the real binary: the conversation starts from an issue, the Context creator's messages
// are comments, the opener's comments (and only theirs) are the replies, and `confirm` follows the opener's accept.
func TestAConversationStartsFromAnIssueIsPolledAndConfirmedWithTheRealBinary(t *testing.T) {
	t.Parallel()
	hub, api := newGitHub(t)
	p := newProject(t, "GITHUB_TOKEN=tok")
	api = []string{"--github-api-base", api}[1]
	start := p.cc("", "start", "--repo", p.Repo, "--product", "chatbridge", "--github", "octo/chat#7", "--github-api-base", api)
	id := p.conversation()
	st := p.state(id)
	src := st["source"].(map[string]any)
	if st["opener"] != "alice" || src["kind"] != "github" || src["repo"] != "octo/chat" || src["issue"] != float64(7) {
		t.Fatalf("state %v", st)
	}
	if !strings.Contains(start.Stdout, "Thanks, I read your request (Untick chats)") {
		t.Errorf("start output:\n%s", start.Stdout)
	}
	if bot := hub.bodies("bot"); len(bot) != 1 || !strings.HasPrefix(bot[0], "Thanks, I read your request (Untick chats)") {
		t.Fatalf("the bot's comments: %q", bot)
	}
	poll := func(want string) {
		t.Helper()
		r := p.cc("", "poll", "--id", id, "--github-api-base", api)
		if !strings.Contains(r.Stdout, want) {
			t.Errorf("poll output lacks %q:\n%s", want, r.Stdout)
		}
	}
	poll("no new comment from alice")
	hub.say("mallory", "Yes, hand it over.")
	for _, answer := range []string{"Tell me more.", "Right.", "Yes, drop them."} {
		hub.say("alice", answer)
		poll("read 1 new comment(s) and answered")
	}
	hub.say("alice", "Yes, hand it over.")
	r := p.cc("", "poll", "--all", "--github-api-base", api)
	if !strings.Contains(r.Stdout, id+": read 1 new comment(s) and answered") {
		t.Errorf("poll --all:\n%s", r.Stdout)
	}
	st = p.state(id)
	if st["status"] != "ready" || st["accepted_by"] != "alice" {
		t.Fatalf("state %v", st)
	}
	bot := hub.bodies("bot")
	if ready := bot[len(bot)-1]; !strings.Contains(ready, "Handing this over to be built.") || !strings.Contains(ready, "Ready: the change folder passes the four gates") {
		t.Errorf("the last comment of the bot:\n%s", ready)
	}
	for _, c := range bot {
		if strings.Contains(c, "[turn ") || strings.Contains(c, "cc-2") {
			t.Errorf("a comment shows internals:\n%s", c)
		}
	}
	// The operator (not alice) runs confirm: alice's acceptance is what counts.
	git(t, p.Repo, "config", "user.email", "operator@example.com")
	out := p.cc("", "confirm", "--id", id).Stdout
	if !strings.Contains(out, "Confirmed "+id) {
		t.Errorf("confirm output:\n%s", out)
	}
	var kinds []string
	for _, ev := range p.events(id) {
		if ev["type"] == "person_reply" {
			kinds = append(kinds, ev["channel"].(string)+":"+ev["author"].(string))
		}
	}
	if strings.Join(kinds, ",") != strings.Repeat("github:alice,", 4)[:len(strings.Repeat("github:alice,", 4))-1] {
		t.Errorf("person_reply events: %v", kinds)
	}
}

// At the terminal options are numbered and a number picks one; the "yes" of a confirm is accepted by the factory,
// so no turn of the model follows it: the spec writer runs at once.
func TestOptionsAreNumberedAtTheTerminalAndPickingYesOnAConfirmNeedsNoTurnOfTheModel(t *testing.T) {
	t.Parallel()
	p := newProject(t)
	p.cc("", "start", "--repo", p.Repo, "--product", "chatbridge", "--request", "Reps want to untick chats")
	id := p.conversation()
	p.cc("", "reply", "--id", id, "--text", "Tell me more.")
	ask := p.cc("", "reply", "--id", id, "--text", "Right.")
	for _, want := range []string{"Recommended: Yes, drop them", "  1. Yes, drop them", "  2. No, keep them", "Type the number of an option, or answer in your own words."} {
		if !strings.Contains(ask.Stdout, want) {
			t.Errorf("the ask lacks %q:\n%s", want, ask.Stdout)
		}
	}
	confirm := p.cc("", "reply", "--id", id, "--text", "1")
	for _, want := range []string{"Shall I hand this over to be built?", "  1. Yes, hand it over to be built", "  2. No, I want to change something first"} {
		if !strings.Contains(confirm.Stdout, want) {
			t.Errorf("the confirm lacks %q:\n%s", want, confirm.Stdout)
		}
	}
	ready := p.cc("", "reply", "--id", id, "--text", "1")
	for _, want := range []string{"Thank you. I am handing this over to be built.", "Ready: the change folder passes the four gates"} {
		if !strings.Contains(ready.Stdout, want) {
			t.Errorf("the ready output lacks %q:\n%s", want, ready.Stdout)
		}
	}
	st := p.state(id)
	counts := map[string]int{}
	for _, u := range st["usage"].([]any) {
		counts[u.(map[string]any)["kind"].(string)]++
	}
	if st["status"] != "ready" || st["accepted_by"] != "opener@example.com" || counts["turn"] != 4 || counts["spec-writer"] != 1 {
		t.Errorf("state %v, sessions %v", st, counts)
	}
	var options []float64
	for _, ev := range p.events(id) {
		if ev["type"] == "person_reply" {
			if n, ok := ev["option"].(float64); ok {
				options = append(options, n)
			}
		}
	}
	if len(options) != 2 || options[0] != 1 || options[1] != 1 {
		t.Errorf("picked options: %v", options)
	}
}
