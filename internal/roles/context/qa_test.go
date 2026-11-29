package rolecontext

import "testing"

func TestHistoryOfReadsBatchAnswersAgainstTheQuestionsAsked(t *testing.T) {
	asked := []Question{
		{ID: "q1-1", MustHave: "goal", Text: "What is it for?"},
		{ID: "q1-2", MustHave: "users", Text: "Who uses it?"},
	}
	h := historyOf([]message{
		{From: "person", Text: "a bakery blog", Turn: 1},
		{From: "factory", Text: "Thanks.", Turn: 1, Questions: asked},
		{From: "person", Turn: 2, Text: "1. What is it for?\nAnswer: Sell cakes\nand pies\n\n2. Who uses it?\nAnswer: Neighbours"},
	})
	if len(h[0].Answers) != 0 {
		t.Fatalf("the brief answers nothing: %+v", h[0].Answers)
	}
	got := h[2].Answers
	if len(got) != 2 || got[0].ID != "q1-1" || got[0].Answer != "Sell cakes\nand pies" || got[1].ID != "q1-2" || got[1].Answer != "Neighbours" {
		t.Fatalf("answers = %+v", got)
	}
}

func TestHistoryOfReadsLegacyWallAndPlainSingleAnswer(t *testing.T) {
	h := historyOf([]message{
		{From: "factory", Turn: 1, Text: "Hello.\n\nTo start, I still need:\n1. Who uses it? My suggestion: Neighbours\n\nSay yes."},
		{From: "person", Turn: 2, Text: "Only me"},
		{From: "factory", Turn: 2, Text: "To start, I still need:\n1. A\n2. B"},
		{From: "person", Turn: 3, Text: "yes"},
	})
	if q := h[0].Questions; len(q) != 1 || q[0].Text != "Who uses it?" || q[0].Recommended != "Neighbours" || q[0].ID != "q1-1" {
		t.Fatalf("legacy questions = %+v", q)
	}
	if a := h[1].Answers; len(a) != 1 || a[0].ID != "q1-1" || a[0].Answer != "Only me" {
		t.Fatalf("single answer = %+v", a)
	}
	if len(h[3].Answers) != 0 {
		t.Fatalf("a bare yes to two questions is not a batch answer: %+v", h[3].Answers)
	}
}
