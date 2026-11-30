package access

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var learnedIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Answer is one question a person answered by choosing among options the factory offered.
type Answer struct {
	Request  string
	Question string
	Chosen   string
	// Recommended says the factory recommended an option; Followed says the person chose it.
	Recommended bool
	Followed    bool
}

// Suggestion is something the Observer thinks it learned from a person's answers. The person confirms, edits or
// dismisses it; nothing reaches the Observer before that.
type Suggestion struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Request string `json:"request,omitempty"`
}

const (
	// minPattern is how many answers a habit needs before it is worth suggesting.
	minPattern = 5
	// maxExamples bounds the single answers offered as examples of a choice.
	maxExamples = 5
	// maxDismissed bounds the suggestions remembered as turned down.
	maxDismissed = 200
)

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// Suggest turns answers, newest first, into suggestions: the person's habit with recommendations when it is clear, and
// their latest single choices as examples. Suggestions the person already confirmed or dismissed are left out.
func Suggest(answers []Answer, have UserProfile) []Suggestion {
	known := map[string]bool{}
	for _, it := range have.Learned {
		known[it.ID] = true
	}
	for _, id := range have.Dismissed {
		known[id] = true
	}
	var out []Suggestion
	add := func(s Suggestion) {
		if !known[s.ID] {
			out = append(out, s)
		}
	}

	rec, followed := 0, 0
	for _, a := range answers {
		if a.Recommended {
			rec++
			if a.Followed {
				followed++
			}
		}
	}
	if rec >= minPattern {
		switch share := float64(followed) / float64(rec); {
		case share >= 0.7:
			add(Suggestion{ID: "follows-recommendation", Text: fmt.Sprintf("You usually go with the recommended option (%d of %d times).", followed, rec)})
		case share <= 0.3:
			add(Suggestion{ID: "overrides-recommendation", Text: fmt.Sprintf("You often choose something other than the recommended option (%d of %d times).", rec-followed, rec)})
		}
	}

	examples := 0
	for _, a := range answers {
		if examples == maxExamples {
			break
		}
		if strings.TrimSpace(a.Question) == "" || strings.TrimSpace(a.Chosen) == "" {
			continue
		}
		sum := sha256.Sum256([]byte(a.Request + "\x00" + a.Question))
		s := Suggestion{
			ID:      "ex-" + hex.EncodeToString(sum[:6]),
			Text:    fmt.Sprintf("When asked “%s”, you chose “%s”.", shorten(a.Question, 110), shorten(a.Chosen, 80)),
			Request: a.Request,
		}
		if known[s.ID] {
			continue
		}
		out = append(out, s)
		examples++
	}
	return out
}

func cleanLearnedText(text string) (string, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return "", fmt.Errorf("write what the Observer should remember: %w", ErrBadInput)
	case utf8.RuneCountInString(text) > MaxLearnedLen:
		return "", fmt.Errorf("keep it under %d characters: %w", MaxLearnedLen, ErrBadInput)
	}
	return text, nil
}

func (s Store) editProfile(email string, edit func(p *UserProfile) error) (UserProfile, error) {
	email = Normalize(email)
	if !validEmail(email) {
		return UserProfile{}, fmt.Errorf("%q is %w", email, ErrBadEmail)
	}
	p, _, err := s.ReadProfile(email)
	if err != nil {
		return UserProfile{}, err
	}
	if err := edit(&p); err != nil {
		return UserProfile{}, err
	}
	p.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := s.writeProfile(email, p); err != nil {
		return UserProfile{}, err
	}
	return p, nil
}

func checkLearnedID(id string) error {
	if !learnedIDRe.MatchString(id) {
		return fmt.Errorf("that suggestion has no valid id: %w", ErrBadInput)
	}
	return nil
}

// ConfirmLearned stores what the Observer learned, in the words the person confirmed. Confirming an id again edits it.
func (s Store) ConfirmLearned(email, id, text string) (UserProfile, error) {
	if err := checkLearnedID(id); err != nil {
		return UserProfile{}, err
	}
	text, err := cleanLearnedText(text)
	if err != nil {
		return UserProfile{}, err
	}
	return s.editProfile(email, func(p *UserProfile) error {
		at := s.now().UTC().Format(time.RFC3339)
		p.Dismissed = slices.DeleteFunc(p.Dismissed, func(d string) bool { return d == id })
		if i := slices.IndexFunc(p.Learned, func(it LearnedItem) bool { return it.ID == id }); i >= 0 {
			p.Learned[i].Text, p.Learned[i].At = text, at
			return nil
		}
		if len(p.Learned) >= MaxLearned {
			return fmt.Errorf("the Observer remembers at most %d things; forget one first: %w", MaxLearned, ErrBadInput)
		}
		p.Learned = append(p.Learned, LearnedItem{ID: id, Text: text, At: at})
		return nil
	})
}

// DismissLearned drops a suggestion for good, or forgets one the person confirmed before; either way it is not suggested again.
func (s Store) DismissLearned(email, id string) (UserProfile, error) {
	if err := checkLearnedID(id); err != nil {
		return UserProfile{}, err
	}
	return s.editProfile(email, func(p *UserProfile) error {
		p.Learned = slices.DeleteFunc(p.Learned, func(it LearnedItem) bool { return it.ID == id })
		if !slices.Contains(p.Dismissed, id) {
			p.Dismissed = append(p.Dismissed, id)
		}
		if over := len(p.Dismissed) - maxDismissed; over > 0 {
			p.Dismissed = p.Dismissed[over:]
		}
		return nil
	})
}
