package rolecontext_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

const comments = `{
  "message": "You want customers to leave comments under a post. I kept everything else as it is.",
  "must_haves": {},
  "questions": [],
  "defaults_used": [],
  "change": {
    "id": "bakery-comments",
    "title": "Comments under posts",
    "why": "Customers can thank the bakery under a post.",
    "capabilities": [{
      "name": "comments",
      "story": "As a customer, I want to comment on a post, so that I can thank the bakery.",
      "type": "feature",
      "requirements": [{
        "id": "COM-REQ-001", "title": "Comment on a post", "priority": "must", "source": "said", "turn": 1,
        "text": "The blog SHALL show a comment under its post right after a customer sends it.",
        "scenarios": [{
          "id": "COM-SC-001", "name": "A comment appears",
          "given": ["a post about rye bread"], "when": ["a customer sends the comment Lovely"], "then": ["Lovely shows under the post"]
        }, {
          "id": "COM-SC-002", "name": "An empty comment is refused", "error": true,
          "given": ["a post about rye bread"], "when": ["a customer sends an empty comment"], "then": ["the page says Write a comment first"]
        }]
      }]
    }],
    "glossary": [{"term": "comment", "meaning": "a short note a customer leaves under a post"}]
  }
}`

func existingProject(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	h := newHome(t)
	_, _ = completeConversation(t, h, "r-1")
	repo := projectRepo(t, "main")
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	if err := project.Write(repo, cat.NewProject("bakery-blog"), project.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", ".t12")
	git(t, repo, "commit", "-q", "-m", "project")
	git(t, repo, "branch", "-f", "staging", "main")
	if _, err := rolecontext.Confirm(h, "r-1", "Rosa", repo); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestARequestOnAnExistingProjectBuildsOnItWithNewIDs(t *testing.T) {
	repo := existingProject(t)
	h := newHome(t)
	reuse := args(t, comments, func(m map[string]any) { m["change"].(map[string]any)["id"] = "bakery-blog" })
	oldID := args(t, comments, func(m map[string]any) {
		r := m["change"].(map[string]any)["capabilities"].([]any)[0].(map[string]any)["requirements"].([]any)[0].(map[string]any)
		r["id"] = "BLOG-REQ-001"
	})
	f := &fakeHarness{t: t, turns: [][]map[string]any{{reuse, oldID, args(t, comments)}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo
	res, err := rolecontext.Start(h, "r-2", "Customers should be able to comment on a post", opts)
	if err != nil {
		t.Fatal(err)
	}
	refusals := strings.Join(f.messages[0], "\n")
	if !strings.Contains(refusals, `"bakery-blog" is an earlier change`) || !strings.Contains(refusals, "BLOG-REQ-001 is already used") {
		t.Fatalf("refusals:\n%s", refusals)
	}
	prompt := f.specs[0].Prompt
	for _, want := range []string{"The project already exists: bakery-blog", "BLOG-REQ-001 List posts", "capability `posts` (feature)"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	draft := loadDraft(t, h, res)
	if draft.ID != "bakery-comments" || !slices.Equal(draft.BuildsOn, []string{"bakery-blog"}) || draft.Project != "bakery-blog" || len(draft.MustHaves.Missing()) != 0 {
		t.Fatalf("draft %+v", draft)
	}
	if gate, err := rolecontext.Gate(h, "r-2"); err != nil || gate.Open {
		t.Fatalf("the earlier must-haves carry over, so the gate closes: %+v %v", gate, err)
	}
	if _, err := rolecontext.Confirm(h, "r-2", "Rosa", repo); err != nil {
		t.Fatal(err)
	}
	proposal := git(t, repo, "show", "staging:openspec/changes/bakery-comments/proposal.md")
	if !strings.Contains(proposal, "**Builds on:** bakery-blog") {
		t.Fatalf("proposal:\n%s", proposal)
	}
	if _, err := os.Stat(filepath.Join(repo, "openspec")); err == nil {
		t.Error("the spec files appeared in the working tree of main")
	}
}

func TestConfirmRefusesAnIDAlreadyOnStaging(t *testing.T) {
	repo := existingProject(t)
	h := newHome(t)
	for i, req := range []string{"r-2", "r-3"} {
		f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, comments)}}}
		opts := f.opts("omp")
		opts.ProjectDir = repo
		if _, err := rolecontext.Start(h, req, fmt.Sprintf("Customers should be able to comment on a post (%d)", i), opts); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rolecontext.Confirm(h, "r-2", "Rosa", repo); err != nil {
		t.Fatal(err)
	}
	before := git(t, repo, "rev-parse", "staging")
	_, err := rolecontext.Confirm(h, "r-3", "Rosa", repo)
	if err == nil || !strings.Contains(err.Error(), "earlier change") {
		t.Fatalf("the second confirm of the same ids was not refused: %v", err)
	}
	if git(t, repo, "rev-parse", "staging") != before {
		t.Error("the refused confirm moved staging")
	}
	if again, err := rolecontext.Confirm(h, "r-2", "Rosa", repo); err != nil || !again.Already {
		t.Fatalf("confirming the first request again: %+v %v", again, err)
	}
}

func TestTheNextConversationRaisesWorkThatPausedOnTheProject(t *testing.T) {
	repo := existingProject(t)
	h := newHome(t)
	if _, err := h.Create("r-1b", map[string]any{"title": "Comments"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment form"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Formatting fix"}},
		{Lane: "t1", Type: record.EvProblem, Detail: map[string]any{"findings": "- [blocking] A 5,000-character name is accepted (input)\nRecipe: ..."}},
		{Lane: "t2", Type: record.EvProblem, Detail: map[string]any{"reason": "a slow start"}},
		{Lane: "t2", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
	} {
		if _, err := h.Append("r-1b", ev); err != nil {
			t.Fatal(err)
		}
	}
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, comments)}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo
	if _, err := rolecontext.Start(h, "r-2", "Please finish the comments", opts); err != nil {
		t.Fatal(err)
	}
	prompt := f.specs[0].Prompt
	if !strings.Contains(prompt, "## Paused work from earlier requests") ||
		!strings.Contains(prompt, "Comment form (request r-1b, part t1): A 5,000-character name is accepted (input)") {
		t.Fatalf("the prompt does not raise the paused part:\n%s", prompt)
	}
	if strings.Contains(prompt, "Formatting fix") {
		t.Error("a part that merged is raised as paused")
	}
}

// After a confirm refuses an id that is already on staging, the next answer with new ids is checked under
// the new change id, not the refused one.
func TestAnAnswerAfterARefusedConfirmTakesTheNewChangeID(t *testing.T) {
	repo := existingProject(t)
	h := newHome(t)
	for i, req := range []string{"r-2", "r-3"} {
		f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, comments)}}}
		opts := f.opts("omp")
		opts.ProjectDir = repo
		if _, err := rolecontext.Start(h, req, fmt.Sprintf("Customers should be able to comment on a post (%d)", i), opts); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rolecontext.Confirm(h, "r-2", "Rosa", repo); err != nil {
		t.Fatal(err)
	}
	if _, err := rolecontext.Confirm(h, "r-3", "Rosa", repo); err == nil || !strings.Contains(err.Error(), "earlier change") {
		t.Fatalf("the second confirm of the same ids was not refused: %v", err)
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
	f := &fakeHarness{t: t, turns: [][]map[string]any{{renumbered}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo
	if _, err := rolecontext.Answer(h, "r-3", "Please keep going", opts); err != nil {
		t.Fatal(err)
	}
	if got, err := rolecontext.Confirm(h, "r-3", "Rosa", repo); err != nil || got.ChangeID != "bakery-comments-2" {
		t.Fatalf("the renumbered request did not confirm: %+v %v", got, err)
	}
}

// A confirm that committed the spec to staging but stopped before saving its state leaves the request
// open; an answer is refused without leaving the last one unworked, and confirming again finishes under
// the request's own change id.
func TestAConfirmThatStoppedAfterCommittingToStagingCanBeRetried(t *testing.T) {
	repo := existingProject(t)
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, comments)}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo
	if _, err := rolecontext.Start(h, "r-2", "Customers should be able to comment on a post", opts); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	saved, err := h.DB.GetDoc(ctx, rolecontext.StateKind, "r-2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rolecontext.Confirm(h, "r-2", "Rosa", repo); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DB.PutDoc(ctx, rolecontext.StateKind, "r-2", saved.Data, db.Any); err != nil {
		t.Fatal(err)
	}

	f = &fakeHarness{t: t, turns: [][]map[string]any{{args(t, comments)}}}
	opts = f.opts("omp")
	opts.ProjectDir = repo
	if _, err := rolecontext.Answer(h, "r-2", "Please keep going", opts); err == nil || !strings.Contains(err.Error(), "confirm again") {
		t.Fatalf("an answer after the spec reached staging was not refused: %v", err)
	}
	got, err := rolecontext.Confirm(h, "r-2", "Rosa", repo)
	if err != nil || got.ChangeID != "bakery-comments" {
		t.Fatalf("the retried confirm did not finish: %+v %v", got, err)
	}
}
