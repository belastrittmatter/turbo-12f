package rolecontext_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func createBareGitHubFixture(t *testing.T, branch string, files map[string]string) (bareDir, initialCommit string) {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	bare := filepath.Join(root, "bare.git")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		full := filepath.Join(work, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", branch},
		{"config", "user.name", "fixture"},
		{"config", "user.email", "fixture@example.com"},
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "initial fixture"},
	} {
		if _, err := gitio.Run(work, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	commit, err := gitio.Exec.RevParse(work, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "clone", "--bare", "-q", work, bare)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git clone --bare: %v\n%s", err, out)
	}
	return bare, commit
}

func runCLI(deps cli.Deps, args ...string) (code int, stdout, stderr string) {
	var outBuf, errBuf bytes.Buffer
	code = cli.Main(args, &outBuf, &errBuf, deps)
	return code, outBuf.String(), errBuf.String()
}

func TestRepoCLIAuthAndListJSON(t *testing.T) {
	t.Parallel()
	homeDir := filepath.Join(t.TempDir(), "home")
	h, err := record.Open(homeDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterProject(record.ConnectedProject{
		Name:          "shop-web",
		RepoDir:       record.ProjectDir(homeDir, "shop-web"),
		Repository:    "acme/shop-web",
		DefaultBranch: "main",
		StagingBranch: "staging",
	}); err != nil {
		t.Fatal(err)
	}

	authedDeps := cli.Deps{
		CheckGitHubAuth: func() (ghrepo.AuthStatus, error) {
			return ghrepo.AuthStatus{Authenticated: true, Login: "alice", Name: "Alice", Host: "github.com"}, nil
		},
		ListGitHubRepos: func(query string, limit int) ([]ghrepo.Repo, error) {
			return []ghrepo.Repo{
				{FullName: "acme/shop-web", Owner: "acme", Name: "shop-web", DefaultBranch: "main", Language: "TypeScript"},
				{FullName: "acme/docs", Owner: "acme", Name: "docs", DefaultBranch: "main", Private: true, Description: "Project docs"},
			}, nil
		},
	}

	code, out, errOut := runCLI(authedDeps, "repo", "auth", "--json")
	if code != 0 {
		t.Fatalf("repo auth code=%d stderr=%s", code, errOut)
	}
	var authRes ghrepo.AuthStatus
	if err := json.Unmarshal([]byte(out), &authRes); err != nil {
		t.Fatalf("decode auth json: %v\n%s", err, out)
	}
	if !authRes.Authenticated || authRes.Login != "alice" {
		t.Fatalf("unexpected auth status: %+v", authRes)
	}

	code, out, errOut = runCLI(authedDeps, "repo", "list", "--home", homeDir, "--json")
	if code != 0 {
		t.Fatalf("repo list code=%d stderr=%s", code, errOut)
	}
	var listRes struct {
		Authenticated bool `json:"authenticated"`
		Repos         []struct {
			FullName         string `json:"fullName"`
			ConnectedProject string `json:"connected_project"`
			Private          bool   `json:"private"`
		} `json:"repos"`
	}
	if err := json.Unmarshal([]byte(out), &listRes); err != nil {
		t.Fatalf("decode list json: %v\n%s", err, out)
	}
	if !listRes.Authenticated || len(listRes.Repos) != 2 {
		t.Fatalf("unexpected list response: %+v", listRes)
	}
	if listRes.Repos[0].ConnectedProject != "shop-web" {
		t.Fatalf("expected connected_project=shop-web, got %+v", listRes.Repos[0])
	}

	unauthedDeps := cli.Deps{
		CheckGitHubAuth: func() (ghrepo.AuthStatus, error) {
			return ghrepo.AuthStatus{Authenticated: false, Host: "github.com", Error: "run gh auth login"}, nil
		},
		ListGitHubRepos: func(query string, limit int) ([]ghrepo.Repo, error) {
			return nil, &ghrepo.Error{Kind: ghrepo.KindAuth, Msg: "not logged into GitHub"}
		},
	}
	code, out, _ = runCLI(unauthedDeps, "repo", "auth", "--json")
	if code != 1 {
		t.Fatalf("expected exit 1 when unauthenticated, got %d", code)
	}
	var unauthed ghrepo.AuthStatus
	if err := json.Unmarshal([]byte(out), &unauthed); err != nil || unauthed.Authenticated {
		t.Fatalf("unexpected unauthed json: err=%v out=%s", err, out)
	}

	missingHome := filepath.Join(t.TempDir(), "fresh-home")
	code, out, _ = runCLI(unauthedDeps, "repo", "list", "--home", missingHome, "--json")
	if code != 1 {
		t.Fatalf("expected exit 1 on list auth error, got %d", code)
	}
	if !strings.Contains(out, `"authenticated": false`) {
		t.Fatalf("expected authenticated:false json, got %s", out)
	}
	if _, err := os.Stat(missingHome); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("repo list must not create missing home dir: %v", err)
	}
}

func TestRepoConnectAskJSONAndConfirmFlow(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	bare, mainCommit := createBareGitHubFixture(t, "main", map[string]string{
		"README.md":     "# Docs Site\n\nStatic handbook for customers.\n",
		"docs/guide.md": "# Guide\n",
		"package.json":  `{"name":"docs-site","scripts":{"build":"node -e 'process.exit(0)'","test":"node -e 'process.exit(0)'"}}`,
	})

	root := t.TempDir()
	homeDir := filepath.Join(root, "home")

	f := &fakeHarness{t: t, turns: [][]map[string]any{{
		args(t, turn1, func(m map[string]any) {
			m["must_haves"] = map[string]any{
				"goal":         map[string]any{"text": "Add changelog search", "quote": "Add changelog search"},
				"users":        map[string]any{"text": "Customers reading the handbook", "quote": "customers"},
				"pages":        map[string]any{"text": "Keep existing guide pages", "quote": "existing guide"},
				"core_journey": map[string]any{"text": "Type a keyword in search bar", "quote": "search bar"},
				"look":         map[string]any{"text": "Keep clean docs style", "quote": "docs style"},
				"out_of_scope": map[string]any{"text": "No user accounts", "quote": "no user accounts"},
			}
			m["questions"] = []any{}
			m["defaults_used"] = []any{}
			ch := m["change"].(map[string]any)
			ch["id"] = "docs-search"
			ch["title"] = "Add changelog search"
			caps := ch["capabilities"].([]any)
			ch["capabilities"] = caps[:1]
			cp0 := caps[0].(map[string]any)
			reqs := cp0["requirements"].([]any)
			cp0["requirements"] = reqs[:1]
			reqs[0].(map[string]any)["keeps"] = true
		}),
	}}}

	deps := cli.Deps{
		Git:   gitio.Exec,
		Host:  sandbox.OSHost,
		Tiers: cli.Real().Tiers,
		Run:   cli.Real().Run,
		Trees: cli.TreeOf,
		GetGitHubRepo: func(ref string) (ghrepo.Repo, error) {
			if ref == "acme/missing" {
				return ghrepo.Repo{}, &ghrepo.Error{Kind: ghrepo.KindNotFound, Msg: "not found"}
			}
			return ghrepo.Repo{
				FullName:      "acme/docs-site",
				Owner:         "acme",
				Name:          "docs-site",
				DefaultBranch: "main",
				HTMLURL:       "https://github.com/acme/docs-site",
			}, nil
		},
		CloneOrSyncRepo: func(ref ghrepo.RepoRef, targetDir, defaultBranch string) error {
			if _, err := os.Stat(targetDir); errors.Is(err, os.ErrNotExist) {
				if err := os.MkdirAll(filepath.Dir(targetDir), 0o755); err != nil {
					return err
				}
				out, err := exec.Command("git", "clone", "-q", bare, targetDir).CombinedOutput()
				if err != nil {
					return errors.New(string(out) + ": " + err.Error())
				}
				return nil
			}
			out, err := exec.Command("git", "-C", targetDir, "fetch", "--prune", "origin").CombinedOutput()
			if err != nil {
				return errors.New(string(out) + ": " + err.Error())
			}
			return nil
		},
		AskSession: f.session,
	}

	code, out, errOut := runCLI(deps, "repo", "connect", "--home", homeDir, "--repo", "https://github.com/acme/docs-site", "--by", "alice@example.com", "--json")
	if code != 0 {
		t.Fatalf("repo connect failed code=%d stderr=%s", code, errOut)
	}
	var connRes struct {
		Project       string `json:"project"`
		ProjectDir    string `json:"project_dir"`
		Repository    string `json:"repository"`
		DefaultBranch string `json:"default_branch"`
		StagingBranch string `json:"staging_branch"`
		Adopted       bool   `json:"adopted"`
	}
	if err := json.Unmarshal([]byte(out), &connRes); err != nil {
		t.Fatalf("decode connect json: %v\n%s", err, out)
	}
	if connRes.Project != "docs-site" || connRes.Repository != "acme/docs-site" || !connRes.Adopted || connRes.StagingBranch != "staging" {
		t.Fatalf("unexpected connect result: %+v", connRes)
	}
	if gotMain, _ := gitio.Exec.RevParse(connRes.ProjectDir, "refs/heads/main"); gotMain != mainCommit {
		t.Fatalf("main moved during connect: got %s want %s", gotMain, mainCommit)
	}

	code, out, errOut = runCLI(deps, "repo", "connect", "--home", homeDir, "--repo", "acme/docs-site", "--json")
	if code != 0 {
		t.Fatalf("idempotent reconnect failed code=%d stderr=%s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &connRes); err != nil || connRes.Adopted {
		t.Fatalf("expected adopted=false on reconnect, err=%v res=%+v", err, connRes)
	}

	code, _, _ = runCLI(deps, "repo", "connect", "--home", homeDir, "--repo", "acme/docs-site", "--name", "other")
	if code != 1 {
		t.Fatalf("expected exit 1 renaming connected repo, got %d", code)
	}

	code, _, _ = runCLI(deps, "ask", "--home", homeDir, "--repo", "acme/docs-site", "--project-dir", connRes.ProjectDir, "Add search")
	if code != 2 {
		t.Fatalf("expected exit 2 for --repo + --project-dir, got %d", code)
	}
	code, _, _ = runCLI(deps, "ask", "--home", homeDir, "--request", "r-existing", "--repo", "acme/docs-site", "--answer", "hi")
	if code != 2 {
		t.Fatalf("expected exit 2 for --repo + --request, got %d", code)
	}
	code, _, _ = runCLI(deps, "ask", "--home", homeDir, "--repo", "not a valid repo", "hi")
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid --repo, got %d", code)
	}
	code, _, _ = runCLI(deps, "ask", "--home", homeDir, "--id", "r-missing-1", "--repo", "acme/missing", "hi")
	if code == 0 {
		t.Fatalf("expected non-zero exit when GetGitHubRepo fails")
	}
	if _, err := os.Stat(record.Home{Dir: homeDir}.RequestDir("r-missing-1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("request dir should not exist after --repo failure, stat=%v", err)
	}

	code, out, errOut = runCLI(deps, "ask", "--home", homeDir, "--id", "r-cli-repo-1", "--repo", "acme/docs-site", "--by", "alice@example.com", "--json",
		"Add changelog search for customers reading the existing guide using a search bar in the clean docs style with no user accounts.")
	if code != 0 {
		t.Fatalf("ask --repo failed code=%d stderr=%s", code, errOut)
	}
	var askRes struct {
		Request       string `json:"request"`
		Ready         bool   `json:"ready"`
		Project       string `json:"project"`
		ProjectDir    string `json:"project_dir"`
		Repository    string `json:"repository"`
		DefaultBranch string `json:"default_branch"`
		StagingBranch string `json:"staging_branch"`
	}
	if err := json.Unmarshal([]byte(out), &askRes); err != nil {
		t.Fatalf("decode ask json: %v\n%s", err, out)
	}
	if askRes.Request != "r-cli-repo-1" || !askRes.Ready || askRes.Project != "docs-site" || askRes.Repository != "acme/docs-site" || askRes.StagingBranch != "staging" {
		t.Fatalf("unexpected ask json: %+v", askRes)
	}

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not on host; skipping real ProjectGate in confirm test")
	}
	code, out, errOut = runCLI(deps, "confirm", "--home", homeDir, "--request", "r-cli-repo-1", "--acceptor", "Alice")
	if code != 0 {
		t.Fatalf("confirm failed code=%d stdout=%s stderr=%s", code, out, errOut)
	}
	if !strings.Contains(out, "(adopted, branch staging)") || !strings.Contains(out, "committed on staging") {
		t.Fatalf("unexpected confirm output:\n%s", out)
	}
	if gotMain, _ := gitio.Exec.RevParse(connRes.ProjectDir, "refs/heads/main"); gotMain != mainCommit {
		t.Fatalf("main moved during confirm: got %s want %s", gotMain, mainCommit)
	}
	h, err := record.Open(homeDir)
	if err != nil {
		t.Fatal(err)
	}
	events, err := h.Events("r-cli-repo-1")
	if err != nil {
		t.Fatal(err)
	}
	var boundGithub string
	for _, ev := range events {
		if ev.Type == record.EvProjectBound {
			boundGithub, _ = ev.Detail["github"].(string)
		}
	}
	if boundGithub != "acme/docs-site" {
		t.Fatalf("expected EvProjectBound github=acme/docs-site, got %q", boundGithub)
	}

	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"connect invalid repo json", []string{"repo", "connect", "--home", homeDir, "--repo", "-bad/repo", "--json"}, 2},
		{"connect missing repo json", []string{"repo", "connect", "--home", homeDir, "--repo", "acme/missing", "--json"}, 1},
		{"ask invalid repo json", []string{"ask", "--home", homeDir, "--repo", "bad repo", "--json", "hi"}, 2},
		{"ask missing repo json", []string{"ask", "--home", homeDir, "--id", "r-missing-json", "--repo", "acme/missing", "--json", "hi"}, 1},
	} {
		code, out, _ := runCLI(deps, tc.args...)
		if code != tc.want {
			t.Errorf("%s: code=%d want %d out=%s", tc.name, code, tc.want, out)
		}
		var errPayload struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(out), &errPayload); err != nil || errPayload.Error == "" {
			t.Errorf("%s: expected JSON error envelope on stdout, err=%v out=%s", tc.name, err, out)
		}
	}
}

func TestRepoConnectAndAskDoNotHoldActivityLockDuringCloneAndRecordBlocked(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	bare, _ := createBareGitHubFixture(t, "main", map[string]string{
		"go.mod":  "module example.com/slow\n\ngo 1.24\n",
		"main.go": "package main\nfunc main() {}\n",
	})
	homeDir := filepath.Join(t.TempDir(), "home")
	h, err := record.Open(homeDir)
	if err != nil {
		t.Fatal(err)
	}

	f := &fakeHarness{t: t, turns: [][]map[string]any{{
		args(t, turn1, func(m map[string]any) {
			m["must_haves"] = map[string]any{
				"goal":         map[string]any{"text": "Add status route", "quote": "Add status route"},
				"users":        map[string]any{"text": "Operators", "quote": "operators"},
				"pages":        map[string]any{"text": "Keep existing API", "quote": "existing API"},
				"core_journey": map[string]any{"text": "GET /status returns ok", "quote": "status route"},
				"look":         map[string]any{"text": "Plain JSON", "quote": "JSON"},
				"out_of_scope": map[string]any{"text": "No UI changes", "quote": "no UI"},
			}
			m["questions"] = []any{}
			m["defaults_used"] = []any{}
			ch := m["change"].(map[string]any)
			ch["id"] = "status-route"
			ch["title"] = "Add status route"
			caps := ch["capabilities"].([]any)
			ch["capabilities"] = caps[:1]
			cp0 := caps[0].(map[string]any)
			reqs := cp0["requirements"].([]any)
			cp0["requirements"] = reqs[:1]
			reqs[0].(map[string]any)["keeps"] = true
		}),
	}}}

	started := make(chan struct{})
	release := make(chan struct{})
	var cloneErr error
	deps := cli.Deps{
		Git:   gitio.Exec,
		Host:  sandbox.OSHost,
		Tiers: cli.Real().Tiers,
		Run:   cli.Real().Run,
		Trees: cli.TreeOf,
		GetGitHubRepo: func(ref string) (ghrepo.Repo, error) {
			owner, name, _ := strings.Cut(ref, "/")
			return ghrepo.Repo{FullName: ref, Owner: owner, Name: name, DefaultBranch: "main"}, nil
		},
		CloneOrSyncRepo: func(ref ghrepo.RepoRef, targetDir, defaultBranch string) error {
			if started != nil {
				close(started)
				<-release
			}
			if cloneErr != nil {
				return cloneErr
			}
			if _, serr := os.Stat(targetDir); errors.Is(serr, os.ErrNotExist) {
				if err := os.MkdirAll(filepath.Dir(targetDir), 0o755); err != nil {
					return err
				}
				out, cerr := exec.Command("git", "clone", "-q", bare, targetDir).CombinedOutput()
				if cerr != nil {
					return errors.New(string(out) + ": " + cerr.Error())
				}
			}
			return nil
		},
		AskSession: f.session,
	}

	done := make(chan int, 1)
	doneOut := make(chan string, 1)
	go func() {
		code, out, errOut := runCLI(deps, "repo", "connect", "--home", homeDir, "--repo", "acme/slow-app", "--json")
		doneOut <- out + errOut
		done <- code
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("repo connect did not enter CloneOrSyncRepo")
	}
	rel, busy, err := h.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		close(release)
		t.Fatalf("active.lock must be free during repo connect clone, got rel=%v busy=%v err=%v", rel != nil, busy, err)
	}
	rel()
	close(release)
	if code := <-done; code != 0 {
		t.Fatalf("repo connect failed with code %d: %s", code, <-doneOut)
	}
	<-doneOut

	started = make(chan struct{})
	release = make(chan struct{})
	go func() {
		code, out, errOut := runCLI(deps, "ask", "--home", homeDir, "--id", "r-clone-lock-1", "--repo", "acme/second-app", "--by", "alice@example.com", "--json",
			"Add status route for operators keeping the existing API with plain JSON and no UI changes.")
		doneOut <- out + errOut
		done <- code
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("ask --repo did not enter CloneOrSyncRepo")
	}
	rel, busy, err = h.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		close(release)
		t.Fatalf("active.lock must be free during ask --repo clone, got rel=%v busy=%v err=%v", rel != nil, busy, err)
	}
	rel()
	events, evErr := h.Events("r-clone-lock-1")
	if evErr != nil || len(events) == 0 || events[0].Type != record.EvRequestOpened {
		close(release)
		t.Fatalf("expected EvRequestOpened before clone finished, events=%+v err=%v", events, evErr)
	}
	repoDetail, _ := events[0].Detail["repository"].(map[string]any)
	if repoDetail["slug"] != "acme/second-app" || repoDetail["default_branch"] != "main" {
		close(release)
		t.Fatalf("unexpected repository detail on early EvRequestOpened: %+v", repoDetail)
	}
	close(release)
	if code := <-done; code != 0 {
		t.Fatalf("ask --repo failed with code %d: %s", code, <-doneOut)
	}
	<-doneOut

	started = nil
	cloneErr = errors.New("clone network failure")
	code, _, _ := runCLI(deps, "ask", "--home", homeDir, "--id", "r-clone-fail-1", "--repo", "acme/fail-app", "--by", "alice@example.com", "Improve")
	if code == 0 {
		t.Fatal("expected ask --repo to fail on clone error")
	}
	failEvents, err := h.Events("r-clone-fail-1")
	if err != nil || len(failEvents) < 2 {
		t.Fatalf("expected EvRequestOpened + EvRequestBlocked, got %+v err=%v", failEvents, err)
	}
	last := failEvents[len(failEvents)-1]
	if last.Type != record.EvRequestBlocked || !strings.Contains(last.Detail["reason"].(string), "clone network failure") {
		t.Fatalf("unexpected last event after clone failure: %+v", last)
	}
	st, err := h.Status("r-clone-fail-1")
	if err != nil || st.State != "blocked" {
		t.Fatalf("expected blocked status after clone failure, got %+v err=%v", st, err)
	}
}
