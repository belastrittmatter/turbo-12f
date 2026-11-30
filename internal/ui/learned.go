package ui

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// learnedScan is how many of the newest conversations the Observer reads to learn from a person's answers.
const learnedScan = 60

type learnedPage struct {
	// Confirmed is what the person confirmed; the Observer uses exactly this.
	Confirmed []access.LearnedItem `json:"confirmed"`
	// Suggestions is what the Observer thinks it learned and waits for the person to confirm, edit or dismiss.
	Suggestions []access.Suggestion `json:"suggestions"`
	// Answers is how many answers the suggestions come from.
	Answers int `json:"answers"`
}

// answersOf lists the choices the person made, newest conversation first, among options the factory offered.
func (s *Server) answersOf(email string) ([]access.Answer, error) {
	ids, err := s.Home.Requests()
	if err != nil {
		return nil, err
	}
	slices.Reverse(ids)
	ids = ids[:min(len(ids), learnedScan)]
	_ = s.Home.PrimeEvents(ids, nil)

	var out []access.Answer
	take := func(id string, entries []questionEntry, by func(questionEntry) bool) {
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			if e.Status != "answered" || !by(e) {
				continue
			}
			a := access.Answer{Request: id, Question: e.Text}
			for _, o := range e.Options {
				a.Recommended = a.Recommended || o.Recommended
				if o.Chosen {
					a.Chosen, a.Followed = o.Label, o.Recommended
				}
			}
			if a.Chosen != "" {
				out = append(out, a)
			}
		}
	}
	for _, id := range ids {
		events, err := s.Home.Events(id)
		if err != nil {
			return nil, err
		}
		take(id, laneQuestionEntries(events), func(e questionEntry) bool { return strings.EqualFold(e.By, email) })
		if opener, err := access.Opener(s.Home, id); err == nil && strings.EqualFold(strings.TrimPrefix(opener, "person:"), email) {
			if c, err := rolecontext.View(s.Home, id); err == nil {
				take(id, contextQuestionEntries(c.Messages), func(questionEntry) bool { return true })
			}
		}
	}
	return out, nil
}

func (s *Server) accountLearned(w http.ResponseWriter, _ *http.Request, v viewer) {
	prof, _, err := s.Access.ReadProfile(v.User.Email)
	if err != nil {
		s.fail(w, err)
		return
	}
	answers, err := s.answersOf(v.User.Email)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, learnedPage{
		Confirmed:   nonNil(prof.Learned),
		Suggestions: nonNil(access.Suggest(answers, prof)),
		Answers:     len(answers),
	})
}

func (s *Server) saveAccountLearned(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxProfileBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read the form")
		return
	}
	id := r.PostFormValue("id")
	var err error
	switch r.PostFormValue("action") {
	case "confirm":
		_, err = s.Access.ConfirmLearned(v.User.Email, id, r.PostFormValue("text"))
	case "dismiss":
		_, err = s.Access.DismissLearned(v.User.Email, id)
	default:
		deny(w, http.StatusBadRequest, "choose confirm or dismiss")
		return
	}
	if err != nil {
		if errors.Is(err, access.ErrBadInput) || errors.Is(err, access.ErrBadEmail) {
			deny(w, http.StatusBadRequest, err.Error())
			return
		}
		s.fail(w, err)
		return
	}
	okJSON(w)
}
