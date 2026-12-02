package access_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func TestUserProfileSaveReadIsolationValidationAndBounds(t *testing.T) {
	t.Parallel()
	s := access.Open(dbtest.New(t))

	boot, err := s.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	if _, u, err := s.Redeem(boot, "op@example.com", ""); err != nil {
		t.Fatal(err)
	} else if !u.NeedsOnboarding {
		t.Fatal("new bootstrap user should require onboarding")
	}

	if _, alice, err := s.Redeem(boot, "alice@example.com", ""); err == nil || alice.Email != "" {
		t.Fatal("reused bootstrap token unexpectedly succeeded")
	}
	invLink, err := s.Invite(access.User{Email: "op@example.com", Operator: true}, "bakery", "alice@example.com", access.TeamDeveloper, access.InviteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, alice, err := s.Redeem(invLink, "", ""); err != nil {
		t.Fatal(err)
	} else if !alice.NeedsOnboarding {
		t.Fatal("invited new user should require onboarding")
	}

	if res, err := s.SignUp("bob@example.com", access.SignUpOptions{Local: true}); err != nil || res.SessionID == "" {
		t.Fatalf("bob SignUp = %+v %v", res, err)
	}
	st, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, wantEmail := range []string{"op@example.com", "alice@example.com", "bob@example.com"} {
		found := false
		for _, u := range st.Users {
			if u.Email == wantEmail {
				found = true
				if !u.NeedsOnboarding {
					t.Errorf("user %s NeedsOnboarding = false, want true", wantEmail)
				}
			}
		}
		if !found {
			t.Fatalf("user %s missing from state", wantEmail)
		}
	}

	_, err = s.SaveProfile("alice@example.com", access.UserProfile{
		DisplayName:      strings.Repeat("x", access.MaxShortFieldLen+1),
		TradeoffPriority: strings.Repeat("t", access.MaxShortFieldLen+1),
		RiskTolerance:    "reckless",
		AskStyle:         "shout",
		NonNegotiables:   strings.Repeat("n", access.MaxLongFieldLen+1),
		GeneralContext:   strings.Repeat("g", access.MaxLongFieldLen+1),
	}, false)
	var vErr *access.ProfileValidationError
	if !errors.As(err, &vErr) || !errors.Is(err, access.ErrBadInput) {
		t.Fatalf("invalid profile error = %T (%v), want *ProfileValidationError wrapping ErrBadInput", err, err)
	}
	for _, key := range []string{"displayName", "tradeoffPriority", "riskTolerance", "askStyle", "nonNegotiables", "generalContext"} {
		if vErr.Fields[key] == "" {
			t.Errorf("missing validation error for %s in %v", key, vErr.Fields)
		}
	}

	savedAlice, err := s.SaveProfile("ALICE@example.com", access.UserProfile{
		DisplayName:       "  Alice Chen  ",
		Role:              "Founder",
		TradeoffPriority:  "Simple over feature-rich",
		RiskTolerance:     "CAREFUL",
		AskStyle:          "Recommend",
		AlwaysAccept:      "Copy tweaks",
		NonNegotiables:    "Losing data",
		ObserverMayAnswer: "UI copy and layout",
		ObserverMustWait:  "Billing changes",
		// The form cannot set what was learned; saving must not smuggle it in or drop it.
		Learned: []access.LearnedItem{{ID: "smuggled", Text: "not confirmed by the person"}},
	}, true)
	if err != nil {
		t.Fatalf("SaveProfile alice: %v", err)
	}
	if savedAlice.DisplayName != "Alice Chen" || savedAlice.RiskTolerance != "careful" || savedAlice.AskStyle != "recommend" {
		t.Fatalf("unexpected normalized alice profile: %+v", savedAlice)
	}

	if _, err := s.SaveProfile("bob@example.com", access.UserProfile{DisplayName: "Bob", TradeoffPriority: "Fast over polished"}, false); err != nil {
		t.Fatalf("SaveProfile bob: %v", err)
	}
	gotAlice, ok, err := s.ReadProfile("alice@example.com")
	if err != nil || !ok || gotAlice.DisplayName != "Alice Chen" || gotAlice.TradeoffPriority != "Simple over feature-rich" || gotAlice.ObserverMustWait != "Billing changes" {
		t.Fatalf("ReadProfile alice = %+v ok=%v err=%v", gotAlice, ok, err)
	}
	gotBob, ok, err := s.ReadProfile("bob@example.com")
	if err != nil || !ok || gotBob.DisplayName != "Bob" || gotBob.RiskTolerance != "" {
		t.Fatalf("ReadProfile bob = %+v ok=%v err=%v", gotBob, ok, err)
	}

	// What the person confirmed is kept across saves of the form; what is dismissed or forgotten is not suggested again.
	if _, err := s.ConfirmLearned("alice@example.com", "follows-recommendation", "I usually go with the recommendation."); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveProfile("alice@example.com", access.UserProfile{DisplayName: "Alice Chen", RiskTolerance: "bold"}, false); err != nil {
		t.Fatal(err)
	}
	gotAlice, _, _ = s.ReadProfile("alice@example.com")
	if len(gotAlice.Learned) != 1 || gotAlice.Learned[0].ID != "follows-recommendation" || gotAlice.RiskTolerance != "bold" || gotAlice.TradeoffPriority != "" {
		t.Fatalf("after a second save alice = %+v", gotAlice)
	}
	if _, err := s.DismissLearned("alice@example.com", "follows-recommendation"); err != nil {
		t.Fatal(err)
	}
	gotAlice, _, _ = s.ReadProfile("alice@example.com")
	if len(gotAlice.Learned) != 0 || len(gotAlice.Dismissed) != 1 {
		t.Fatalf("after forgetting alice = %+v", gotAlice)
	}

	// Learned items are bounded in number and length, and need a valid id and a text.
	for i := range access.MaxLearned {
		if _, err := s.ConfirmLearned("bob@example.com", "item-"+strings.Repeat("a", i%5)+string(rune('a'+i%26))+string(rune('a'+i/26)), "fact"); err != nil {
			t.Fatalf("confirm %d: %v", i, err)
		}
	}
	for name, call := range map[string]func() error{
		"over the cap": func() error { _, err := s.ConfirmLearned("bob@example.com", "one-more", "fact"); return err },
		"too long": func() error {
			_, err := s.ConfirmLearned("alice@example.com", "long", strings.Repeat("x", access.MaxLearnedLen+1))
			return err
		},
		"empty text":    func() error { _, err := s.ConfirmLearned("alice@example.com", "empty", "  "); return err },
		"bad id":        func() error { _, err := s.ConfirmLearned("alice@example.com", "Bad Id!", "fact"); return err },
		"bad id forget": func() error { _, err := s.DismissLearned("alice@example.com", ""); return err },
	} {
		if err := call(); !errors.Is(err, access.ErrBadInput) {
			t.Errorf("%s: err = %v, want ErrBadInput", name, err)
		}
	}
	// Editing an item that exists is not adding one, even at the cap.
	if _, err := s.ConfirmLearned("bob@example.com", "item-aa", "edited fact"); err != nil {
		t.Fatalf("editing at the cap: %v", err)
	}

	summary := gotAlice.PromptSummary()
	if _, ok := summary["learned_from_their_answers"]; ok {
		t.Fatalf("a forgotten item reached the Observer: %v", summary)
	}
	rawSummary, err := json.Marshal(savedAlice.PromptSummary())
	if err != nil {
		t.Fatalf("PromptSummary JSON marshal: %v", err)
	}
	for _, want := range []string{"Simple over feature-rich", "Losing data", "Billing changes", "careful"} {
		if !strings.Contains(string(rawSummary), want) {
			t.Errorf("PromptSummary lacks %q: %s", want, rawSummary)
		}
	}
	if strings.Contains(string(rawSummary), "smuggled") {
		t.Fatalf("an item the person never confirmed reached the Observer: %s", rawSummary)
	}

	oversized := access.UserProfile{GeneralContext: strings.Repeat("z", access.MaxLongFieldLen+200)}
	clamped := oversized.PromptSummary()["identity"].(map[string]any)["general_context"].(string)
	if len(clamped) != access.MaxLongFieldLen {
		t.Fatalf("PromptSummary general_context len = %d, want %d", len(clamped), access.MaxLongFieldLen)
	}

	if err := s.MarkOnboardingDone("bob@example.com"); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Read()
	for _, u := range st.Users {
		if (u.Email == "alice@example.com" || u.Email == "bob@example.com") && u.NeedsOnboarding {
			t.Errorf("%s still NeedsOnboarding = true", u.Email)
		}
	}
}
