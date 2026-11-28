package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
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

type stubCloudBackend struct{}

func (stubCloudBackend) RunAsk(record.Home, CloudAskInput) error { return nil }
func (stubCloudBackend) UpdateIssues(record.Home, string, []ghissue.Issue, string, string, string, int) error {
	return nil
}
func (stubCloudBackend) Dispatch(record.Home, string, string, string, string, string, string, map[string]string) error {
	return nil
}
func (stubCloudBackend) JobStatus(record.Home, string) (CloudJobStatus, bool) {
	return CloudJobStatus{}, false
}
func (stubCloudBackend) CancelJob(record.Home, string, bool, string) error { return nil }
func (stubCloudBackend) ConnectProduct(record.Home, ghrepo.Repo, string, string, string) (devops.ConnectResult, error) {
	return devops.ConnectResult{}, nil
}
func (stubCloudBackend) InitProduct(record.Home, string, string, string) (devops.ConnectResult, error) {
	return devops.ConnectResult{}, nil
}
func (stubCloudBackend) ReadProductConfig(record.Home, string, string, string) (product.Config, bool, error) {
	return product.Config{}, false, nil
}
func (stubCloudBackend) StagingTree(context.Context, record.Home, string, string, string) (string, error) {
	return "", nil
}
func (stubCloudBackend) AgentAvailability() map[string]harnessAvailability { return nil }
func (stubCloudBackend) SetupStatus(context.Context) setup.StatusResponse  { return setup.StatusResponse{} }
func (stubCloudBackend) TestProvider(context.Context, string) (setup.TestResult, error) {
	return setup.TestResult{}, nil
}
func (stubCloudBackend) GitHubOwnerName() string { return "acme" }
func (stubCloudBackend) SyncProjectPlan(context.Context, record.Home, string, string, string, string) (string, []GitHubManagedIssueExport, error) {
	return "", nil, nil
}
func (stubCloudBackend) CreateProjectIssue(context.Context, record.Home, string, string, string, string, string) (GitHubManagedIssueExport, error) {
	return GitHubManagedIssueExport{}, nil
}
func (stubCloudBackend) RunConfirmState(record.Home, string, string, string, string) error {
	return nil
}
func (stubCloudBackend) RunApprove(record.Home, string, string, string, string, string, bool) error {
	return nil
}
func (stubCloudBackend) RunReleaseHoldOrSignoff(record.Home, string, string, string, string, string, string) error {
	return nil
}
func (stubCloudBackend) RunChange(record.Home, string, string, string, string, string) error {
	return nil
}

func TestCloudProductsAndHomeResolveWorkerBoundProducts(t *testing.T) {
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := home.RegisterProduct(record.ConnectedProduct{
		Name:       "cloud-only-no-dir",
		Repository: "acme/cloud-only-no-dir",
	}); err != nil {
		t.Fatal(err)
	}
	if err := home.RegisterProduct(record.ConnectedProduct{
		Name:       "shop",
		RepoDir:    record.ProductDir(home.Dir, "shop"),
		Repository: "acme/shop",
	}); err != nil {
		t.Fatal(err)
	}

	reqID := "r-20261128-153001-cd34"
	if _, err := home.Create(reqID, map[string]any{"title": "Worker bound", "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	// Simulate worker binding a product using a temp dir that does not exist on Vercel.
	if _, err := home.Append(reqID, record.Event{
		Type: record.EvProductBound,
		Detail: map[string]any{
			"repo":   filepath.Join(t.TempDir(), "missing-worker-dir", "products", "worker-app"),
			"github": "acme/worker-app",
			"change": "c-1",
		},
	}); err != nil {
		t.Fatal(err)
	}
	// Also bind a conversation for "shop" using a worker temp dir path.
	shopReqID := "r-20261128-153002-ef56"
	if _, err := home.Create(shopReqID, map[string]any{"title": "Shop feature", "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(shopReqID, record.Event{
		Type: record.EvProductBound,
		Detail: map[string]any{
			"repo":   "/tmp/worker-999/products/shop",
			"github": "acme/shop",
			"change": "c-2",
		},
	}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		Home:    home,
		Access:  access.Open(home),
		BaseURL: "https://t12.example.com",
		Cloud:   stubCloudBackend{},
	}
	v := viewer{User: access.User{Email: "op@example.com", Operator: true}}

	// Note: worker-app has stateProduct="" here unless set, so let's also register worker-app without RepoDir or set state.json;
	// here shopReqID has github="acme/shop" which should resolve to "shop" even with worker temp dir.
	prodRec := httptest.NewRecorder()
	srv.productsPage(prodRec, httptest.NewRequest(http.MethodGet, "/api/products", nil), v)
	if prodRec.Code != http.StatusOK {
		t.Fatalf("productsPage = %d %s", prodRec.Code, prodRec.Body.String())
	}
	var pv productsView
	if err := json.Unmarshal(prodRec.Body.Bytes(), &pv); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cloud-only-no-dir", "shop"} {
		if !slices.Contains(pv.Seen, want) {
			t.Fatalf("productsPage seen = %v, missing %q", pv.Seen, want)
		}
	}

	homeRec := httptest.NewRecorder()
	srv.home(homeRec, httptest.NewRequest(http.MethodGet, "/api/home", nil), v)
	if homeRec.Code != http.StatusOK {
		t.Fatalf("home = %d %s", homeRec.Code, homeRec.Body.String())
	}
	var hp homePage
	if err := json.Unmarshal(homeRec.Body.Bytes(), &hp); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cloud-only-no-dir", "shop"} {
		if !slices.Contains(hp.Seen, want) {
			t.Fatalf("home seen = %v, missing %q", hp.Seen, want)
		}
	}
	foundShopReq := false
	for _, row := range hp.Requests {
		if row.ID == shopReqID && row.Product == "shop" {
			foundShopReq = true
		}
	}
	if !foundShopReq {
		t.Fatalf("home requests = %+v, want %s bound to shop", hp.Requests, shopReqID)
	}
}
