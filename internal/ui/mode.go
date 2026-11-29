package ui

import (
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/project"
)

type modePage struct {
	Mode      approvals.Mode       `json:"mode"`
	By        string               `json:"by"`
	At        string               `json:"at"`
	CanChange bool                 `json:"canChange"`
	Modes     []approvals.ModeInfo `json:"modes"`
	Error     string               `json:"error"`
}

func (s *Server) modePage(w http.ResponseWriter, r *http.Request, v viewer) {
	m, err := approvals.ReadMode(s.Home.Dir)
	problem := ""
	if err != nil {
		m, problem = approvals.ModeSetting{Mode: approvals.Default}, err.Error()
	}
	writeJSON(w, http.StatusOK, modePage{
		Mode:      m.Mode,
		By:        m.By,
		At:        m.At,
		CanChange: v.User.Operator,
		Modes:     approvals.Modes,
		Error:     problem,
	})
}

func (s *Server) setMode(w http.ResponseWriter, r *http.Request, v viewer) {
	mode, ok := approvals.ParseMode(r.PostFormValue("mode"))
	if !ok {
		ids := make([]string, len(approvals.Modes))
		for i, m := range approvals.Modes {
			ids[i] = string(m.ID)
		}
		deny(w, http.StatusBadRequest, "choose one of "+strings.Join(ids, ", "))
		return
	}
	if err := approvals.WriteMode(s.Home.Dir, mode, v.User.Email); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w)
}

func (s *Server) jobEnv(override *project.RoleModel) ([]string, error) {
	var env []string
	var err error
	if override != nil {
		env = applyRoleModelEnv(os.Environ(), *override)
	} else {
		env, err = s.agentEnv()
		if err != nil {
			return nil, err
		}
	}
	m, err := approvals.ReadMode(s.Home.Dir)
	if err != nil || !m.Chosen() {
		return env, err
	}
	if env == nil {
		env = os.Environ()
	}
	env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, project.AutonomyEnv+"=") })
	return append(env, project.AutonomyEnv+"="+string(m.Mode)), nil
}
