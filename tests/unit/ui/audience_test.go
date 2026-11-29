package ui_test

import (
	"net/http"
	"net/url"
	"testing"
)

func TestAudienceChoiceFollowsTheUserThroughTheSession(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	session := func() struct{ AudienceView string } {
		return decode[struct{ AudienceView string }](t, a.get("/api/session", op))
	}
	if got := session().AudienceView; got != "" {
		t.Fatalf("before a choice the session carries %q", got)
	}
	if rec := a.post("/api/account/audience", url.Values{"view": {"client"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if got := session().AudienceView; got != "client" {
		t.Fatalf("session audienceView = %q, want client", got)
	}
	if rec := a.post("/api/account/audience", url.Values{"view": {"everyone"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown view: %d", rec.Code)
	}
	if got := session().AudienceView; got != "client" {
		t.Fatalf("a refused choice changed the stored one: %q", got)
	}
	other := a.member(op, "vi@example.com", "bakery-blog", "viewer")
	if got := decode[struct{ AudienceView string }](t, a.get("/api/session", other)).AudienceView; got != "" {
		t.Fatalf("another user inherited the choice: %q", got)
	}
	if rec := a.post("/api/account/audience", url.Values{"view": {"client"}}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", rec.Code)
	}
}
