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

// A run starts with the credentials of the person who asked for it: their GitHub, agy, omp and Claude connections
// (internal/connections), written into a credential home that lives as long as the job. The factory's own
// credentials reach a run only when the Operator turned T12_SHARED_CREDENTIALS on, and then only where the person
// has none of their own.

// githubApp is the GitHub App that refreshes a person's token: the one sign-in uses.
func (s *Server) githubApp() connections.GitHubApp {
	if s.GitHub != nil {
		return connections.GitHubApp{ClientID: s.GitHub.ClientID, ClientSecret: s.GitHub.ClientSecret, TokenURL: s.GitHub.endpoint(s.GitHub.TokenURL, defaultGitHubTokenURL), HTTP: s.GitHub.HTTP}
	}
	return connections.GitHubAppFromEnv(os.Getenv)
}

// runUser is the email a job runs for: the person who started it, else (an observer or a system action) the person
// who opened the conversation.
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

// noAgentCommands are the commands that need no agent of their own, so they do not wait for an agent connection.
var noAgentCommands = map[string]bool{"preview": true, "config": true}

// personalEnv is env for a job of slot: the person's credentials in, the factory's out. release removes the
// credential home and is safe to call once the job ended (or never started).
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
	creds, err := connections.Open(s.Home).Resolve(context.Background(), email, s.githubApp())
	if err != nil {
		if shared && errors.Is(err, projectenv.ErrNoKey) {
			return env, release, nil
		}
		if errors.Is(err, projectenv.ErrNoKey) {
			return nil, release, errors.New("this factory has no sealing key for connections (T12_PROJECT_ENV_KEY); ask the Operator")
		}
		return nil, release, err
	}
	if !noAgentCommands[command] {
		if err := s.requireAI(email); err != nil {
			return nil, release, err
		}
		harness := envValue(env, "T12_HARNESS")
		if harness == "" {
			harness = project.HostRoleModel().Harness
		}
		if err := creds.NeedHarness(shared, harness); err != nil {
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
