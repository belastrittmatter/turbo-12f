package ui

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
)

func connectAI(t *testing.T, f accountFixture, email string) {
	t.Helper()
	if err := connections.Open(f.srv.Home).Save(email, connections.Omp, map[string]string{connections.FieldAnthropicKey: "sk-ant-" + strings.Repeat("a", 24)}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func connectGitHub(t *testing.T, f accountFixture, email string) {
	t.Helper()
	if err := connections.Open(f.srv.Home).SaveGitHub(email, "ada", connections.GitHubToken{AccessToken: "ghu_" + strings.Repeat("b", 20)}); err != nil {
		t.Fatal(err)
	}
}

func TestACapabilityFollowsWhatThePersonConnected(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")

	none := f.srv.capabilitiesOf("ada@example.com")
	if none.StartConversation.Allowed || none.StartConversation.Reason != reasonNoAI || none.CreateProject.Allowed || none.CreateProject.Reason != reasonNoGitHub {
		t.Fatalf("nothing connected: %+v", none)
	}
	connectAI(t, f, "ada@example.com")
	ai := f.srv.capabilitiesOf("ada@example.com")
	if !ai.StartConversation.Allowed || ai.CreateProject.Allowed {
		t.Fatalf("an AI only: %+v", ai)
	}
	connectGitHub(t, f, "ada@example.com")
	if all := f.srv.capabilitiesOf("ada@example.com"); !all.StartConversation.Allowed || !all.CreateProject.Allowed || all.CreateProject.Reason != "" {
		t.Fatalf("both: %+v", all)
	}
	if _, err := connections.Open(f.srv.Home).Delete("ada@example.com", connections.Omp); err != nil {
		t.Fatal(err)
	}
	if err := connections.Open(f.srv.Home).Save("ada@example.com", connections.Agy, map[string]string{connections.FieldGeminiKey: "AIza" + strings.Repeat("c", 24)}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if !f.srv.capabilitiesOf("ada@example.com").StartConversation.Allowed {
		t.Fatal("agy did not satisfy the AI gate")
	}
}

func TestTheFactorysSharedCredentialsStandInForGitHubOnlyAndOnlyForOperators(t *testing.T) {
	projectenvtest.UseKey(t)
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")

	t.Setenv(connections.SharedEnv, "1")
	if c := f.srv.capabilitiesOf("op@example.com"); c.StartConversation.Allowed || c.StartConversation.Reason != reasonNoAI || !c.CreateProject.Allowed {
		t.Fatalf("an Operator with shared credentials on still needs their own agy or omp: %+v", c)
	}
	if c := f.srv.capabilitiesOf("ada@example.com"); c.StartConversation.Allowed || c.CreateProject.Allowed {
		t.Fatalf("a regular user must connect their own even with shared credentials on: %+v", c)
	}
	t.Setenv(connections.SharedEnv, "")
	if c := f.srv.capabilitiesOf("op@example.com"); c.StartConversation.Allowed || c.CreateProject.Allowed {
		t.Fatalf("an Operator with shared credentials off connects their own too: %+v", c)
	}
}

func TestATeammatesAIDoesNotOpenAPersonsGate(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "1")
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	f.addUser(t, "bob@example.com")
	connectAI(t, f, "ada@example.com")
	if c := f.srv.capabilitiesOf("bob@example.com"); c.StartConversation.Allowed {
		t.Fatalf("bob started on ada's connection: %+v", c)
	}
	if err := f.srv.requireAI("bob@example.com"); err == nil {
		t.Fatal("bob passed the AI gate on ada's connection")
	}
}

func TestSharedCredentialsNeverMakeAHarnessAvailable(t *testing.T) {
	host := map[string]harnessAvailability{"agy": {Installed: true, Connected: true}, "omp": {Installed: true, Connected: true}}
	mine := map[string]connections.Status{"omp": {Kind: "omp", Connected: true}}
	t.Setenv(connections.SharedEnv, "1")
	got := personalAvailability(host, mine)
	if got["agy"].Connected || got["agy"].Reason == "" || !got["omp"].Connected {
		t.Fatalf("availability = %+v", got)
	}
}

func TestStartingAConversationNeedsAnAI(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	ada := viewerOf(f, t, "ada@example.com")

	rec := postForm(f.srv.startRequest, "/api/conversations", ada, url.Values{"text": {"A to-do app"}}, nil)
	if rec.Code != http.StatusConflict || errorOf(t, rec) != reasonNoAI {
		t.Fatalf("start without an AI = %d %s", rec.Code, rec.Body.String())
	}
	if rec := postForm(f.srv.answer, "/api/c/x/answer", ada, url.Values{"text": {"hello"}}, map[string]string{"id": "x"}); rec.Code == http.StatusConflict && errorOf(t, rec) == reasonNoAI {
		t.Fatalf("answering is gated before the conversation is even found: %s", rec.Body.String())
	}
}

func TestCreatingAProjectNeedsTheirOwnGitHub(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	ada := viewerOf(f, t, "ada@example.com")

	rec := postForm(f.srv.createProject, "/api/projects", ada, url.Values{"name": {"bakery-blog"}}, nil)
	if rec.Code != http.StatusConflict || errorOf(t, rec) != reasonNoGitHub {
		t.Fatalf("create without GitHub = %d %s", rec.Code, rec.Body.String())
	}
	rec = postForm(f.srv.createProject, "/api/projects", ada, url.Values{"repo": {"acme/shop"}}, nil)
	if rec.Code != http.StatusConflict || errorOf(t, rec) != reasonNoGitHub {
		t.Fatalf("connect without GitHub = %d %s", rec.Code, rec.Body.String())
	}
	connectGitHub(t, f, "ada@example.com")
	rec = postForm(f.srv.createProject, "/api/projects", ada, url.Values{"name": {"bakery-blog"}}, nil)
	if rec.Code == http.StatusConflict && errorOf(t, rec) == reasonNoGitHub {
		t.Fatalf("a person with GitHub connected was refused: %s", rec.Body.String())
	}
	t.Setenv(connections.SharedEnv, "1")
	op := viewerOf(f, t, "op@example.com")
	rec = postForm(f.srv.createProject, "/api/projects", op, url.Values{"name": {"op-blog"}}, nil)
	if rec.Code == http.StatusConflict && errorOf(t, rec) == reasonNoGitHub {
		t.Fatalf("an Operator on shared credentials was refused: %s", rec.Body.String())
	}
}

func TestTheSessionCarriesWhatThePersonMayStart(t *testing.T) {
	projectenvtest.UseKey(t)
	t.Setenv(connections.SharedEnv, "")
	f := newAccountFixture(t)
	f.addUser(t, "ada@example.com")
	c := f.srv.capabilitiesOf("ada@example.com")
	raw, err := jsonOf(c)
	if err != nil || !strings.Contains(raw, `"startConversation":{"allowed":false,"reason":"Connect agy or omp`) || !strings.Contains(raw, `"createProject":{"allowed":false,"reason":"Connect GitHub`) {
		t.Fatalf("capabilities JSON = %s %v", raw, err)
	}
}

func jsonOf(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
