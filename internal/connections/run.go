package connections

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/credhome"
	"github.com/huyle-gradion/turbo-12f/internal/hosting"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// hostAgentVars are the factory's own agent credentials in the environment: a run for a named person never gets them.
var hostAgentVars = []string{
	"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "CLAUDE_CONFIG_DIR", "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH",
}

// hostSecretVars are the factory's own GitHub and deploy credentials: a run for a named person gets them only when
// the Operator turned shared credentials on and the person is an Operator.
var hostSecretVars = []string{
	"GITHUB_TOKEN", "GH_TOKEN", "T12_GH_TOKEN", "TURBO_GITHUB_TOKEN", "GIT_ASKPASS",
	hosting.CloudflareTokenEnv, hosting.CloudflareAccountEnv, hosting.VercelTokenEnv, hosting.VercelTeamEnv,
}

func (s Store) Resolve(ctx context.Context, email string, app GitHubApp, withhold ...string) (Credentials, error) {
	c, err := s.Load(email)
	if err != nil {
		return Credentials{}, err
	}
	for _, k := range withhold {
		delete(c.Fields, k)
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
	kinds := make([]string, 0, len(c.Fields))
	for k := range c.Fields {
		kinds = append(kinds, k)
	}
	s.Touch(email, kinds)
	return c, nil
}

// AgentKinds are the connections that are strictly the starting person's own: no shared fallback, no other member's.
var AgentKinds = []string{Agy, Omp}

// ResolveRun is Resolve for a run: GitHub and deploy connections come from actor (who dispatched it), agy and omp
// only from starter (who started the conversation), so a retry by another member never runs on theirs.
func (s Store) ResolveRun(ctx context.Context, actor, starter string, app GitHubApp, withhold ...string) (Credentials, error) {
	actor, starter = normalize(actor), normalize(starter)
	if starter == "" || starter == actor {
		return s.Resolve(ctx, actor, app, withhold...)
	}
	c, err := s.Resolve(ctx, actor, app, append(slices.Clone(withhold), AgentKinds...)...)
	if err != nil {
		return Credentials{}, err
	}
	own, err := s.Load(starter)
	if err != nil {
		return Credentials{}, err
	}
	var used []string
	for _, k := range AgentKinds {
		if own.Has(k) {
			c.Fields[k] = own.Fields[k]
			used = append(used, k)
		}
	}
	s.Touch(starter, used)
	return c, nil
}

func (c Credentials) Need(kinds ...string) error {
	for _, k := range kinds {
		if !c.Has(k) {
			return &NotConnectedError{Kind: k}
		}
	}
	return nil
}

func (c Credentials) NeedHarness(harness string) error {
	switch harness {
	case "agy":
		return c.Need(Agy)
	case "omp", "claude":
		return c.Need(Omp)
	}
	return nil
}

type RunEnv struct {
	Dir  string
	Set  []string
	Drop []string
}

func (c Credentials) Prepare(dir string, shared bool, hostHome, ompProfile string) (RunEnv, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return RunEnv{}, err
	}
	re := RunEnv{Dir: dir, Set: []string{credhome.Env + "=" + dir}}
	// Only a run with no person (the factory's own, such as a docs chat) keeps the factory's agent credentials.
	hostAgent := c.Email == ""
	for _, v := range hostSecretVars {
		if !shared {
			re.Drop = append(re.Drop, v)
		}
	}
	if !hostAgent {
		re.Drop = append(re.Drop, hostAgentVars...)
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
	if c.Has(Omp) {
		re.Drop = append(re.Drop, "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "CLAUDE_CONFIG_DIR")
		for field, env := range map[string]string{FieldAnthropicKey: "ANTHROPIC_API_KEY", FieldOpenAIKey: "OPENAI_API_KEY"} {
			if key := c.Get(Omp, field); key != "" {
				runner.RegisterSecret(key)
				re.Set = append(re.Set, env+"="+key)
			}
		}
	}
	if c.Has(Cloudflare) {
		tok := c.Get(Cloudflare, FieldCloudflareToken)
		runner.RegisterSecret(tok)
		re.Drop = append(re.Drop, hosting.CloudflareTokenEnv, hosting.CloudflareAccountEnv)
		re.Set = append(re.Set, hosting.CloudflareTokenEnv+"="+tok, hosting.CloudflareAccountEnv+"="+c.Get(Cloudflare, FieldCloudflareAccount))
	}
	if c.Has(Vercel) {
		tok := c.Get(Vercel, FieldVercelToken)
		runner.RegisterSecret(tok)
		re.Drop = append(re.Drop, hosting.VercelTokenEnv, hosting.VercelTeamEnv)
		re.Set = append(re.Set, hosting.VercelTokenEnv+"="+tok)
		if team := c.Get(Vercel, FieldVercelTeam); team != "" {
			re.Set = append(re.Set, hosting.VercelTeamEnv+"="+team)
		}
	}
	files := map[string][]byte{}
	if t := c.Get(Agy, FieldOAuthToken); t != "" {
		registerFile(t)
		files[filepath.Join(".gemini", "antigravity-cli", "antigravity-oauth-token")] = fileBytes(t)
		if sc := c.Get(Agy, FieldScope); sc != "" {
			registerFile(sc)
			files[filepath.Join(".config", "antigravity", "credential-user-scope")] = fileBytes(sc)
		}
	}
	if c.Has(Agy) {
		// AGY_ADC_AUTH too: the host's application default credentials would outrank the person's own licence.
		re.Drop = append(re.Drop, "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH")
		if key := c.Get(Agy, FieldGeminiKey); key != "" {
			runner.RegisterSecret(key)
			re.Set = append(re.Set, "GEMINI_API_KEY="+key)
		}
		settings, err := agySettings(hostHome, c.Get(Agy, FieldGeminiKey) != "", c.Get(Agy, FieldGCPProject), c.Get(Agy, FieldGCPLocation))
		if err != nil {
			return RunEnv{}, err
		}
		files[filepath.Join(".gemini", "antigravity-cli", "settings.json")] = settings
	}
	if a := c.Get(Omp, FieldAuthJSON); a != "" {
		runner.RegisterSecret(a)
		files[filepath.Join(OmpProfileDir(ompProfile), "auth.json")] = []byte(a)
	}
	for rel, content := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return RunEnv{}, err
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			return RunEnv{}, err
		}
	}
	if hostHome != "" {
		hostFiles := []string{".docker"}
		if !c.Has(Agy) {
			hostFiles = append(hostFiles, filepath.Join(".gemini", "antigravity-cli", "settings.json"))
		}
		if hostAgent && shared && !c.Has(Agy) {
			hostFiles = append(hostFiles, filepath.Join(".gemini", "antigravity-cli", "antigravity-oauth-token"), filepath.Join(".config", "antigravity", "credential-user-scope"))
		}
		if hostAgent && shared && !c.Has(Omp) {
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

func OmpProfileDir(profile string) string {
	if profile == "" {
		return filepath.Join(".omp", "agent")
	}
	return filepath.Join(".omp", "profiles", profile)
}

func (re RunEnv) Apply(base []string) []string {
	out := slices.DeleteFunc(slices.Clone(base), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(re.Drop, name) || name == credhome.Env
	})
	return append(out, re.Set...)
}

func (re RunEnv) Remove() {
	if re.Dir != "" {
		_ = os.RemoveAll(re.Dir)
	}
}

func (c Credentials) Secrets() []string {
	var out []string
	for _, fields := range c.Fields {
		for name, v := range fields {
			if name == FieldExpiresAt || name == FieldRefreshExpiry || name == FieldGCPProject || name == FieldGCPLocation ||
				name == FieldCloudflareAccount || name == FieldVercelTeam {
				continue
			}
			if name == FieldOAuthToken || name == FieldScope {
				if b := fileBytes(v); utf8.Valid(b) {
					v += "\n" + string(b)
				}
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

func fileBytes(v string) []byte {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
		if b, err := enc.DecodeString(strings.TrimSpace(v)); err == nil {
			return b
		}
	}
	return []byte(v)
}

func registerFile(v string) {
	runner.RegisterSecret(v)
	if b := fileBytes(v); utf8.Valid(b) && len(b) >= 8 {
		runner.RegisterSecret(strings.TrimSpace(string(b)))
	}
}

// agySettings is the settings file of a run's agy: the host's own settings (docker, defaults) with the model
// provider set for the way the person signs in ("gemini" for an API key, none for a Google sign-in) and the licence
// set for the project they chose: gcp.project and gcp.location make a Google sign-in run on that Google Cloud
// project's Gemini Enterprise licence, and are removed otherwise, so the host's own project never bills a person
// who did not pick it.
func agySettings(hostHome string, apiKey bool, project, location string) ([]byte, error) {
	cfg := map[string]any{}
	if hostHome != "" {
		if raw, err := os.ReadFile(filepath.Join(hostHome, ".gemini", "antigravity-cli", "settings.json")); err == nil {
			if json.Unmarshal(raw, &cfg) != nil || cfg == nil {
				cfg = map[string]any{}
			}
		}
	}
	if apiKey {
		cfg["modelProvider"] = "gemini"
	} else {
		delete(cfg, "modelProvider")
	}
	delete(cfg, "gcp")
	if project != "" && !apiKey {
		cfg["gcp"] = map[string]string{"project": project, "location": GCPLocation(location)}
	}
	return json.Marshal(cfg)
}
