package ui

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/trysite"
)

// The free test site on the internet ("Try it online for 2 hours", internal/trysite) is the cloud factory's
// counterpart of a local preview: the project's latest staging build, published on the factory's own hosting account,
// for a few hours. The server only checks the limits and dispatches the worker; the worker builds and uploads.

// trySiteView is one project's test site as a page shows it: one state, the link only while it is live.
type trySiteView struct {
	trysite.Status
	// Busy says a publish job is running: the state line reads "publishing".
	Busy bool `json:"busy"`
	// CanPublish says the viewer may start one: an Editor of the project, or whoever may build the conversation.
	CanPublish bool `json:"canPublish"`
	// TTLMinutes is how long a site lives, for the control's label.
	TTLMinutes int `json:"ttlMinutes"`
}

// trySiteOfProject reads a project's test site. It is nil where there is none to offer: a server that runs the
// factory locally publishes nothing, and one that cannot read the record shows nothing rather than a wrong state.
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
		// The worker failed before it recorded anything (no runner, the repository could not be fetched).
		view.State, view.URL, view.Reason = trysite.Failed, "", j.failed
	}
	return view
}

// trySiteOf is the test site of a bound conversation's project.
func (s *Server) trySiteOf(a reqAccess, bound bool) *trySiteView {
	if !bound {
		return nil
	}
	return s.trySiteOfProject(a.Project, a.Editor || a.Run)
}

// tryPublish starts the project's free test site. A limit is answered here at once, from the database, and recorded
// so the page shows it; otherwise the worker is dispatched, which checks the limits again under a lock.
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
