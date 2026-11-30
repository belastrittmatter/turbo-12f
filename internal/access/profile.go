package access

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

const (
	MaxShortFieldLen = 120
	MaxLongFieldLen  = 600
	// MaxLearned bounds what the Observer remembers about a person from their own answers.
	MaxLearned    = 30
	MaxLearnedLen = 240
)

var (
	allowedRisk     = []string{"careful", "balanced", "bold"}
	allowedAskStyle = []string{"recommend", "options", "rarely"}
)

// UserProfile is what the Observer knows about a person so it can answer routine questions the way they would: a few
// answers they gave themselves, and what it learned from their past answers that they confirmed.
type UserProfile struct {
	DisplayName       string `json:"displayName,omitempty"`
	Role              string `json:"role,omitempty"`
	TradeoffPriority  string `json:"tradeoffPriority,omitempty"`
	RiskTolerance     string `json:"riskTolerance,omitempty"`
	AskStyle          string `json:"askStyle,omitempty"`
	AlwaysAccept      string `json:"alwaysAccept,omitempty"`
	NonNegotiables    string `json:"nonNegotiables,omitempty"`
	ObserverMayAnswer string `json:"observerMayAnswer,omitempty"`
	ObserverMustWait  string `json:"observerMustWait,omitempty"`
	GeneralContext    string `json:"generalContext,omitempty"`
	// Learned and Dismissed are kept by the learning flow, never by the profile form.
	Learned   []LearnedItem `json:"learned,omitempty"`
	Dismissed []string      `json:"dismissed,omitempty"`
	UpdatedAt string        `json:"updatedAt,omitempty"`
}

// LearnedItem is one thing the Observer learned from a person's answers, in the words the person confirmed.
type LearnedItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	At   string `json:"at"`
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
		{"tradeoffPriority", &p.TradeoffPriority, MaxShortFieldLen},
		{"riskTolerance", &p.RiskTolerance, MaxShortFieldLen},
		{"askStyle", &p.AskStyle, MaxShortFieldLen},
		{"alwaysAccept", &p.AlwaysAccept, MaxLongFieldLen},
		{"nonNegotiables", &p.NonNegotiables, MaxLongFieldLen},
		{"observerMayAnswer", &p.ObserverMayAnswer, MaxLongFieldLen},
		{"observerMustWait", &p.ObserverMustWait, MaxLongFieldLen},
		{"generalContext", &p.GeneralContext, MaxLongFieldLen},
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
		{"riskTolerance", &p.RiskTolerance, allowedRisk},
		{"askStyle", &p.AskStyle, allowedAskStyle},
	}
	for _, ec := range enumChecks {
		*ec.val = strings.ToLower(*ec.val)
		if *ec.val != "" && !slices.Contains(ec.allowed, *ec.val) {
			fields[ec.key] = "choose one of: " + strings.Join(ec.allowed, ", ")
		}
	}
	p.UpdatedAt = strings.TrimSpace(p.UpdatedAt)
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
	doc, err := s.DB.GetDoc(bg(), docProfile, email)
	if errors.Is(err, db.ErrNotFound) {
		return UserProfile{}, false, nil
	}
	if err != nil {
		return UserProfile{}, false, err
	}
	var p UserProfile
	if err := doc.Decode(&p); err != nil {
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
	// What was learned is kept by the learning flow alone: the form neither sets it nor drops it.
	clean.Learned, clean.Dismissed = nil, nil
	if prev, ok, err := s.ReadProfile(email); err == nil && ok {
		clean.Learned, clean.Dismissed = prev.Learned, prev.Dismissed
	}
	clean.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	if err := s.writeProfile(email, clean); err != nil {
		return UserProfile{}, err
	}
	if completeOnboarding {
		if err := s.MarkOnboardingDone(email); err != nil {
			return UserProfile{}, err
		}
	}
	return clean, nil
}

func (s Store) writeProfile(email string, p UserProfile) error {
	_, err := s.DB.PutDoc(bg(), docProfile, email, p, db.Any)
	return err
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

var riskWords = map[string]string{
	"careful":  "careful: takes the safe option and asks before anything hard to undo",
	"balanced": "balanced: moves on routine things and asks about the ones that are costly to undo",
	"bold":     "bold: moves fast and fixes forward; asks only about what cannot be undone",
}

var askWords = map[string]string{
	"recommend": "wants one recommended answer to approve",
	"options":   "wants to see the options and choose",
	"rarely":    "wants to be asked only when it matters",
}

// PromptSummary is the profile in the shape the Observer reads: only what the person said or confirmed.
func (p UserProfile) PromptSummary() map[string]any {
	out := map[string]any{}
	group := func(key string, fill func(m map[string]any)) {
		m := map[string]any{}
		fill(m)
		if len(m) > 0 {
			out[key] = m
		}
	}
	group("identity", func(m map[string]any) {
		addBounded(m, "display_name", p.DisplayName, MaxShortFieldLen)
		addBounded(m, "role", p.Role, MaxShortFieldLen)
		addBounded(m, "general_context", p.GeneralContext, MaxLongFieldLen)
	})
	group("how_they_decide", func(m map[string]any) {
		addBounded(m, "tradeoff_priority", p.TradeoffPriority, MaxShortFieldLen)
		addBounded(m, "risk_tolerance", riskWords[p.RiskTolerance], MaxShortFieldLen)
		addBounded(m, "likes_to_be_asked", askWords[p.AskStyle], MaxShortFieldLen)
	})
	group("standards", func(m map[string]any) {
		addBounded(m, "always_accepts", p.AlwaysAccept, MaxLongFieldLen)
		addBounded(m, "never_accepts", p.NonNegotiables, MaxLongFieldLen)
	})
	group("observer_boundaries", func(m map[string]any) {
		addBounded(m, "may_answer", p.ObserverMayAnswer, MaxLongFieldLen)
		addBounded(m, "must_wait", p.ObserverMustWait, MaxLongFieldLen)
	})
	var learned []string
	for _, it := range p.Learned {
		if t := clampRunes(it.Text, MaxLearnedLen); t != "" {
			learned = append(learned, t)
		}
	}
	if len(learned) > 0 {
		out["learned_from_their_answers"] = learned
	}
	return out
}
