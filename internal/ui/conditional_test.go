package ui

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	condConvA = "r-20261201-100000-aaaa"
	condConvB = "r-20261201-100000-bbbb"
)

type condFixture struct {
	accountFixture
	h      http.Handler
	cookie *http.Cookie
	builds atomic.Int32
	now    time.Time
}

// newCondFixture serves the real routes plus /probe/{id}, a conversation page that counts how often it is built.
func newCondFixture(t *testing.T) *condFixture {
	t.Helper()
	f := &condFixture{accountFixture: newAccountFixture(t), now: time.Date(2026, 12, 1, 10, 0, 5, 0, time.UTC)}
	f.srv.cond.now = func() time.Time { return f.now }
	for _, id := range []string{condConvA, condConvB} {
		if _, err := f.srv.Home.Create(id, map[string]any{"title": id, "opened_by": "person:op@example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	sid, _, err := f.acc.SignInPassword(f.op.Email, "operator-pass-123")
	if err != nil {
		t.Fatal(err)
	}
	f.cookie = &http.Cookie{Name: CookieName, Value: sid}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /probe/{id}", f.srv.signedIn(f.srv.conditional(convPage, func(w http.ResponseWriter, r *http.Request, v viewer) {
		f.builds.Add(1)
		writeJSON(w, http.StatusOK, map[string]string{"id": r.PathValue("id")})
	})))
	mux.HandleFunc("GET /api/c/{id}/conversation", f.srv.signedIn(f.srv.conditional(convPage, f.srv.conversationPage)))
	f.h = mux
	return f
}

func (f *condFixture) get(path, ifNoneMatch string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func (f *condFixture) etag(t *testing.T, path string) string {
	t.Helper()
	rec := f.get(path, "", f.cookie)
	tag := rec.Header().Get("ETag")
	if rec.Code != http.StatusOK || tag == "" {
		t.Fatalf("GET %s = %d, ETag %q, body %s", path, rec.Code, tag, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private, no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	return tag
}

func (f *condFixture) appendEvent(t *testing.T, id string) {
	t.Helper()
	if _, err := f.srv.Home.Append(id, record.Event{Type: "note", Detail: map[string]any{"n": 1}}); err != nil {
		t.Fatal(err)
	}
}

func TestPageVersionFollowsOnlyWhatThePageReads(t *testing.T) {
	f := newCondFixture(t)
	probeA := "/probe/" + condConvA
	tag := f.etag(t, probeA)
	if again := f.etag(t, probeA); again != tag {
		t.Fatalf("nothing changed but the version did: %s -> %s", tag, again)
	}

	f.appendEvent(t, condConvB)
	if got := f.etag(t, probeA); got != tag {
		t.Fatal("an event in another conversation changed this page's version")
	}

	f.appendEvent(t, condConvA)
	afterEvent := f.etag(t, probeA)
	if afterEvent == tag {
		t.Fatal("an event in the conversation did not change its version")
	}

	if _, err := f.srv.Home.DB.PutDoc(f.srv.ctx(), "context-state", condConvA, map[string]any{"a": 1}, db.Any); err != nil {
		t.Fatal(err)
	}
	afterDoc := f.etag(t, probeA)
	if afterDoc == afterEvent {
		t.Fatal("a document of the conversation did not change its version")
	}

	if _, err := f.acc.CreateTeam(f.op, "", "Studio", ""); err != nil {
		t.Fatal(err)
	}
	if got := f.etag(t, probeA); got == afterDoc {
		t.Fatal("a change to accounts and teams did not change the version")
	}

	last := f.etag(t, probeA)
	f.now = f.now.Add(2 * time.Minute)
	if got := f.etag(t, probeA); got == last {
		t.Fatal("the version did not expire with the minute")
	}
}

func TestMatchingVersionAnswers304WithoutBuildingThePage(t *testing.T) {
	f := newCondFixture(t)
	path := "/probe/" + condConvA
	tag := f.etag(t, path)
	built := f.builds.Load()

	rec := f.get(path, tag, f.cookie)
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 || rec.Header().Get("ETag") != tag {
		t.Fatalf("matching If-None-Match = %d, ETag %q, body %q", rec.Code, rec.Header().Get("ETag"), rec.Body.String())
	}
	if f.builds.Load() != built {
		t.Fatal("the page was built for a 304")
	}

	f.appendEvent(t, condConvA)
	rec = f.get(path, tag, f.cookie)
	if rec.Code != http.StatusOK || f.builds.Load() != built+1 {
		t.Fatalf("a stale If-None-Match = %d after %d builds", rec.Code, f.builds.Load()-built)
	}
}

func TestMatchingVersionNeverSkipsTheAccessCheck(t *testing.T) {
	f := newCondFixture(t)
	path := "/api/c/" + condConvA + "/conversation"
	tag := f.etag(t, path)

	if rec := f.get(path, tag, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out with a valid version = %d, want 401", rec.Code)
	}
	if rec := f.get(path, tag, &http.Cookie{Name: CookieName, Value: "not-a-session"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unknown session with a valid version = %d, want 401", rec.Code)
	}

	if _, err := f.acc.SignUp("lee@example.com", access.SignUpOptions{Password: "lee-password-123", Local: true}); err != nil {
		t.Fatal(err)
	}
	sid, _, err := f.acc.SignInPassword("lee@example.com", "lee-password-123")
	if err != nil {
		t.Fatal(err)
	}
	lee := &http.Cookie{Name: CookieName, Value: sid}
	if rec := f.get(path, tag, lee); rec.Code != http.StatusNotFound {
		t.Fatalf("another account with the operator's version = %d, want 404", rec.Code)
	}
	if rec := f.get(path, "", lee); rec.Code != http.StatusNotFound || rec.Header().Get("ETag") != "" {
		t.Fatalf("another account = %d with ETag %q, want 404 and none", rec.Code, rec.Header().Get("ETag"))
	}
}
