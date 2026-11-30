package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/project"
)

// agentHarnesses are the agents a person picks from: one per connection that runs them (agy, omp). The retired
// claude harness is not offered; a stored setting that names it is read as omp on the same Anthropic model.
var agentHarnesses = []string{"agy", "omp"}

var agentModels = map[string][]string{
	"agy": {"gemini-4-neon", "gemini-4-hydrogen", "gemini-2.5-pro", "gemini-2.5-flash"},
	"omp": {"anthropic/claude-sonnet-5-5", "anthropic/claude-opus-5-5", "anthropic/claude-haiku-4-5", "openai/gpt-5", "openai/o3"},
}

// agentModelsFor is the models of each agent the person can use: omp's are the providers whose key they added (all
// of them with an omp sign-in file, or when nothing is connected yet, so the choice still shows what exists).
func agentModelsFor(conn map[string]connections.Status) map[string][]string {
	out := map[string][]string{"agy": agentModels["agy"]}
	omp := conn[connections.Omp]
	if !omp.Connected || slices.Contains(omp.Provides, connections.FieldAuthJSON) {
		out["omp"] = agentModels["omp"]
		return out
	}
	for _, m := range agentModels["omp"] {
		if (strings.HasPrefix(m, "anthropic/") && slices.Contains(omp.Provides, connections.FieldAnthropicKey)) ||
			(strings.HasPrefix(m, "openai/") && slices.Contains(omp.Provides, connections.FieldOpenAIKey)) {
			out["omp"] = append(out["omp"], m)
		}
	}
	return out
}

func (s *Server) agentSetting() (project.RoleModel, bool, error) {
	data, set, err := s.state().Agent(s.ctx())
	if err != nil {
		return project.RoleModel{}, false, err
	}
	if !set {
		return project.HostRoleModel(), false, nil
	}
	var rm project.RoleModel
	err = json.Unmarshal(data, &rm)
	if err == nil && rm.Harness == "claude" {
		rm.Harness, rm.Model = "omp", "anthropic/"+strings.TrimPrefix(rm.Model, "anthropic/")
		if rm.Thinking != "" && !project.ValidThinkingFor("omp", rm.Thinking) {
			rm.Thinking = ""
		}
	}
	if err != nil || !slices.Contains(agentHarnesses, rm.Harness) ||
		(strings.TrimSpace(rm.Thinking) != "" && !project.ValidThinkingFor(rm.Harness, strings.TrimSpace(rm.Thinking))) {
		return project.RoleModel{}, false, errors.New("the agent setting is unreadable; choose the agent again")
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
	// The setting is a database read and the availability asks the machine; neither waits for the other.
	var avail map[string]harnessAvailability
	var wg sync.WaitGroup
	wg.Go(func() {
		if s.Cloud != nil {
			avail = s.Cloud.AgentAvailability()
			return
		}
		availRaw := s.setupManager().HarnessStatus(r.Context())
		avail = make(map[string]harnessAvailability, len(availRaw))
		for k, st := range availRaw {
			avail[k] = harnessAvailability{
				Connected: st.Connected,
				Installed: st.Installed,
				Reason:    st.Reason,
			}
		}
	})
	rm, set, err := s.agentSetting()
	problem := ""
	if err != nil {
		rm, set, problem = project.HostRoleModel(), false, err.Error()
	}
	wg.Wait()
	mine := map[string]connections.Status{}
	if list, lerr := connections.Open(s.Home).List(v.User.Email); lerr == nil {
		for _, st := range list {
			mine[st.Kind] = st
		}
	}
	thinking := map[string][]string{}
	for _, h := range agentHarnesses {
		thinking[h] = project.HarnessThinkingLevels[h]
	}
	writeJSON(w, http.StatusOK, agentPage{
		Harness:        rm.Harness,
		Model:          rm.Model,
		Thinking:       rm.Thinking,
		Set:            set,
		Error:          problem,
		Harnesses:      agentHarnesses,
		Models:         agentModelsFor(mine),
		ThinkingLevels: thinking,
		Availability:   personalAvailability(avail, mine),
	})
}

// personalAvailability is whether each agent can run for this person: they connected it. With the Operator's shared
// credentials on, an agent the factory itself has connected also counts.
func personalAvailability(host map[string]harnessAvailability, mine map[string]connections.Status) map[string]harnessAvailability {
	out := make(map[string]harnessAvailability, len(agentHarnesses))
	shared := connections.SharedAllowed()
	for _, h := range agentHarnesses {
		a := harnessAvailability{Installed: true, Connected: mine[h].Connected}
		if st, ok := host[h]; ok {
			a.Installed = st.Installed
			if shared && st.Connected {
				a.Connected = true
			}
		}
		if !a.Connected {
			a.Reason = "Connect " + connections.Title(h) + " under Your connections."
		}
		out[h] = a
	}
	return out
}

func validateRoleModel(harness, model, thinking string) (project.RoleModel, error) {
	model = strings.TrimSpace(model)
	thinking = strings.TrimSpace(thinking)
	if !slices.Contains(agentHarnesses, harness) {
		return project.RoleModel{}, errors.New("choose one of " + strings.Join(agentHarnesses, ", "))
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
	if err := s.state().SetAgent(s.ctx(), rm); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w, fields{"harness": rm.Harness, "model": rm.Model, "thinking": rm.Thinking})
}
