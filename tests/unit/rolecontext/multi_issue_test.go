package rolecontext_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func sampleGHRepoFixture(t *testing.T, repoSlug string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "existing-app")
	if err := os.MkdirAll(filepath.Join(repo, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/existing\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "src", "main.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "test"},
		{"config", "user.email", "test@example.com"},
		{"add", "-A"},
		{"-c", "commit.gpgsign=false", "commit", "-q", "-m", "initial"},
	} {
		if _, err := gitio.Run(repo, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if _, err := devops.Adopt(repo, devops.AdoptOptions{
		Slug:       "existing-app",
		Repository: repoSlug,
	}); err != nil {
		t.Fatal(err)
	}
	return repo
}

func makeIssues(repo string, nums ...int) []ghissue.Issue {
	out := make([]ghissue.Issue, 0, len(nums))
	for _, n := range nums {
		out = append(out, ghissue.Issue{
			Ref:    fmt.Sprintf("%s#%d", repo, n),
			URL:    fmt.Sprintf("https://github.com/%s/issues/%d", repo, n),
			Repo:   repo,
			Number: n,
			Title:  fmt.Sprintf("Issue %d feature", n),
			Body:   fmt.Sprintf("Requirement details for issue %d feature.", n),
			State:  "open",
			Author: "alice",
		})
	}
	return out
}

func readyTurnPayload(t *testing.T, quote string) map[string]any {
	t.Helper()
	return args(t, turn1, func(m map[string]any) {
		m["must_haves"] = map[string]any{
			"goal":         map[string]any{"text": "Deliver selected issues", "quote": quote},
			"users":        map[string]any{"text": "Customers using the app", "quote": quote},
			"pages":        map[string]any{"text": "Keep existing pages", "quote": quote},
			"core_journey": map[string]any{"text": "User completes issue workflow", "quote": quote},
			"look":         map[string]any{"text": "Keep existing styling", "quote": quote},
			"out_of_scope": map[string]any{"text": "No unrelated rewrites", "quote": quote},
		}
		m["questions"] = []any{}
		m["defaults_used"] = []any{}
		ch := m["change"].(map[string]any)
		ch["id"] = "multi-issue-change"
		ch["title"] = "Multi-issue change"
		caps := ch["capabilities"].([]any)
		ch["capabilities"] = caps[:1]
		cp0 := caps[0].(map[string]any)
		reqs := cp0["requirements"].([]any)
		cp0["requirements"] = reqs[:1]
		reqs[0].(map[string]any)["keeps"] = true
	})
}

func TestMultiIssueStartCapsValidationAndPromptAwareness(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	repoDir := sampleGHRepoFixture(t, "acme/existing-app")

	six := makeIssues("acme/existing-app", 1, 2, 3, 4, 5, 6)
	_, err := rolecontext.Start(h, "r-over-cap", "", rolecontext.Options{
		ProductDir: repoDir,
		Issues:     six,
	})
	if err == nil || !strings.Contains(err.Error(), "maximum allowed is 5") {
		t.Fatalf("expected 5-issue cap error, got %v", err)
	}
	if _, serr := os.Stat(h.RequestDir("r-over-cap")); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("over-cap start should leave no request dir, stat=%v", serr)
	}

	mixed := []ghissue.Issue{
		makeIssues("acme/existing-app", 1)[0],
		makeIssues("other/repo", 9)[0],
	}
	_, err = rolecontext.Start(h, "r-cross-repo", "", rolecontext.Options{
		ProductDir: repoDir,
		Issues:     mixed,
	})
	if err == nil || !strings.Contains(err.Error(), "not selected repository acme/existing-app") {
		t.Fatalf("expected cross-repo error, got %v", err)
	}

	turnAskGap := args(t, turn1, func(m map[string]any) {
		m["must_haves"] = map[string]any{
			"goal": map[string]any{"text": "Deliver issues 1 and 2", "quote": "Issue 1 feature"},
		}
		m["questions"] = []any{
			map[string]any{
				"must_have":   "open_point",
				"text":        "What empty state should appear when no items match?",
				"recommended": "Show a clear empty-state message.",
			},
		}
		m["defaults_used"] = []any{}
		ch := m["change"].(map[string]any)
		ch["id"] = "issues-one-two"
		ch["title"] = "Issues 1 and 2"
		caps := ch["capabilities"].([]any)
		ch["capabilities"] = caps[:1]
		cp0 := caps[0].(map[string]any)
		reqs := cp0["requirements"].([]any)
		cp0["requirements"] = reqs[:1]
	})

	f := &fakeHarness{t: t, turns: [][]map[string]any{{turnAskGap}}}
	opts := f.opts("omp")
	opts.ProductDir = repoDir
	opts.Issues = []ghissue.Issue{
		makeIssues("acme/existing-app", 1)[0],
		makeIssues("acme/existing-app", 1)[0],
		makeIssues("acme/existing-app", 2)[0],
		makeIssues("acme/existing-app", 3)[0],
	}

	res, err := rolecontext.Start(h, "r-multi-1", "", opts)
	if err != nil {
		t.Fatalf("multi start: %v", err)
	}
	if res.Ready {
		t.Fatal("expected waiting conversation while must-haves/open points remain")
	}

	prompt := f.specs[0].Prompt
	for _, want := range []string{
		"Attached GitHub issues (3 of 5)",
		"acme/existing-app#1",
		"acme/existing-app#2",
		"acme/existing-app#3",
		"partial starting context only",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}

	view, err := rolecontext.View(h, "r-multi-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Issues) != 3 || view.MaxIssues != 5 {
		t.Fatalf("expected 3 deduped issues with max 5, got %+v (max=%d)", view.Issues, view.MaxIssues)
	}

	sum, err := rollup.Summarize(h, "r-multi-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Sources) != 3 || sum.Source == nil || sum.Source["ref"] != "acme/existing-app#1" {
		t.Fatalf("unexpected rollup sources: %+v source=%+v", sum.Sources, sum.Source)
	}
}

func TestUpdateIssuesMidConversationAndRejectsAfterConfirm(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	repoDir := sampleGHRepoFixture(t, "acme/existing-app")

	firstTurn := args(t, turn1, func(m map[string]any) {
		m["must_haves"] = map[string]any{
			"goal": map[string]any{"text": "Handle issue 1", "quote": "Issue 1 feature"},
		}
		m["questions"] = []any{
			map[string]any{"must_have": "out_of_scope", "text": "What is out of scope?", "recommended": "No admin panel."},
		}
		m["defaults_used"] = []any{}
		ch := m["change"].(map[string]any)
		ch["id"] = "evolve-issues"
		ch["title"] = "Evolve issues"
		caps := ch["capabilities"].([]any)
		ch["capabilities"] = caps[:1]
		cp0 := caps[0].(map[string]any)
		reqs := cp0["requirements"].([]any)
		cp0["requirements"] = reqs[:1]
	})
	secondTurn := readyTurnPayload(t, "Requirement details for issue 4 feature.")

	f := &fakeHarness{t: t, turns: [][]map[string]any{{firstTurn}, {secondTurn}}}
	opts := f.opts("omp")
	opts.ProductDir = repoDir
	opts.Issues = makeIssues("acme/existing-app", 1, 2)

	if _, err := rolecontext.Start(h, "r-update-1", "", opts); err != nil {
		t.Fatal(err)
	}
	beforeView, err := rolecontext.View(h, "r-update-1")
	if err != nil {
		t.Fatal(err)
	}
	origEv1 := beforeView.Issues[0].Evidence

	updateOpts := f.opts("omp")
	res2, err := rolecontext.UpdateIssues(h, "r-update-1", makeIssues("acme/existing-app", 1, 4), "Dropped #2, added #4 instead", updateOpts)
	if err != nil {
		t.Fatalf("UpdateIssues: %v", err)
	}
	if !res2.Ready || res2.Turn != 2 {
		t.Fatalf("expected ready turn 2 after update, got %+v", res2)
	}

	afterView, err := rolecontext.View(h, "r-update-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(afterView.Issues) != 2 || afterView.Issues[0].Ref != "acme/existing-app#1" || afterView.Issues[1].Ref != "acme/existing-app#4" {
		t.Fatalf("unexpected updated issues: %+v", afterView.Issues)
	}
	if afterView.Issues[0].Evidence != origEv1 {
		t.Fatalf("existing issue evidence changed: %q vs %q", afterView.Issues[0].Evidence, origEv1)
	}
	if afterView.Issues[1].Evidence == "" || afterView.Issues[1].AddedTurn != 2 {
		t.Fatalf("newly added issue missing evidence or AddedTurn=2: %+v", afterView.Issues[1])
	}

	reorderedRes, err := rolecontext.UpdateIssues(h, "r-update-1", makeIssues("acme/existing-app", 4, 1), "", updateOpts)
	if err != nil {
		t.Fatalf("reorder UpdateIssues: %v", err)
	}
	if reorderedRes.Turn != 2 {
		t.Fatalf("reordering issues should not add a turn, got turn %d", reorderedRes.Turn)
	}
	reorderedView, err := rolecontext.View(h, "r-update-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(reorderedView.Issues) != 2 || reorderedView.Issues[0].Ref != "acme/existing-app#4" || reorderedView.Issues[1].Ref != "acme/existing-app#1" {
		t.Fatalf("reordered issues did not persist: %+v", reorderedView.Issues)
	}

	sum, err := rollup.Summarize(h, "r-update-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Sources) != 2 || sum.Sources[1]["ref"] != "acme/existing-app#4" {
		t.Fatalf("rollup did not update Sources after EvInput: %+v", sum.Sources)
	}

	if _, err := rolecontext.Confirm(h, "r-update-1", "Alice", repoDir); err != nil {
		t.Fatal(err)
	}
	if _, err := rolecontext.UpdateIssues(h, "r-update-1", makeIssues("acme/existing-app", 5), "", updateOpts); err == nil || !strings.Contains(err.Error(), "already confirmed") {
		t.Fatalf("expected error updating confirmed request, got %v", err)
	}
}

func TestConfigurableMaxIssueLimitFromProductPreferencesAndEnv(t *testing.T) {
	h := newHome(t)
	repoDir := sampleGHRepoFixture(t, "acme/existing-app")

	rawPrefs, err := gitio.Exec.FileAt(repoDir, "refs/heads/staging", ".t12/preferences.json")
	if err != nil {
		t.Fatal(err)
	}
	updatedPrefs := strings.Replace(string(rawPrefs), "\n}", ",\n  \"context\": {\n    \"max_issue_inputs\": 7\n  }\n}", 1)
	commitFiles := func(branch string, files map[string]string) {
		tmp := filepath.Join(t.TempDir(), "wt")
		commit, cerr := gitio.Exec.RevParse(repoDir, "refs/heads/"+branch)
		if cerr != nil {
			t.Fatal(cerr)
		}
		clean, derr := gitio.Exec.DetachedCheckout(repoDir, tmp, commit)
		if derr != nil {
			t.Fatal(derr)
		}
		defer clean()
		for rel, content := range files {
			full := filepath.Join(tmp, rel)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, args := range [][]string{
			{"add", "-A"},
			{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "update prefs"},
		} {
			if _, rerr := gitio.Run(tmp, args...); rerr != nil {
				t.Fatalf("git %v: %v", args, rerr)
			}
		}
		newCommit, perr := gitio.Exec.RevParse(tmp, "HEAD")
		if perr != nil {
			t.Fatal(perr)
		}
		if _, rerr := gitio.Run(repoDir, "update-ref", "refs/heads/"+branch, newCommit); rerr != nil {
			t.Fatal(rerr)
		}
	}
	commitFiles("staging", map[string]string{".t12/preferences.json": updatedPrefs})

	f := &fakeHarness{t: t, turns: [][]map[string]any{{readyTurnPayload(t, "Requirement details for issue 1 feature.")}}}
	opts := f.opts("omp")
	opts.ProductDir = repoDir
	opts.Issues = makeIssues("acme/existing-app", 1, 2, 3, 4, 5, 6)

	res, err := rolecontext.Start(h, "r-pref-cap", "", opts)
	if err != nil || !res.Ready {
		t.Fatalf("expected 6 issues allowed when staging preference cap=7, res=%+v err=%v", res, err)
	}
	view, err := rolecontext.View(h, "r-pref-cap")
	if err != nil || view.MaxIssues != 7 {
		t.Fatalf("expected view.MaxIssues=7, got %d (err=%v)", view.MaxIssues, err)
	}

	commitFiles("staging", map[string]string{".t12/preferences.json": string(rawPrefs)})
	t.Setenv(ghissue.MaxIssuesEnv, "6")
	viewAfter, err := rolecontext.View(h, "r-pref-cap")
	if err != nil || viewAfter.MaxIssues != 6 {
		t.Fatalf("expected env T12_MAX_ISSUE_INPUTS=6 to apply after reset, got %d (err=%v)", viewAfter.MaxIssues, err)
	}
}
