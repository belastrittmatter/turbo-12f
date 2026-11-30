package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
)

func TestSuggestRepoSlug(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Build a bakery storefront app for fresh bread", "bakery-storefront-fresh-bread"},
		{"   ", "new-project"},
		{"In the video '22 kỹ năng…' … planning…", "video-22-ky-nang"},
		{"Lập kế hoạch đồ án tốt nghiệp", "lap-ke-hoach-do"},
		{"日本語だけ", "new-project"},
	}
	for _, c := range cases {
		if got := suggestRepoSlug(c.in); got != c.want {
			t.Errorf("suggestRepoSlug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDraftRepoNameAndMockUIApproveEndpoints(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{
		Home:    home,
		Access:  access.Open(home.DB),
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
func (stubCloudBackend) ConnectProject(record.Home, ghrepo.Repo, string, string, string) (devops.ConnectResult, error) {
	return devops.ConnectResult{}, nil
}
func (stubCloudBackend) InitProject(record.Home, string, string, string) (devops.ConnectResult, error) {
	return devops.ConnectResult{}, nil
}
func (stubCloudBackend) ReadProjectConfig(record.Home, string, string, string) (project.Config, bool, error) {
	return project.Config{}, false, nil
}
func (stubCloudBackend) StagingTree(context.Context, record.Home, string, string, string) (string, error) {
	return "", nil
}
func (stubCloudBackend) AgentAvailability() map[string]harnessAvailability { return nil }
func (stubCloudBackend) SetupStatus(context.Context) setup.StatusResponse {
	return setup.StatusResponse{}
}
func (stubCloudBackend) TestProvider(context.Context, string) (setup.TestResult, error) {
	return setup.TestResult{}, nil
}
func (stubCloudBackend) RepoOwners(context.Context, record.Home, string) (GitHubOwnersExport, error) {
	return GitHubOwnersExport{Login: "ada-gh", LoginReady: true, Orgs: []string{"acme-org"}}, nil
}
func (stubCloudBackend) SyncBoardPlan(context.Context, record.Home, string, string, string, string) (string, []GitHubManagedIssueExport, error) {
	return "", nil, nil
}
func (stubCloudBackend) CreateBoardIssue(context.Context, record.Home, string, string, string, string, string) (GitHubManagedIssueExport, error) {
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

func TestCloudProjectsAndHomeResolveWorkerBoundProjects(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := home.RegisterProject(record.ConnectedProject{
		Name:       "cloud-only-no-dir",
		Repository: "acme/cloud-only-no-dir",
	}); err != nil {
		t.Fatal(err)
	}
	if err := home.RegisterProject(record.ConnectedProject{
		Name:       "shop",
		RepoDir:    record.ProjectDir(home.Dir, "shop"),
		Repository: "acme/shop",
	}); err != nil {
		t.Fatal(err)
	}

	reqID := "r-20261128-153001-cd34"
	if _, err := home.Create(reqID, map[string]any{"title": "Worker bound", "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	// Simulate worker binding a project using a temp dir that does not exist on Vercel.
	if _, err := home.Append(reqID, record.Event{
		Type: record.EvProjectBound,
		Detail: map[string]any{
			"repo":   filepath.Join(t.TempDir(), "missing-worker-dir", "projects", "worker-app"),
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
		Type: record.EvProjectBound,
		Detail: map[string]any{
			"repo":   "/tmp/worker-999/projects/shop",
			"github": "acme/shop",
			"change": "c-2",
		},
	}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		Home:    home,
		Access:  access.Open(home.DB),
		BaseURL: "https://t12.example.com",
		Cloud:   stubCloudBackend{},
	}
	v := viewer{User: access.User{Email: "op@example.com", Operator: true}}

	// Note: worker-app has stateProject="" here unless set, so let's also register worker-app without RepoDir or set state.json;
	// here shopReqID has github="acme/shop" which should resolve to "shop" even with worker temp dir.
	prodRec := httptest.NewRecorder()
	srv.projectsPage(prodRec, httptest.NewRequest(http.MethodGet, "/api/projects", nil), v)
	if prodRec.Code != http.StatusOK {
		t.Fatalf("projectsPage = %d %s", prodRec.Code, prodRec.Body.String())
	}
	var pv projectsView
	if err := json.Unmarshal(prodRec.Body.Bytes(), &pv); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cloud-only-no-dir", "shop"} {
		if !slices.Contains(pv.Seen, want) {
			t.Fatalf("projectsPage seen = %v, missing %q", pv.Seen, want)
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
		if row.ID == shopReqID && row.Project == "shop" {
			foundShopReq = true
		}
	}
	if !foundShopReq {
		t.Fatalf("home requests = %+v, want %s bound to shop", hp.Requests, shopReqID)
	}
}

type capturingCloudBackend struct {
	stubCloudBackend
	stagingTree string
	dispatched  []string
}

func (c *capturingCloudBackend) StagingTree(context.Context, record.Home, string, string, string) (string, error) {
	return c.stagingTree, nil
}

func (c *capturingCloudBackend) RunReleaseHoldOrSignoff(home record.Home, reqID, verb, by, why, projectName, tree string) error {
	ledger := release.LedgerOf(home, projectName)
	if verb == "signoff" {
		return ledger.SignOff(release.SignOff{Request: reqID, Tree: tree, By: by, At: 1700000100})
	}
	return ledger.Hold(release.Hold{Request: reqID, By: by, Why: why, At: 1700000100})
}

func (c *capturingCloudBackend) Dispatch(_ record.Home, reqID, _, kind, projectName, _, _ string, _ map[string]string) error {
	c.dispatched = append(c.dispatched, kind+":"+projectName+":"+reqID)
	return nil
}

func TestCloudSidebarFiltersLocalAndDiscoversSnapshotsAndReleases(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Stale local-only project with empty Repository must NOT appear in cloud mode.
	if err := home.RegisterProject(record.ConnectedProject{
		Name:    "stale-local",
		RepoDir: "/Users/someone/local-only",
	}); err != nil {
		t.Fatal(err)
	}
	// Cloud-synced snapshot project on SSoT home/projects/<name>/config.json.
	snapDir := filepath.Join(home.Dir, "projects", "cloud-snap")
	if err := os.MkdirAll(snapDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapDir, "config.json"), []byte(`{"name":"cloud-snap","repository":"acme/cloud-snap","branches":{"main":"main","staging":"staging"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Conversation linked to GitHub repo without local boundRepo, plus visual snapshot & task metrics.
	reqID := "r-20261128-160000-ab12"
	if _, err := home.Create(reqID, map[string]any{
		"title":      "Cloud portal dashboard",
		"opened_by":  "person:op@example.com",
		"repository": map[string]any{"slug": "acme/cloud-snap", "url": "https://github.com/acme/cloud-snap", "defaultBranch": "main"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"github": "acme/cloud-snap", "change": "c-1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Type: orchestrator.EvTaskAdded, Lane: "t1", Detail: map[string]any{"title": "Dashboard tile", "sprint": 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Type: record.EvStepDone, Lane: "t1", Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.WriteReport(record.RoleReport{
		Request: reqID,
		Lane:    "t1",
		Role:    "ui-check",
		Step:    "ui-check",
		Verdict: record.Pass,
		Did:     []string{"Captured before/after screenshots"},
		Next:    "Proceed to release gate",
		Findings: []record.Finding{
			{ID: "f1", Rule: "ui-predicted", Severity: record.Note, Message: "Home at 1280x720 changed (before evidence/b.png, after evidence/a.png)"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := release.LedgerOf(home, "cloud-snap").SaveChecks(release.Checks{
		Tree:   "tree-abc123",
		Commit: "deadbeef",
		At:     1700000050,
		Checks: []release.Check{{Name: "unit", Verdict: string(record.Pass)}},
	}); err != nil {
		t.Fatal(err)
	}

	cloud := &capturingCloudBackend{stagingTree: "tree-abc123"}
	srv := &Server{
		Home:    home,
		Access:  access.Open(home.DB),
		BaseURL: "https://t12.example.com",
		Cloud:   cloud,
	}
	v := viewer{User: access.User{Email: "op@example.com", Operator: true}}

	// Verify /api/projects excludes stale-local and discovers cloud-snap.
	prodRec := httptest.NewRecorder()
	srv.projectsPage(prodRec, httptest.NewRequest(http.MethodGet, "/api/projects", nil), v)
	if prodRec.Code != http.StatusOK {
		t.Fatalf("projectsPage = %d %s", prodRec.Code, prodRec.Body.String())
	}
	var pv projectsView
	if err := json.Unmarshal(prodRec.Body.Bytes(), &pv); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(pv.Seen, "stale-local") {
		t.Fatalf("stale-local must be excluded in cloud mode, got %v", pv.Seen)
	}
	if !slices.Contains(pv.Seen, "cloud-snap") {
		t.Fatalf("cloud-snap missing from cloud projects seen: %v", pv.Seen)
	}

	// Verify /api/p/cloud-snap exposes teamRoles, contributors, milestones, and release center.
	pReq := httptest.NewRequest(http.MethodGet, "/api/p/cloud-snap", nil)
	pReq.SetPathValue("project", "cloud-snap")
	pRec := httptest.NewRecorder()
	srv.projectRollupPage(pRec, pReq, v)
	if pRec.Code != http.StatusOK {
		t.Fatalf("projectRollupPage = %d %s", pRec.Code, pRec.Body.String())
	}
	var pp projectPage
	if err := json.Unmarshal(pRec.Body.Bytes(), &pp); err != nil {
		t.Fatal(err)
	}
	if !pp.Repository.Healthy || pp.Repository.Slug != "acme/cloud-snap" {
		t.Fatalf("cloud-snap repository unexpected: %+v", pp.Repository)
	}
	if len(pp.TeamRoles) == 0 || pp.TeamRoles[0].Title != "UI QA Engineer" {
		t.Fatalf("teamRoles = %+v, want UI QA Engineer", pp.TeamRoles)
	}
	if len(pp.Contributors) == 0 || pp.Contributors[0].Actor != "op@example.com" {
		t.Fatalf("contributors = %+v", pp.Contributors)
	}
	if len(pp.Milestones) == 0 || pp.Milestones[0].Name != "Sprint 1" {
		t.Fatalf("milestones = %+v", pp.Milestones)
	}
	if pp.Release.PrimaryRequest != reqID || !pp.Release.CanSignOff {
		t.Fatalf("release = %+v, want PrimaryRequest=%s and CanSignOff=true", pp.Release, reqID)
	}

	// Verify /api/c/{id}/conversation exposes pairs visual snapshots.
	cReq := httptest.NewRequest(http.MethodGet, "/api/c/"+reqID+"/conversation", nil)
	cReq.SetPathValue("id", reqID)
	cRec := httptest.NewRecorder()
	srv.conversationPage(cRec, cReq, v)
	if cRec.Code != http.StatusOK {
		t.Fatalf("conversationPage = %d %s", cRec.Code, cRec.Body.String())
	}
	var cp conversationPage
	if err := json.Unmarshal(cRec.Body.Bytes(), &cp); err != nil {
		t.Fatal(err)
	}
	if len(cp.Pairs) != 1 || cp.Pairs[0].After != "a.png" {
		t.Fatalf("conversation pairs = %+v", cp.Pairs)
	}

	// Sign off via project-level release endpoint, then trigger merge.
	signForm := url.Values{"verb": {"signoff"}, "request": {reqID}}
	signReq := httptest.NewRequest(http.MethodPost, "/api/p/cloud-snap/release", strings.NewReader(signForm.Encode()))
	signReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	signReq.SetPathValue("project", "cloud-snap")
	signRec := httptest.NewRecorder()
	srv.projectReleaseAction(signRec, signReq, v)
	if signRec.Code != http.StatusOK {
		t.Fatalf("project signoff = %d %s", signRec.Code, signRec.Body.String())
	}

	mergeForm := url.Values{"verb": {"merge"}}
	mergeReq := httptest.NewRequest(http.MethodPost, "/api/p/cloud-snap/release", strings.NewReader(mergeForm.Encode()))
	mergeReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mergeReq.SetPathValue("project", "cloud-snap")
	mergeRec := httptest.NewRecorder()
	srv.projectReleaseAction(mergeRec, mergeReq, v)
	if mergeRec.Code != http.StatusOK {
		t.Fatalf("project merge = %d %s", mergeRec.Code, mergeRec.Body.String())
	}
	if !slices.Contains(cloud.dispatched, "release-merge:cloud-snap:"+reqID) {
		t.Fatalf("expected release-merge dispatch, got %v", cloud.dispatched)
	}
}

func TestCloudTeamEndpointsAndStagingSession(t *testing.T) {
	home, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	acc := access.Open(home.DB)
	if _, err := acc.SignUp("op@example.com", access.SignUpOptions{Password: "operator-pass-123", FirstOperator: true}); err != nil {
		t.Fatal(err)
	}
	if err := home.RegisterProject(record.ConnectedProject{
		Name:       "storefront",
		Repository: "acme/storefront",
	}); err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		Home:        home,
		Access:      acc,
		BaseURL:     "https://t12.example.com",
		Cloud:       stubCloudBackend{},
		Environment: "staging",
		StateBranch: "staging",
	}
	v := viewer{User: access.User{Email: "op@example.com", Operator: true}}

	// Verify /api/session exposes staging environment + stateBranch.
	sessRec := httptest.NewRecorder()
	srv.session(sessRec, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if sessRec.Code != http.StatusOK || !strings.Contains(sessRec.Body.String(), `"environment":"staging"`) || !strings.Contains(sessRec.Body.String(), `"stateBranch":"staging"`) {
		t.Fatalf("unexpected session response: %d %s", sessRec.Code, sessRec.Body.String())
	}

	// Create team -> assign project -> invite member -> inspect team detail & project access inheritance.
	createForm := url.Values{"name": {"Commerce"}, "description": {"Storefront apps"}}
	cReq := httptest.NewRequest(http.MethodPost, "/api/teams", strings.NewReader(createForm.Encode()))
	cReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cRec := httptest.NewRecorder()
	srv.createTeam(cRec, cReq, v)
	if cRec.Code != http.StatusOK {
		t.Fatalf("createTeam = %d %s", cRec.Code, cRec.Body.String())
	}

	assignForm := url.Values{"project": {"storefront"}, "action": {"add"}}
	aReq := httptest.NewRequest(http.MethodPost, "/api/t/commerce/projects", strings.NewReader(assignForm.Encode()))
	aReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	aReq.SetPathValue("team", "commerce")
	aRec := httptest.NewRecorder()
	srv.assignTeamProject(aRec, aReq, v)
	if aRec.Code != http.StatusOK {
		t.Fatalf("assignTeamProject = %d %s", aRec.Code, aRec.Body.String())
	}

	invForm := url.Values{"email": {"member@example.com"}, "role": {"member"}}
	iReq := httptest.NewRequest(http.MethodPost, "/api/t/commerce/members/invite", strings.NewReader(invForm.Encode()))
	iReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	iReq.SetPathValue("team", "commerce")
	iRec := httptest.NewRecorder()
	srv.inviteTeamMember(iRec, iReq, v)
	if iRec.Code != http.StatusOK {
		t.Fatalf("inviteTeamMember = %d %s", iRec.Code, iRec.Body.String())
	}

	tReq := httptest.NewRequest(http.MethodGet, "/api/t/commerce", nil)
	tReq.SetPathValue("team", "commerce")
	tRec := httptest.NewRecorder()
	srv.teamDetailPage(tRec, tReq, v)
	if tRec.Code != http.StatusOK {
		t.Fatalf("teamDetailPage = %d %s", tRec.Code, tRec.Body.String())
	}
	var tp teamDetailPage
	if err := json.Unmarshal(tRec.Body.Bytes(), &tp); err != nil {
		t.Fatal(err)
	}
	if tp.Name != "Commerce" || len(tp.Projects) != 1 || tp.Projects[0].Name != "storefront" || len(tp.Members) != 2 {
		t.Fatalf("unexpected teamDetailPage: %+v", tp)
	}

	paReq := httptest.NewRequest(http.MethodGet, "/api/p/storefront/access", nil)
	paReq.SetPathValue("project", "storefront")
	paRec := httptest.NewRecorder()
	srv.projectAccessPage(paRec, paReq, v)
	if paRec.Code != http.StatusOK {
		t.Fatalf("projectAccessPage = %d %s", paRec.Code, paRec.Body.String())
	}
	var pap projectAccessPage
	if err := json.Unmarshal(paRec.Body.Bytes(), &pap); err != nil {
		t.Fatal(err)
	}
	if pap.Team == nil || pap.Team.Slug != "commerce" || len(pap.TeamMembers) != 1 || pap.TeamMembers[0].Email != "member@example.com" {
		t.Fatalf("expected team inheritance in projectAccessPage, got %+v", pap)
	}
}
