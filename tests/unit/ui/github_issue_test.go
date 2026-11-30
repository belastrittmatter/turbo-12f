package ui_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func (a *app) withIssueReader(t *testing.T, fn func(string) (ghissue.Issue, error)) {
	t.Helper()
	dir := filepath.Dir(a.calls)
	fake := filepath.Join(dir, "t12")
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: fake, ReadIssue: fn}).Handler()
}

func TestStartingRequestFromGitHubIssueEnforcesPermissionsAndPassesSnapshot(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")
	a.connectGitHub(viewer)
	editor := a.member(op, "editor@example.com", "bakery-blog", "editor")
	a.connectGitHub(editor)

	snapOut := filepath.Join(filepath.Dir(a.calls), "staged-snapshot.json")
	script := "#!/bin/sh\nprev=''\nfor a in \"$@\"; do\n  if [ \"$prev\" = '--issue-file' ]; then cp \"$a\" '" + snapOut + "'; fi\n  prev=\"$a\"\n  printf '%s|' \"$a\" >> '" + a.calls + "'\ndone\necho >> '" + a.calls + "'\n"
	if err := exefile.Write(filepath.Join(filepath.Dir(a.calls), "t12"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	called := false
	a.withIssueReader(t, func(ref string) (ghissue.Issue, error) {
		called = true
		return ghissue.Issue{
			Ref:    ref,
			URL:    "https://github.com/acme/shop/issues/42",
			Repo:   "acme/shop",
			Number: 42,
			Title:  "Add wish list",
			Body:   "Users want to save items.",
			State:  "open",
			Author: "alice",
		}, nil
	})

	for name, tc := range map[string]struct {
		session string
		form    url.Values
		want    int
	}{
		"viewer cannot start on project": {viewer, url.Values{"issue": {"acme/shop#42"}, "project": {"bakery-blog"}}, http.StatusForbidden},
		"editor cannot start on florist": {editor, url.Values{"issue": {"acme/shop#42"}, "project": {"florist"}}, http.StatusForbidden},
		"empty text and empty issue":     {op, url.Values{"text": {"  "}, "issue": {"  "}}, http.StatusBadRequest},
	} {
		if rec := a.post("/api/requests", tc.form, tc.session); rec.Code != tc.want {
			t.Errorf("%s: got %d %s, want %d", name, rec.Code, rec.Body.String(), tc.want)
		}
	}
	if called {
		t.Fatal("ReadIssue was called on rejected permission/empty request")
	}

	rec := a.post("/api/requests", url.Values{"issue": {"https://github.com/acme/shop/issues/42"}, "project": {"bakery-blog"}}, editor)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor start from issue: %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, editor, "/api/home")
	if !strings.Contains(calls[0], "|--project-dir|") || !strings.Contains(calls[0], "|--issue|acme/shop#42|--issue-file|") || strings.Contains(calls[0], "|--|") {
		t.Fatalf("unexpected t12 args for issue-only start: %s", calls[0])
	}
	snapBytes, err := os.ReadFile(snapOut)
	if err != nil {
		t.Fatal(err)
	}
	var snap ghissue.Issue
	if err := json.Unmarshal(snapBytes, &snap); err != nil || snap.Title != "Add wish list" || snap.Author != "alice" {
		t.Fatalf("staged snapshot mismatch: err=%v snap=%+v", err, snap)
	}

	rec = a.post("/api/requests", url.Values{"issue": {"acme/shop#42"}, "text": {"Prioritize mobile"}, "project": {"bakery-blog"}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator start from issue + text: %d %s", rec.Code, rec.Body.String())
	}
	calls = a.callsAfter(2, op, "/api/home")
	if !strings.HasSuffix(calls[1], "|--|Prioritize mobile|") {
		t.Fatalf("expected extra text after --, got: %s", calls[1])
	}

	// Anyone may start a project of their own from an issue; only now is the issue read.
	called = false
	if rec := a.post("/api/requests", url.Values{"issue": {"acme/shop#42"}}, editor); rec.Code != http.StatusOK || !called {
		t.Fatalf("editor starts a new project from an issue: %d %s (issue read: %v)", rec.Code, rec.Body.String(), called)
	}
}

func TestStartingRequestFromGitHubIssueRejectsBadRefsAndMapsUpstreamErrors(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	var nextErr error
	readerCalls := 0
	a.withIssueReader(t, func(ref string) (ghissue.Issue, error) {
		readerCalls++
		return ghissue.Issue{}, nextErr
	})

	for _, bad := range []string{"#42", "acme/shop#0", "https://github.com/acme/shop/pull/42"} {
		rec := a.post("/api/requests", url.Values{"issue": {bad}, "project": {"bakery-blog"}}, op)
		if rec.Code != http.StatusBadRequest || decode[errorBody](t, rec).Error == "" {
			t.Errorf("bad ref %q: got %d %s", bad, rec.Code, rec.Body.String())
		}
	}
	if readerCalls != 0 {
		t.Fatalf("ReadIssue called %d times on syntactically invalid refs", readerCalls)
	}

	for name, tc := range map[string]struct {
		err      error
		wantCode int
		wantMsg  string
	}{
		"auth missing":  {&ghissue.Error{Kind: ghissue.KindAuth, Msg: "run gh auth login"}, http.StatusBadGateway, "gh auth login"},
		"not found":     {&ghissue.Error{Kind: ghissue.KindNotFound, Msg: "issue not found"}, http.StatusNotFound, "not found"},
		"rate limited":  {&ghissue.Error{Kind: ghissue.KindRateLimit, Msg: "rate limit exceeded"}, http.StatusTooManyRequests, "rate limit"},
		"pull object":   {&ghissue.Error{Kind: ghissue.KindPullRequest, Msg: "is a pull request"}, http.StatusBadRequest, "pull request"},
		"generic error": {&ghissue.Error{Kind: ghissue.KindUnavailable, Msg: "network down"}, http.StatusBadGateway, "network down"},
	} {
		nextErr = tc.err
		rec := a.post("/api/requests", url.Values{"issue": {"acme/shop#42"}, "project": {"bakery-blog"}}, op)
		body := decode[errorBody](t, rec)
		if rec.Code != tc.wantCode || !strings.Contains(body.Error, tc.wantMsg) {
			t.Errorf("%s: got %d %q, want %d containing %q", name, rec.Code, body.Error, tc.wantCode, tc.wantMsg)
		}
		if rec.Code == http.StatusUnauthorized {
			t.Errorf("%s: must never return 401 so web session is not cleared", name)
		}
	}
	if _, err := os.Stat(a.calls); err == nil {
		t.Fatal("t12 was invoked despite GitHub fetch errors")
	}
}

func TestHomeAndRequestPagesExposeSafeSourceMetadata(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const reqID = "r-20261125-120000-cafe"
	if _, err := a.home.Create(reqID, map[string]any{
		"title":     "Closed issue title",
		"opened_by": "person:lan@example.com",
		"source": map[string]any{
			"ref":    "acme/shop#88",
			"url":    "https://github.com/acme/shop/issues/88",
			"title":  "Closed issue full title from GitHub",
			"state":  "closed",
			"author": "alice",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(reqID, record.Event{Type: record.EvInput, Detail: map[string]any{"turn": 1, "text": "From GitHub issue..."}}); err != nil {
		t.Fatal(err)
	}

	const evilReq = "r-20261125-120000-bad0"
	if _, err := a.home.Create(evilReq, map[string]any{
		"title": "Unsafe link",
		"source": map[string]any{
			"ref": "acme/shop#1",
			"url": "javascript:alert(1)",
		},
	}); err != nil {
		t.Fatal(err)
	}

	type source struct {
		Ref, URL, Title, State, Author string
	}
	conv := decode[struct {
		FullTitle string
		Source    *source
	}](t, a.get("/api/r/"+reqID+"/conversation", op))
	if conv.FullTitle != "Closed issue full title from GitHub" || conv.Source == nil ||
		conv.Source.Ref != "acme/shop#88" || conv.Source.URL != "https://github.com/acme/shop/issues/88" ||
		conv.Source.State != "closed" || conv.Source.Author != "alice" {
		t.Fatalf("conversation source/fullTitle mismatch: %+v", conv)
	}

	evilConv := decode[struct{ Source *source }](t, a.get("/api/r/"+evilReq+"/conversation", op))
	if evilConv.Source == nil || evilConv.Source.URL != "" {
		t.Fatalf("unsafe source URL was not stripped: %+v", evilConv.Source)
	}

	home := decode[struct {
		Requests []struct {
			ID     string
			Source *source
		}
	}](t, a.get("/api/home", op))
	found := false
	for _, r := range home.Requests {
		if r.ID == reqID {
			found = true
			if r.Source == nil || r.Source.Ref != "acme/shop#88" {
				t.Fatalf("home request missing source: %+v", r)
			}
		}
	}
	if !found {
		t.Fatalf("home did not list %s", reqID)
	}
}
