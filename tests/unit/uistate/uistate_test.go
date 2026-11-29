package uistate_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

const req = "r-20261123-090000-abcd"

func newStore(t *testing.T) (record.Home, uistate.Store) {
	t.Helper()
	h := recordtest.New(t)
	if _, err := h.Create(req, map[string]any{"title": "Opened title"}); err != nil {
		t.Fatal(err)
	}
	return h, uistate.Open(h.DB)
}

func TestConversationMetaIsKeptApartFromTheOpenedTitle(t *testing.T) {
	h, s := newStore(t)
	ctx := t.Context()
	if err := s.SetTitle(ctx, req, "Mine"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPinned(ctx, req, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetArchived(ctx, req, true); err != nil {
		t.Fatal(err)
	}
	m, err := s.Meta(ctx, req)
	if err != nil || m != (uistate.ConvMeta{Title: "Mine", Pinned: true, Archived: true}) {
		t.Fatalf("meta = %+v, %v", m, err)
	}
	if err := s.SetTitle(ctx, req, ""); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.Meta(ctx, req); m.Title != "" || !m.Pinned {
		t.Fatalf("clearing the title must keep the pin: %+v", m)
	}
	row, err := h.DB.QueryRow(ctx, `SELECT title FROM conversations WHERE request_id = $1`, req)
	if err != nil {
		t.Fatal(err)
	}
	var opened string
	if err := row.Scan(&opened); err != nil || opened != "Opened title" {
		t.Fatalf("the opened title was touched: %q %v", opened, err)
	}
	if err := s.SetPinned(ctx, "r-none", true); !errors.Is(err, uistate.ErrNoConversation) {
		t.Fatalf("pinning a conversation that does not exist: %v", err)
	}
}

func TestStampMovesWithTheLog(t *testing.T) {
	h, s := newStore(t)
	before, ok, err := s.Conversation(t.Context(), req)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if _, err := h.Append(req, record.Event{Type: record.EvInput, Detail: map[string]any{"text": "hi"}}); err != nil {
		t.Fatal(err)
	}
	after, _, _ := s.Conversation(t.Context(), req)
	if after.Stamp == before.Stamp || after.Stamp.Seq <= before.Stamp.Seq {
		t.Fatalf("stamp did not move: %+v -> %+v", before.Stamp, after.Stamp)
	}
	all, err := s.Conversations(t.Context())
	if err != nil || len(all) != 1 || all[0].ID != req {
		t.Fatalf("%+v %v", all, err)
	}
}

func TestAudienceIsPerUserAndKeepsOtherPreferences(t *testing.T) {
	h, s := newStore(t)
	ctx := t.Context()
	if a, err := s.Audience(ctx, "lan@example.com"); err != nil || a != "" {
		t.Fatalf("before a choice: %q %v", a, err)
	}
	if _, err := h.DB.PutDoc(ctx, uistate.KindPrefs, "lan@example.com", map[string]any{"other": 1}, -1); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAudience(ctx, " Lan@Example.com ", uistate.AudienceClient); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Audience(ctx, "lan@example.com"); a != uistate.AudienceClient {
		t.Fatalf("audience = %q", a)
	}
	if a, _ := s.Audience(ctx, "dev@example.com"); a != "" {
		t.Fatalf("another user inherited the choice: %q", a)
	}
	d, err := h.DB.GetDoc(ctx, uistate.KindPrefs, "lan@example.com")
	if err != nil || !strings.Contains(string(d.Data), `"other"`) {
		t.Fatalf("the user's other preferences were lost: %s %v", d.Data, err)
	}
	if _, ok := uistate.ParseAudience("everyone"); ok {
		t.Fatal("an unknown view was accepted")
	}
}

func TestAgentAndInboxSentRoundTrip(t *testing.T) {
	_, s := newStore(t)
	ctx := t.Context()
	if _, ok, err := s.Agent(ctx); ok || err != nil {
		t.Fatalf("agent before a choice: %v %v", ok, err)
	}
	if err := s.SetAgent(ctx, map[string]string{"harness": "omp", "model": "m"}); err != nil {
		t.Fatal(err)
	}
	raw, ok, err := s.Agent(ctx)
	if err != nil || !ok || !strings.Contains(string(raw), `"omp"`) {
		t.Fatalf("%s %v %v", raw, ok, err)
	}
	sent := map[string][]string{"a@example.com": {"r1|x"}}
	if err := s.SaveInboxSent(ctx, sent); err != nil {
		t.Fatal(err)
	}
	got, err := s.InboxSent(ctx)
	if err != nil || len(got["a@example.com"]) != 1 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestLogWriterStoresLinesInOrderAndTheUnfinishedLastOne(t *testing.T) {
	h, s := newStore(t)
	w := s.NewLogWriter("p:demo", func(err error) { t.Error(err) })
	for _, chunk := range []string{"== start\nfirst li", "ne\nsecond\n", "no newline"} {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := h.DB.ReadLog(t.Context(), uistate.JobLogStream("p:demo"), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		var l struct{ Text string }
		if err := json.Unmarshal(e.Line, &l); err != nil {
			t.Fatal(err)
		}
		got = append(got, l.Text)
	}
	if want := "== start|first line|second|no newline"; strings.Join(got, "|") != want {
		t.Fatalf("log = %q, want %q", strings.Join(got, "|"), want)
	}
}

func TestImportOldUIFiles(t *testing.T) {
	h, s := newStore(t)
	home := filepath.Join(t.TempDir(), "home")
	write := func(rel, body string) {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("requests/"+req+"/ui-meta.json", `{"title":"Old name","pinned":true}`)
	write("access/agent.json", `{"harness":"omp","model":"fake/model"}`)
	write("access/inbox-sent.json", `{"a@example.com":["r1|x"]}`)

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	for pass := range 2 {
		rep, err := importer.Run(ctx, h.DB, home, importer.Options{Only: []string{"ui"}})
		if err != nil || rep.Failed() {
			t.Fatalf("pass %d: %v %+v", pass, err, rep.Steps)
		}
	}
	if m, _ := s.Meta(ctx, req); m != (uistate.ConvMeta{Title: "Old name", Pinned: true}) {
		t.Fatalf("meta = %+v", m)
	}
	if raw, ok, _ := s.Agent(ctx); !ok || !strings.Contains(string(raw), "fake/model") {
		t.Fatalf("agent = %s %v", raw, ok)
	}
	if sent, _ := s.InboxSent(ctx); len(sent["a@example.com"]) != 1 {
		t.Fatalf("inbox sent = %v", sent)
	}
}
