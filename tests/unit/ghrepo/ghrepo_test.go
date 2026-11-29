package ghrepo_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
)

func TestParseRepoRefAcceptsValidInputsAndRejectsNonRepoURLs(t *testing.T) {
	t.Parallel()
	valid := map[string]struct{ owner, name, slug, url string }{
		"acme/shop":                                 {"acme", "shop", "acme/shop", "https://github.com/acme/shop"},
		"  org-1/my.repo_v2/  ":                     {"org-1", "my.repo_v2", "org-1/my.repo_v2", "https://github.com/org-1/my.repo_v2"},
		"acme/shop.git":                             {"acme", "shop", "acme/shop", "https://github.com/acme/shop"},
		"https://github.com/acme/shop":              {"acme", "shop", "acme/shop", "https://github.com/acme/shop"},
		"https://www.github.com/acme/shop/":         {"acme", "shop", "acme/shop", "https://github.com/acme/shop"},
		"https://github.com/acme/shop.git":          {"acme", "shop", "acme/shop", "https://github.com/acme/shop"},
		"github.com/acme/shop":                      {"acme", "shop", "acme/shop", "https://github.com/acme/shop"},
		"git@github.com:acme/shop.git":              {"acme", "shop", "acme/shop", "https://github.com/acme/shop"},
		"git@github.com:org-1/my.repo_v2":           {"org-1", "my.repo_v2", "org-1/my.repo_v2", "https://github.com/org-1/my.repo_v2"},
	}
	for raw, want := range valid {
		got, err := ghrepo.ParseRepoRef(raw)
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", raw, err)
		}
		if got.Owner != want.owner || got.Name != want.name || got.Slug() != want.slug || got.HTMLURL() != want.url {
			t.Errorf("%q: got %+v, want %+v", raw, got, want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"acme",
		"../shop",
		"acme/..",
		"http://github.com/acme/shop",
		"https://gitlab.com/acme/shop",
		"https://user@github.com/acme/shop",
		"https://github.com/acme/shop/issues/12",
		"https://github.com/acme/shop/pull/45",
		"https://github.com/acme/shop/pulls/45",
		"https://github.com/acme/shop/tree/main",
		"acme/shop#42",
	}
	for _, raw := range invalid {
		if _, err := ghrepo.ParseRepoRef(raw); err == nil {
			t.Errorf("%q: expected error, got nil", raw)
		}
	}
}

func TestCheckAuthWithHandlesLoginAndErrors(t *testing.T) {
	t.Parallel()
	t.Run("authenticated user", func(t *testing.T) {
		t.Parallel()
		run := func(_ context.Context, args ...string) (string, string, error) {
			return `{"login":"octocat","name":"The Octocat"}`, "", nil
		}
		st, err := ghrepo.CheckAuthWith(context.Background(), run)
		if err != nil {
			t.Fatal(err)
		}
		if !st.Authenticated || st.Login != "octocat" || st.Name != "The Octocat" {
			t.Fatalf("unexpected auth status: %+v", st)
		}
	})

	t.Run("not logged in", func(t *testing.T) {
		t.Parallel()
		run := func(_ context.Context, args ...string) (string, string, error) {
			return "", "To get started with GitHub CLI, please run: gh auth login", errors.New("exit status 1")
		}
		st, err := ghrepo.CheckAuthWith(context.Background(), run)
		if err != nil {
			t.Fatalf("auth-missing should return unauthenticated status cleanly, got err: %v", err)
		}
		if st.Authenticated || !strings.Contains(st.Error, "gh auth login") {
			t.Fatalf("unexpected unauthenticated status: %+v", st)
		}
	})

	t.Run("gh cli missing", func(t *testing.T) {
		t.Parallel()
		run := func(_ context.Context, args ...string) (string, string, error) {
			return "", "", exec.ErrNotFound
		}
		st, err := ghrepo.CheckAuthWith(context.Background(), run)
		if err != nil {
			t.Fatalf("expected clean AuthStatus when gh missing, got err: %v", err)
		}
		if st.Authenticated || !strings.Contains(st.Error, "gh auth login") {
			t.Fatalf("unexpected status: %+v", st)
		}
	})

	t.Run("timeout surfaces error", func(t *testing.T) {
		t.Parallel()
		run := func(_ context.Context, args ...string) (string, string, error) {
			return "", "", context.DeadlineExceeded
		}
		_, err := ghrepo.CheckAuthWith(context.Background(), run)
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("expected timeout error, got: %v", err)
		}
	})
}

func TestListReposAndGetRepoFilterAndClassifyErrors(t *testing.T) {
	t.Parallel()
	payload, _ := json.Marshal([]map[string]any{
		{
			"full_name":      "acme/shop",
			"name":           "shop",
			"owner":          map[string]any{"login": "acme"},
			"description":    "Online storefront",
			"default_branch": "main",
			"html_url":       "https://github.com/acme/shop",
			"language":       "TypeScript",
			"private":        true,
			"permissions":    map[string]any{"push": true},
		},
		{
			"full_name":      "acme/api",
			"name":           "api",
			"owner":          map[string]any{"login": "acme"},
			"description":    "Go backend service",
			"default_branch": "master",
			"html_url":       "https://github.com/acme/api",
			"language":       "Go",
			"private":        false,
			"permissions":    map[string]any{"push": false},
		},
	})
	run := func(_ context.Context, args ...string) (string, string, error) {
		path := args[len(args)-1]
		if strings.HasPrefix(path, "user/repos") {
			return string(payload), "", nil
		}
		if path == "repos/acme/api" {
			return `{"full_name":"acme/api","name":"api","owner":{"login":"acme"},"default_branch":"master","html_url":"https://github.com/acme/api","language":"Go"}`, "", nil
		}
		return `{"message":"Not Found"}`, "gh: Not Found (HTTP 404)", errors.New("exit status 1")
	}

	all, err := ghrepo.ListReposWith(context.Background(), run, "", 10)
	if err != nil || len(all) != 2 {
		t.Fatalf("ListRepos all: len=%d err=%v", len(all), err)
	}
	filtered, err := ghrepo.ListReposWith(context.Background(), run, "backend", 10)
	if err != nil || len(filtered) != 1 || filtered[0].FullName != "acme/api" {
		t.Fatalf("ListRepos filtered: got=%+v err=%v", filtered, err)
	}
	limited, err := ghrepo.ListReposWith(context.Background(), run, "", 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("ListRepos limited: got=%+v err=%v", limited, err)
	}

	repo, err := ghrepo.GetRepoWith(context.Background(), run, "https://github.com/acme/api.git")
	if err != nil || repo.DefaultBranch != "master" || repo.Owner != "acme" {
		t.Fatalf("GetRepo: repo=%+v err=%v", repo, err)
	}

	_, err = ghrepo.GetRepoWith(context.Background(), run, "acme/missing")
	var gerr *ghrepo.Error
	if !errors.As(err, &gerr) || gerr.Kind != ghrepo.KindNotFound {
		t.Fatalf("expected KindNotFound, got %v", err)
	}
}

func TestCloneOrSyncWithClonesFetchesAndRejectsMismatchedOrigin(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "shop")
	ref := ghrepo.RepoRef{Owner: "acme", Name: "shop"}
	var ghCalls [][]string
	ghRun := func(_ context.Context, args ...string) (string, string, error) {
		ghCalls = append(ghCalls, args)
		if err := os.MkdirAll(args[len(args)-1], 0o755); err != nil {
			return "", "", err
		}
		return "", "", nil
	}
	var gitCalls [][]string
	originURL := "https://github.com/acme/shop.git"
	gitRun := func(_ context.Context, _ string, args ...string) (string, string, error) {
		gitCalls = append(gitCalls, args)
		if len(args) >= 3 && args[0] == "remote" && args[1] == "get-url" {
			return originURL, "", nil
		}
		if len(args) >= 2 && args[0] == "branch" && args[1] == "--show-current" {
			return "staging", "", nil
		}
		return "", "", nil
	}

	if err := ghrepo.CloneOrSyncWith(context.Background(), ghRun, gitRun, ref, dir, "main"); err != nil {
		t.Fatalf("clone: %v", err)
	}
	if len(ghCalls) != 1 || ghCalls[0][0] != "repo" || ghCalls[0][1] != "clone" || ghCalls[0][2] != "https://github.com/acme/shop.git" {
		t.Fatalf("unexpected gh clone calls: %v", ghCalls)
	}

	if err := ghrepo.CloneOrSyncWith(context.Background(), ghRun, gitRun, ref, dir, "main"); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(ghCalls) != 1 {
		t.Fatalf("sync should not re-clone, ghCalls=%v", ghCalls)
	}
	sawFetch := false
	for _, c := range gitCalls {
		if len(c) >= 2 && c[0] == "fetch" && c[1] == "--prune" {
			sawFetch = true
		}
	}
	if !sawFetch {
		t.Fatalf("expected fetch --prune, got gitCalls=%v", gitCalls)
	}

	originURL = "https://github.com/other/repo.git"
	if err := ghrepo.CloneOrSyncWith(context.Background(), ghRun, gitRun, ref, dir, "main"); err == nil || !strings.Contains(err.Error(), "already points to origin") {
		t.Fatalf("expected mismatched origin error, got: %v", err)
	}
}

func TestSameOriginAndValidationRejectUnsafeInputs(t *testing.T) {
	t.Parallel()
	ref := ghrepo.RepoRef{Owner: "acme", Name: "shop"}
	if ghrepo.SameOriginRepo("https://evil.example.com/acme/shop", ref) {
		t.Fatal("SameOriginRepo accepted arbitrary host suffix")
	}
	for _, good := range []string{
		"https://github.com/Acme/Shop.git",
		"git@github.com:acme/shop.git",
		"ssh://git@github.com/acme/shop.git",
	} {
		if !ghrepo.SameOriginRepo(good, ref) {
			t.Errorf("SameOriginRepo rejected valid origin %q", good)
		}
	}
	for _, bad := range []string{"-acme/shop", "acme/-shop", "https://github.com/-acme/shop", "git@github.com:acme/.git"} {
		if _, err := ghrepo.ParseRepoRef(bad); err == nil {
			t.Errorf("ParseRepoRef accepted leading hyphen %q", bad)
		}
	}
	for _, bad := range []string{"", "-main", "a..b", "bad:ref", "ref.lock", "bad ref"} {
		if err := ghrepo.ValidateBranchName(bad); err == nil {
			t.Errorf("ValidateBranchName accepted %q", bad)
		}
	}
	if err := ghrepo.ValidateBranchName("release/v1.0"); err != nil {
		t.Errorf("ValidateBranchName rejected valid branch: %v", err)
	}
}

func TestOSGitRunAndCloneEdgeCases(t *testing.T) {
	t.Parallel()
	noOrigin := filepath.Join(t.TempDir(), "no-origin")
	if err := os.MkdirAll(noOrigin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "t"},
		{"config", "user.email", "t@example.com"},
		{"commit", "--allow-empty", "-q", "-m", "init"},
	} {
		if _, _, err := ghrepo.OSGitRun(context.Background(), noOrigin, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	ref := ghrepo.RepoRef{Owner: "acme", Name: "shop"}
	if err := ghrepo.CloneOrSyncWith(context.Background(), nil, ghrepo.OSGitRun, ref, noOrigin, "main"); err == nil || !strings.Contains(err.Error(), "no origin remote") {
		t.Fatalf("expected missing origin error, got: %v", err)
	}

	root := t.TempDir()
	bare := filepath.Join(root, "bare.git")
	work := filepath.Join(root, "work")
	cloned := filepath.Join(root, "cloned")
	for _, args := range [][]string{
		{"init", "-q", "--bare", bare},
		{"clone", "-q", bare, work},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, args := range [][]string{
		{"-C", work, "checkout", "-q", "-b", "main"},
		{"-C", work, "config", "user.name", "t"},
		{"-C", work, "config", "user.email", "t@example.com"},
		{"-C", work, "commit", "--allow-empty", "-q", "-m", "first"},
		{"-C", work, "push", "-q", "origin", "main"},
		{"clone", "-q", bare, cloned},
		{"-C", cloned, "remote", "set-url", "origin", "https://github.com/acme/shop.git"},
		{"-C", cloned, "remote", "set-url", "--push", "origin", "https://github.com/acme/shop.git"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	_, _, err := ghrepo.OSGitRun(context.Background(), cloned, "-c", "url."+bare+".insteadOf=https://github.com/acme/shop.git", "fetch", "--prune", "origin")
	if err != nil {
		t.Fatalf("OSGitRun real fetch failed: %v", err)
	}

	failDir := filepath.Join(root, "failed-clone")
	failParentEntriesBefore, _ := os.ReadDir(root)
	err = ghrepo.CloneOrSyncWith(context.Background(), func(_ context.Context, args ...string) (string, string, error) {
		dest := args[len(args)-1]
		_ = os.MkdirAll(dest, 0o755)
		_ = os.WriteFile(filepath.Join(dest, "partial"), []byte("x"), 0o644)
		return "", "network down", errors.New("exit 1")
	}, ghrepo.OSGitRun, ref, failDir, "main")
	if err == nil {
		t.Fatal("expected failed clone error")
	}
	if _, serr := os.Stat(failDir); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("failed clone left targetDir behind: %v", serr)
	}
	failParentEntriesAfter, _ := os.ReadDir(root)
	if len(failParentEntriesAfter) != len(failParentEntriesBefore) {
		t.Fatalf("failed clone leaked temp dir: before=%d after=%d", len(failParentEntriesBefore), len(failParentEntriesAfter))
	}
}

func TestListReposWithPaginatesBeyondFirstPage(t *testing.T) {
	t.Parallel()
	page1 := make([]map[string]any, ghrepo.MaxLimit)
	for i := range page1 {
		page1[i] = map[string]any{
			"full_name": "acme/item-" + string(rune('a'+i%26)),
			"name":      "item",
			"owner":     map[string]any{"login": "acme"},
		}
	}
	page2 := []map[string]any{{
		"full_name": "acme/page-two-service",
		"name":      "page-two-service",
		"owner":     map[string]any{"login": "acme"},
	}}
	p1, _ := json.Marshal(page1)
	p2, _ := json.Marshal(page2)
	run := func(_ context.Context, args ...string) (string, string, error) {
		path := args[len(args)-1]
		if strings.Contains(path, "page=2") {
			return string(p2), "", nil
		}
		return string(p1), "", nil
	}
	found, err := ghrepo.ListReposWith(context.Background(), run, "page-two", 10)
	if err != nil || len(found) != 1 || found[0].FullName != "acme/page-two-service" {
		t.Fatalf("paginated search failed: got=%+v err=%v", found, err)
	}
}

func TestWithLanguagesBatchesTopFourSharesAndCaches(t *testing.T) {
	t.Parallel()
	calls := 0
	run := func(_ context.Context, args ...string) (string, string, error) {
		calls++
		query := args[len(args)-1]
		if args[1] != "graphql" || !strings.Contains(query, `repository(owner:"langco",name:"svc")`) || !strings.Contains(query, "first:4") {
			t.Errorf("unexpected query args: %v", args)
		}
		return `{"data":{"r0":{"languages":{"totalSize":1000,"edges":[` +
			`{"size":600,"node":{"name":"Go","color":"#00ADD8"}},` +
			`{"size":250,"node":{"name":"TypeScript","color":"#3178c6"}}]}},` +
			`"r1":null}}`, "", nil
	}
	repos := []ghrepo.Repo{
		{FullName: "langco/svc", Owner: "langco", Name: "svc", PushedAt: "2026-01-01T00:00:00Z"},
		{FullName: "langco/gone", Owner: "langco", Name: "gone", PushedAt: "2026-01-01T00:00:00Z"},
		{FullName: "bad/na me", Owner: "bad", Name: "na me"},
	}
	got := ghrepo.WithLanguages(context.Background(), run, repos)
	langs := got[0].Languages
	if len(langs) != 2 || langs[0].Name != "Go" || langs[0].Color != "#00ADD8" || langs[0].Share != 0.6 || langs[1].Name != "TypeScript" {
		t.Fatalf("unexpected languages: %+v", langs)
	}
	if len(got[1].Languages) != 0 || len(got[2].Languages) != 0 {
		t.Fatalf("missing/invalid repos must have no languages: %+v %+v", got[1], got[2])
	}

	again := ghrepo.WithLanguages(context.Background(), run, []ghrepo.Repo{repos[0]})
	if len(again[0].Languages) != 2 || calls != 1 {
		t.Fatalf("second lookup must be served from cache: calls=%d langs=%+v", calls, again[0].Languages)
	}

	failing := func(context.Context, ...string) (string, string, error) {
		return "", "boom", errors.New("exit status 1")
	}
	out := ghrepo.WithLanguages(context.Background(), failing, []ghrepo.Repo{{FullName: "langco/other", Owner: "langco", Name: "other"}})
	if len(out) != 1 || len(out[0].Languages) != 0 {
		t.Fatalf("failures must degrade to no languages: %+v", out)
	}
}
