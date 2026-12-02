package ui

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/trysite"
)

type trySiteView struct {
	trysite.Status
	Busy       bool `json:"busy"`
	CanPublish bool `json:"canPublish"`
	TTLMinutes int  `json:"ttlMinutes"`
}

func (s *Server) trySiteOfProject(project string, canPublish bool) *trySiteView {
	if s.Cloud == nil || project == "" {
		return nil
	}
	limits, err := trysite.LimitsFromEnv(os.Getenv)
	if err != nil {
		return nil
	}
	st, err := trysite.Open(s.Home.DB).StatusOf(context.Background(), project)
	if err != nil {
		return nil
	}
	view := &trySiteView{Status: st, CanPublish: canPublish, TTLMinutes: int(limits.TTL / time.Minute)}
	if j := s.cloudJob(trysite.Slot(project)); j.running {
		view.Busy = true
		view.State, view.URL, view.Reason = trysite.Building, "", ""
	} else if j.failed != "" && j.startedAt > st.At.Unix() {
		view.State, view.URL, view.Reason = trysite.Failed, "", j.failed
	}
	return view
}

func (s *Server) trySiteOf(a reqAccess, bound bool) *trySiteView {
	if !bound {
		return nil
	}
	return s.trySiteOfProject(a.Project, a.Editor || a.Run)
}

func (s *Server) tryPublish(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if s.Cloud == nil {
		deny(w, http.StatusConflict, "free test sites are published by the cloud factory")
		return
	}
	if !a.Editor && !a.Run {
		deny(w, http.StatusForbidden, "only an Editor of the project, or the person who accepts this conversation, publishes its test site")
		return
	}
	if ok, err := s.bound(a.ID); err != nil || !ok {
		deny(w, http.StatusConflict, "the conversation has no project yet")
		return
	}
	b, ok := s.cloudBound(a.ID)
	if !ok {
		deny(w, http.StatusConflict, "the conversation has no project yet")
		return
	}
	limits, err := trysite.LimitsFromEnv(os.Getenv)
	if err != nil {
		s.fail(w, err)
		return
	}
	store := trysite.Open(s.Home.DB)
	refusal, err := store.Check(context.Background(), a.Project, limits)
	if err != nil {
		s.fail(w, err)
		return
	}
	if refusal != nil {
		if err := store.RecordRefusal(context.Background(), a.Project, a.ID, v.User.Email, refusal.Reason); err != nil {
			s.fail(w, err)
			return
		}
		deny(w, http.StatusConflict, refusal.Reason)
		return
	}
	done(w, s.Cloud.Dispatch(s.Home, trysite.Slot(a.Project), a.ID, "try-publish", a.Project, b.GitHub, v.User.Email, nil))
}
