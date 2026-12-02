package ui_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func (a *app) withGitHubHooks(
	t *testing.T,
	listFn func(string, int) ([]ghrepo.Repo, error),
	getFn func(string) (ghrepo.Repo, error),
) {
	t.Helper()
	fake := filepath.Join(filepath.Dir(a.calls), "t12")
	a.srv = (&ui.Server{
		Home:                   a.home,
		Access:                 a.acc,
		BaseURL:                base,
		Log:                    a.log,
		T12:                    fake,
		ListGitHubRepos:        listFn,
		PersonalGitHubViaHooks: true,
		GetGitHubRepo:          getFn,
	}).Handler()
}

func seedGitHubReposApp(t *testing.T) (*app, string, func(string)) {
	t.Helper()
	a := newApp(t)
	op := a.operator()
	if err := a.home.RegisterProject(record.ConnectedProject{
		Name:          "shop-web",
		RepoDir:       record.ProjectDir(a.home.Dir, "shop-web"),
		Repository:    "acme/shop-web",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}

	var mode string
	a.withGitHubHooks(t,
		func(q string, limit int) ([]ghrepo.Repo, error) {
			switch mode {
			case "auth":
				return nil, &ghrepo.Error{Kind: ghrepo.KindAuth, Msg: "not logged into GitHub"}
			case "timeout":
				return nil, errors.New("network timeout")
			}
			all := []ghrepo.Repo{
				{FullName: "acme/shop-web", Owner: "acme", Name: "shop-web", DefaultBranch: "main", Language: "TypeScript", Languages: []ghrepo.Language{{Name: "TypeScript", Color: "#3178c6", Share: 0.8}}},
				{FullName: "acme/docs", Owner: "acme", Name: "docs", DefaultBranch: "main", Private: true, Description: "Handbook"},
			}
			if q == "" {
				return all, nil
			}
			var filtered []ghrepo.Repo
			for _, r := range all {
				if strings.Contains(strings.ToLower(r.FullName+" "+r.Description), strings.ToLower(q)) {
					filtered = append(filtered, r)
				}
			}
			return filtered, nil
		},
		nil,
	)
	return a, op, func(next string) { mode = next }
}

func TestGitHubReposEndpointNeverReturns401(t *testing.T) {
	t.Parallel()
	a, op, setMode := seedGitHubReposApp(t)

	if rec := a.get("/api/github/status", op); rec.Code != http.StatusNotFound {
		t.Fatalf("removed /api/github/status must return 404, got %d %s", rec.Code, rec.Body.String())
	}

	rec := a.get("/api/github/repos?q=shop", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("repos code=%d %s", rec.Code, rec.Body.String())
	}
	list := decode[struct {
		Authenticated bool `json:"authenticated"`
		Repos         []struct {
			FullName         string `json:"fullName"`
			ConnectedProject string `json:"connectedProject"`
			Languages        []struct {
				Name  string  `json:"name"`
				Color string  `json:"color"`
				Share float64 `json:"share"`
			} `json:"languages"`
		} `json:"repos"`
	}](t, rec)
	if !list.Authenticated || len(list.Repos) != 1 || list.Repos[0].ConnectedProject != "shop-web" ||
		len(list.Repos[0].Languages) != 1 || list.Repos[0].Languages[0].Name != "TypeScript" || list.Repos[0].Languages[0].Share != 0.8 {
		t.Fatalf("unexpected repos response: %+v", list)
	}

	setMode("auth")
	rec = a.get("/api/github/repos", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("unauthed repos must return 200 (not 401), got %d %s", rec.Code, rec.Body.String())
	}
	unauthedList := decode[struct {
		Authenticated bool   `json:"authenticated"`
		Error         string `json:"error"`
	}](t, rec)
	if unauthedList.Authenticated || !strings.Contains(unauthedList.Error, "not logged into") {
		t.Fatalf("unexpected unauthed repos body: %+v", unauthedList)
	}

	setMode("timeout")
	rec = a.get("/api/github/repos", op)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("unexpected failure must return 502, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestStartingRequestWithRepoEnforcesPermissionsAndPassesRepoFlag(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	if err := a.home.RegisterProject(record.ConnectedProject{
		Name:          "shop-web",
		RepoDir:       record.ProjectDir(a.home.Dir, "shop-web"),
		Repository:    "acme/shop-web",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}
	viewer := a.member(op, "viewer@example.com", "shop-web", "pm")
	a.connectGitHub(viewer)
	editor := a.member(op, "editor@example.com", "shop-web", "developer")
	a.connectGitHub(editor)

	var getErr error
	getCalls := 0
	a.withGitHubHooks(t, nil, func(ref string) (ghrepo.Repo, error) {
		getCalls++
		if getErr != nil {
			return ghrepo.Repo{}, getErr
		}
		return ghrepo.Repo{
			FullName:      ref,
			DefaultBranch: "main",
			HTMLURL:       "https://github.com/" + ref,
		}, nil
	})

	for name, tc := range map[string]struct {
		session string
		form    url.Values
		want    int
	}{
		"invalid repo ref":             {op, url.Values{"repo": {"https://github.com/acme/shop/issues/9"}, "text": {"Fix bug"}}, http.StatusBadRequest},
		"conflicting project and repo": {op, url.Values{"project": {"bakery-blog"}, "repo": {"acme/shop-web"}, "text": {"Fix bug"}}, http.StatusBadRequest},
		"viewer cannot use connected":  {viewer, url.Values{"repo": {"acme/shop-web"}, "text": {"Fix bug"}}, http.StatusForbidden},
	} {
		rec := a.post("/api/requests", tc.form, tc.session)
		if rec.Code != tc.want {
			t.Errorf("%s: got %d %s, want %d", name, rec.Code, rec.Body.String(), tc.want)
		}
	}
	if getCalls != 0 {
		t.Fatalf("GetGitHubRepo called %d times on validation/permission errors", getCalls)
	}
	getCalls = 0

	// A repository nobody connected is the person's to start on only if their own GitHub reaches it.
	getErr = &ghrepo.Error{Kind: ghrepo.KindNotFound, Msg: "not found"}
	if rec := a.post("/api/requests", url.Values{"repo": {"acme/brand-new"}, "text": {"Add page"}}, editor); rec.Code != http.StatusNotFound {
		t.Errorf("editor, a repo their GitHub cannot reach: got %d %s, want 404", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(a.calls); err == nil {
		t.Fatal("t12 was invoked for a repository GitHub could not reach")
	}
	getErr = &ghrepo.Error{Kind: ghrepo.KindAuth, Msg: "run gh auth login"}
	rec := a.post("/api/requests", url.Values{"repo": {"acme/new-app"}, "text": {"Improve header"}}, op)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("auth failure must return 502 (not 401), got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(a.calls); err == nil {
		t.Fatal("t12 was invoked despite GetGitHubRepo error")
	}

	getErr = nil
	rec = a.post("/api/requests", url.Values{"repo": {"https://github.com/acme/shop-web"}, "text": {"Improve mobile cart"}}, editor)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor start on connected repo: %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, editor, "/api/home")
	if !strings.Contains(calls[0], "|--repo|acme/shop-web|") || !strings.HasSuffix(calls[0], "|--|Improve mobile cart|") {
		t.Fatalf("unexpected t12 args for repo start: %s", calls[0])
	}

	rec = a.post("/api/requests", url.Values{"repo": {"acme/brand-new"}, "text": {"Add dark mode"}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator start on new repo: %d %s", rec.Code, rec.Body.String())
	}
	calls = a.callsAfter(2, op, "/api/home")
	if !strings.Contains(calls[1], "|--repo|acme/brand-new|") {
		t.Fatalf("unexpected t12 args for operator repo start: %s", calls[1])
	}
}

func TestHomeConversationAndConfirmExposeRepositoryMetadata(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	projectDir := record.ProjectDir(a.home.Dir, "shop-web")
	if err := a.home.RegisterProject(record.ConnectedProject{
		Name:          "shop-web",
		RepoDir:       projectDir,
		Repository:    "acme/shop-web",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}

	const reqID = "r-20261125-120500-beef"
	if _, err := a.home.Create(reqID, map[string]any{
		"title":     "Add dark mode",
		"opened_by": "person:lan@example.com",
		"repository": map[string]any{
			"slug":           "acme/shop-web",
			"url":            "javascript:alert(1)",
			"default_branch": "main",
		},
	}); err != nil {
		t.Fatal(err)
	}
	stateBody, err := json.Marshal(map[string]any{
		"version":      1,
		"project_type": "web-app",
		"change_id":    "dark-mode",
		"draft":        map[string]any{"id": "dark-mode", "title": "Add dark mode"},
		"project": map[string]any{
			"name":           "shop-web",
			"dir":            projectDir,
			"repository":     "acme/shop-web",
			"default_branch": "main",
			"staging_branch": "staging",
		},
		"must_haves": map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	putState(t, a.home, reqID, stateBody)

	type repoMeta struct {
		Slug          string `json:"slug"`
		URL           string `json:"url"`
		DefaultBranch string `json:"defaultBranch"`
	}
	convRec := a.get("/api/r/"+reqID+"/conversation", op)
	if convRec.Code != http.StatusOK {
		t.Fatalf("conversation status=%d %s", convRec.Code, convRec.Body.String())
	}
	conv := decode[struct {
		Project    string    `json:"project"`
		Repository *repoMeta `json:"repository"`
	}](t, convRec)
	if conv.Project != "shop-web" || conv.Repository == nil || conv.Repository.Slug != "acme/shop-web" || conv.Repository.URL != "" {
		t.Fatalf("unexpected conversation repo metadata (unsafe url must be stripped): %+v", conv)
	}

	home := decode[struct {
		Projects     []string          `json:"projects"`
		ProjectRepos map[string]string `json:"projectRepos"`
		Requests     []struct {
			ID         string    `json:"id"`
			Project    string    `json:"project"`
			Repository *repoMeta `json:"repository"`
		} `json:"requests"`
	}](t, a.get("/api/home", op))
	if home.ProjectRepos["shop-web"] != "acme/shop-web" {
		t.Fatalf("home missing ProjectRepos for connected repo: %+v", home.ProjectRepos)
	}
	found := false
	for _, r := range home.Requests {
		if r.ID == reqID {
			found = true
			if r.Project != "shop-web" || r.Repository == nil || r.Repository.Slug != "acme/shop-web" {
				t.Fatalf("home request missing repo metadata: %+v", r)
			}
		}
	}
	if !found {
		t.Fatalf("home did not list %s", reqID)
	}

	if rec := a.post("/api/r/"+reqID+"/confirm", url.Values{}, op); rec.Code != http.StatusOK {
		t.Fatalf("confirm failed: %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, op, "/api/r/"+reqID+"/conversation")
	if !strings.Contains(calls[0], "|--github|acme/shop-web|") {
		t.Fatalf("confirm did not forward --github acme/shop-web: %s", calls[0])
	}
}

func TestGitHubRoutesRequireOperatorHideProjectDirAndPreventRedirectTOCTOU(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	if err := a.home.RegisterProject(record.ConnectedProject{
		Name:          "shop-web",
		RepoDir:       record.ProjectDir(a.home.Dir, "shop-web"),
		Repository:    "acme/shop-web",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}
	editor := a.member(op, "editor@example.com", "shop-web", "developer")
	a.connectGitHub(editor)

	var repoErr error
	var redirected bool
	a.withGitHubHooks(t,
		func(string, int) ([]ghrepo.Repo, error) {
			return []ghrepo.Repo{{FullName: "acme/shop-web", Owner: "acme", Name: "shop-web", DefaultBranch: "main"}}, nil
		},
		func(ref string) (ghrepo.Repo, error) {
			if repoErr != nil {
				return ghrepo.Repo{}, repoErr
			}
			if redirected {
				return ghrepo.Repo{FullName: "secret/unowned", DefaultBranch: "main"}, nil
			}
			return ghrepo.Repo{FullName: ref, DefaultBranch: "main"}, nil
		},
	)

	// A person with no GitHub of their own is refused everywhere GitHub is read: the host's login, which on this
	// factory is the Operator's, is never lent to them.
	plain := a.member(op, "plain@example.com", "shop-web", "developer")
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"repository list": a.get("/api/github/repos", plain),
		"issue read":      a.get("/api/github/issues?repo=acme/unconnected", plain),
		"start on a repo": a.post("/api/requests", url.Values{"repo": {"acme/shop-web"}, "text": {"Improve"}}, plain),
	} {
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Connect GitHub") {
			t.Errorf("%s for a person with no GitHub connection: got %d %s, want 409", name, rec.Code, rec.Body.String())
		}
	}

	// Anyone lists the repositories their own GitHub sees; the project folder never leaks.
	if rec := a.get("/api/github/repos", editor); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "projectDir") || strings.Contains(rec.Body.String(), a.home.Dir) {
		t.Errorf("/api/github/repos for a member: got %d %s", rec.Code, rec.Body.String())
	}

	rec := a.get("/api/github/repos", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator repos: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "projectDir") {
		t.Fatalf("/api/github/repos exposed projectDir: %s", rec.Body.String())
	}

	redirected = true
	rec = a.post("/api/requests", url.Values{"repo": {"acme/shop-web"}, "text": {"Improve"}}, editor)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("redirected unowned repo for editor: got %d, want 403 (%s)", rec.Code, rec.Body.String())
	}
	redirected = false

	for kind, want := range map[ghrepo.ErrorKind]int{
		ghrepo.KindInvalid:   http.StatusBadRequest,
		ghrepo.KindNotFound:  http.StatusNotFound,
		ghrepo.KindRateLimit: http.StatusTooManyRequests,
		ghrepo.KindForbidden: http.StatusForbidden,
	} {
		repoErr = &ghrepo.Error{Kind: kind, Msg: "err"}
		rec = a.post("/api/requests", url.Values{"repo": {"acme/shop-web"}, "text": {"Test"}}, op)
		if rec.Code != want {
			t.Errorf("error kind %s: got %d, want %d", kind, rec.Code, want)
		}
	}
}

func TestAdoptedRepoHomeCachesProjectName(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	a := newApp(t)
	op := a.operator()
	repo := filepath.Join(t.TempDir(), "adopted-app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/adopted\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "t"},
		{"config", "user.email", "t@example.com"},
		{"add", "README.md", "go.mod"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "init"},
	} {
		if out, cerr := exec.Command(realGit, append([]string{"-C", repo}, args...)...).CombinedOutput(); cerr != nil {
			t.Fatalf("git %v: %v\n%s", args, cerr, out)
		}
	}
	adopted, err := devops.Adopt(repo, devops.AdoptOptions{Slug: "adopted-app", Repository: "acme/adopted-app", DefaultBranch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if out, cerr := exec.Command(realGit, "-C", repo, "branch", "-m", adopted.StagingBranch, project.FallbackStagingBranch).CombinedOutput(); cerr != nil {
		t.Fatalf("rename staging branch: %v\n%s", cerr, out)
	}

	const reqID = "r-20261126-100000-cafe"
	if _, err := a.home.Create(reqID, map[string]any{"title": "Fix bug", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(reqID, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}

	shimDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "git-calls")
	shim := filepath.Join(shimDir, "git")
	script := "#!/bin/sh\necho \"$*\" >> " + strconv.Quote(logPath) + "\nexec " + strconv.Quote(realGit) + " \"$@\"\n"
	if err := os.WriteFile(shim, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	rec1 := a.get("/api/home", op)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first GET /api/home: %d %s", rec1.Code, rec1.Body.String())
	}
	raw1, _ := os.ReadFile(logPath)
	callsAfterFirst := len(strings.Split(strings.TrimSpace(string(raw1)), "\n"))

	rec2 := a.get("/api/home", op)
	if rec2.Code != http.StatusOK {
		t.Fatalf("second GET /api/home: %d %s", rec2.Code, rec2.Body.String())
	}
	raw2, _ := os.ReadFile(logPath)
	callsAfterSecond := len(strings.Split(strings.TrimSpace(string(raw2)), "\n"))
	if callsAfterSecond != callsAfterFirst {
		t.Fatalf("expected second GET /api/home to hit cache without running git: calls1=%d calls2=%d\n%s", callsAfterFirst, callsAfterSecond, string(raw2))
	}
	if strings.Contains(string(raw1), "rev-parse") {
		t.Fatalf("ProjectNameAt must not invoke git rev-parse: %s", string(raw1))
	}
}

func TestSlowRepoHelper(t *testing.T) {
	if os.Getenv("T12_TEST_HELPER") != "slow-ask" {
		return
	}
	var homeDir, reqID, slug, branch string
	for i := 1; i+1 < len(os.Args); i++ {
		switch os.Args[i] {
		case "--home":
			homeDir = os.Args[i+1]
		case "--id":
			reqID = os.Args[i+1]
		case "--repo":
			slug = os.Args[i+1]
		case "--repo-branch":
			branch = os.Args[i+1]
		}
	}
	c, err := db.FromEnv()
	if err != nil {
		os.Exit(2)
	}
	h, err := record.Open(c, homeDir)
	if err != nil {
		os.Exit(2)
	}
	if _, err := h.Create(reqID, map[string]any{
		"title":     "Slow clone request",
		"opened_by": "person:lan@example.com",
		"repository": map[string]any{
			"slug":           slug,
			"url":            "https://github.com/" + slug,
			"default_branch": branch,
		},
	}); err != nil {
		os.Exit(3)
	}
	sentinel := os.Getenv("T12_TEST_SENTINEL")
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if sentinel != "" {
			if _, err := os.Stat(sentinel); err == nil {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestSlowRepoStartReturnsImmediatelyAndSurfacesBlockedErrors(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(t)
	op := a.operator()
	sentinel := filepath.Join(t.TempDir(), "release-helper")
	slowT12 := filepath.Join(t.TempDir(), "t12")
	// The helper child talks to this test's schema: its environment carries the database settings, so the script is private.
	var exports strings.Builder
	for _, kv := range recordtest.Env(a.home) {
		k, v, _ := strings.Cut(kv, "=")
		exports.WriteString("export " + k + "=" + strconv.Quote(v) + "\n")
	}
	script := "#!/bin/sh\n" + exports.String() + "T12_TEST_HELPER=slow-ask T12_TEST_SENTINEL=" + strconv.Quote(sentinel) + " exec " + strconv.Quote(exe) + " -test.run='^TestSlowRepoHelper$' -- \"$@\"\n"
	if err := exefile.Write(slowT12, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.WriteFile(sentinel, []byte("done"), 0o600) })

	srv := &ui.Server{
		Home:    a.home,
		Access:  a.acc,
		BaseURL: base,
		Log:     a.log,
		T12:     slowT12,
		GetGitHubRepo: func(ref string) (ghrepo.Repo, error) {
			return ghrepo.Repo{FullName: ref, Owner: "acme", Name: "slow-repo", DefaultBranch: "develop"}, nil
		},
	}
	a.srv = srv.Handler()
	t.Cleanup(srv.Close)

	start := time.Now()
	rec := a.post("/api/requests", url.Values{"repo": {"acme/slow-repo"}, "text": {"Speed up build"}}, op)
	elapsed := time.Since(start)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/requests = %d %s", rec.Code, rec.Body.String())
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("POST /api/requests blocked for %v while clone ran", elapsed)
	}
	id := decode[struct{ ID string }](t, rec).ID

	convRec := a.get("/api/r/"+id+"/conversation", op)
	if convRec.Code != http.StatusOK {
		t.Fatalf("GET conversation while running = %d %s", convRec.Code, convRec.Body.String())
	}
	conv := decode[struct {
		Busy       bool `json:"busy"`
		Repository *struct {
			Slug          string `json:"slug"`
			DefaultBranch string `json:"defaultBranch"`
		} `json:"repository"`
	}](t, convRec)
	if !conv.Busy || conv.Repository == nil || conv.Repository.Slug != "acme/slow-repo" || conv.Repository.DefaultBranch != "develop" {
		t.Fatalf("unexpected conversation while cloning: %+v", conv)
	}
	_ = os.WriteFile(sentinel, []byte("done"), 0o600)

	const blockedID = "r-20261126-111000-dead"
	if _, err := a.home.Create(blockedID, map[string]any{
		"title":      "Unsupported repo",
		"opened_by":  "person:lan@example.com",
		"repository": map[string]any{"slug": "acme/html-only", "url": "https://github.com/acme/html-only"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(blockedID, record.Event{
		Role:   "context-creator",
		Type:   record.EvRequestBlocked,
		Detail: map[string]any{"reason": "unsupported repository stack for acme/html-only"},
	}); err != nil {
		t.Fatal(err)
	}
	blockedRec := a.get("/api/r/"+blockedID+"/conversation", op)
	if blockedRec.Code != http.StatusOK {
		t.Fatalf("GET blocked conversation = %d %s", blockedRec.Code, blockedRec.Body.String())
	}
	blockedConv := decode[struct {
		Busy   bool   `json:"busy"`
		State  string `json:"state"`
		Failed string `json:"failed"`
	}](t, blockedRec)
	if blockedConv.Busy || blockedConv.State != "blocked" || !strings.Contains(blockedConv.Failed, "unsupported repository stack") {
		t.Fatalf("expected EvRequestBlocked to surface in conversation failed field, got %+v", blockedConv)
	}
}
