package ui_test

import (
	"net/http"
	"slices"
	"testing"
)

// One request whose record cannot be read is skipped for a Member, not turned into a 500 for the whole list.
func TestACorruptRequestDoesNotBreakAMembersList(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	member := a.member(op, "baker@example.com", "bakery-blog", "viewer")

	const bad = "r-20261122-100000-cccc"
	if _, err := a.home.Create(bad, map[string]any{"title": "Broken", "opened_by": "person:baker@example.com"}); err != nil {
		t.Fatal(err)
	}
	corruptEvents(t, a.home, bad)

	rec := a.get("/api/home", member)
	if h := decode[homePayload](t, rec); rec.Code != http.StatusOK || !slices.Contains(h.ids(), bakeryReq) || slices.Contains(h.ids(), bad) {
		t.Fatalf("the Member's home: %d\n%s", rec.Code, rec.Body.String())
	}
}
