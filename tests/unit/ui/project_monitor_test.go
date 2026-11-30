package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func initFakeRemoteClone(t *testing.T, targetDir, branch string) {
	t.Helper()
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "package.json"), []byte(`{"name":"shop-site","scripts":{"dev":"vite","build":"vite build"},"dependencies":{"react":"19.0.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", branch},
		{"add", "-A"},
		{"commit", "-q", "-m", "initial"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = targetDir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func newProjectServerApp(t *testing.T, configure func(*ui.Server)) *app {
	t.Helper()
	h, err := record.Open(dbtest.New(t), filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "t12")
	if err := exefile.Write(fake, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s|' \"$a\"; done >> '"+calls+"'\necho >> '"+calls+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC)}
	acc := access.Store{DB: h.DB, Now: clk.now}
	log := &syncLog{}
	srv := &ui.Server{Home: h, Access: acc, BaseURL: base, Log: log, T12: fake}
	if configure != nil {
		configure(srv)
	}
	return &app{t: t, srv: srv.Handler(), acc: acc, home: h, log: log, clk: clk, calls: calls, origin: base}
}

func TestPostProjectsInitializesLocalAndConnectsGitHubWithZeroHostPathsInJSON(t *testing.T) {
	t.Parallel()
	a := newProjectServerApp(t, func(s *ui.Server) {
		s.GetGitHubRepo = func(ref string) (ghrepo.Repo, error) {
			return ghrepo.Repo{
				FullName:      ref,
				Owner:         "acme",
				Name:          "storefront",
				DefaultBranch: "main",
				HTMLURL:       "https://github.com/" + ref,
			}, nil
		}
		s.CloneOrSyncRepo = func(ref ghrepo.RepoRef, targetDir, defaultBranch string) error {
			initFakeRemoteClone(t, targetDir, defaultBranch)
			return nil
		}
	})
	op := a.operator()
	editor := a.member(op, "ed@example.com", "shop", "editor")
	parentDir := filepath.Dir(a.home.Dir)
	a.connectGitHub(editor)

	if rec := a.post("/api/projects", url.Values{"name": {"ed-app"}, "type": {"web-app"}}, editor); rec.Code != http.StatusOK {
		t.Fatalf("a Member's POST /api/projects = %d %s, want 200: anyone starts a project in their own team", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/teams", url.Values{"name": {"x"}}, ""); rec.Code == http.StatusOK {
		t.Fatal("a team was created without a session")
	}
	if rec := a.post("/api/projects", url.Values{"name": {"ed-app"}, "type": {"web-app"}}, a.member(op, "other@example.com", "shop", "editor")); rec.Code == http.StatusOK {
		t.Fatalf("another person started a project under a name that is taken: %d", rec.Code)
	}

	localRec := a.post("/api/projects", url.Values{"name": {"local-app"}, "type": {"web-app"}}, op)
	if localRec.Code != http.StatusOK {
		t.Fatalf("POST /api/projects (local init) = %d %s", localRec.Code, localRec.Body.String())
	}
	if strings.Contains(localRec.Body.String(), a.home.Dir) || strings.Contains(localRec.Body.String(), parentDir) {
		t.Fatalf("response leaked host path: %s", localRec.Body.String())
	}
	localBody := decode[struct {
		Ok      bool `json:"ok"`
		Project struct {
			Name          string `json:"name"`
			DefaultBranch string `json:"defaultBranch"`
			StagingBranch string `json:"stagingBranch"`
			Created       bool   `json:"created"`
			ProjectType   string `json:"projectType"`
		} `json:"project"`
	}](t, localRec)
	if !localBody.Ok || localBody.Project.Name != "local-app" || !localBody.Project.Created || localBody.Project.DefaultBranch != "main" || localBody.Project.StagingBranch != "staging" || localBody.Project.ProjectType != "web-app" {
		t.Fatalf("unexpected local project response: %+v", localBody)
	}
	if _, _, err := project.LoadRepo(record.ProjectDir(a.home.Dir, "local-app")); err != nil {
		t.Fatalf("initialized repo unreadable: %v", err)
	}

	ghRec := a.post("/api/projects", url.Values{"repo": {"acme/storefront"}, "name": {"shop"}}, op)
	if ghRec.Code != http.StatusOK {
		t.Fatalf("POST /api/projects (github) = %d %s", ghRec.Code, ghRec.Body.String())
	}
	if strings.Contains(ghRec.Body.String(), a.home.Dir) || strings.Contains(ghRec.Body.String(), parentDir) {
		t.Fatalf("github response leaked host path: %s", ghRec.Body.String())
	}
	ghBody := decode[struct {
		Project struct {
			Name       string `json:"name"`
			Repository string `json:"repository"`
		} `json:"project"`
	}](t, ghRec)
	if ghBody.Project.Name != "shop" || ghBody.Project.Repository != "acme/storefront" {
		t.Fatalf("unexpected github project response: %+v", ghBody)
	}

	for _, tc := range []struct {
		name string
		form url.Values
		want int
	}{
		{"duplicate-local", url.Values{"name": {"local-app"}, "type": {"web-app"}}, http.StatusConflict},
		{"duplicate-github-slug", url.Values{"repo": {"acme/other"}, "name": {"shop"}}, http.StatusConflict},
		{"reserved-name", url.Values{"name": {"home"}, "type": {"web-app"}}, http.StatusBadRequest},
		{"bad-slug", url.Values{"name": {"Bad Slug!"}, "type": {"web-app"}}, http.StatusBadRequest},
		{"bad-type", url.Values{"name": {"other-app"}, "type": {"desktop"}}, http.StatusBadRequest},
	} {
		rec := a.post("/api/projects", tc.form, op)
		if rec.Code != tc.want {
			t.Fatalf("%s = %d %s, want %d", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
		if strings.Contains(rec.Body.String(), parentDir) {
			t.Fatalf("%s error leaked host path: %s", tc.name, rec.Body.String())
		}
	}

	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for range 2 {
		wg.Go(func() {
			r := a.post("/api/projects", url.Values{"name": {"race-app"}, "type": {"web-blog"}}, op)
			codes <- r.Code
		})
	}
	wg.Wait()
	close(codes)
	var okCount, conflictCount int
	for c := range codes {
		switch c {
		case http.StatusOK:
			okCount++
		case http.StatusConflict:
			conflictCount++
		default:
			t.Fatalf("unexpected concurrent status %d", c)
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("concurrent POST /api/projects counts ok=%d conflict=%d, want 1 and 1", okCount, conflictCount)
	}
}

func TestConversationsRequireValidRepoAndSupportMultiplePerProject(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	editor := a.member(op, "ed@example.com", "bakery-blog", "editor")

	before, err := a.home.Requests()
	if err != nil {
		t.Fatal(err)
	}
	beforeCount := len(before)

	if rec := a.post("/api/conversations", url.Values{"text": {"Start on florist"}, "project": {"florist"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("non-git project start = %d %s, want 400", rec.Code, rec.Body.String())
	}

	after, err := a.home.Requests()
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != beforeCount {
		t.Fatalf("rejected conversation starts created conversations: before=%d after=%d", beforeCount, len(after))
	}

	// A member may start a new project of their own: an empty project and repo is a draft.
	if rec := a.post("/api/conversations", url.Values{"text": {"Create something"}}, editor); rec.Code != http.StatusOK {
		t.Fatalf("member empty project+repo = %d %s, want 200", rec.Code, rec.Body.String())
	}
	draftRec := a.post("/api/conversations", url.Values{"text": {"Create something"}}, op)
	if draftID := decode[struct{ ID string }](t, draftRec).ID; draftRec.Code != http.StatusOK || draftID == "" {
		t.Fatalf("operator empty project+repo = %d %s, want 200 with ID", draftRec.Code, draftRec.Body.String())
	}

	r1 := a.post("/api/conversations", url.Values{"text": {"First conversation"}, "project": {"bakery-blog"}}, op)
	r2 := a.post("/api/conversations", url.Values{"text": {"Second conversation"}, "project": {"bakery-blog"}}, editor)
	if r1.Code != http.StatusOK || r2.Code != http.StatusOK {
		t.Fatalf("multi-conversation starts failed: r1=%d (%s) r2=%d (%s)", r1.Code, r1.Body.String(), r2.Code, r2.Body.String())
	}
	id1 := decode[struct{ ID string }](t, r1).ID
	id2 := decode[struct{ ID string }](t, r2).ID
	if id1 == "" || id2 == "" || id1 == id2 {
		t.Fatalf("expected distinct conversation IDs, got %q and %q", id1, id2)
	}
}

func TestProjectMonitoringEndpointPermissionsZeroConversationsAndCorruptRepo(t *testing.T) {
	t.Parallel()
	a := newProjectServerApp(t, nil)
	op := a.operator()

	if rec := a.post("/api/projects", url.Values{"name": {"alpha"}, "type": {"web-app"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("init alpha: %d %s", rec.Code, rec.Body.String())
	}
	viewer := a.member(op, "view@example.com", "alpha", "viewer")
	editor := a.member(op, "ed@example.com", "alpha", "editor")

	type projectMonitorPayload struct {
		Project    string `json:"project"`
		Level      string `json:"level"`
		CanStart   bool   `json:"canStart"`
		Repository struct {
			DefaultBranch string `json:"defaultBranch"`
			StagingBranch string `json:"stagingBranch"`
			ProjectType   string `json:"projectType"`
			Healthy       bool   `json:"healthy"`
			Diagnostic    string `json:"diagnostic"`
		} `json:"repository"`
		Active struct {
			Conversations int `json:"conversations"`
			Building      int `json:"building"`
			NeedsYou      int `json:"needsYou"`
			Approvals     int `json:"approvals"`
		} `json:"active"`
		Release struct {
			State   string   `json:"state"`
			Reasons []string `json:"reasons"`
		} `json:"release"`
		Requests []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"requests"`
	}

	emptyView := decode[projectMonitorPayload](t, a.get("/api/p/alpha", op))
	if emptyView.Project != "alpha" || emptyView.Level != "operator" || !emptyView.CanStart || !emptyView.Repository.Healthy || emptyView.Repository.ProjectType != "web-app" || len(emptyView.Requests) != 0 || emptyView.Active.Conversations != 0 || emptyView.Release.State != "idle" {
		t.Fatalf("zero-conversation monitor mismatch: %+v", emptyView)
	}
	viewerZero := decode[projectMonitorPayload](t, a.get("/api/p/alpha", viewer))
	if viewerZero.Level != "viewer" || viewerZero.CanStart {
		t.Fatalf("viewer monitor permissions mismatch: %+v", viewerZero)
	}
	editorZero := decode[projectMonitorPayload](t, a.get("/api/p/alpha", editor))
	if editorZero.Level != "editor" || !editorZero.CanStart {
		t.Fatalf("editor monitor permissions mismatch: %+v", editorZero)
	}

	repoDir := record.ProjectDir(a.home.Dir, "alpha")
	for id, title := range map[string]string{
		"r-20261125-100000-aa01": "First alpha feature",
		"r-20261125-100001-aa02": "Second alpha feature",
	} {
		if _, err := a.home.Create(id, map[string]any{"title": title, "opened_by": "person:lan@example.com"}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.home.Append(id, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repoDir}}); err != nil {
			t.Fatal(err)
		}
	}

	withConvs := decode[projectMonitorPayload](t, a.get("/api/p/alpha", op))
	if len(withConvs.Requests) != 2 || !withConvs.Repository.Healthy {
		t.Fatalf("healthy monitor with 2 conversations mismatch: %+v", withConvs)
	}

	if err := os.RemoveAll(repoDir); err != nil {
		t.Fatal(err)
	}

	brokenRec := a.get("/api/p/alpha", op)
	if brokenRec.Code != http.StatusOK {
		t.Fatalf("GET /api/p/alpha with missing clone = %d %s", brokenRec.Code, brokenRec.Body.String())
	}
	if strings.Contains(brokenRec.Body.String(), a.home.Dir) || strings.Contains(brokenRec.Body.String(), filepath.Dir(a.home.Dir)) {
		t.Fatalf("broken repo diagnostic leaked host path: %s", brokenRec.Body.String())
	}
	brokenView := decode[projectMonitorPayload](t, brokenRec)
	if brokenView.Repository.Healthy || brokenView.Repository.Diagnostic == "" || brokenView.Release.State != "unavailable" || len(brokenView.Requests) != 2 {
		t.Fatalf("broken repo monitor mismatch: %+v", brokenView)
	}

	homeView := decode[struct {
		ProjectStats []struct {
			Name       string `json:"name"`
			Healthy    bool   `json:"healthy"`
			Diagnostic string `json:"diagnostic"`
		} `json:"projectStats"`
	}](t, a.get("/api/home", op))
	if len(homeView.ProjectStats) != 1 || homeView.ProjectStats[0].Name != "alpha" || homeView.ProjectStats[0].Healthy || homeView.ProjectStats[0].Diagnostic == "" {
		t.Fatalf("home projectStats did not report unhealthy missing repo: %+v", homeView.ProjectStats)
	}
}

func TestLegacyRepoLessConversationsRemainReadableAndObserverFiltersByProject(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()

	const legacyID = "r-20261120-090000-dead"
	if err := rolecontext.Open(a.home, legacyID, "Legacy prompt", rolecontext.Options{Person: "lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(legacyID, record.Event{Type: record.EvQuestion, Detail: map[string]any{"question": "Pick a palette?"}}); err != nil {
		t.Fatal(err)
	}

	homeBody := decode[struct {
		Requests []struct {
			ID string `json:"id"`
		} `json:"requests"`
	}](t, a.get("/api/home", op))
	var foundLegacy bool
	for _, r := range homeBody.Requests {
		if r.ID == legacyID {
			foundLegacy = true
		}
	}
	if !foundLegacy {
		t.Fatalf("legacy repo-less conversation %s missing from /api/home: %+v", legacyID, homeBody.Requests)
	}
	if convRec := a.get("/api/c/"+legacyID+"/conversation", op); convRec.Code != http.StatusOK {
		t.Fatalf("GET /api/c/%s/conversation = %d %s", legacyID, convRec.Code, convRec.Body.String())
	}

	for _, ent := range []observer.Entry{
		{At: "2026-11-22T20:00:00Z", Request: bakeryReq, Kind: observer.Answer, Item: "q1", Chosen: observer.ActAnswer, Text: "Use warm tones", Reason: "Bakery", Result: observer.Done},
		{At: "2026-11-22T20:01:00Z", Request: floristReq, Kind: observer.Answer, Item: "q2", Chosen: observer.ActAnswer, Text: "Use greenery", Reason: "Florist", Result: observer.Done},
	} {
		if _, err := a.home.DB.AppendLog(t.Context(), observer.LogStream, ent); err != nil {
			t.Fatal(err)
		}
	}

	obsRec := a.get("/api/observer?project=bakery-blog", op)
	if obsRec.Code != http.StatusOK {
		t.Fatalf("GET /api/observer?project=bakery-blog = %d %s", obsRec.Code, obsRec.Body.String())
	}
	obsBody := decode[struct {
		Log []observer.Entry `json:"log"`
	}](t, obsRec)
	if len(obsBody.Log) != 1 || obsBody.Log[0].Request != bakeryReq || obsBody.Log[0].Project != "bakery-blog" {
		t.Fatalf("filtered observer log mismatch: %+v", obsBody.Log)
	}

	if rec := a.post("/api/observer", url.Values{"on": {"true"}, "projects": {"florist"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/observer florist = %d %s", rec.Code, rec.Body.String())
	}
	bakeryOtherObs := decode[struct {
		Observer struct {
			On              bool     `json:"on"`
			Watching        bool     `json:"watching"`
			WatchingProject bool     `json:"watchingProject"`
			Conversations   []string `json:"conversations"`
			Status          string   `json:"status"`
		} `json:"observer"`
	}](t, a.get("/api/p/bakery-blog", op))
	if bakeryOtherObs.Observer.On || bakeryOtherObs.Observer.Watching || bakeryOtherObs.Observer.Status != "off" {
		t.Fatalf("expected bakery-blog observer inactive while florist is watched, got %+v", bakeryOtherObs.Observer)
	}

	if rec := a.post("/api/observer", url.Values{"on": {"true"}, "conversations": {bakeryReq}}, op); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/observer bakeryReq = %d %s", rec.Code, rec.Body.String())
	}
	bakeryConvObs := decode[struct {
		Observer struct {
			On              bool     `json:"on"`
			Watching        bool     `json:"watching"`
			WatchingProject bool     `json:"watchingProject"`
			Conversations   []string `json:"conversations"`
			Status          string   `json:"status"`
		} `json:"observer"`
	}](t, a.get("/api/p/bakery-blog", op))
	if !bakeryConvObs.Observer.On || !bakeryConvObs.Observer.Watching || bakeryConvObs.Observer.WatchingProject || !slices.Equal(bakeryConvObs.Observer.Conversations, []string{bakeryReq}) {
		t.Fatalf("expected bakery-blog conversation-scoped observer status, got %+v", bakeryConvObs.Observer)
	}
}
