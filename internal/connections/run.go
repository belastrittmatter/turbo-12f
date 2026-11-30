package connections

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// HomeEnv names the environment variable a run process reads its credential files from instead of the host's home
// directory: the agy, omp and Claude sign-in files of the person the run is for. See RealHome.
const HomeEnv = "T12_CREDENTIALS_HOME"

// RealHome is the directory the harnesses look for sign-in files in: the run's credential home when there is one,
// else the process's home directory. Code that used to read $HOME for credentials calls this.
func RealHome() string {
	if d := strings.TrimSpace(os.Getenv(HomeEnv)); d != "" {
		return d
	}
	if h := strings.TrimSpace(os.Getenv("HOME")); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

// hostSecretVars are the environment variables that carry the factory's own credentials. A run for a person starts
// without them; the person's connections put theirs back.
var hostSecretVars = []string{
	"GITHUB_TOKEN", "GH_TOKEN", "T12_GH_TOKEN", "TURBO_GITHUB_TOKEN", "GIT_ASKPASS",
	"ANTHROPIC_API_KEY", "CLAUDE_CONFIG_DIR", "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL",
}

// Resolve opens the person's connections for a run, refreshing the GitHub token first. A GitHub sign-in that cannot
// be refreshed any more counts as not connected (Expired reports it). The master key missing is an error.
func (s Store) Resolve(ctx context.Context, email string, app GitHubApp) (Credentials, error) {
	c, err := s.Load(email)
	if err != nil {
		return Credentials{}, err
	}
	if c.Has(GitHub) {
		tok, err := s.GitHubToken(ctx, email, app)
		switch {
		case err == nil:
			c.Fields[GitHub] = map[string]string{FieldAccessToken: tok}
		case errors.Is(err, ErrReconnect):
			delete(c.Fields, GitHub)
			c.Expired = true
		default:
			return Credentials{}, err
		}
	}
	return c, nil
}

// Need reports the first of kinds the person lacks, unless factory-wide fallback credentials are allowed.
func (c Credentials) Need(shared bool, kinds ...string) error {
	if shared {
		return nil
	}
	for _, k := range kinds {
		if !c.Has(k) {
			return &NotConnectedError{Kind: k}
		}
	}
	return nil
}

// NeedHarness is Need for the agent a run uses: agy needs agy, claude needs the Claude key, omp needs omp or the
// Claude key.
func (c Credentials) NeedHarness(shared bool, harness string) error {
	switch harness {
	case "agy":
		return c.Need(shared, Agy)
	case "claude":
		return c.Need(shared, Claude)
	case "omp":
		if c.Has(Omp) || c.Has(Claude) {
			return nil
		}
		return c.Need(shared, Omp)
	}
	return nil
}

// RunEnv is what a run process starts with on a person's behalf.
type RunEnv struct {
	// Dir is the credential home the run's harnesses read sign-in files from.
	Dir string
	// Set are KEY=VALUE pairs to add.
	Set []string
	// Drop are the names of variables to remove from the host environment first.
	Drop []string
}

// Prepare writes the person's file credentials under dir (mode 0700) and returns the environment their run starts
// with. With shared set, a connection the person lacks keeps the host's own credential; without it the run has none.
// hostHome is where the host's settings (and, with shared, credentials) are linked from; "" links nothing.
// Token and key values are registered with the runner so no command output records them.
func (c Credentials) Prepare(dir string, shared bool, hostHome, ompProfile string) (RunEnv, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return RunEnv{}, err
	}
	re := RunEnv{Dir: dir, Set: []string{HomeEnv + "=" + dir}}
	for _, v := range hostSecretVars {
		if !shared {
			re.Drop = append(re.Drop, v)
		}
	}
	if gh := c.Get(GitHub, FieldAccessToken); gh != "" {
		askpass := filepath.Join(dir, "git-askpass.sh")
		script := "#!/bin/sh\ncase \"$1\" in\n  *Username*) printf 'x-access-token\\n' ;;\n  *) printf '%s\\n' \"$T12_GH_TOKEN\" ;;\nesac\n"
		if err := os.WriteFile(askpass, []byte(script), 0o700); err != nil {
			return RunEnv{}, err
		}
		runner.RegisterSecret(gh)
		re.Drop = append(re.Drop, "GITHUB_TOKEN", "GH_TOKEN", "T12_GH_TOKEN", "GIT_ASKPASS")
		re.Set = append(re.Set, "GITHUB_TOKEN="+gh, "GH_TOKEN="+gh, "T12_GH_TOKEN="+gh, "GIT_ASKPASS="+askpass, "GIT_TERMINAL_PROMPT=0")
	}
	if key := c.Get(Claude, FieldAPIKey); key != "" {
		runner.RegisterSecret(key)
		re.Drop = append(re.Drop, "ANTHROPIC_API_KEY", "CLAUDE_CONFIG_DIR")
		re.Set = append(re.Set, "ANTHROPIC_API_KEY="+key)
	}
	files := map[string]string{}
	if t := c.Get(Agy, FieldOAuthToken); t != "" {
		runner.RegisterSecret(t)
		files[filepath.Join(".gemini", "antigravity-cli", "antigravity-oauth-token")] = t
		if sc := c.Get(Agy, FieldScope); sc != "" {
			files[filepath.Join(".config", "antigravity", "credential-user-scope")] = sc
		}
		re.Drop = append(re.Drop, "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL")
	}
	if a := c.Get(Omp, FieldAuthJSON); a != "" {
		runner.RegisterSecret(a)
		files[filepath.Join(OmpProfileDir(ompProfile), "auth.json")] = a
	}
	for rel, content := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return RunEnv{}, err
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return RunEnv{}, err
		}
	}
	if hostHome != "" {
		// Settings the harnesses read next to the credentials but that hold none: the host's agy settings and the
		// docker contexts the agy sandbox uses. Linked, not copied.
		hostFiles := []string{filepath.Join(".gemini", "antigravity-cli", "settings.json"), ".docker"}
		if shared && !c.Has(Agy) {
			hostFiles = append(hostFiles, filepath.Join(".gemini", "antigravity-cli", "antigravity-oauth-token"), filepath.Join(".config", "antigravity", "credential-user-scope"))
		}
		if shared && !c.Has(Omp) {
			hostFiles = append(hostFiles, filepath.Join(OmpProfileDir(ompProfile), "auth.json"), filepath.Join(OmpProfileDir(ompProfile), "agent.db"))
		}
		for _, rel := range hostFiles {
			src := filepath.Join(hostHome, rel)
			if _, err := os.Stat(src); err != nil {
				continue
			}
			dst := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return RunEnv{}, err
			}
			if err := os.Symlink(src, dst); err != nil && !os.IsExist(err) {
				return RunEnv{}, err
			}
		}
	}
	return re, nil
}

// OmpProfileDir is the omp profile directory under a home, for the profile T12_OMP_PROFILE names: "" is omp's
// default profile, a missing value the factory's worker profile.
func OmpProfileDir(profile string) string {
	if profile == "" {
		return filepath.Join(".omp", "agent")
	}
	return filepath.Join(".omp", "profiles", profile)
}

// Apply is base without the variables re drops, then with the variables re sets.
func (re RunEnv) Apply(base []string) []string {
	out := slices.DeleteFunc(slices.Clone(base), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(re.Drop, name) || name == HomeEnv
	})
	return append(out, re.Set...)
}

// Remove deletes the credential home of a finished run.
func (re RunEnv) Remove() {
	if re.Dir != "" {
		_ = os.RemoveAll(re.Dir)
	}
}

// Secrets are the credential values of a person's connections, one per line of a multi-line value, for a log
// masker: a worker hands them to GitHub Actions' ::add-mask:: so no step output shows them.
func (c Credentials) Secrets() []string {
	var out []string
	for _, fields := range c.Fields {
		for name, v := range fields {
			if name == FieldExpiresAt || name == FieldRefreshExpiry {
				continue
			}
			for line := range strings.SplitSeq(v, "\n") {
				if line = strings.TrimSpace(line); len(line) >= 8 {
					out = append(out, line)
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
