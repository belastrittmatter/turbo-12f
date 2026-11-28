package ui

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestSuggestRepoSlug(t *testing.T) {
	if got := suggestRepoSlug("Build a bakery storefront app for fresh bread"); got != "bakery-storefront-fresh-bread" {
		t.Fatalf("suggestRepoSlug = %q", got)
	}
	if got := suggestRepoSlug("   "); got != "new-project" {
		t.Fatalf("empty suggestRepoSlug = %q", got)
	}
}

func TestDraftRepoNameAndMockUIApproveEndpoints(t *testing.T) {
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{
		Home:    home,
		Access:  access.Open(home),
		BaseURL: "https://t12.example.com",
	}
	reqID := "r-20261128-153000-ab12"
	if _, err := home.Create(reqID, map[string]any{"title": "Bakery shop", "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Type: "repo-name-suggested", Detail: map[string]any{"name": "bakery-shop"}}); err != nil {
		t.Fatal(err)
	}

	v := viewer{User: access.User{Email: "op@example.com", Operator: true}}
	h := srv.Handler()
	_ = h

	form := url.Values{"name": {"artisan-bakery"}}
	req := httptest.NewRequest(http.MethodPost, "/api/c/"+reqID+"/repo-name", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("id", reqID)
	rec := httptest.NewRecorder()
	srv.setRepoName(rec, req, v)
	if rec.Code != http.StatusOK {
		t.Fatalf("setRepoName status=%d body=%s", rec.Code, rec.Body.String())
	}

	name, confirmed := srv.resolvedDraftRepoName(reqID)
	if !confirmed || name != "artisan-bakery" {
		t.Fatalf("resolvedDraftRepoName = (%q, %v)", name, confirmed)
	}

	mform := url.Values{"tokens": {`{"accent":"#2563EB"}`}}
	mreq := httptest.NewRequest(http.MethodPost, "/api/c/"+reqID+"/mock-ui/approve", strings.NewReader(mform.Encode()))
	mreq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mreq.SetPathValue("id", reqID)
	mrec := httptest.NewRecorder()
	srv.approveMockUI(mrec, mreq, v)
	if mrec.Code != http.StatusOK {
		t.Fatalf("approveMockUI status=%d body=%s", mrec.Code, mrec.Body.String())
	}
}
