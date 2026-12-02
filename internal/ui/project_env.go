package ui

import (
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
)

type projectEnvVar struct {
	Name         string   `json:"name"`
	Environments []string `json:"environments"`
	UpdatedAt    string   `json:"updatedAt"`
	UpdatedBy    string   `json:"updatedBy"`
	RequiredBy   string   `json:"requiredBy,omitempty"`
}

type projectEnvPage struct {
	Project         string            `json:"project"`
	CanEdit         bool              `json:"canEdit"`
	Environments    []string          `json:"environments"`
	KeyEnvironments []string          `json:"keyEnvironments"`
	MaxVars         int               `json:"maxVars"`
	MaxBytes        int               `json:"maxBytes"`
	Vars            []projectEnvVar   `json:"vars"`
	Integrations    []integrationView `json:"integrations"`
}

func (s *Server) projectEnvPage(w http.ResponseWriter, r *http.Request, v viewer) {
	name, _, st, ok := s.projectWithState(w, r, v)
	if !ok {
		return
	}
	entries, err := projectenv.Open(s.Home).List(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	integrations := s.integrationsOf(name)
	requiredBy := map[string]string{}
	for _, in := range integrations {
		for _, iv := range in.Vars {
			requiredBy[iv.Name] = in.Name
		}
	}
	vars := make([]projectEnvVar, 0, len(entries))
	for _, e := range entries {
		vars = append(vars, projectEnvVar{Name: e.Name, Environments: e.Environments, UpdatedAt: e.UpdatedAt, UpdatedBy: e.UpdatedBy, RequiredBy: requiredBy[e.Name]})
	}
	writeJSON(w, http.StatusOK, projectEnvPage{Project: name, CanEdit: st.CapsIn(v.User, name).Run, Environments: projectenv.Environments,
		MaxVars: projectenv.MaxVars, MaxBytes: projectenv.MaxValueBytes, Vars: vars, Integrations: integrations, KeyEnvironments: projectenv.RuntimeEnvironments})
}

func (s *Server) projectEnvSet(w http.ResponseWriter, r *http.Request, v viewer) {
	name, _, st, ok := s.projectWithState(w, r, v)
	if !ok {
		return
	}
	if !st.CapsIn(v.User, name).Run {
		deny(w, http.StatusForbidden, lacks(st.RoleIn(v.User, name), "change this project's environment variables", "Developer"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, projectenv.MaxValueBytes+maxAuthBodyBytes)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	var envs []string
	for _, raw := range r.PostForm["environments"] {
		for part := range strings.SplitSeq(raw, ",") {
			if part = strings.TrimSpace(part); part != "" {
				envs = append(envs, part)
			}
		}
	}
	entry, err := projectenv.Open(s.Home).Set(name, strings.TrimSpace(r.PostFormValue("name")), r.PostFormValue("value"), envs, v.User.Email)
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	okJSON(w, fields{"name": entry.Name, "environments": entry.Environments})
}

func (s *Server) projectEnvDelete(w http.ResponseWriter, r *http.Request, v viewer) {
	name, _, st, ok := s.projectWithState(w, r, v)
	if !ok {
		return
	}
	if !st.CapsIn(v.User, name).Run {
		deny(w, http.StatusForbidden, lacks(st.RoleIn(v.User, name), "change this project's environment variables", "Developer"))
		return
	}
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	found, err := projectenv.Open(s.Home).Delete(name, strings.TrimSpace(r.PostFormValue("name")))
	if err != nil {
		s.fail(w, err)
		return
	}
	if !found {
		notFound(w)
		return
	}
	okJSON(w)
}
