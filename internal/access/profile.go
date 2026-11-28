package access

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	MaxShortFieldLen  = 120
	MaxLongFieldLen   = 600
	MaxSampleLen      = 1200
	MaxFavoriteColors = 8
)

var (
	hexColorRe         = regexp.MustCompile(`^#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$`)
	allowedConciseness = []string{"brief", "balanced", "thorough"}
	allowedFormality   = []string{"casual", "neutral", "formal"}
	allowedThemeTone   = []string{"light", "dark", "system"}
)

type UserProfile struct {
	DisplayName        string   `json:"displayName,omitempty"`
	Role               string   `json:"role,omitempty"`
	TypicalAudience    string   `json:"typicalAudience,omitempty"`
	GeneralContext     string   `json:"generalContext,omitempty"`
	WritingTone        string   `json:"writingTone,omitempty"`
	Conciseness        string   `json:"conciseness,omitempty"`
	Formality          string   `json:"formality,omitempty"`
	FormattingNotes    string   `json:"formattingNotes,omitempty"`
	WritingSample      string   `json:"writingSample,omitempty"`
	TradeoffPriority   string   `json:"tradeoffPriority,omitempty"`
	DecisionHeuristics string   `json:"decisionHeuristics,omitempty"`
	NonNegotiables     string   `json:"nonNegotiables,omitempty"`
	FavoriteColors     []string `json:"favoriteColors,omitempty"`
	VisualMood         string   `json:"visualMood,omitempty"`
	ThemeTone          string   `json:"themeTone,omitempty"`
	ObserverMayAnswer  string   `json:"observerMayAnswer,omitempty"`
	ObserverMustWait   string   `json:"observerMustWait,omitempty"`
	UpdatedAt          string   `json:"updatedAt,omitempty"`
}

type ProfileValidationError struct {
	Fields map[string]string
}

func (e *ProfileValidationError) Error() string {
	if len(e.Fields) == 0 {
		return "invalid profile"
	}
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+e.Fields[k])
	}
	return strings.Join(parts, "; ")
}

func (e *ProfileValidationError) Unwrap() error { return ErrBadInput }

func ProfilePath(accessDir, email string) string {
	return filepath.Join(accessDir, "profiles", hash(Normalize(email))+".json")
}

func (s Store) ProfilePath(email string) string {
	return ProfilePath(s.Dir, email)
}

func cleanColors(raw []string, clamp bool) ([]string, string) {
	var clean []string
	for _, item := range raw {
		c := strings.TrimSpace(item)
		if c == "" {
			continue
		}
		if !hexColorRe.MatchString(c) {
			if clamp {
				continue
			}
			return nil, "enter hex colors like #3B82F6 or #0F0"
		}
		norm := strings.ToUpper(c)
		if !slices.Contains(clean, norm) {
			clean = append(clean, norm)
			if clamp && len(clean) == MaxFavoriteColors {
				break
			}
		}
	}
	if !clamp && len(clean) > MaxFavoriteColors {
		return nil, fmt.Sprintf("choose at most %d colors", MaxFavoriteColors)
	}
	return clean, ""
}

func (p UserProfile) HasContent() bool {
	return len(p.PromptSummary()) > 0
}

func (p UserProfile) SanitizeAndValidate() (UserProfile, error) {
	fields := map[string]string{}
	textFields := []struct {
		key string
		val *string
		max int
	}{
		{"displayName", &p.DisplayName, MaxShortFieldLen},
		{"role", &p.Role, MaxShortFieldLen},
		{"typicalAudience", &p.TypicalAudience, MaxShortFieldLen},
		{"generalContext", &p.GeneralContext, MaxLongFieldLen},
		{"writingTone", &p.WritingTone, MaxShortFieldLen},
		{"conciseness", &p.Conciseness, MaxShortFieldLen},
		{"formality", &p.Formality, MaxShortFieldLen},
		{"formattingNotes", &p.FormattingNotes, MaxLongFieldLen},
		{"writingSample", &p.WritingSample, MaxSampleLen},
		{"tradeoffPriority", &p.TradeoffPriority, MaxShortFieldLen},
		{"decisionHeuristics", &p.DecisionHeuristics, MaxLongFieldLen},
		{"nonNegotiables", &p.NonNegotiables, MaxLongFieldLen},
		{"visualMood", &p.VisualMood, MaxShortFieldLen},
		{"themeTone", &p.ThemeTone, MaxShortFieldLen},
		{"observerMayAnswer", &p.ObserverMayAnswer, MaxLongFieldLen},
		{"observerMustWait", &p.ObserverMustWait, MaxLongFieldLen},
	}
	for _, tf := range textFields {
		trimmed := strings.TrimSpace(*tf.val)
		*tf.val = trimmed
		if utf8.RuneCountInString(trimmed) > tf.max {
			fields[tf.key] = fmt.Sprintf("keep under %d characters", tf.max)
		}
	}
	enumChecks := []struct {
		key     string
		val     *string
		allowed []string
	}{
		{"conciseness", &p.Conciseness, allowedConciseness},
		{"formality", &p.Formality, allowedFormality},
		{"themeTone", &p.ThemeTone, allowedThemeTone},
	}
	for _, ec := range enumChecks {
		*ec.val = strings.ToLower(*ec.val)
		if *ec.val != "" && !slices.Contains(ec.allowed, *ec.val) {
			fields[ec.key] = "choose one of: " + strings.Join(ec.allowed, ", ")
		}
	}
	p.UpdatedAt = strings.TrimSpace(p.UpdatedAt)

	if len(p.FavoriteColors) > 0 {
		colors, colorErr := cleanColors(p.FavoriteColors, false)
		if colorErr != "" {
			fields["favoriteColors"] = colorErr
		} else {
			p.FavoriteColors = colors
		}
	}
	if len(fields) > 0 {
		return UserProfile{}, &ProfileValidationError{Fields: fields}
	}
	return p, nil
}

func (s Store) ReadProfile(email string) (UserProfile, bool, error) {
	email = Normalize(email)
	if email == "" {
		return UserProfile{}, false, nil
	}
	var p UserProfile
	err := store.LoadJSON(s.ProfilePath(email), &p)
	if errors.Is(err, os.ErrNotExist) {
		return UserProfile{}, false, nil
	}
	if err != nil {
		return UserProfile{}, false, err
	}
	return p, true, nil
}

func (s Store) SaveProfile(email string, p UserProfile, completeOnboarding bool) (UserProfile, error) {
	email = Normalize(email)
	if !validEmail(email) {
		return UserProfile{}, fmt.Errorf("%q is %w", email, ErrBadEmail)
	}
	clean, err := p.SanitizeAndValidate()
	if err != nil {
		return UserProfile{}, err
	}
	clean.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	path := s.ProfilePath(email)
	if err := store.MkdirPrivate(filepath.Dir(path)); err != nil {
		return UserProfile{}, err
	}
	if err := store.SaveJSON(path, clean); err != nil {
		return UserProfile{}, err
	}
	if completeOnboarding {
		if err := s.MarkOnboardingDone(email); err != nil {
			return UserProfile{}, err
		}
	}
	return clean, nil
}

func clampRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}

func addBounded(m map[string]any, key, val string, max int) {
	if c := clampRunes(val, max); c != "" {
		m[key] = c
	}
}

func (p UserProfile) PromptSummary() map[string]any {
	out := map[string]any{}

	identity := map[string]any{}
	addBounded(identity, "display_name", p.DisplayName, MaxShortFieldLen)
	addBounded(identity, "role", p.Role, MaxShortFieldLen)
	addBounded(identity, "typical_audience", p.TypicalAudience, MaxShortFieldLen)
	addBounded(identity, "general_context", p.GeneralContext, MaxLongFieldLen)
	if len(identity) > 0 {
		out["identity"] = identity
	}

	writing := map[string]any{}
	addBounded(writing, "tone", p.WritingTone, MaxShortFieldLen)
	addBounded(writing, "conciseness", p.Conciseness, MaxShortFieldLen)
	addBounded(writing, "formality", p.Formality, MaxShortFieldLen)
	addBounded(writing, "formatting_notes", p.FormattingNotes, MaxLongFieldLen)
	addBounded(writing, "sample", p.WritingSample, MaxSampleLen)
	if len(writing) > 0 {
		out["writing_style"] = writing
	}

	thinking := map[string]any{}
	addBounded(thinking, "tradeoff_priority", p.TradeoffPriority, MaxShortFieldLen)
	addBounded(thinking, "heuristics", p.DecisionHeuristics, MaxLongFieldLen)
	addBounded(thinking, "non_negotiables", p.NonNegotiables, MaxLongFieldLen)
	if len(thinking) > 0 {
		out["thinking"] = thinking
	}

	visual := map[string]any{}
	if colors, _ := cleanColors(p.FavoriteColors, true); len(colors) > 0 {
		visual["favorite_colors"] = colors
	}
	addBounded(visual, "mood", p.VisualMood, MaxShortFieldLen)
	addBounded(visual, "theme_tone", p.ThemeTone, MaxShortFieldLen)
	if len(visual) > 0 {
		out["visual"] = visual
	}

	boundaries := map[string]any{}
	addBounded(boundaries, "may_answer", p.ObserverMayAnswer, MaxLongFieldLen)
	addBounded(boundaries, "must_wait", p.ObserverMustWait, MaxLongFieldLen)
	if len(boundaries) > 0 {
		out["observer_boundaries"] = boundaries
	}

	return out
}
