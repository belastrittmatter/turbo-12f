package rolecontext_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func TestRepoIssuesCLICommand(t *testing.T) {
	t.Parallel()
	deps := cli.Deps{
		ListGitHubIssues: func(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error) {
			if repoSlug != "acme/docs-site" {
				return nil, &ghissue.Error{Kind: ghissue.KindNotFound, Msg: "not found"}
			}
			return []ghissue.IssueSummary{
				{Ref: "acme/docs-site#1", Owner: "acme", Repo: "docs-site", Number: 1, Title: "Search bar", State: state, URL: "https://github.com/acme/docs-site/issues/1", Labels: []string{"enhancement"}},
				{Ref: "acme/docs-site#2", Owner: "acme", Repo: "docs-site", Number: 2, Title: "Dark theme", State: state, URL: "https://github.com/acme/docs-site/issues/2"},
			}, nil
		},
	}

	code, out, errOut := runCLI(deps, "repo", "issues", "--repo", "https://github.com/acme/docs-site", "--state", "open", "--json")
	if code != 0 {
		t.Fatalf("repo issues code=%d stderr=%s", code, errOut)
	}
	var res struct {
		Authenticated bool                   `json:"authenticated"`
		Repository    string                 `json:"repository"`
		MaxIssues     int                    `json:"max_issues"`
		Issues        []ghissue.IssueSummary `json:"issues"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("decode repo issues json: %v\n%s", err, out)
	}
	if !res.Authenticated || res.Repository != "acme/docs-site" || res.MaxIssues != 5 || len(res.Issues) != 2 {
		t.Fatalf("unexpected repo issues json: %+v", res)
	}

	unauthedDeps := cli.Deps{
		ListGitHubIssues: func(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error) {
			return nil, &ghissue.Error{Kind: ghissue.KindAuth, Msg: "run gh auth login"}
		},
	}
	code, out, _ = runCLI(unauthedDeps, "repo", "issues", "--repo", "acme/docs-site", "--json")
	if code != 1 || !strings.Contains(out, `"authenticated": false`) {
		t.Fatalf("expected exit 1 + authenticated:false, code=%d out=%s", code, out)
	}
}

func TestMultiIssueAskAndRequestIssuesUpdateCLI(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	bare, _ := createBareGitHubFixture(t, "main", map[string]string{
		"README.md": "# Docs Site\n\nCustomer handbook.\n",
		"go.mod":    "module example.com/docs\n\ngo 1.24\n",
	})

	root := t.TempDir()
	homeDir := filepath.Join(root, "home")

	askGap := args(t, turn1, func(m map[string]any) {
		m["must_haves"] = map[string]any{
			"goal": map[string]any{"text": "Handle selected issues", "quote": "Details for issue 1."},
		}
		m["questions"] = []any{
			map[string]any{"must_have": "out_of_scope", "text": "What is out of scope?", "recommended": "No admin changes."},
		}
		m["defaults_used"] = []any{}
		ch := m["change"].(map[string]any)
		ch["id"] = "docs-multi"
		ch["title"] = "Docs multi-issue improvements"
		caps := ch["capabilities"].([]any)
		ch["capabilities"] = caps[:1]
		cp0 := caps[0].(map[string]any)
		reqs := cp0["requirements"].([]any)
		cp0["requirements"] = reqs[:1]
	})
	turnAfterAdd := readyTurnPayload(t, "Details for issue 4.")
	turnAfterSet := readyTurnPayload(t, "Details for issue 5.")
	turnAfterClear := readyTurnPayload(t, "Updated attached GitHub issues.")

	turnSplitCap := readyTurnPayload(t, "Details for issue 1.")

	f := &fakeHarness{t: t, turns: [][]map[string]any{{askGap}, {turnAfterAdd}, {turnAfterSet}, {turnAfterClear}, {turnAfterClear}, {turnAfterClear}, {turnSplitCap}}}
	readCalls := 0
	deps := cli.Deps{
		Git:   gitio.Exec,
		Host:  sandbox.OSHost,
		Tiers: cli.Real().Tiers,
		Run:   cli.Real().Run,
		Trees: cli.TreeOf,
		GetGitHubRepo: func(ref string) (ghrepo.Repo, error) {
			return ghrepo.Repo{FullName: "acme/docs-site", Owner: "acme", Name: "docs-site", DefaultBranch: "main"}, nil
		},
		ListGitHubIssues: func(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error) {
			return []ghissue.IssueSummary{
				{Ref: repoSlug + "#1", Owner: "acme", Repo: "docs-site", Number: 1, Title: "Issue 1 title", State: state, URL: "https://github.com/" + repoSlug + "/issues/1"},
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
			}
			return nil
		},
		ReadIssue: func(ref string) (ghissue.Issue, error) {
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
				Title:  fmt.Sprintf("Issue %d title", parsed.Number),
				Body:   fmt.Sprintf("Details for issue %d.", parsed.Number),
				State:  "open",
				Author: "alice",
			}, nil
		},
		AskSession: f.session,
	}

	code, _, _ := runCLI(deps, "ask", "--home", homeDir, "--id", "r-bad-cross", "--repo", "acme/docs-site", "--issue", "other/repo#9")
	if code != 2 {
		t.Fatalf("expected exit 2 on cross-repo issue, got %d", code)
	}
	code, _, _ = runCLI(deps, "ask", "--home", homeDir, "--id", "r-too-many", "--repo", "acme/docs-site",
		"--issue", "#1", "--issue", "#2", "--issue", "#3", "--issue", "#4", "--issue", "#5", "--issue", "#6")
	if code == 0 {
		t.Fatal("expected failure when 6 issues passed with default max 5")
	}
	if readCalls != 0 {
		t.Fatalf("ReadIssue called %d times before validation rejected", readCalls)
	}
	if _, err := os.Stat(record.Home{Dir: homeDir}.RequestDir("r-too-many")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("over-cap failure left request dir: %v", err)
	}

	code, out, errOut := runCLI(deps, "ask", "--home", homeDir, "--id", "r-mi-1", "--repo", "acme/docs-site",
		"--issue", "#1", "--issue", "#2", "--issue", "https://github.com/acme/docs-site/issues/3", "--json")
	if code != 0 {
		t.Fatalf("multi ask failed code=%d stderr=%s", code, errOut)
	}
	var askJSON struct {
		Request   string `json:"request"`
		MaxIssues int    `json:"max_issues"`
		Issues    []struct {
			Ref string `json:"ref"`
		} `json:"issues"`
	}
	if err := json.Unmarshal([]byte(out), &askJSON); err != nil {
		t.Fatalf("decode ask json: %v\n%s", err, out)
	}
	if askJSON.MaxIssues != 5 || len(askJSON.Issues) != 3 {
		t.Fatalf("unexpected ask json issues: %+v", askJSON)
	}

	code, out, errOut = runCLI(deps, "ask", "--home", homeDir, "--request", "r-mi-1", "--add-issue", "#4", "--remove-issue", "#2", "--answer", "Replaced #2 with #4", "--json")
	if code != 0 {
		t.Fatalf("ask --add-issue failed code=%d stderr=%s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &askJSON); err != nil {
		t.Fatalf("decode updated ask json: %v\n%s", err, out)
	}
	if len(askJSON.Issues) != 3 || askJSON.Issues[2].Ref != "acme/docs-site#4" {
		t.Fatalf("expected #1, #3, #4 after add/remove, got %+v", askJSON.Issues)
	}

	code, out, errOut = runCLI(deps, "request", "issues", "--home", homeDir, "--request", "r-mi-1", "--set", "#1", "--set", "#5", "--json")
	if code != 0 {
		t.Fatalf("request issues --set failed code=%d stderr=%s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &askJSON); err != nil {
		t.Fatalf("decode request issues --set json: %v\n%s", err, out)
	}
	if len(askJSON.Issues) != 2 || askJSON.Issues[0].Ref != "acme/docs-site#1" || askJSON.Issues[1].Ref != "acme/docs-site#5" {
		t.Fatalf("expected [#1, #5], got %+v", askJSON.Issues)
	}

	code, out, errOut = runCLI(deps, "request", "issues", "--home", homeDir, "--request", "r-mi-1", "--clear", "--note", "Start fresh", "--json")
	if code != 0 {
		t.Fatalf("request issues --clear failed code=%d stderr=%s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &askJSON); err != nil || len(askJSON.Issues) != 0 {
		t.Fatalf("expected 0 issues after clear, err=%v res=%+v", err, askJSON)
	}

	if code, _, _ := runCLI(deps, "request", "issues", "--home", homeDir, "--request", "r-does-not-exist", "--json"); code == 0 {
		t.Fatal("expected non-zero exit for missing request in read-only mode")
	}
	if code, _, _ := runCLI(deps, "request", "issues", "--home", homeDir, "--request", "r-mi-1", "--note", "ignored"); code != 2 {
		t.Fatalf("expected usage exit 2 when --note has no mutating flag, got %d", code)
	}

	code, out, errOut = runCLI(deps, "ask", "--home", homeDir, "--request", "r-mi-1", "--add-issue", "#7", "--answer", "Add #7", "--json")
	if code != 0 {
		t.Fatalf("ask --add-issue #7 failed: code=%d stderr=%s", code, errOut)
	}
	code, out, errOut = runCLI(deps, "ask", "--home", homeDir, "--request", "r-mi-1", "--remove-issue", "#7", "--answer", "Drop #7", "--json")
	if code != 0 {
		t.Fatalf("ask --remove-issue #7 failed: code=%d stderr=%s", code, errOut)
	}
	var rawAsk map[string]any
	if err := json.Unmarshal([]byte(out), &rawAsk); err != nil {
		t.Fatalf("decode raw ask json: %v", err)
	}
	if issuesField, exists := rawAsk["issues"]; !exists || issuesField == nil {
		t.Fatalf("expected empty issues array in ask --json after removing last issue, got %v", rawAsk)
	}

	code, out, errOut = runCLI(deps, "repo", "issues", "--home", homeDir, "--repo", "acme/docs-site", "--json")
	if code != 0 || !strings.Contains(out, `"max_issues": 5`) {
		t.Fatalf("repo issues --home failed code=%d out=%s err=%s", code, out, errOut)
	}

	prodDir := record.ProductDir(homeDir, "docs-site")
	code, _, errOut = runCLI(deps, "config", "set", "--home", homeDir, "--repo", prodDir, "--key", "context.max_issue_inputs", "--value", "9", "--by", "Alice", "--why", "Allow bigger issue batches")
	if code != 0 {
		t.Fatalf("config set failed code=%d stderr=%s", code, errOut)
	}
	code, out, errOut = runCLI(deps, "repo", "issues", "--home", homeDir, "--repo", "acme/docs-site", "--json")
	if code != 0 || !strings.Contains(out, `"max_issues": 9`) {
		t.Fatalf("expected repo issues --home to reflect updated max_issues=9 after config set, code=%d out=%s err=%s", code, out, errOut)
	}

	cat, err := product.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	wtProd := cat.NewProduct("docs-site")
	wtProd.Repository = "acme/docs-site"
	if err := product.Write(prodDir, wtProd, product.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runCLI(deps, "ask", "--home", homeDir, "--id", "r-mi-cap-split", "--product-dir", prodDir,
		"--issue", "#1", "--issue", "#2", "--issue", "#3", "--issue", "#4", "--issue", "#5", "--issue", "#6", "--json")
	if code != 0 {
		t.Fatalf("ask with 6 issues should honor staging max_issue_inputs=9 despite stale working-tree default: code=%d out=%s stderr=%s", code, out, errOut)
	}
	if err := json.Unmarshal([]byte(out), &askJSON); err != nil || askJSON.MaxIssues != 9 || len(askJSON.Issues) != 6 {
		t.Fatalf("expected staging max_issues=9 with 6 issues, err=%v res=%+v", err, askJSON)
	}
}
