package ui

import (
	"errors"
	"net/http"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

// metricsStore is the store the metrics pages read: the server's own, else the one the process recorded
// through. A process with neither has no metrics database, which the page says instead of showing zeros.
func (s *Server) metricsStore(w http.ResponseWriter) (*metrics.Store, bool) {
	st := s.Metrics
	if st == nil {
		st = metrics.DefaultStore()
	}
	if st == nil {
		deny(w, http.StatusServiceUnavailable, "the metrics database is not connected")
		return nil, false
	}
	return st, true
}

// timelinePage is GET /api/c/{id}/timeline: the conversation's agent spans (a working agent as a span with no end) and waits for the Gantt chart.
func (s *Server) timelinePage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	st, ok := s.metricsStore(w)
	if !ok {
		return
	}
	now := time.Now()
	page, err := st.Timeline(r.Context(), a.ID, now)
	if err != nil {
		s.fail(w, err)
		return
	}
	// A span is recorded when its session ends; while a build runs, the log's step-started events tell which agents are
	// working now. A step that started in a build that died never ends, so without a running build there is none.
	if s.buildBusy(a.ID) {
		events, err := s.Home.Events(a.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		page = rollup.WithRunningSpans(page, events, now)
	}
	if page.Project == "" {
		page.Project = a.Project
	}
	writeJSON(w, http.StatusOK, page)
}

// projectMetricsPage is GET /api/p/{project}/metrics?range=7d|30d|90d.
func (s *Server) projectMetricsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	name, _, _, ok := s.projectWithState(w, r, v)
	if !ok {
		return
	}
	days, label, err := metrics.ParseRange(r.URL.Query().Get("range"))
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	st, ok := s.metricsStore(w)
	if !ok {
		return
	}
	page, err := st.ProjectMetrics(r.Context(), name, days, label, time.Now())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// sloppinessPage is GET /api/metrics/sloppiness?scope=ui|code|questions&project=&range=. Without a project it
// covers the whole factory and is for operators; with one it needs access to that project.
func (s *Server) sloppinessPage(w http.ResponseWriter, r *http.Request, v viewer) {
	q := r.URL.Query()
	project := q.Get("project")
	if project == "" {
		if !v.User.Operator {
			deny(w, http.StatusForbidden, "the factory-wide sloppiness trends are for operators; ask for one project's")
			return
		}
	} else {
		st, err := s.Access.Read()
		if err != nil {
			s.fail(w, err)
			return
		}
		if _, granted := st.Level(v.User, project); !granted && !v.User.Operator {
			notFound(w)
			return
		}
		if st.RoleIn(v.User, project) == access.TeamClient {
			deny(w, http.StatusForbidden, teamOnlyMessage)
			return
		}
	}
	days, label, err := metrics.ParseRange(q.Get("range"))
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	store, ok := s.metricsStore(w)
	if !ok {
		return
	}
	page, err := store.Sloppiness(r.Context(), q.Get("scope"), project, days, label, time.Now())
	if errors.Is(err, metrics.ErrBadScope) {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
