package ui_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func (a *app) withMultiIssueHooks(
	t *testing.T,
	listFn func(string, string, string, int) ([]ghissue.IssueSummary, error),
	readFn func(string) (ghissue.Issue, error),
	getRepoFn func(string) (ghrepo.Repo, error),
) {
	t.Helper()
	fake := filepath.Join(filepath.Dir(a.calls), "t12")
	a.srv = (&ui.Server{
		Home:             a.home,
		Access:           a.acc,
		BaseURL:          base,
		Log:              a.log,
		T12:              fake,
		ListGitHubIssues: listFn,
		ReadIssue:        readFn,
		GetGitHubRepo:    getRepoFn,
	}).Handler()
}

func (a *app) waitNotBusy(t *testing.T, reqID, session string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rec := a.get("/api/r/"+reqID+"/conversation", session)
		if rec.Code == http.StatusOK {
			conv := decode[struct {
				Busy bool `json:"busy"`
			}](t, rec)
			if !conv.Busy {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("request %s remained busy", reqID)
}

func TestGitHubIssuesEndpointFiltersAuthErrorsAndProjectCap(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()

	bakeryRepo, err := filepath.EvalSymlinks(filepath.Join(a.home.Dir, "projects"))
	if err != nil {
		bakeryRepo = filepath.Join(a.home.Dir, "projects", "shop-custom")
	} else {
		bakeryRepo = filepath.Join(bakeryRepo, "shop-custom")
	}
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	prefs := project.DefaultPreferences()
	prefs.Context = project.ContextPrefs{MaxIssueInputs: 8}
	if err := project.Write(bakeryRepo, cat.NewProject("shop-custom"), prefs); err != nil {
		t.Fatal(err)
	}
	if err := a.home.RegisterProject(record.ConnectedProject{
		Name:          "shop-custom",
		RepoDir:       bakeryRepo,
		Repository:    "acme/shop-custom",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}
	member := a.member(op, "member@example.com", "shop-custom", "viewer")
	outsider := a.member(op, "outsider@example.com", "bakery-blog", "editor")

	var gotRepo, gotState, gotQuery string
	var gotLimit int
	var hookErr error
	a.withMultiIssueHooks(t,
		func(repo, state, query string, limit int) ([]ghissue.IssueSummary, error) {
			gotRepo, gotState, gotQuery, gotLimit = repo, state, query, limit
			if hookErr != nil {
				return nil, hookErr
			}
			return []ghissue.IssueSummary{
				{Number: 12, Ref: repo + "#12", URL: "https://github.com/" + repo + "/issues/12", Title: "Fix checkout", State: "open", Author: "alice"},
			}, nil
		},
		nil,
		nil,
	)

	if rec := a.get("/api/github/issues?repo=acme/other", outsider); rec.Code != http.StatusForbidden {
		t.Fatalf("unconnected repo for non-operator: got %d, want 403", rec.Code)
	}
	if rec := a.get("/api/github/issues?repo=acme/shop-custom", outsider); rec.Code != http.StatusForbidden {
		t.Fatalf("non-member on connected repo: got %d, want 403", rec.Code)
	}
	if rec := a.get("/api/github/issues?repo=acme/shop-custom", member); rec.Code != http.StatusOK {
		t.Fatalf("authorized member on connected repo: got %d (%s), want 200", rec.Code, rec.Body.String())
	}

	rec := a.get("/api/github/issues?repo=acme/shop-custom&state=all&q=checkout&limit=15", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("issues endpoint failed: %d %s", rec.Code, rec.Body.String())
	}
	if gotRepo != "acme/shop-custom" || gotState != "all" || gotQuery != "checkout" || gotLimit != 15 {
		t.Fatalf("unexpected filter args: repo=%q state=%q q=%q limit=%d", gotRepo, gotState, gotQuery, gotLimit)
	}
	body := decode[struct {
		Authenticated bool                   `json:"authenticated"`
		Repository    string                 `json:"repository"`
		MaxIssues     int                    `json:"maxIssues"`
		Issues        []ghissue.IssueSummary `json:"issues"`
	}](t, rec)
	if !body.Authenticated || body.Repository != "acme/shop-custom" || body.MaxIssues != 8 || len(body.Issues) != 1 || body.Issues[0].Ref != "acme/shop-custom#12" {
		t.Fatalf("unexpected response payload: %+v", body)
	}

	home := decode[struct {
		MaxIssues        int            `json:"maxIssues"`
		ProjectMaxIssues map[string]int `json:"projectMaxIssues"`
	}](t, a.get("/api/home", op))
	if home.MaxIssues != 5 || home.ProjectMaxIssues["shop-custom"] != 8 {
		t.Fatalf("home did not expose per-project maxIssues=8: %+v", home)
	}

	hookErr = &ghissue.Error{Kind: ghissue.KindAuth, Msg: "run gh auth login"}
	rec = a.get("/api/github/issues?repo=acme/other", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("auth error must return 200 (never 401), got %d %s", rec.Code, rec.Body.String())
	}
	unauth := decode[struct {
		Authenticated bool   `json:"authenticated"`
		MaxIssues     int    `json:"maxIssues"`
		Error         string `json:"error"`
	}](t, rec)
	if unauth.Authenticated || unauth.MaxIssues != 5 || !strings.Contains(unauth.Error, "gh auth login") {
		t.Fatalf("unexpected unauthed payload: %+v", unauth)
	}

	hookErr = nil
	for _, bad := range []string{"/api/github/issues?repo=not-a-repo", "/api/github/issues?repo=acme/shop&state=bogus"} {
		rec = a.get(bad, op)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", bad, rec.Code)
		}
	}

	for name, tc := range map[string]struct {
		err      error
		wantCode int
	}{
		"not found":   {&ghissue.Error{Kind: ghissue.KindNotFound, Msg: "repo not found"}, http.StatusNotFound},
		"rate limit":  {&ghissue.Error{Kind: ghissue.KindRateLimit, Msg: "rate limit"}, http.StatusTooManyRequests},
		"unavailable": {&ghissue.Error{Kind: ghissue.KindUnavailable, Msg: "down"}, http.StatusBadGateway},
	} {
		hookErr = tc.err
		rec = a.get("/api/github/issues?repo=acme/shop", op)
		if rec.Code != tc.wantCode || rec.Code == http.StatusUnauthorized {
			t.Errorf("%s: got %d, want %d (never 401)", name, rec.Code, tc.wantCode)
		}
	}
}

func TestStartRequestMultiIssueStagesIssuesFileAndEnforcesLimitsAndRepoScope(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()

	snapOut := filepath.Join(filepath.Dir(a.calls), "staged-multi.json")
	script := "#!/bin/sh\nprev=''\nfor a in \"$@\"; do\n  if [ \"$prev\" = '--issues-file' ]; then cp \"$a\" '" + snapOut + "'; fi\n  prev=\"$a\"\n  printf '%s|' \"$a\" >> '" + a.calls + "'\ndone\necho >> '" + a.calls + "'\n"
	if err := exefile.Write(filepath.Join(filepath.Dir(a.calls), "t12"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	readCalls := 0
	a.withMultiIssueHooks(t, nil,
		func(ref string) (ghissue.Issue, error) {
			readCalls++
			parsed, err := ghissue.ParseRef(ref)
			if err != nil {
				return ghissue.Issue{}, err
			}
			return ghissue.Issue{
				Ref:    parsed.String(),
				URL:    parsed.HTMLURL(),
				Repo:   parsed.Slug(),
				Number: parsed.Number,
				Title:  fmt.Sprintf("Issue #%d", parsed.Number),
				State:  "open",
				Author: "alice",
			}, nil
		},
		func(slug string) (ghrepo.Repo, error) {
			return ghrepo.Repo{FullName: slug, DefaultBranch: "main"}, nil
		},
	)

	tooMany := url.Values{"repo": {"acme/shop"}}
	for i := 1; i <= 6; i++ {
		tooMany.Add("issue", fmt.Sprintf("#%d", i))
	}
	if rec := a.post("/api/requests", tooMany, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("6 issues should fail with 400, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/requests", url.Values{"repo": {"acme/shop"}, "issue": {"other/repo#9"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("cross-repo issue should fail with 400, got %d %s", rec.Code, rec.Body.String())
	}
	if readCalls != 0 {
		t.Fatalf("ReadIssue called %d times on rejected requests", readCalls)
	}

	form := url.Values{
		"repo":  {"acme/shop"},
		"issue": {"#1", "https://github.com/acme/shop/issues/2", "acme/shop#1", "3"},
		"text":  {"Combine these three"},
	}
	rec := a.post("/api/requests", form, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("multi-issue start failed: %d %s", rec.Code, rec.Body.String())
	}
	if readCalls != 3 {
		t.Fatalf("expected deduplicated 3 ReadIssue calls, got %d", readCalls)
	}
	calls := a.callsAfter(1, op, "/api/home")
	if !strings.Contains(calls[0], "|--repo|acme/shop|") ||
		!strings.Contains(calls[0], "|--issue|acme/shop#1|--issue|acme/shop#2|--issue|acme/shop#3|--issues-file|") ||
		strings.Contains(calls[0], "|--issue-file|") {
		t.Fatalf("unexpected CLI args for multi-issue start: %s", calls[0])
	}
	rawSnap, err := os.ReadFile(snapOut)
	if err != nil {
		t.Fatal(err)
	}
	var snaps []ghissue.Issue
	if err := json.Unmarshal(rawSnap, &snaps); err != nil || len(snaps) != 3 || snaps[2].Number != 3 {
		t.Fatalf("staged multi-issue snapshot mismatch: err=%v snaps=%+v", err, snaps)
	}
}

func TestUpdateRequestIssuesReusesEvidenceClearsAndEnforcesAccess(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")

	snapOut := filepath.Join(filepath.Dir(a.calls), "updated-issues.json")
	script := "#!/bin/sh\nprev=''\nfor a in \"$@\"; do\n  if [ \"$prev\" = '--issues-file' ]; then cp \"$a\" '" + snapOut + "'; fi\n  prev=\"$a\"\n  printf '%s|' \"$a\" >> '" + a.calls + "'\ndone\necho >> '" + a.calls + "'\n"
	if err := exefile.Write(filepath.Join(filepath.Dir(a.calls), "t12"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	var readRefs []string
	a.withMultiIssueHooks(t, nil,
		func(ref string) (ghissue.Issue, error) {
			readRefs = append(readRefs, ref)
			parsed, err := ghissue.ParseRef(ref)
			if err != nil {
				return ghissue.Issue{}, err
			}
			return ghissue.Issue{
				Ref:    parsed.String(),
				URL:    parsed.HTMLURL(),
				Repo:   parsed.Slug(),
				Number: parsed.Number,
				Title:  fmt.Sprintf("Issue #%d", parsed.Number),
				State:  "open",
			}, nil
		},
		nil,
	)

	if err := os.MkdirAll(filepath.Join(a.home.RequestDir(bakeryReq), "evidence"), 0o755); err != nil {
		t.Fatal(err)
	}
	existingBytes, _ := json.Marshal(ghissue.Issue{
		Ref: "acme/bakery#10", URL: "https://github.com/acme/bakery/issues/10",
		Repo: "acme/bakery", Number: 10, Title: "Existing issue", State: "open",
	})
	if err := os.WriteFile(filepath.Join(a.home.RequestDir(bakeryReq), "evidence", "github-issue-1.json"), existingBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(a.home.RequestDir(bakeryReq), "context"), 0o755); err != nil {
		t.Fatal(err)
	}
	statePayload, _ := json.Marshal(map[string]any{
		"version":      1,
		"project_type": "web-blog",
		"project": map[string]any{
			"name":       "bakery-blog",
			"type":       "web-blog",
			"dir":        a.home.Dir,
			"repository": "acme/bakery",
			"changes":    []string{},
			"ids":        []string{},
			"summary":    "",
			"must_haves": map[string]any{},
		},
		"issues": []map[string]any{{
			"ref":      "acme/bakery#10",
			"url":      "https://github.com/acme/bakery/issues/10",
			"title":    "Existing issue",
			"state":    "open",
			"evidence": "evidence/github-issue-1.json",
		}},
	})
	if err := os.WriteFile(filepath.Join(a.home.RequestDir(bakeryReq), "context", "state.json"), statePayload, 0o644); err != nil {
		t.Fatal(err)
	}

	if rec := a.post("/api/r/"+bakeryReq+"/issues", url.Values{"issue": {"#10"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer update got %d, want 403", rec.Code)
	}
	if rec := a.post("/api/r/"+bakeryReq+"/issues", url.Values{"issue": {"other/repo#9"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("cross-repo update got %d, want 400", rec.Code)
	}
	overCap := url.Values{}
	for i := 1; i <= 6; i++ {
		overCap.Add("issue", fmt.Sprintf("#%d", i))
	}
	if rec := a.post("/api/r/"+bakeryReq+"/issues", overCap, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("over-cap update got %d, want 400", rec.Code)
	}

	rec := a.post("/api/r/"+bakeryReq+"/issues", url.Values{"issue": {"#10", "#11"}, "note": {"Also need dark mode"}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor update failed: %d %s", rec.Code, rec.Body.String())
	}
	calls := a.callsAfter(1, op, "/api/home")
	if !strings.HasPrefix(calls[0], "request|issues|") ||
		!strings.Contains(calls[0], "|--request|"+bakeryReq+"|") ||
		!strings.Contains(calls[0], "|--note|Also need dark mode|") ||
		!strings.Contains(calls[0], "|--issues-file|") ||
		strings.Contains(calls[0], "|--clear|") {
		t.Fatalf("unexpected CLI args for update: %s", calls[0])
	}
	if len(readRefs) != 1 || readRefs[0] != "acme/bakery#11" {
		t.Fatalf("expected only #11 to be fetched (reusing #10), got %v", readRefs)
	}
	rawSnap, err := os.ReadFile(snapOut)
	if err != nil {
		t.Fatal(err)
	}
	var snapped []ghissue.Issue
	if err := json.Unmarshal(rawSnap, &snapped); err != nil || len(snapped) != 2 || snapped[0].Title != "Existing issue" || snapped[1].Number != 11 {
		t.Fatalf("unexpected updated snapshot: err=%v snapped=%+v", err, snapped)
	}

	a.waitNotBusy(t, bakeryReq, op)
	rec = a.post("/api/r/"+bakeryReq+"/issues", url.Values{"note": {"Cleared issues"}}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear update failed: %d %s", rec.Code, rec.Body.String())
	}
	calls = a.callsAfter(2, op, "/api/home")
	if !strings.Contains(calls[1], "|--clear|") || strings.Contains(calls[1], "|--issues-file|") {
		t.Fatalf("clear should pass --clear without --issues-file, got: %s", calls[1])
	}

	confirmedPayload, _ := json.Marshal(map[string]any{
		"version":      1,
		"project_type": "web-blog",
		"confirmed": map[string]any{
			"acceptor":          "alice@example.com",
			"commit":            "abc123",
			"decision":          "accept",
			"catalogue_version": 1,
			"change_id":         "c1",
		},
		"project": map[string]any{
			"name":       "bakery-blog",
			"type":       "web-blog",
			"dir":        a.home.Dir,
			"repository": "acme/bakery",
			"changes":    []string{},
			"ids":        []string{},
			"summary":    "",
			"must_haves": map[string]any{},
		},
	})
	if err := os.WriteFile(filepath.Join(a.home.RequestDir(bakeryReq), "context", "state.json"), confirmedPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	a.waitNotBusy(t, bakeryReq, op)
	if rec := a.post("/api/r/"+bakeryReq+"/issues", url.Values{"issue": {"#12"}}, op); rec.Code != http.StatusConflict {
		t.Fatalf("confirmed request update got %d, want 409", rec.Code)
	}
}

func TestClearingSourcesDoesNotResurrectInitialSource(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	const reqID = "r-20261126-090000-dead"
	if _, err := a.home.Create(reqID, map[string]any{
		"title":     "Cleared source check",
		"opened_by": "person:alice@example.com",
		"source": map[string]any{
			"ref":   "acme/shop#88",
			"url":   "https://github.com/acme/shop/issues/88",
			"title": "Initial issue",
		},
		"sources": []map[string]any{{
			"ref":   "acme/shop#88",
			"url":   "https://github.com/acme/shop/issues/88",
			"title": "Initial issue",
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(reqID, record.Event{
		Type: record.EvInput,
		Detail: map[string]any{
			"turn":    2,
			"text":    "Cleared attached issues",
			"sources": []map[string]any{},
		},
	}); err != nil {
		t.Fatal(err)
	}

	conv := decode[struct {
		Source  *json.RawMessage  `json:"source"`
		Sources []json.RawMessage `json:"sources"`
	}](t, a.get("/api/r/"+reqID+"/conversation", op))
	if conv.Source != nil || len(conv.Sources) != 0 {
		t.Fatalf("cleared conversation still exposed source=%v sources=%d", conv.Source != nil, len(conv.Sources))
	}

	home := decode[struct {
		Requests []struct {
			ID      string            `json:"id"`
			Source  *json.RawMessage  `json:"source"`
			Sources []json.RawMessage `json:"sources"`
		} `json:"requests"`
	}](t, a.get("/api/home", op))
	for _, r := range home.Requests {
		if r.ID == reqID {
			if r.Source != nil || len(r.Sources) != 0 {
				t.Fatalf("cleared home row still exposed source=%v sources=%d", r.Source != nil, len(r.Sources))
			}
			return
		}
	}
	t.Fatalf("home did not list %s", reqID)
}

func TestRequestOverviewPollSkipsGitSubprocessesOnAdoptedRepo(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	a := newApp(t)
	op := a.operator()

	repo := filepath.Join(t.TempDir(), "adopted-cap")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/adoptedcap\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		if out, cerr := exec.Command(realGit, append([]string{"-C", repo}, args...)...).CombinedOutput(); cerr != nil {
			t.Fatalf("git %v: %v\n%s", args, cerr, out)
		}
	}
	runGit("init", "-q", "-b", "main")
	runGit("config", "user.name", "t")
	runGit("config", "user.email", "t@example.com")
	runGit("add", "README.md", "go.mod")
	runGit("-c", "commit.gpgsign=false", "commit", "-q", "-m", "init")

	adopted, err := devops.Adopt(repo, devops.AdoptOptions{Slug: "adopted-cap", Repository: "acme/adopted-cap", DefaultBranch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	runGit("checkout", "-q", adopted.StagingBranch)
	prod, prefs, err := project.LoadRepo(repo)
	if err != nil {
		t.Fatal(err)
	}
	prefs.Context = project.ContextPrefs{MaxIssueInputs: 8}
	if err := project.Write(repo, prod, prefs); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".t12")
	runGit("-c", "commit.gpgsign=false", "commit", "-q", "-m", "set max issues 8")
	runGit("checkout", "-q", "main")

	if err := a.home.RegisterProject(record.ConnectedProject{
		Name:          "adopted-cap",
		RepoDir:       repo,
		Repository:    "acme/adopted-cap",
		DefaultBranch: "main",
		StagingBranch: adopted.StagingBranch,
	}); err != nil {
		t.Fatal(err)
	}

	writeState := func(reqID string) {
		t.Helper()
		stateDir := filepath.Join(a.home.RequestDir(reqID), "context")
		if err := os.MkdirAll(stateDir, 0o755); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(map[string]any{
			"version":      1,
			"project_type": prod.Type,
			"max_issues":   5,
			"project": map[string]any{
				"name":           "adopted-cap",
				"type":           prod.Type,
				"dir":            repo,
				"repository":     "acme/adopted-cap",
				"default_branch": "main",
				"changes":        []string{},
				"ids":            []string{},
				"summary":        "",
				"must_haves":     map[string]any{},
			},
		})
		if err := os.WriteFile(filepath.Join(stateDir, "state.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const reqWithSources = "r-20261126-101000-aa01"
	if _, err := a.home.Create(reqWithSources, map[string]any{
		"title":     "Poll with sources",
		"opened_by": "person:lan@example.com",
		"repository": map[string]any{
			"slug":           "acme/adopted-cap",
			"url":            "https://github.com/acme/adopted-cap",
			"default_branch": "main",
		},
		"sources": []map[string]any{{
			"ref":   "acme/adopted-cap#42",
			"url":   "https://github.com/acme/adopted-cap/issues/42",
			"title": "Fix bug",
		}},
	}); err != nil {
		t.Fatal(err)
	}
	writeState(reqWithSources)

	const reqNoIssues = "r-20261126-101000-bb02"
	if _, err := a.home.Create(reqNoIssues, map[string]any{
		"title":     "Poll without issues",
		"opened_by": "person:lan@example.com",
		"repository": map[string]any{
			"slug":           "acme/adopted-cap",
			"url":            "https://github.com/acme/adopted-cap",
			"default_branch": "main",
		},
	}); err != nil {
		t.Fatal(err)
	}
	writeState(reqNoIssues)

	shimDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "git-calls")
	shim := filepath.Join(shimDir, "git")
	script := "#!/bin/sh\necho \"$*\" >> " + strconv.Quote(logPath) + "\nexec " + strconv.Quote(realGit) + " \"$@\"\n"
	if err := os.WriteFile(shim, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	type overviewPayload struct {
		MaxIssues  int `json:"maxIssues"`
		Repository *struct {
			Slug string `json:"slug"`
		} `json:"repository"`
		Sources []json.RawMessage `json:"sources"`
	}
	fetch := func(reqID string) overviewPayload {
		t.Helper()
		rec := a.get("/api/r/"+reqID+"/overview", op)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/r/%s/overview: %d %s", reqID, rec.Code, rec.Body.String())
		}
		return decode[overviewPayload](t, rec)
	}
	countGitCalls := func() int {
		raw, _ := os.ReadFile(logPath)
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "" {
			return 0
		}
		return len(strings.Split(trimmed, "\n"))
	}

	p1 := fetch(reqWithSources)
	p2 := fetch(reqNoIssues)
	if p1.MaxIssues != 8 || p1.Repository == nil || p1.Repository.Slug != "acme/adopted-cap" || len(p1.Sources) != 1 {
		t.Fatalf("first poll reqWithSources mismatch: %+v", p1)
	}
	if p2.MaxIssues != 8 || p2.Repository == nil || p2.Repository.Slug != "acme/adopted-cap" || len(p2.Sources) != 0 {
		t.Fatalf("first poll reqNoIssues mismatch: %+v", p2)
	}
	callsAfterFirst := countGitCalls()

	p1Again := fetch(reqWithSources)
	p2Again := fetch(reqNoIssues)
	if p1Again.MaxIssues != 8 || p2Again.MaxIssues != 8 {
		t.Fatalf("second poll lost maxIssues=8: p1=%+v p2=%+v", p1Again, p2Again)
	}
	callsAfterSecond := countGitCalls()
	if callsAfterSecond != callsAfterFirst {
		raw, _ := os.ReadFile(logPath)
		t.Fatalf("steady-state overview poll spawned git subprocesses: first=%d second=%d\n%s", callsAfterFirst, callsAfterSecond, string(raw))
	}
}
