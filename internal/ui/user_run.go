package ui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
)

func (s *Server) githubApp() connections.GitHubApp {
	if s.GitHub != nil {
		return connections.GitHubApp{ClientID: s.GitHub.ClientID, ClientSecret: s.GitHub.ClientSecret, TokenURL: s.GitHub.endpoint(s.GitHub.TokenURL, defaultGitHubTokenURL), HTTP: s.GitHub.HTTP}
	}
	return connections.GitHubAppFromEnv(os.Getenv)
}

func (s *Server) runUser(slot jobSlot) string {
	if strings.Contains(slot.by, "@") {
		return slot.by
	}
	if slot.req == "" {
		return ""
	}
	res, err := s.Home.DB.Query(context.Background(), `SELECT created_by FROM conversations WHERE request_id = $1`, slot.req)
	if err != nil || res.Len() == 0 {
		return ""
	}
	var by string
	if res.Row(0).Scan(&by) != nil || !strings.Contains(by, "@") {
		return ""
	}
	return by
}

func envValue(env []string, name string) string {
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v
		}
	}
	return ""
}

var noAgentCommands = map[string]bool{"preview": true, "config": true}

func (s *Server) personalEnv(slot jobSlot, command string, env []string) (out []string, release func(), err error) {
	release = func() {}
	if env == nil {
		env = os.Environ()
	}
	email := s.runUser(slot)
	shared := connections.SharedAllowed()
	if email != "" {
		shared = connections.Open(s.Home).SharedFor(email)
	}
	if email == "" {
		if shared {
			return env, release, nil
		}
		return nil, release, errors.New("this action has no person to run for; start it from your own account")
	}
	store := connections.Open(s.Home)
	creds, err := store.ResolveRun(context.Background(), email, store.Starter(slot.req, email), s.githubApp())
	if err != nil {
		if errors.Is(err, projectenv.ErrNoKey) {
			return nil, release, errors.New("this factory has no sealing key for connections (T12_PROJECT_ENV_KEY); ask the Operator")
		}
		return nil, release, err
	}
	if !noAgentCommands[command] {
		if err := s.requireAI(email); err != nil {
			return nil, release, err
		}
		rm := project.RoleModel{Harness: envValue(env, "T12_HARNESS"), Model: envValue(env, "T12_MODEL"), Thinking: envValue(env, "T12_THINKING")}
		if rm.Harness == "" {
			rm = project.HostRoleModel()
		}
		// A person with only one of agy and omp connected runs on that one, not on the factory's default.
		if mine := creds.AgentFor(rm); mine != rm {
			env, rm = applyRoleModelEnv(env, mine), mine
		}
		if err := creds.NeedHarness(rm.Harness); err != nil {
			return nil, release, err
		}
	}
	var salt [4]byte
	_, _ = rand.Read(salt[:])
	name := strings.NewReplacer("/", "_", ":", "_", "\\", "_").Replace(slot.key) + "-" + hex.EncodeToString(salt[:])
	hostHome, _ := os.UserHomeDir()
	re, err := creds.Prepare(filepath.Join(s.Home.Dir, "credentials", name), shared, hostHome, omprpc.HostProfile())
	if err != nil {
		re.Remove()
		return nil, release, err
	}
	return re.Apply(env), re.Remove, nil
}
