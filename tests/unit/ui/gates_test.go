package ui_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	noAI     = "Connect agy or omp under Your connections to start a conversation."
	noGitHub = "Connect GitHub under Your connections to create the project."
)

func TestAPersonWithNoAIConnectedCannotStartOrContinueAConversation(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed@example.com", "bakery-blog", "editor")
	if _, err := connections.Open(a.home).Delete("ed@example.com", connections.Agy); err != nil {
		t.Fatal(err)
	}

	for name, call := range map[string]func() int{
		"start in a project": func() int {
			return a.postCode("/api/conversations", url.Values{"text": {"Compact nav"}, "project": {"bakery-blog"}}, ed, noAI, t)
		},
		"a new project": func() int { return a.postCode("/api/conversations", url.Values{"text": {"A to-do app"}}, ed, noAI, t) },
		"answer":        func() int { return a.postCode("/api/c/"+bakeryReq+"/answer", url.Values{"text": {"yes"}}, ed, noAI, t) },
		"build":         func() int { return a.postCode("/api/c/"+bakeryReq+"/build", nil, ed, noAI, t) },
	} {
		if code := call(); code != http.StatusConflict {
			t.Errorf("%s without an AI = %d, want 409", name, code)
		}
	}
	if _, err := os.Stat(a.calls); !os.IsNotExist(err) {
		t.Fatal("a refused start still ran t12")
	}
	// Reading stays open.
	if rec := a.get("/api/c/"+bakeryReq+"/conversation", ed); rec.Code != http.StatusOK {
		t.Fatalf("reading a conversation without an AI = %d", rec.Code)
	}

	// With an AI connected the same start goes through; an Operator on the factory's own credentials needs none.
	a.connectFake(ed)
	if rec := a.post("/api/conversations", url.Values{"text": {"Compact nav"}, "project": {"bakery-blog"}}, ed); rec.Code != http.StatusOK {
		t.Fatalf("start with an AI = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/conversations", url.Values{"text": {"Footer"}, "project": {"bakery-blog"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("an Operator on shared credentials = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSharedCredentialsDoNotLetARegularUserStartOnTheOperatorsAI(t *testing.T) {
	a := newApp(t) // T12_SHARED_CREDENTIALS=1 for the whole package
	op := a.operator()
	ed := a.member(op, "ed2@example.com", "bakery-blog", "editor")
	if _, err := connections.Open(a.home).Delete("ed2@example.com", connections.Agy); err != nil {
		t.Fatal(err)
	}
	if a.postCode("/api/conversations", url.Values{"text": {"x"}, "project": {"bakery-blog"}}, ed, noAI, t) != http.StatusConflict {
		t.Fatal("a regular user ran on the factory's credentials")
	}
}

func TestANewProjectIsConfirmedOnlyWithTheirOwnGitHubButAnExistingProjectIsNot(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed3@example.com", "bakery-blog", "editor") // has an AI, no GitHub

	// A new project (no project in the conversation's state): the repository would be created for them.
	const newReq = "r-20261130-100000-aaaa"
	if _, err := a.home.Create(newReq, map[string]any{"title": "To-do app", "opened_by": "person:ed3@example.com"}); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/c/"+newReq+"/confirm", url.Values{"name": {"todo-app"}}, ed); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), noGitHub) {
		t.Fatalf("confirm a new project without GitHub = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/projects", url.Values{"name": {"todo-app"}, "type": {"web-app"}}, ed); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), noGitHub) {
		t.Fatalf("create a project without GitHub = %d %s", rec.Code, rec.Body.String())
	}

	// A change in an existing project is not about creating a repository: the conversation's state names its project.
	const oldReq = "r-20261130-100000-bbbb"
	if _, err := a.home.Create(oldReq, map[string]any{"title": "Compact nav", "opened_by": "person:ed3@example.com"}); err != nil {
		t.Fatal(err)
	}
	events, err := a.home.Events(bakeryReq)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := events[1].Detail["repo"].(string)
	putState(t, a.home, oldReq, mustJSON(t, map[string]any{
		"version": 1, "turns": 1, "messages": []any{}, "must_haves": map[string]any{},
		"project": map[string]any{"name": "bakery-blog", "type": "web-blog", "dir": repo, "changes": []string{}, "ids": []string{}},
	}))
	if _, err := a.home.Append(oldReq, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	rec := a.post("/api/c/"+oldReq+"/confirm", url.Values{}, ed)
	if strings.Contains(rec.Body.String(), noGitHub) {
		t.Fatalf("confirming a change in an existing project asked for GitHub: %d %s", rec.Code, rec.Body.String())
	}

	// With their own GitHub the new project passes the gate (what follows is the ordinary confirm).
	a.connectGitHub(ed)
	rec = a.post("/api/c/"+newReq+"/confirm", url.Values{"name": {"todo-app"}}, ed)
	if strings.Contains(rec.Body.String(), noGitHub) {
		t.Fatalf("a person with GitHub connected was refused: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTheSessionSaysWhatThePersonMayStart(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed4@example.com", "bakery-blog", "editor")
	if _, err := connections.Open(a.home).Delete("ed4@example.com", connections.Agy); err != nil {
		t.Fatal(err)
	}
	type can struct {
		Allowed bool
		Reason  string
	}
	type session struct {
		Can struct{ StartConversation, CreateProject can }
	}
	s := decode[session](t, a.get("/api/session", ed))
	if s.Can.StartConversation.Allowed || s.Can.StartConversation.Reason != noAI || s.Can.CreateProject.Allowed || s.Can.CreateProject.Reason != noGitHub {
		t.Fatalf("session.can = %+v", s.Can)
	}
	a.connectFake(ed)
	a.connectGitHub(ed)
	s = decode[session](t, a.get("/api/session", ed))
	if !s.Can.StartConversation.Allowed || !s.Can.CreateProject.Allowed {
		t.Fatalf("session.can after connecting = %+v", s.Can)
	}
	if so := decode[session](t, a.get("/api/session", op)); !so.Can.StartConversation.Allowed || !so.Can.CreateProject.Allowed {
		t.Fatalf("an Operator on shared credentials = %+v", so.Can)
	}
}

// postCode posts and checks a refusal carries the gate's words.
func (a *app) postCode(path string, form url.Values, session, reason string, t *testing.T) int {
	t.Helper()
	rec := a.post(path, form, session)
	if rec.Code == http.StatusConflict && !strings.Contains(rec.Body.String(), reason) {
		t.Errorf("POST %s = 409 %s, want the words %q", path, rec.Body.String(), reason)
	}
	return rec.Code
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
