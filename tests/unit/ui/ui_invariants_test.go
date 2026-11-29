package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestARequestAMemberMayNotSeeIsA404TheSameAsOneThatDoesNotExist(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	member := a.member(op, "baker@example.com", "bakery-blog", "viewer")
	hidden, missing := a.get("/api/r/"+floristReq, member), a.get("/api/r/r-20261122-100000-cccc", member)
	if hidden.Code != http.StatusNotFound || missing.Code != http.StatusNotFound || hidden.Body.String() != missing.Body.String() {
		t.Fatalf("another team's request: %d %q; a request that does not exist: %d %q", hidden.Code, hidden.Body.String(), missing.Code, missing.Body.String())
	}
}

func TestATesterSeesTheScriptAndNotTheRequestsStateOrNow(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const req = "r-20261122-100000-abab"
	if _, err := a.home.Create(req, map[string]any{"title": "Reader comments", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	before := a.log.Len()
	if rec := a.post("/api/r/"+req+"/bugbash/invite", url.Values{"email": {"tess@example.com"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("invite a tester: %d %s", rec.Code, rec.Body.String())
	}
	tester := a.signIn(linkRe.FindStringSubmatch(a.log.String()[before:])[1], "")
	type page struct {
		Tester     bool
		Now, State string
	}
	if acceptor := decode[page](t, a.get("/api/r/"+req+"/bugbash", op)); acceptor.Tester || acceptor.State == "" {
		t.Fatalf("the acceptor's page: %+v", acceptor)
	}
	if got := decode[page](t, a.get("/api/r/"+req+"/bugbash", tester)); !got.Tester || got.Now != "" || got.State != "" {
		t.Fatalf("the tester's page shows more of the request than the script: %+v", got)
	}
}

func TestAnInboxItemIsNotMailedToSomeoneTakenOffTheTeam(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.member(op, "ed@example.com", "bakery-blog", "editor")
	for req, by := range map[string]string{"r-20261122-100000-abab": "ed@example.com", "r-20261122-100000-acac": "lan@example.com"} {
		a.openedOnBakery(t, req, by)
		for _, ev := range []record.Event{
			{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Writer sign-in"}},
			{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "auth"}},
		} {
			if _, err := a.home.Append(req, ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	st, _ := a.acc.Read()
	if err := a.acc.SetLevel(operatorOf(st), "bakery-blog", "ed@example.com", ""); err != nil {
		t.Fatal(err)
	}
	var sent []string
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: &strings.Builder{},
		Mail: func(to, subject, body string) error { sent = append(sent, to); return nil }}
	if err := srv.MailInbox(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent, []string{"lan@example.com"}) {
		t.Fatalf("mails to %v: a person taken off the team no longer acts on the project", sent)
	}
}

func inboxRequest(t *testing.T, a *app, req string) {
	t.Helper()
	a.openedOnBakery(t, req, "lan@example.com")
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Writer sign-in"}},
		{Lane: "t1", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "auth"}},
	} {
		if _, err := a.home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
}

func TestARequestThatCannotBeReadForAWhileIsNotMailedAgainWhenItCan(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.operator()
	const req = "r-20261122-100000-abab"
	inboxRequest(t, a, req)
	data := []byte(`{"choice":"x"}`)
	ref, err := a.home.Blob(req, "evidence/d.json", data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(req, record.Event{Type: record.EvDecision, Detail: map[string]any{"ref": map[string]any{"path": ref.Path, "sha256": ref.SHA256, "bytes": ref.Bytes}}}); err != nil {
		t.Fatal(err)
	}
	var sent []string
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: &strings.Builder{},
		Mail: func(to, subject, body string) error { sent = append(sent, to); return nil }}
	look := func() {
		t.Helper()
		if err := srv.MailInbox(); err != nil {
			t.Fatal(err)
		}
	}
	look()
	if len(sent) != 1 {
		t.Fatalf("first look: %v", sent)
	}
	if _, err := a.home.DB.Exec(t.Context(), `DELETE FROM files WHERE scope = $1 AND path = 'evidence/d.json'`, record.RequestScope(req)); err != nil {
		t.Fatal(err)
	}
	look()
	if _, err := a.home.Blob(req, "evidence/d.json", data); err != nil {
		t.Fatal(err)
	}
	look()
	if len(sent) != 1 {
		t.Fatalf("mails %v: an item already sent was mailed again after its request could not be read for a look", sent)
	}
}

func TestAnInboxThatCannotBeListedForAWhileIsNotMailedAgainWhenItCan(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.operator()
	const req = "r-20261122-100000-abab"
	inboxRequest(t, a, req)
	var sent []string
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: &strings.Builder{},
		Mail: func(to, subject, body string) error { sent = append(sent, to); return nil }}
	look := func() {
		t.Helper()
		if err := srv.MailInbox(); err != nil {
			t.Fatal(err)
		}
	}
	look()
	if len(sent) != 1 {
		t.Fatalf("first look: %v", sent)
	}
	corruptEvents(t, a.home, req)
	look()
	repairEvents(t, a.home, req)
	look()
	if len(sent) != 1 {
		t.Fatalf("mails %v: an item already sent was mailed again after the inbox could not be listed for a look", sent)
	}
}

func TestStartingARequestAnswersOnlyOnceTheFactoryHasMadeItsFolder(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	slow := filepath.Join(t.TempDir(), "t12")
	marker := filepath.Join(t.TempDir(), "started")
	script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do case \"$1\" in --id) id=\"$2\";; esac; shift; done\necho \"$id\" > '" + marker + ".tmp'\nmv '" + marker + ".tmp' '" + marker + "'\nsleep 1\n"
	if err := exefile.Write(slow, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: slow}).Handler()
	// The fake factory names the request it was told to open, then takes its time making it.
	go func() {
		for range 200 {
			if raw, err := os.ReadFile(marker); err == nil {
				time.Sleep(400 * time.Millisecond)
				_, _ = a.home.Create(strings.TrimSpace(string(raw)), map[string]any{"title": "A blog"})
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	rec := a.post("/api/requests", url.Values{"text": {"A blog"}, "project": {"bakery-blog"}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	id := decode[struct{ ID string }](t, rec).ID
	if !a.home.RequestExists(id) {
		t.Fatal("the answer came before the request existed, so the next page cannot find it")
	}
}
