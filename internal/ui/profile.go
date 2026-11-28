package ui

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/huyle-gradion/turbo-12f/internal/access"
)

const maxProfileBodyBytes = 64 << 10

func (s *Server) readProfile(scope, email string) (access.UserProfile, bool, error) {
	prof, exists, err := s.Access.ReadProfile(email)
	if err != nil {
		if s.Log != nil {
			fmt.Fprintf(s.Log, "t12 ui: %s for %s: %v\n", scope, email, err)
		}
		return access.UserProfile{}, false, err
	}
	return prof, exists && prof.HasContent(), nil
}

type profileLimits struct {
	Short  int `json:"short"`
	Long   int `json:"long"`
	Sample int `json:"sample"`
	Colors int `json:"colors"`
}

type profileResponse struct {
	Email           string             `json:"email"`
	NeedsOnboarding bool               `json:"needsOnboarding"`
	ProfileReady    bool               `json:"profileReady"`
	Profile         access.UserProfile `json:"profile"`
	Warning         string             `json:"warning,omitempty"`
	Limits          profileLimits      `json:"limits"`
}

func (s *Server) accountProfile(w http.ResponseWriter, _ *http.Request, v viewer) {
	prof, ready, err := s.readProfile("profile", v.User.Email)
	warning := ""
	if err != nil {
		warning = "Your saved Observer profile could not be read; saving here replaces it."
	}
	out := profileResponse{
		Email:           v.User.Email,
		NeedsOnboarding: v.User.NeedsOnboarding,
		ProfileReady:    ready,
		Profile:         prof,
		Warning:         warning,
		Limits: profileLimits{
			Short:  access.MaxShortFieldLen,
			Long:   access.MaxLongFieldLen,
			Sample: access.MaxSampleLen,
			Colors: access.MaxFavoriteColors,
		},
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) saveAccountProfile(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxProfileBodyBytes)
	prof, err := decodeProfileRequest(r)
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.Access.SaveProfile(v.User.Email, prof, true)
	if err != nil {
		var vErr *access.ProfileValidationError
		if errors.As(err, &vErr) {
			writeJSON(w, http.StatusBadRequest, fields{"error": err.Error(), "fields": vErr.Fields})
			return
		}
		if errors.Is(err, access.ErrBadInput) || errors.Is(err, access.ErrBadEmail) {
			deny(w, http.StatusBadRequest, err.Error())
			return
		}
		s.fail(w, err)
		return
	}
	okJSON(w, fields{
		"notice":          "Profile saved.",
		"profile":         saved,
		"profileReady":    saved.HasContent(),
		"needsOnboarding": false,
	})
}

func (s *Server) skipOnboarding(w http.ResponseWriter, _ *http.Request, v viewer) {
	if err := s.Access.MarkOnboardingDone(v.User.Email); err != nil {
		if errors.Is(err, access.ErrNoAccount) {
			deny(w, http.StatusNotFound, err.Error())
			return
		}
		s.fail(w, err)
		return
	}
	okJSON(w, fields{"needsOnboarding": false})
}

func decodeProfileRequest(r *http.Request) (access.UserProfile, error) {
	if err := r.ParseForm(); err != nil {
		return access.UserProfile{}, errors.New("could not read profile form")
	}
	return access.UserProfile{
		DisplayName:        r.PostFormValue("displayName"),
		Role:               r.PostFormValue("role"),
		TypicalAudience:    r.PostFormValue("typicalAudience"),
		GeneralContext:     r.PostFormValue("generalContext"),
		WritingTone:        r.PostFormValue("writingTone"),
		Conciseness:        r.PostFormValue("conciseness"),
		Formality:          r.PostFormValue("formality"),
		FormattingNotes:    r.PostFormValue("formattingNotes"),
		WritingSample:      r.PostFormValue("writingSample"),
		TradeoffPriority:   r.PostFormValue("tradeoffPriority"),
		DecisionHeuristics: r.PostFormValue("decisionHeuristics"),
		NonNegotiables:     r.PostFormValue("nonNegotiables"),
		FavoriteColors:     r.PostForm["favoriteColors"],
		VisualMood:         r.PostFormValue("visualMood"),
		ThemeTone:          r.PostFormValue("themeTone"),
		ObserverMayAnswer:  r.PostFormValue("observerMayAnswer"),
		ObserverMustWait:   r.PostFormValue("observerMustWait"),
	}, nil
}
