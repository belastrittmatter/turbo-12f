package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const chatReq = "r-20261202-100000-ab12"

// askCloud is a cloud backend whose RunAsk follows a script, so a test can say when the factory is down.
type askCloud struct {
	stubCloudBackend
	mu    sync.Mutex
	texts []string
	steps []func(record.Home, CloudAskInput) error
}

func (c *askCloud) RunAsk(h record.Home, in CloudAskInput) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.texts = append(c.texts, in.Text)
	if len(c.steps) == 0 {
		return nil
	}
	step := c.steps[0]
	c.steps = c.steps[1:]
	return step(h, in)
}

func (c *askCloud) calls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.texts...)
}

var factoryDown = func(record.Home, CloudAskInput) error { return fmt.Errorf("neon: %w", db.ErrTransient) }

type chatFixture struct {
	srv   *Server
	cloud *askCloud
	chat  *chatdb.Store
	a     reqAccess
	v     viewer
}

func newChatFixture(t *testing.T, withChat bool, steps ...func(record.Home, CloudAskInput) error) *chatFixture {
	t.Helper()
	projectenvtest.UseKey(t)
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(chatReq, map[string]any{"title": "Bakery", "opened_by": "person:ada@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Open(home.DB).SignUp("ada@example.com", access.SignUpOptions{Password: "ada-pass-12345", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	if err := connections.Open(home).Save("ada@example.com", connections.Omp, map[string]string{connections.FieldAnthropicKey: "sk-ant-" + strings.Repeat("a", 24)}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	f := &chatFixture{
		cloud: &askCloud{steps: steps},
		a:     reqAccess{ID: chatReq, Caps: access.Caps{Run: true, Answer: true}},
		v:     viewer{User: access.User{Email: "ada@example.com"}, Session: "cookie-1"},
	}
	f.srv = &Server{Home: home, Access: access.Open(home.DB), Cloud: f.cloud, Log: io.Discard}
	if withChat {
		f.chat = chatdb.New(dbtest.Scratch(t))
		f.srv.Chat = f.chat
	}
	return f
}

func (f *chatFixture) queued(t *testing.T) []chatdb.Message {
	t.Helper()
	q, err := f.chat.Queued(context.Background(), chatReq)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestMessageTypedWhileTheFactoryIsDownIsKeptAndDeliveredOnce(t *testing.T) {
	f := newChatFixture(t, true, factoryDown)
	if err := f.srv.submitAnswer(f.a, f.v, turnSubmission{text: "make it blue"}, false); err != nil {
		t.Fatalf("a message typed while the factory is down must be accepted: %v", err)
	}
	if q := f.queued(t); len(q) != 1 || q[0].Text != "make it blue" || q[0].Writer != "ada@example.com" {
		t.Fatalf("queued = %+v, want the message stored in the chat database", q)
	}
	var page conversationPage
	f.srv.chatAfterPage(f.v, f.a, nil, nil, &page)
	if len(page.Messages) != 1 || page.Messages[0].Delivery != "queued" || page.Messages[0].Writer != "You" {
		t.Fatalf("the queued message is not visible on the page: %+v", page.Messages)
	}

	// the page load that found it queued started the delivery
	deadline := time.Now().Add(10 * time.Second)
	for len(f.queued(t)) > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	f.srv.drainChat(context.Background())
	if got := f.cloud.calls(); len(got) != 2 || got[1] != "make it blue" {
		t.Fatalf("the factory was asked %v, want the failed try and one delivery", got)
	}
	if q := f.queued(t); len(q) != 0 {
		t.Fatalf("still queued after delivery: %+v", q)
	}
}

func TestMessageThatLandedBeforeTheFactoryErroredIsNotSentAgain(t *testing.T) {
	landedThenFailed := func(h record.Home, in CloudAskInput) error {
		_, err := h.Append(in.RequestID, record.Event{Type: record.EvInput, Detail: map[string]any{"turn": 1, "by": "person:" + in.By, "text": in.Text}})
		if err != nil {
			return err
		}
		return fmt.Errorf("neon: %w", db.ErrTransient)
	}
	f := newChatFixture(t, true, landedThenFailed)
	if err := f.srv.submitAnswer(f.a, f.v, turnSubmission{text: "add a menu"}, false); err != nil {
		t.Fatal(err)
	}
	f.srv.drainChat(context.Background())
	if got := f.cloud.calls(); len(got) != 1 {
		t.Fatalf("the factory was asked %v: a message already in its log was sent again", got)
	}
	if q := f.queued(t); len(q) != 0 {
		t.Fatalf("a message the factory already has is still queued: %+v", q)
	}
}

func TestRefusedMessageIsReportedAndNotKept(t *testing.T) {
	refuse := func(record.Home, CloudAskInput) error { return errors.New("request is already confirmed") }
	f := newChatFixture(t, true, refuse)
	err := f.srv.submitAnswer(f.a, f.v, turnSubmission{text: "too late"}, false)
	if err == nil || !strings.Contains(err.Error(), "already confirmed") {
		t.Fatalf("err = %v, want the factory's refusal", err)
	}
	if got, _ := f.chat.Transcript(context.Background(), chatReq); len(got) != 0 {
		t.Fatalf("a refused message stayed in the transcript: %+v", got)
	}
}

func TestWithoutAChatDatabaseTheFactoryTakesTheMessageDirectly(t *testing.T) {
	f := newChatFixture(t, false)
	if err := f.srv.submitAnswer(f.a, f.v, turnSubmission{text: "hello"}, false); err != nil {
		t.Fatal(err)
	}
	if got := f.cloud.calls(); len(got) != 1 || got[0] != "hello" {
		t.Fatalf("calls = %v", got)
	}
	var page conversationPage
	f.srv.chatAfterPage(f.v, f.a, nil, nil, &page)
	if len(page.Messages) != 0 {
		t.Fatalf("page = %+v", page.Messages)
	}
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { deny(w, http.StatusInternalServerError, "boom") })
	rec := httptest.NewRecorder()
	f.srv.chatFailover(inner).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d: without a chat database nothing replaces the factory's answer", rec.Code)
	}
}

func deadFactory(t *testing.T) *db.Client {
	t.Helper()
	c, err := db.New(db.Config{URL: "postgres://u:p@127.0.0.1:1/x", Endpoint: "http://127.0.0.1:1/sql", Retries: 1, Backoff: 5 * time.Millisecond, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTranscriptAndPostingWorkFromTheChatDatabaseWhenTheFactoryIsDown(t *testing.T) {
	chat := chatdb.New(dbtest.Scratch(t))
	ctx := context.Background()
	if _, err := chat.Mirror(ctx, chatReq, []chatdb.Entry{
		{From: chatdb.FromPerson, Turn: 1, Writer: "person:ada@example.com", Text: "build a bakery site", At: time.Unix(1000, 0)},
		{From: chatdb.FromFactory, Turn: 1, Text: "Which colours?", At: time.Unix(1010, 0)},
	}); err != nil {
		t.Fatal(err)
	}
	key := chatdb.SessionKey("cookie-1")
	for _, req := range []string{"", chatReq} {
		if err := chat.Remember(ctx, key, req, chatdb.Grant{Email: "ada@example.com", Answer: true}, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{Home: record.Home{DB: deadFactory(t), Dir: t.TempDir()}, Chat: chat, Log: io.Discard}
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { srv.fail(w, fmt.Errorf("neon: %w", db.ErrTransient)) })
	h := srv.chatFailover(inner)
	do := func(req *http.Request, cookie string) *httptest.ResponseRecorder {
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: CookieName, Value: cookie})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := do(httptest.NewRequest(http.MethodGet, "/api/session", nil), "cookie-1")
	var sess signedInSession
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &sess) != nil || !sess.SignedIn || sess.Email != "ada@example.com" || sess.CSRF == "" {
		t.Fatalf("session = %d %s", rec.Code, rec.Body)
	}

	rec = do(httptest.NewRequest(http.MethodGet, "/api/c/"+chatReq+"/conversation", nil), "cookie-1")
	var page conversationPage
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil || !page.Offline || len(page.Messages) != 2 ||
		page.Messages[0].Writer != "You" || page.Messages[1].Writer != "The factory" || page.Messages[1].Text != "Which colours?" || !page.Access.Editor {
		t.Fatalf("conversation = %d %s", rec.Code, rec.Body)
	}

	post := func(cookie, csrfToken, text string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/c/"+chatReq+"/answer", strings.NewReader(url.Values{"text": {text}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-CSRF-Token", csrfToken)
		return do(req, cookie)
	}
	if rec = post("cookie-1", "wrong", "blue"); rec.Code != http.StatusForbidden {
		t.Fatalf("a post without the session's CSRF token = %d", rec.Code)
	}
	if rec = post("cookie-1", sess.CSRF, "warm colours, like bread"); rec.Code != http.StatusOK {
		t.Fatalf("post = %d %s", rec.Code, rec.Body)
	}
	q, _ := chat.Queued(ctx, chatReq)
	if len(q) != 1 || q[0].Text != "warm colours, like bread" || q[0].Writer != "ada@example.com" {
		t.Fatalf("queued = %+v", q)
	}
	rec = do(httptest.NewRequest(http.MethodGet, "/api/c/"+chatReq+"/conversation", nil), "cookie-1")
	page = conversationPage{}
	if json.Unmarshal(rec.Body.Bytes(), &page) != nil || len(page.Messages) != 3 || page.Messages[2].Delivery != "queued" || page.Messages[2].Turn != 2 {
		t.Fatalf("the posted message is not visible: %s", rec.Body)
	}

	if rec = do(httptest.NewRequest(http.MethodGet, "/api/c/"+chatReq+"/conversation", nil), "someone-else"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("a session the factory never confirmed read the conversation: %d", rec.Code)
	}
	if rec = do(httptest.NewRequest(http.MethodGet, "/api/c/r-20261202-100000-ffff/conversation", nil), "cookie-1"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("a grant for one conversation opened another: %d", rec.Code)
	}
}

func TestAConversationThatReadsAsMissingBecauseTheFactoryIsDownStillOpens(t *testing.T) {
	chat := chatdb.New(dbtest.Scratch(t))
	ctx := context.Background()
	if _, err := chat.Mirror(ctx, chatReq, []chatdb.Entry{{From: chatdb.FromPerson, Turn: 1, Text: "hello"}}); err != nil {
		t.Fatal(err)
	}
	key := chatdb.SessionKey("cookie-1")
	if err := chat.Remember(ctx, key, chatReq, chatdb.Grant{Email: "ada@example.com", Answer: true}, time.Hour); err != nil {
		t.Fatal(err)
	}
	srv := &Server{Home: record.Home{DB: deadFactory(t), Dir: t.TempDir()}, Chat: chat, Log: io.Discard}
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { notFound(w) })
	req := httptest.NewRequest(http.MethodGet, "/api/c/"+chatReq+"/conversation", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: "cookie-1"})
	rec := httptest.NewRecorder()
	srv.chatFailover(inner).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"offline":true`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestAFailureWhileTheFactoryIsUpIsNotReplacedByTheChatDatabase(t *testing.T) {
	f := newChatFixture(t, true)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { deny(w, http.StatusInternalServerError, "bug") })
	rec := httptest.NewRecorder()
	f.srv.chatFailover(inner).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "bug") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}
