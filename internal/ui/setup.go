package ui

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
)

func (s *Server) setupManager() *setup.Manager {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.Setup == nil {
		m := &setup.Manager{}
		if s.CheckGitHubAuth != nil {
			m.CheckGitHubAuth = func(context.Context) (ghrepo.AuthStatus, error) {
				return s.CheckGitHubAuth()
			}
		}
		if s.ListGitHubRepos != nil {
			m.ListGitHubRepos = func(_ context.Context, limit int) ([]ghrepo.Repo, error) {
				return s.ListGitHubRepos("", limit)
			}
		}
		s.Setup = m
	}
	return s.Setup
}

func (s *Server) closeSetup() {
	s.setupMu.Lock()
	m := s.Setup
	s.setupMu.Unlock()
	if m != nil {
		m.Close()
	}
}

func writeSetupError(w http.ResponseWriter, err error, secrets ...string) {
	msg := setup.RedactSecrets(err.Error(), secrets...)
	switch {
	case errors.Is(err, setup.ErrBadInput):
		deny(w, http.StatusBadRequest, msg)
	case errors.Is(err, setup.ErrUnavailable):
		deny(w, http.StatusServiceUnavailable, msg)
	default:
		deny(w, http.StatusConflict, msg)
	}
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request, _ viewer) {
	if s.Cloud != nil {
		writeJSON(w, http.StatusOK, s.Cloud.SetupStatus(r.Context()))
		return
	}
	writeJSON(w, http.StatusOK, s.setupManager().Status(r.Context()))
}

func (s *Server) cloudSetupStatus(r *http.Request) setup.StatusResponse {
	return s.Cloud.SetupStatus(r.Context())
}

const cloudSetupReadOnlyErr = "cloud hosting manages credentials via Vercel environment variables and GitHub Actions secrets"

func (s *Server) setupStart(provider string, start func(*setup.Manager) (setup.FlowView, error)) handler {
	return func(w http.ResponseWriter, r *http.Request, _ viewer) {
		if s.Cloud != nil {
			deny(w, http.StatusBadRequest, cloudSetupReadOnlyErr)
			return
		}
		m := s.setupManager()
		flow, err := start(m)
		if err != nil {
			writeSetupError(w, err)
			return
		}
		okJSON(w, fields{"flow": flow, "status": m.Status(r.Context()), "provider": provider})
	}
}

func (s *Server) setupCancel(provider, label string) handler {
	return func(w http.ResponseWriter, r *http.Request, _ viewer) {
		if s.Cloud != nil {
			deny(w, http.StatusBadRequest, cloudSetupReadOnlyErr)
			return
		}
		m := s.setupManager()
		flow := m.CancelFlow(provider)
		okJSON(w, fields{"flow": flow, "status": m.Status(r.Context()), "notice": label + " sign-in cancelled."})
	}
}

func (s *Server) setupSaveAgyKey(w http.ResponseWriter, r *http.Request, _ viewer) {
	if s.Cloud != nil {
		deny(w, http.StatusBadRequest, cloudSetupReadOnlyErr)
		return
	}
	apiKey := r.PostFormValue("apiKey")
	baseURL := r.PostFormValue("baseUrl")
	m := s.setupManager()
	if err := m.SaveAgyAPIKey(apiKey, baseURL); err != nil {
		writeSetupError(w, err, apiKey)
		return
	}
	okJSON(w, fields{"notice": "Gemini API key saved for agy.", "status": m.Status(r.Context())})
}

func (s *Server) setupSaveClaudeKey(w http.ResponseWriter, r *http.Request, _ viewer) {
	if s.Cloud != nil {
		deny(w, http.StatusBadRequest, cloudSetupReadOnlyErr)
		return
	}
	apiKey := r.PostFormValue("apiKey")
	m := s.setupManager()
	if err := m.SaveClaudeAPIKey(apiKey); err != nil {
		writeSetupError(w, err, apiKey)
		return
	}
	okJSON(w, fields{"notice": "Anthropic API key saved for Claude.", "status": m.Status(r.Context())})
}

func (s *Server) setupSetMode(notice string, set func(*setup.Manager, string) error) handler {
	return func(w http.ResponseWriter, r *http.Request, _ viewer) {
		if s.Cloud != nil {
			deny(w, http.StatusBadRequest, cloudSetupReadOnlyErr)
			return
		}
		mode := r.PostFormValue("mode")
		m := s.setupManager()
		if err := set(m, mode); err != nil {
			writeSetupError(w, err)
			return
		}
		okJSON(w, fields{"notice": notice, "status": m.Status(r.Context())})
	}
}

func (s *Server) setupSetOmpProfile(w http.ResponseWriter, r *http.Request, _ viewer) {
	if s.Cloud != nil {
		deny(w, http.StatusBadRequest, cloudSetupReadOnlyErr)
		return
	}
	profile := r.PostFormValue("profile")
	m := s.setupManager()
	if err := m.SetOmpProfile(profile); err != nil {
		writeSetupError(w, err)
		return
	}
	status := m.Status(r.Context())
	okJSON(w, fields{"notice": "Switched omp profile to " + status.Omp.Profile + ".", "status": status})
}

func (s *Server) setupTestProvider(w http.ResponseWriter, r *http.Request, _ viewer) {
	provider := strings.TrimSpace(r.PostFormValue("provider"))
	if s.Cloud != nil {
		res, err := s.Cloud.TestProvider(r.Context(), provider)
		if err != nil {
			writeSetupError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, fields{
			"result": res,
			"status": s.cloudSetupStatus(r),
		})
		return
	}
	m := s.setupManager()
	res, err := m.TestProvider(r.Context(), provider)
	if err != nil {
		writeSetupError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, fields{
		"result": res,
		"status": m.Status(r.Context()),
	})
}
