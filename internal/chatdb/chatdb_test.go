package chatdb_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// newStore is a chat database in a schema of its own, the way production has a project of its own.
func newStore(t *testing.T) *chatdb.Store {
	t.Helper()
	return chatdb.New(dbtest.Scratch(t))
}

func texts(msgs []chatdb.Message) []string {
	var out []string
	for _, m := range msgs {
		out = append(out, fmt.Sprintf("%s:%d:%s", m.From, m.Turn, m.Text))
	}
	return out
}

func TestOpenWithoutURLIsNil(t *testing.T) {
	s, err := chatdb.Open(func(string) string { return "  " })
	if s != nil || err != nil {
		t.Fatalf("Open with %s unset = %v, %v; want nil, nil so callers fall back to the factory database", chatdb.EnvURL, s, err)
	}
}

func TestMigrateIsIdempotentAndSeparate(t *testing.T) {
	c := dbtest.Scratch(t)
	s := chatdb.New(c)
	ctx := context.Background()
	did, err := s.Migrate(ctx)
	if err != nil || len(did) != chatdb.Latest() {
		t.Fatalf("first Migrate = %v, %v", did, err)
	}
	if did, err = s.Migrate(ctx); err != nil || len(did) != 0 {
		t.Fatalf("second Migrate = %v, %v; want nothing to do", did, err)
	}
	if v, err := s.Version(ctx); err != nil || v != chatdb.Latest() {
		t.Fatalf("Version = %d, %v", v, err)
	}
	if _, err := c.Query(ctx, `SELECT 1 FROM schema_migrations`); err == nil {
		t.Fatal("the chat migrations created the factory's schema_migrations table")
	}
}

func TestQueuedMessageIsDeliveredOnceAfterTheFactoryReturns(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	m, err := s.Post(ctx, chatdb.Draft{Request: "r-1", Writer: "ada@example.com", Text: "make it blue"})
	if err != nil || m.Delivery != chatdb.Queued {
		t.Fatalf("Post = %+v, %v", m, err)
	}
	down := fmt.Errorf("neon: %w", db.ErrTransient)
	calls := 0
	for range 20 {
		ok, err := s.Deliver(ctx, m, func(context.Context, chatdb.Message) error { calls++; return down })
		if ok || !errors.Is(err, db.ErrTransient) {
			t.Fatalf("Deliver while the factory is down = %v, %v", ok, err)
		}
	}
	queued, err := s.Pending(ctx, 10)
	if err != nil || len(queued) != 1 || queued[0].Attempts != 0 || queued[0].LastError == "" {
		t.Fatalf("a factory that is down must not use up attempts: %+v, %v", queued, err)
	}

	var sent []string
	send := func(_ context.Context, m chatdb.Message) error { sent = append(sent, m.Text); return nil }
	n, err := s.Drain(ctx, send)
	if err != nil || n != 1 {
		t.Fatalf("Drain after the factory is back = %d, %v", n, err)
	}
	if n, err = s.Drain(ctx, send); err != nil || n != 0 {
		t.Fatalf("a second Drain delivered %d more, %v", n, err)
	}
	if ok, err := s.Deliver(ctx, m, send); ok || err != nil {
		t.Fatalf("Deliver of a delivered message = %v, %v", ok, err)
	}
	if len(sent) != 1 || sent[0] != "make it blue" {
		t.Fatalf("the factory got %v, want the message once", sent)
	}
	got, _ := s.Transcript(ctx, "r-1")
	if len(got) != 1 || got[0].Delivery != chatdb.Delivered {
		t.Fatalf("transcript = %+v", got)
	}
}

func TestPostWithTheSameKeyStoresOneMessage(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for range 3 {
		if _, err := s.Post(ctx, chatdb.Draft{Request: "r-1", Key: "k", Text: "hello"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := s.Transcript(ctx, "r-1"); len(got) != 1 {
		t.Fatalf("transcript has %d messages, want 1", len(got))
	}
}

func TestRefusedMessageStopsAfterMaxAttemptsAndStaysVisible(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	m, _ := s.Post(ctx, chatdb.Draft{Request: "r-1", Text: "nope"})
	refuse := func(context.Context, chatdb.Message) error { return errors.New("the conversation is confirmed") }
	for range chatdb.MaxAttempts + 3 {
		_, _ = s.Drain(ctx, refuse)
	}
	if q, _ := s.Pending(ctx, 10); len(q) != 0 {
		t.Fatalf("a message the factory keeps refusing is still retried: %+v", q)
	}
	got, _ := s.Transcript(ctx, "r-1")
	if len(got) != 1 || got[0].Delivery != chatdb.Failed || got[0].Attempts != chatdb.MaxAttempts {
		t.Fatalf("transcript = %+v, want one failed message with %d attempts", got, chatdb.MaxAttempts)
	}
	if err := s.Discard(ctx, m, errors.New("dropped")); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Transcript(ctx, "r-1"); len(got) != 0 {
		t.Fatalf("a discarded message is still in the transcript: %+v", got)
	}
}

func TestDrainKeepsOneConversationInOrder(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for _, text := range []string{"first", "second"} {
		if _, err := s.Post(ctx, chatdb.Draft{Request: "r-1", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	var sent []string
	n, err := s.Drain(ctx, func(_ context.Context, m chatdb.Message) error {
		if m.Text == "first" && len(sent) == 0 {
			sent = append(sent, "first-refused")
			return errors.New("busy")
		}
		sent = append(sent, m.Text)
		return nil
	})
	if err != nil || n != 0 || len(sent) != 1 {
		t.Fatalf("a refused first message must hold the second back: n=%d sent=%v err=%v", n, sent, err)
	}
}

func TestMirrorAdoptsAMessageQueuedOffline(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	m, _ := s.Post(ctx, chatdb.Draft{Request: "r-1", Writer: "ada@example.com", Text: "add a menu"})
	if ok, err := s.Deliver(ctx, m, func(context.Context, chatdb.Message) error { return nil }); !ok || err != nil {
		t.Fatal(ok, err)
	}
	entries := []chatdb.Entry{
		{From: chatdb.FromPerson, Turn: 1, Writer: "person:ada@example.com", Text: "build a shop", At: time.Unix(1000, 0)},
		{From: chatdb.FromFactory, Turn: 1, Text: "Which colours?", At: time.Unix(1010, 0), Took: 10, Questions: json.RawMessage(`[{"id":"q1","text":"Which colours?"}]`)},
		{From: chatdb.FromPerson, Turn: 2, Writer: "person:ada@example.com", Text: "add a menu", At: time.Unix(1020, 0)},
		{From: chatdb.FromFactory, Turn: 2, Text: "Done.", At: time.Unix(1030, 0)},
	}
	changed, err := s.Mirror(ctx, "r-1", entries)
	if err != nil || changed == 0 {
		t.Fatalf("Mirror = %d, %v", changed, err)
	}
	got, _ := s.Transcript(ctx, "r-1")
	want := []string{"person:1:build a shop", "factory:1:Which colours?", "person:2:add a menu", "factory:2:Done."}
	if fmt.Sprint(texts(got)) != fmt.Sprint(want) {
		t.Fatalf("transcript = %v, want %v (the queued message must not appear twice)", texts(got), want)
	}
	if got[2].Writer != "ada@example.com" || got[2].Delivery != chatdb.Delivered || got[1].Took != 10 {
		t.Fatalf("adopted message = %+v", got[2])
	}
	if changed, err = s.Mirror(ctx, "r-1", entries); err != nil || changed != 0 {
		t.Fatalf("an unchanged transcript wrote %d rows, %v; want 0", changed, err)
	}
}

func TestQueuedMessagesSortAfterTheFactorysTurns(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	_, _ = s.Post(ctx, chatdb.Draft{Request: "r-1", Text: "later A"})
	_, _ = s.Post(ctx, chatdb.Draft{Request: "r-1", Text: "later B"})
	if _, err := s.Mirror(ctx, "r-1", []chatdb.Entry{
		{From: chatdb.FromPerson, Turn: 1, Text: "start"}, {From: chatdb.FromFactory, Turn: 1, Text: "hi"},
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Transcript(ctx, "r-1")
	want := []string{"person:1:start", "factory:1:hi", "person:0:later A", "person:0:later B"}
	if fmt.Sprint(texts(got)) != fmt.Sprint(want) {
		t.Fatalf("transcript = %v, want %v", texts(got), want)
	}
	if q, _ := s.Queued(ctx, "r-1"); len(q) != 2 {
		t.Fatalf("Queued = %+v", q)
	}
}

func TestGrantsExpireAndSignOutForgets(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	key := chatdb.SessionKey("cookie-1")
	if err := s.Remember(ctx, key, "r-1", chatdb.Grant{Email: "ada@example.com", Answer: true}, time.Hour); err != nil {
		t.Fatal(err)
	}
	g, ok, err := s.Granted(ctx, key, "r-1")
	if err != nil || !ok || g.Email != "ada@example.com" || !g.Answer {
		t.Fatalf("Granted = %+v, %v, %v", g, ok, err)
	}
	if _, ok, _ := s.Granted(ctx, key, "r-2"); ok {
		t.Fatal("a grant for one conversation opened another")
	}
	if _, ok, _ := s.Granted(ctx, chatdb.SessionKey("cookie-2"), "r-1"); ok {
		t.Fatal("a grant opened another session")
	}
	if _, err := s.DB().Exec(ctx, `UPDATE chat_grants SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Granted(ctx, key, "r-1"); ok {
		t.Fatal("an expired grant still opens the conversation")
	}
	_ = s.Remember(ctx, key, "r-1", chatdb.Grant{Email: "ada@example.com"}, time.Hour)
	if err := s.Forget(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Granted(ctx, key, "r-1"); ok {
		t.Fatal("Forget left the grant")
	}
}

func TestEntriesTakeTimesAndWritersFromTheEventLog(t *testing.T) {
	msgs := []rolecontext.Message{
		{From: "person", Turn: 1, Text: "build a bakery site", Images: []rolecontext.ImageAttachment{{Name: "a.png", MIMEType: "image/png", Ref: record.Ref{Path: "evidence/context-a.png", Bytes: 9}}}},
		{From: "factory", Turn: 1, Text: "Which colours?", Questions: []rolecontext.Question{{ID: "t1q1", Text: "Which colours?"}}},
	}
	events := []record.Event{
		{Type: record.EvInput, TS: 1000, Detail: map[string]any{"turn": float64(1), "by": "person:ada@example.com"}},
		{Type: record.EvSpecWritten, TS: 1012.5, Detail: map[string]any{"turn": float64(1), "draft": true}},
	}
	got := chatdb.Entries(msgs, events)
	if len(got) != 2 || got[0].Writer != "person:ada@example.com" || got[0].At.Unix() != 1000 || got[1].Took != 13 || got[1].At.Unix() != 1012 {
		t.Fatalf("entries = %+v", got)
	}
	var imgs []chatdb.Image
	if err := json.Unmarshal(got[0].Images, &imgs); err != nil || len(imgs) != 1 || imgs[0].File != "context-a.png" || imgs[0].Bytes != 9 {
		t.Fatalf("images = %s, %v", got[0].Images, err)
	}
	if got[1].Questions == nil || got[1].Images != nil {
		t.Fatalf("factory entry = %+v", got[1])
	}
}

func TestBackfillCopiesOnceAndOneBadConversationDoesNotStopTheRest(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	src := map[string][]chatdb.Entry{
		"r-1": {{From: chatdb.FromPerson, Turn: 1, Writer: "person:ada@example.com", Text: "build a bakery site"}, {From: chatdb.FromFactory, Turn: 1, Text: "Which colours?"}},
		"r-2": {{From: chatdb.FromPerson, Turn: 1, Text: "a blog"}},
	}
	read := func(id string) ([]chatdb.Entry, error) {
		if id == "r-bad" {
			return nil, errors.New("state is unreadable")
		}
		return src[id], nil
	}
	ids := []string{"r-1", "r-bad", "r-2", "r-empty"}
	rep, err := chatdb.BackfillFrom(ctx, s, ids, read, nil)
	if err != nil || rep.Conversations != 3 || rep.Messages != 3 || rep.Written != 3 || rep.Failed["r-bad"] == nil {
		t.Fatalf("Backfill = %+v, %v", rep, err)
	}
	got, _ := s.Transcript(ctx, "r-1")
	if fmt.Sprint(texts(got)) != "[person:1:build a bakery site factory:1:Which colours?]" {
		t.Fatalf("transcript = %v", texts(got))
	}
	if again, err := chatdb.BackfillFrom(ctx, s, ids, read, nil); err != nil || again.Written != 0 {
		t.Fatalf("a second Backfill wrote %d rows, %v; it must be idempotent", again.Written, err)
	}
}

func TestBackfillReadsTheFactoryDatabase(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-20261202-100000-aaaa", map[string]any{"title": "no chat yet", "opened_by": "person:ada@example.com"}); err != nil {
		t.Fatal(err)
	}
	rep, err := chatdb.Backfill(context.Background(), home, newStore(t), nil)
	if err != nil || len(rep.Failed) != 0 || rep.Conversations != 1 || rep.Written != 0 {
		t.Fatalf("Backfill = %+v, %v", rep, err)
	}
}
