package access_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

func TestUserProfileSaveReadIsolationValidationAndBounds(t *testing.T) {
	t.Parallel()
	s := access.Store{Dir: filepath.Join(t.TempDir(), "access")}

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
	invLink, err := s.Invite(access.User{Email: "op@example.com", Operator: true}, "bakery", "alice@example.com", access.Editor, access.InviteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, alice, err := s.Redeem(invLink, "", ""); err != nil {
		t.Fatal(err)
	} else if !alice.NeedsOnboarding {
		t.Fatal("invited new user should require onboarding")
	}

	askSess, signedIn, err := s.AskAccess("bob@example.com", access.AskOptions{})
	if err != nil || signedIn {
		t.Fatalf("bob AskAccess = %v, signedIn=%v", err, signedIn)
	}
	asked, ok, err := s.Asked(askSess)
	if err != nil || !ok {
		t.Fatalf("Asked = %v ok=%v", err, ok)
	}
	if err := s.Approve(access.User{Email: "op@example.com", Operator: true}, "bob@example.com", asked.Code); err != nil {
		t.Fatal(err)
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

	badColors := make([]string, access.MaxFavoriteColors+1)
	for i := range badColors {
		badColors[i] = "#11223" + string(rune('0'+i))
	}
	_, err = s.SaveProfile("alice@example.com", access.UserProfile{
		DisplayName:   strings.Repeat("x", access.MaxShortFieldLen+1),
		Conciseness:   "verbose",
		Formality:     "slang",
		ThemeTone:     "neon",
		WritingSample: strings.Repeat("y", access.MaxSampleLen+1),
		FavoriteColors: []string{
			"not-hex",
		},
	}, false)
	var vErr *access.ProfileValidationError
	if !errors.As(err, &vErr) || !errors.Is(err, access.ErrBadInput) {
		t.Fatalf("invalid profile error = %T (%v), want *ProfileValidationError wrapping ErrBadInput", err, err)
	}
	for _, key := range []string{"displayName", "conciseness", "formality", "themeTone", "writingSample", "favoriteColors"} {
		if vErr.Fields[key] == "" {
			t.Errorf("missing validation error for %s in %v", key, vErr.Fields)
		}
	}

	if _, err := s.SaveProfile("alice@example.com", access.UserProfile{FavoriteColors: badColors}, false); !errors.As(err, &vErr) || vErr.Fields["favoriteColors"] == "" {
		t.Fatalf("expected favoriteColors count error, got %v", err)
	}

	sample := "Line 1 with \"quotes\" & <tags>\n## Heading\nKeep ```fences``` safe."
	savedAlice, err := s.SaveProfile("ALICE@example.com", access.UserProfile{
		DisplayName:        "  Alice Chen  ",
		Role:               "Founder",
		WritingTone:        "Crisp and direct",
		Conciseness:        "BRIEF",
		Formality:          "Neutral",
		WritingSample:      sample,
		DecisionHeuristics: "Simplicity over options",
		FavoriteColors:     []string{" #abc ", "#2563eb", "#ABC"},
		VisualMood:         "Editorial",
		ThemeTone:          "LIGHT",
		ObserverMayAnswer:  "UI copy and layout",
		ObserverMustWait:   "Billing changes",
	}, true)
	if err != nil {
		t.Fatalf("SaveProfile alice: %v", err)
	}
	if savedAlice.DisplayName != "Alice Chen" || savedAlice.Conciseness != "brief" || savedAlice.ThemeTone != "light" {
		t.Fatalf("unexpected normalized alice profile: %+v", savedAlice)
	}
	if len(savedAlice.FavoriteColors) != 2 || savedAlice.FavoriteColors[0] != "#ABC" || savedAlice.FavoriteColors[1] != "#2563EB" {
		t.Fatalf("unexpected colors: %v", savedAlice.FavoriteColors)
	}

	info, err := os.Stat(s.ProfilePath("alice@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("profile file mode = %o, want 0600", mode)
	}

	if _, err := s.SaveProfile("bob@example.com", access.UserProfile{DisplayName: "Bob", VisualMood: "Playful"}, false); err != nil {
		t.Fatalf("SaveProfile bob: %v", err)
	}
	gotAlice, ok, err := s.ReadProfile("alice@example.com")
	if err != nil || !ok || gotAlice.DisplayName != "Alice Chen" {
		t.Fatalf("ReadProfile alice = %+v ok=%v err=%v", gotAlice, ok, err)
	}
	gotBob, ok, err := s.ReadProfile("bob@example.com")
	if err != nil || !ok || gotBob.DisplayName != "Bob" || len(gotBob.FavoriteColors) != 0 {
		t.Fatalf("ReadProfile bob = %+v ok=%v err=%v", gotBob, ok, err)
	}

	summary := gotAlice.PromptSummary()
	rawSummary, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("PromptSummary JSON marshal: %v", err)
	}
	if !strings.Contains(string(rawSummary), "Editorial") || !strings.Contains(string(rawSummary), "#2563EB") {
		t.Fatalf("unexpected PromptSummary JSON: %s", rawSummary)
	}

	oversized := access.UserProfile{WritingSample: strings.Repeat("z", access.MaxSampleLen+200)}
	clampedWriting := oversized.PromptSummary()["writing_style"].(map[string]any)["sample"].(string)
	if len(clampedWriting) != access.MaxSampleLen {
		t.Fatalf("PromptSummary sample len = %d, want %d", len(clampedWriting), access.MaxSampleLen)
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
