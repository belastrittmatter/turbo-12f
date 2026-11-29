package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var agentModels = map[string][]string{
	"agy":    {"gemini-4-neon", "gemini-4-hydrogen", "gemini-2.5-pro", "gemini-2.5-flash"},
	"omp":    {"anthropic/claude-sonnet-5-5", "anthropic/claude-opus-5-5", "anthropic/claude-haiku-4-5", "openai/gpt-5", "openai/o3"},
	"claude": {"claude-sonnet-5-5", "claude-opus-5-5", "claude-haiku-4-5"},
}

func (s *Server) agentPath() string { return filepath.Join(s.Access.Dir, "agent.json") }

func (s *Server) agentSetting() (project.RoleModel, bool, error) {
	data, err := os.ReadFile(s.agentPath())
	if errors.Is(err, os.ErrNotExist) {
		return project.HostRoleModel(), false, nil
	}
	if err != nil {
		return project.RoleModel{}, false, err
	}
	var rm project.RoleModel
	if err := json.Unmarshal(data, &rm); err != nil || !slices.Contains(project.Harnesses, rm.Harness) ||
		(strings.TrimSpace(rm.Thinking) != "" && !project.ValidThinkingFor(rm.Harness, strings.TrimSpace(rm.Thinking))) {
		return project.RoleModel{}, false, errors.New("the agent setting " + s.agentPath() + " is unreadable; choose the agent again")
	}
	return project.NormalizeRoleModel(rm), true, nil
}

func applyRoleModelEnv(base []string, rm project.RoleModel) []string {
	drop := []string{"T12_HARNESS=", "T12_MODEL=", "T12_THINKING="}
	if rm.Harness == "agy" {
		drop = append(drop, "SSH_CONNECTION=", "SSH_CLIENT=", "SSH_TTY=")
	}
	env := slices.DeleteFunc(slices.Clone(base), func(kv string) bool {
		return slices.ContainsFunc(drop, func(p string) bool { return strings.HasPrefix(kv, p) })
	})
	return append(env, "T12_HARNESS="+rm.Harness, "T12_MODEL="+rm.Model, "T12_THINKING="+rm.Thinking)
}

func (s *Server) agentEnv() ([]string, error) {
	rm, set, err := s.agentSetting()
	if err != nil || !set {
		return nil, err
	}
	return applyRoleModelEnv(os.Environ(), rm), nil
}

type harnessAvailability struct {
	Connected bool   `json:"connected"`
	Installed bool   `json:"installed"`
	Reason    string `json:"reason,omitempty"`
}

type agentPage struct {
	Harness        string                         `json:"harness"`
	Model          string                         `json:"model"`
	Thinking       string                         `json:"thinking"`
	Set            bool                           `json:"set"`
	Error          string                         `json:"error"`
	Harnesses      []string                       `json:"harnesses"`
	Models         map[string][]string            `json:"models"`
	ThinkingLevels map[string][]string            `json:"thinkingLevels"`
	Availability   map[string]harnessAvailability `json:"availability,omitempty"`
}

func (s *Server) agentPage(w http.ResponseWriter, r *http.Request, v viewer) {
	rm, set, err := s.agentSetting()
	problem := ""
	if err != nil {
		rm, set, problem = project.HostRoleModel(), false, err.Error()
	}
	var avail map[string]harnessAvailability
	if s.Cloud != nil {
		avail = s.Cloud.AgentAvailability()
	} else {
		availRaw := s.setupManager().HarnessStatus(r.Context())
		avail = make(map[string]harnessAvailability, len(availRaw))
		for k, st := range availRaw {
			avail[k] = harnessAvailability{
				Connected: st.Connected,
				Installed: st.Installed,
				Reason:    st.Reason,
			}
		}
	}
	writeJSON(w, http.StatusOK, agentPage{
		Harness:        rm.Harness,
		Model:          rm.Model,
		Thinking:       rm.Thinking,
		Set:            set,
		Error:          problem,
		Harnesses:      project.Harnesses,
		Models:         agentModels,
		ThinkingLevels: project.HarnessThinkingLevels,
		Availability:   avail,
	})
}

func validateRoleModel(harness, model, thinking string) (project.RoleModel, error) {
	model = strings.TrimSpace(model)
	thinking = strings.TrimSpace(thinking)
	if !slices.Contains(project.Harnesses, harness) {
		return project.RoleModel{}, errors.New("choose one of " + strings.Join(project.Harnesses, ", "))
	}
	if thinking != "" && !project.ValidThinkingFor(harness, thinking) {
		return project.RoleModel{}, errors.New("choose thinking for " + harness + " from " + strings.Join(project.ThinkingLevelsFor(harness), ", "))
	}
	rm := project.NormalizeRoleModel(project.RoleModel{Harness: harness, Model: model, Thinking: thinking})
	if rm.Model == "" || strings.ContainsAny(rm.Model, " \t\n") {
		return project.RoleModel{}, errors.New("name the model, with no spaces")
	}
	return rm, nil
}

func (s *Server) setAgent(w http.ResponseWriter, r *http.Request, v viewer) {
	rm, err := validateRoleModel(r.PostFormValue("harness"), r.PostFormValue("model"), r.PostFormValue("thinking"))
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := json.Marshal(rm)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := store.AtomicWrite(s.agentPath(), data, 0o600); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w, fields{"harness": rm.Harness, "model": rm.Model, "thinking": rm.Thinking})
}
