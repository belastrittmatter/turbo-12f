package rolecontext_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

const openPointText = "Home page: how many posts does it list before older ones need a click?"

func withOpenPoint(recommended string) func(map[string]any) {
	q := map[string]any{"must_have": rolecontext.OpenPoint, "text": openPointText}
	if recommended != "" {
		q["recommended"] = recommended
	}
	return set("questions", []any{q})
}

func completeDraft(t *testing.T, edits ...func(map[string]any)) map[string]any {
	t.Helper()
	return args(t, turn1, append([]func(map[string]any){withMustHaves(t, turn2Musts), set("message", "Thank you. Here is the plan.")}, edits...)...)
}

func openPointConversation(t *testing.T, h record.Home, later ...[]map[string]any) *fakeHarness {
	t.Helper()
	f := &fakeHarness{t: t, turns: append([][]map[string]any{{args(t, turn1)}, {completeDraft(t, withOpenPoint("10 posts, newest first"))}}, later...)}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	res, err := rolecontext.Answer(h, "r-1", answerText, f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Ready || strings.Contains(res.Message, "The plan is ready") {
		t.Fatalf("a draft with an open point was offered for confirmation: %+v", res)
	}
	if !strings.Contains(res.Message, openPointText) || !strings.Contains(res.Message, "My suggestion: 10 posts, newest first") {
		t.Fatalf("the person was not asked the open point with its suggestion:\n%s", res.Message)
	}
	if len(f.gate) != 0 {
		t.Fatalf("the spec gate ran while a point was open with the person: %v", f.gate)
	}
	g, err := rolecontext.Gate(h, "r-1")
	if err != nil || !g.Open || !strings.Contains(g.Reason, "still open with the person: "+openPointText) {
		t.Fatalf("gate %+v, %v", g, err)
	}
	if _, err := rolecontext.Confirm(h, "r-1", "Rosa", projectRepo(t, "staging")); err == nil || !strings.Contains(err.Error(), "still open with the person") {
		t.Fatalf("confirm while a point was open with the person: %v", err)
	}
	return f
}

func TestADetailLeftOpenAfterTheMustHavesIsAskedAndHoldsThePlanUntilAnswered(t *testing.T) {
	h := newHome(t)
	f := openPointConversation(t, h, []map[string]any{completeDraft(t)})
	res, err := rolecontext.Answer(h, "r-1", "Yes, 10 posts.", f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ready || len(f.gate) != 0 {
		t.Fatalf("the answered plan is not ready or ran unexpected gate sessions: %+v, gate sessions %v", res, f.gate)
	}
	if !strings.Contains(f.specs[2].Prompt, "open_point: "+openPointText) {
		t.Fatalf("the next turn does not show the open point it answers:\n%s", f.specs[2].Prompt)
	}
}

func TestDecideForMeTakesTheSuggestionsForTheOpenPointsAndRefusesANewOne(t *testing.T) {
	h := newHome(t)
	f := openPointConversation(t, h, []map[string]any{completeDraft(t, withOpenPoint("a new point")), completeDraft(t)})
	res, err := rolecontext.Answer(h, "r-1", "Decide for me.", f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Ready || len(res.Questions) != 0 {
		t.Fatalf("after Decide for me the plan still waits on the person: %+v", res)
	}
	if calls := f.messages[2]; len(calls) != 2 || calls[1] != "accepted" {
		t.Fatalf("a new open point on the hand-back turn was not refused first: %q", calls)
	}
}

func TestAnOpenPointDoesNotHideTheQuestionsForMissingMustHaves(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, withOpenPoint("10 posts"))}}}
	res, err := rolecontext.Start(h, "r-1", request, f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	asked := map[string]bool{}
	for _, q := range res.Questions {
		asked[q.MustHave] = true
	}
	for _, k := range append(res.Missing, rolecontext.OpenPoint) {
		if !asked[k] {
			t.Errorf("not asked: %s (questions %+v)", k, res.Questions)
		}
	}
}

func TestAnOpenPointWithoutASuggestionIsRefused(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}, {completeDraft(t, withOpenPoint("")), completeDraft(t, withOpenPoint("10 posts"))}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	if _, err := rolecontext.Answer(h, "r-1", answerText, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	if got := f.messages[1][0]; !strings.Contains(got, "has no recommended answer") {
		t.Fatalf("refusal = %q", got)
	}
}
