package access

import (
	"strings"
	"testing"
)

func answers(n int, followed func(i int) bool) []Answer {
	out := make([]Answer, n)
	for i := range out {
		out[i] = Answer{Request: "r-1", Question: "Which palette " + string(rune('a'+i)) + "?", Chosen: "Warm", Recommended: true, Followed: followed(i)}
	}
	return out
}

func TestSuggestNamesAHabitOnlyWhenItIsClear(t *testing.T) {
	got := Suggest(answers(6, func(i int) bool { return i < 5 }), UserProfile{})
	if len(got) == 0 || got[0].ID != "follows-recommendation" || !strings.Contains(got[0].Text, "5 of 6") {
		t.Fatalf("a person who follows the recommendation 5 of 6 times: %+v", got)
	}
	got = Suggest(answers(6, func(i int) bool { return i == 0 }), UserProfile{})
	if got[0].ID != "overrides-recommendation" || !strings.Contains(got[0].Text, "5 of 6") {
		t.Fatalf("a person who mostly overrides: %+v", got)
	}
	for _, s := range Suggest(answers(4, func(int) bool { return true }), UserProfile{}) {
		if !strings.HasPrefix(s.ID, "ex-") {
			t.Fatalf("four answers are too few for a habit, got %+v", s)
		}
	}
}

func TestSuggestOffersAtMostFiveExamplesAndSkipsWhatThePersonDecided(t *testing.T) {
	all := answers(8, func(int) bool { return false })
	got := Suggest(all, UserProfile{})
	examples := 0
	for _, s := range got {
		if strings.HasPrefix(s.ID, "ex-") {
			examples++
		}
	}
	if examples != maxExamples {
		t.Fatalf("examples = %d, want %d", examples, maxExamples)
	}
	have := UserProfile{Learned: []LearnedItem{{ID: got[0].ID}}, Dismissed: []string{got[1].ID}}
	for _, s := range Suggest(all, have) {
		if s.ID == got[0].ID || s.ID == got[1].ID {
			t.Fatalf("%s was already decided but is suggested again", s.ID)
		}
	}
}

func TestPromptSummaryCarriesOnlyWhatThePersonSaidOrConfirmed(t *testing.T) {
	if (UserProfile{}).HasContent() {
		t.Fatal("an empty profile has no content")
	}
	p := UserProfile{RiskTolerance: "careful", AskStyle: "recommend", Learned: []LearnedItem{{ID: "x", Text: "I go with the recommendation."}}}
	sum := p.PromptSummary()
	decide, _ := sum["how_they_decide"].(map[string]any)
	if decide["risk_tolerance"] == nil || decide["likes_to_be_asked"] == nil {
		t.Fatalf("how_they_decide = %v", decide)
	}
	if got, _ := sum["learned_from_their_answers"].([]string); len(got) != 1 {
		t.Fatalf("learned = %v", sum["learned_from_their_answers"])
	}
	if _, bad := (UserProfile{AskStyle: "shout"}).SanitizeAndValidate(); bad == nil {
		t.Fatal("an unknown ask style must be refused")
	}
}
