package ui_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

func TestTheInboxIsEmailedOnceToThePersonItWaitsFor(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	a.member(op, "viewer@example.com", "bakery-blog", "client")

	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	const req = "r-20261122-100000-ffff"
	if _, err := a.home.Create(req, map[string]any{"title": "Comments", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Writer sign-in"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment moderation"}},
		{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "auth"}},
	} {
		if _, err := a.home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	type mail struct{ to, subject, body string }
	var sent []mail
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: &strings.Builder{},
		Mail: func(to, subject, body string) error { sent = append(sent, mail{to, subject, body}); return nil }}

	if err := srv.MailInbox(); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].to != "lan@example.com" || !strings.Contains(sent[0].body, "Writer sign-in") ||
		!strings.Contains(sent[0].body, base+"/r/"+req+"/release") {
		t.Fatalf("first look: %+v", sent)
	}
	if err := srv.MailInbox(); err != nil || len(sent) != 1 {
		t.Fatalf("a second look sent the same item again: %+v %v", sent, err)
	}
	if _, err := a.home.Append(req, record.Event{Lane: "t2", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "data"}}); err != nil {
		t.Fatal(err)
	}
	if err := srv.MailInbox(); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || !strings.Contains(sent[1].body, "Comment moderation") || strings.Contains(sent[1].body, "Writer sign-in") {
		t.Fatalf("after a new item: %+v", sent)
	}
}

func TestAnUnreadableRequestDoesNotStopTheInboxMail(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.member(op, "bad@example.com", "bakery-blog", "developer")

	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	open := func(req, by string, extra ...record.Event) {
		if _, err := a.home.Create(req, map[string]any{"title": "Comments", "opened_by": "person:" + by}); err != nil {
			t.Fatal(err)
		}
		for _, ev := range append([]record.Event{{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}}, extra...) {
			if _, err := a.home.Append(req, ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	open("r-20261122-100000-ffff", "lan@example.com",
		record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Writer sign-in"}},
		record.Event{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "auth"}})
	open("r-20261122-100000-dddd", "bad@example.com",
		record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment moderation"}},
		record.Event{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "data"}})
	open("r-20261122-100000-eeee", "bad@example.com",
		record.Event{Type: record.EvDecision, Detail: map[string]any{"ref": map[string]any{"path": "evidence/gone.json", "sha256": "00", "bytes": 1}}})

	var sent []string
	log := &strings.Builder{}
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: log,
		Mail: func(to, subject, body string) error { sent = append(sent, to); return nil }}
	for look := 1; look <= 2; look++ {
		if err := srv.MailInbox(); err != nil {
			t.Fatalf("look %d: %v", look, err)
		}
	}
	slices.Sort(sent)
	if !slices.Equal(sent, []string{"bad@example.com", "lan@example.com"}) || !strings.Contains(log.String(), "bad@example.com, request r-20261122-100000-eeee") {
		t.Fatalf("mails %v, log %q: want one mail each, sent once, and the unreadable request logged", sent, log.String())
	}
}
