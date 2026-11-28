package rolecontext_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func TestAHandedBackMustHaveTakesTheRecommendationsOfTheQuestionsAskedAboutIt(t *testing.T) {
	h := newHome(t)
	asked := func(m map[string]any) {
		m["questions"] = []any{
			map[string]any{"must_have": "pages", "text": "How should the home page look?", "recommended": "Home page: the newest post large at the top"},
			map[string]any{"must_have": "pages", "text": "How should a post page look?", "recommended": "Post page: the title, the date, then the text"},
		}
	}
	f := &fakeHarness{t: t, turns: [][]map[string]any{
		{args(t, turn1, asked)},
		{args(t, turn1, withMustHaves(t, `{"users": {"text": "Customers", "quote": "my customers"}}`))},
	}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	byObserver := f.opts("omp")
	byObserver.Person = "observer"
	res, err := rolecontext.Answer(h, "r-1", "my customers read it, and you decide the rest", byObserver)
	if err != nil {
		t.Fatal(err)
	}
	events, err := h.Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	if by := events[slices.IndexFunc(events, func(e record.Event) bool { return e.Type == record.EvInput && e.Detail["turn"] == 2.0 })].Detail["by"]; by != "observer" {
		t.Errorf("the Observer's answer records by %v", by)
	}
	plain, err := os.ReadFile(res.PlainPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "Home page: the newest post large at the top; Post page: the title, the date, then the text"
	if !strings.Contains(string(plain), want) {
		t.Fatalf("the handed-back pages did not take the recommendations the factory last offered, %q:\n%s", want, plain)
	}
}

func TestALaterTurnContinuesFromStagingAsItIsNowNotAsItWasWhenTheConversationBegan(t *testing.T) {
	repo := existingProduct(t)
	h := newHome(t)
	for i, req := range []string{"r-2", "r-3"} {
		f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, comments)}}}
		opts := f.opts("omp")
		opts.ProductDir = repo
		if _, err := rolecontext.Start(h, req, fmt.Sprintf("Customers should be able to comment on a post (%d)", i), opts); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rolecontext.Confirm(h, "r-2", "Rosa", repo); err != nil {
		t.Fatal(err)
	}
	renumbered := args(t, comments, func(m map[string]any) {
		ch := m["change"].(map[string]any)
		ch["id"] = "bakery-comments-2"
		r := ch["capabilities"].([]any)[0].(map[string]any)["requirements"].([]any)[0].(map[string]any)
		r["id"] = "COM-REQ-002"
		for i, s := range r["scenarios"].([]any) {
			s.(map[string]any)["id"] = fmt.Sprintf("COM-SC-%03d", i+3)
		}
	})
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, comments), renumbered}}}
	opts := f.opts("omp")
	opts.ProductDir = repo
	if _, err := rolecontext.Answer(h, "r-3", "Please keep going", opts); err != nil {
		t.Fatal(err)
	}
	if refusals := strings.Join(f.messages[0], "\n"); !strings.Contains(refusals, "is an earlier change") {
		t.Fatalf("the ids another request confirmed meanwhile were still accepted:\n%s", refusals)
	}
}

func TestConfirmCommitsOnlyTheSpecAndLeavesOtherWorksTreeAndIndexAlone(t *testing.T) {
	for _, checkedOut := range []string{"staging", "main"} {
		t.Run(checkedOut, func(t *testing.T) {
			t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
			t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
			h := newHome(t)
			completeConversation(t, h, "r-1")
			repo := productRepo(t, checkedOut)
			write := func(name, text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("staged.txt", "another request's work\n")
			git(t, repo, "add", "staged.txt")
			write("README.md", "bakery, edited\n")
			write("untracked.txt", "notes\n")

			out, err := rolecontext.Confirm(h, "r-1", "Rosa", repo)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range strings.Fields(git(t, repo, "show", "--name-only", "--format=", out.Commit)) {
				if !strings.HasPrefix(f, "openspec/") {
					t.Errorf("the confirm commit carries %s, which is not the spec", f)
				}
			}
			if got := git(t, repo, "diff", "--cached", "--name-only"); got != "staged.txt" {
				t.Errorf("index after the confirm: %q, want only the other work's staged.txt", got)
			}
			if got := git(t, repo, "diff", "--name-only"); got != "README.md" {
				t.Errorf("unstaged changes after the confirm: %q, want README.md", got)
			}
			if got := git(t, repo, "ls-files", "--others", "--exclude-standard", "--", "untracked.txt"); got != "untracked.txt" {
				t.Errorf("untracked file after the confirm: %q", got)
			}
		})
	}
}
