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
}

type projectEnvPage struct {
	Product      string          `json:"product"`
	CanEdit      bool            `json:"canEdit"`
	Environments []string        `json:"environments"`
	MaxVars      int             `json:"maxVars"`
	MaxBytes     int             `json:"maxBytes"`
	Vars         []projectEnvVar `json:"vars"`
}

// projectEnvPage lists a project's variables. A saved value is never sent back: the page shows
// the name, the environments and who saved it last.
func (s *Server) projectEnvPage(w http.ResponseWriter, r *http.Request, v viewer) {
	name, _, st, ok := s.productWithState(w, r, v)
	if !ok {
		return
	}
	entries, err := projectenv.Open(s.Home).List(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	vars := make([]projectEnvVar, 0, len(entries))
	for _, e := range entries {
		vars = append(vars, projectEnvVar{Name: e.Name, Environments: e.Environments, UpdatedAt: e.UpdatedAt, UpdatedBy: e.UpdatedBy})
	}
	writeJSON(w, http.StatusOK, projectEnvPage{Product: name, CanEdit: v.User.Operator || st.CanManageProduct(v.User, name), Environments: projectenv.Environments,
		MaxVars: projectenv.MaxVars, MaxBytes: projectenv.MaxValueBytes, Vars: vars})
}

// projectEnvSet saves a variable: a new name, or a new value (and environments) for a name that
// exists. Only someone who manages the project may.
func (s *Server) projectEnvSet(w http.ResponseWriter, r *http.Request, v viewer) {
	name, _, st, ok := s.productWithState(w, r, v)
	if !ok {
		return
	}
	if !v.User.Operator && !st.CanManageProduct(v.User, name) {
		deny(w, http.StatusForbidden, "only an Operator or an Editor of this project can change its environment variables")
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
	name, _, st, ok := s.productWithState(w, r, v)
	if !ok {
		return
	}
	if !v.User.Operator && !st.CanManageProduct(v.User, name) {
		deny(w, http.StatusForbidden, "only an Operator or an Editor of this project can change its environment variables")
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
