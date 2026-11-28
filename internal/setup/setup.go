package setup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

var (
	ErrBadInput    = errors.New("invalid input")
	ErrUnavailable = errors.New("tool unavailable")
)

type FlowState string

const (
	FlowIdle      FlowState = "idle"
	FlowPending   FlowState = "pending"
	FlowSucceeded FlowState = "succeeded"
	FlowExpired   FlowState = "expired"
	FlowCancelled FlowState = "cancelled"
	FlowFailed    FlowState = "failed"
)

type FlowView struct {
	Provider        string    `json:"provider"`
	State           FlowState `json:"state"`
	UserCode        string    `json:"userCode,omitempty"`
	VerificationURL string    `json:"verificationUrl,omitempty"`
	Command         string    `json:"command,omitempty"`
	Message         string    `json:"message,omitempty"`
	Error           string    `json:"error,omitempty"`
	StartedAt       string    `json:"startedAt,omitempty"`
	UpdatedAt       string    `json:"updatedAt,omitempty"`
}

type GitHubSetupStatus struct {
	Installed     bool      `json:"installed"`
	Connected     bool      `json:"connected"`
	Login         string    `json:"login,omitempty"`
	Name          string    `json:"name,omitempty"`
	RepoCount     int       `json:"repoCount,omitempty"`
	RepoCountTrim bool      `json:"repoCountTruncated,omitempty"`
	Error         string    `json:"error,omitempty"`
	Flow          *FlowView `json:"flow,omitempty"`
}

type AgySetupStatus struct {
	Installed    bool      `json:"installed"`
	Connected    bool      `json:"connected"`
	Mode         string    `json:"mode"`
	OAuthPresent bool      `json:"oauthPresent"`
	APIKeySet    bool      `json:"apiKeySet"`
	APIKeyMask   string    `json:"apiKeyMask,omitempty"`
	BaseURL      string    `json:"baseUrl,omitempty"`
	Provider     string    `json:"modelProvider,omitempty"`
	Error        string    `json:"error,omitempty"`
	Flow         *FlowView `json:"flow,omitempty"`
}

type ClaudeSetupStatus struct {
	ClaudeInstalled bool      `json:"claudeInstalled"`
	OmpInstalled    bool      `json:"ompInstalled"`
	Connected       bool      `json:"connected"`
	Mode            string    `json:"mode"`
	OAuthPresent    bool      `json:"oauthPresent"`
	OmpPresent      bool      `json:"ompPresent"`
	ConfigDir       string    `json:"configDir,omitempty"`
	Account         string    `json:"account,omitempty"`
	APIKeySet       bool      `json:"apiKeySet"`
	APIKeyMask      string    `json:"apiKeyMask,omitempty"`
	Error           string    `json:"error,omitempty"`
	Flow            *FlowView `json:"flow,omitempty"`
}

type OmpSetupStatus struct {
	Installed   bool      `json:"installed"`
	Connected   bool      `json:"connected"`
	Profile     string    `json:"profile"`
	AuthPresent bool      `json:"authPresent"`
	Error       string    `json:"error,omitempty"`
	Flow        *FlowView `json:"flow,omitempty"`
}

type CloudSetupStatus struct {
	Enabled      bool   `json:"enabled"`
	StateRepo    string `json:"stateRepo,omitempty"`
	StateBranch  string `json:"stateBranch,omitempty"`
	WorkflowRepo string `json:"workflowRepo,omitempty"`
	WorkflowFile string `json:"workflowFile,omitempty"`
	GitHubOwner  string `json:"githubOwner,omitempty"`
	AskMode      string `json:"askMode,omitempty"`
	AgyOAuth     bool   `json:"agyOAuth"`
	WorkerReady  bool   `json:"workerReady"`
}

type StatusResponse struct {
	EnvFile    string            `json:"envFile"`
	NeedsSetup bool              `json:"needsSetup"`
	Cloud      *CloudSetupStatus `json:"cloud,omitempty"`
	GitHub     GitHubSetupStatus `json:"github"`
	Agy        AgySetupStatus    `json:"agy"`
	Omp        OmpSetupStatus    `json:"omp"`
	Claude     ClaudeSetupStatus `json:"claude"`
}

type TestResult struct {
	Provider string `json:"provider"`
	OK       bool   `json:"ok"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

type HarnessAvailability struct {
	Connected bool   `json:"connected"`
	Installed bool   `json:"installed"`
	Reason    string `json:"reason,omitempty"`
}

type FlowCmdFunc func(ctx context.Context, name string, args []string, env []string, stdin string) (stdout io.ReadCloser, stderr io.ReadCloser, wait func() error, err error)

type RunCmdFunc func(ctx context.Context, name string, args []string, env []string) (stdout, stderr string, err error)

type activeFlow struct {
	view      FlowView
	cancel    context.CancelFunc
	cancelled bool
	gen       uint64
}

type Manager struct {
	EnvFile         string
	RealHome        string
	LookPath        func(string) (string, error)
	CheckGitHubAuth func(context.Context) (ghrepo.AuthStatus, error)
	ListGitHubRepos func(context.Context, int) ([]ghrepo.Repo, error)
	StartFlowCmd    FlowCmdFunc
	RunCmd          RunCmdFunc
	SyncProcess     func(map[string]string, []string) error
	Environ         func() []string
	Clock           func() time.Time
	FlowTimeout     time.Duration
	AgyPollInterval time.Duration

	mu      sync.Mutex
	flows   map[string]*activeFlow
	nextGen uint64
}

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]+`),
	regexp.MustCompile(`AIza[A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`gh[opusr]_[A-Za-z0-9_]+`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]+`),
	regexp.MustCompile(`ya29\.[A-Za-z0-9._-]+`),
	regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._~+/=-]+`),
}

func RedactSecrets(text string, secrets ...string) string {
	out := text
	for _, s := range secrets {
		s = strings.TrimSpace(s)
		if len(s) >= 6 {
			out = strings.ReplaceAll(out, s, "[REDACTED]")
		}
	}
	for _, re := range secretPatterns {
		out = re.ReplaceAllString(out, "[REDACTED]")
	}
	return out
}

func (m *Manager) envPath() string {
	if m.EnvFile != "" {
		return m.EnvFile
	}
	return envfile.Path()
}

func (m *Manager) realHome() string {
	if m.RealHome != "" {
		return m.RealHome
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

func (m *Manager) now() time.Time {
	if m.Clock != nil {
		return m.Clock()
	}
	return time.Now()
}

func (m *Manager) flowTimeout() time.Duration {
	if m.FlowTimeout > 0 {
		return m.FlowTimeout
	}
	return 5 * time.Minute
}

func (m *Manager) agyPollInterval() time.Duration {
	if m.AgyPollInterval > 0 {
		return m.AgyPollInterval
	}
	return time.Second
}

func (m *Manager) lookPath(bin string) (string, error) {
	if m.LookPath != nil {
		return m.LookPath(bin)
	}
	return exec.LookPath(bin)
}

func (m *Manager) hasBinary(bin string) bool {
	_, err := m.lookPath(bin)
	return err == nil
}

func (m *Manager) environ() []string {
	if m.Environ != nil {
		return m.Environ()
	}
	return os.Environ()
}

func (m *Manager) syncProcess(set map[string]string, unset []string) error {
	if m.SyncProcess != nil {
		return m.SyncProcess(set, unset)
	}
	return envfile.SyncProcess(set, unset)
}

func (m *Manager) envMap() (map[string]string, error) {
	fromFile, err := envfile.ReadMap(m.envPath())
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(fromFile))
	maps.Copy(out, fromFile)
	for _, kv := range m.environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			out[k] = v
		}
	}
	return out, nil
}

func envSliceFromMap(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}
	return out
}

func knownSecrets(envMap map[string]string, extra ...string) []string {
	secrets := make([]string, 0, 4+len(extra))
	for _, k := range []string{"GEMINI_API_KEY", "ANTHROPIC_API_KEY", "GH_TOKEN", "GITHUB_TOKEN"} {
		if v := strings.TrimSpace(envMap[k]); v != "" {
			secrets = append(secrets, v)
		}
	}
	for _, s := range extra {
		if s = strings.TrimSpace(s); s != "" {
			secrets = append(secrets, s)
		}
	}
	return secrets
}

func (m *Manager) checkGitHubAuth(ctx context.Context) (ghrepo.AuthStatus, error) {
	if m.CheckGitHubAuth != nil {
		return m.CheckGitHubAuth(ctx)
	}
	return ghrepo.CheckAuthWith(ctx, nil)
}

func (m *Manager) listGitHubRepos(ctx context.Context, limit int) ([]ghrepo.Repo, error) {
	if m.ListGitHubRepos != nil {
		return m.ListGitHubRepos(ctx, limit)
	}
	return ghrepo.ListReposWith(ctx, nil, "", limit)
}

func (m *Manager) flowSnapshot(provider string) *FlowView {
	m.mu.Lock()
	defer m.mu.Unlock()
	af := m.flows[provider]
	if af == nil {
		return nil
	}
	cp := af.view
	return &cp
}

func (m *Manager) Close() {
	m.mu.Lock()
	var cancels []context.CancelFunc
	for _, af := range m.flows {
		if af != nil && af.view.State == FlowPending && af.cancel != nil {
			af.cancelled = true
			cancels = append(cancels, af.cancel)
		}
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func resolveOmpProfile(envMap map[string]string) string {
	switch p := strings.TrimSpace(envMap["T12_OMP_PROFILE"]); p {
	case "":
		return omprpc.WorkerProfile
	case "default":
		return ""
	default:
		return p
	}
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func agyTokenPaths(realHome string) []string {
	if realHome == "" {
		return nil
	}
	return []string{
		filepath.Join(realHome, ".gemini", "antigravity-cli", "antigravity-oauth-token"),
		filepath.Join(realHome, ".config", "antigravity", "credential-user-scope"),
	}
}

func agyOAuthFilesPresent(realHome string) bool {
	return slices.ContainsFunc(agyTokenPaths(realHome), fileExists)
}

func ompProfileDir(realHome, profile string) string {
	if realHome == "" {
		return ""
	}
	if profile == "" {
		return filepath.Join(realHome, ".omp", "agent")
	}
	return filepath.Join(realHome, ".omp", "profiles", profile)
}

func ompHostAuthPresent(realHome, profile string) bool {
	base := ompProfileDir(realHome, profile)
	if base == "" {
		return false
	}
	if fileExists(filepath.Join(base, "auth.json")) {
		return true
	}
	info, err := os.Stat(filepath.Join(base, "agent.db"))
	return err == nil && info.Size() > 0
}

func (m *Manager) githubStatus(ctx context.Context, secrets []string) GitHubSetupStatus {
	out := GitHubSetupStatus{
		Installed: m.hasBinary("gh"),
		Flow:      m.flowSnapshot("github"),
	}
	if !out.Installed {
		out.Error = "GitHub CLI (`gh`) is not installed on this host."
		return out
	}
	ghCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	st, err := m.checkGitHubAuth(ghCtx)
	if err != nil {
		out.Error = RedactSecrets(err.Error(), secrets...)
		return out
	}
	if !st.Authenticated {
		out.Error = RedactSecrets(st.Error, secrets...)
		return out
	}
	out.Connected = true
	out.Login = st.Login
	out.Name = st.Name
	if repos, rErr := m.listGitHubRepos(ghCtx, ghrepo.MaxLimit); rErr == nil {
		out.RepoCount = len(repos)
		out.RepoCountTrim = len(repos) >= ghrepo.MaxLimit
	}
	return out
}

func (m *Manager) agyStatus(envMap map[string]string, envErr error) AgySetupStatus {
	realHome := m.realHome()
	out := AgySetupStatus{
		Installed:    m.hasBinary("agy"),
		Mode:         "none",
		OAuthPresent: agyOAuthFilesPresent(realHome),
		Flow:         m.flowSnapshot("agy"),
	}
	if envErr != nil {
		out.Error = envErr.Error()
	}
	agyKey := strings.TrimSpace(envMap["GEMINI_API_KEY"])
	out.APIKeySet = agyKey != ""
	out.APIKeyMask = envfile.MaskSecret(agyKey)
	out.BaseURL = strings.TrimSpace(envMap["GOOGLE_GEMINI_BASE_URL"])
	provider, mpErr := agyrpc.ReadModelProvider(realHome)
	if mpErr != nil {
		if out.Error == "" {
			out.Error = mpErr.Error()
		}
	} else {
		out.Provider = provider
	}
	switch {
	case provider == "gemini" && out.APIKeySet:
		out.Mode = "api_key"
		out.Connected = true
	case out.OAuthPresent:
		out.Mode = "oauth"
		out.Connected = true
	case out.APIKeySet:
		if out.Error == "" {
			out.Error = "GEMINI_API_KEY is saved, but agy settings.json does not enable Gemini API key mode."
		}
	case provider == "gemini":
		out.Mode = "api_key"
		if out.Error == "" {
			out.Error = "agy is set to API key mode, but GEMINI_API_KEY is missing."
		}
	case !out.Installed && out.Error == "":
		out.Error = "`agy` CLI is not installed on this host."
	}
	return out
}

func (m *Manager) claudeStatus(ctx context.Context, envMap map[string]string, envErr error) ClaudeSetupStatus {
	realHome := m.realHome()
	out := ClaudeSetupStatus{
		ClaudeInstalled: m.hasBinary("claude"),
		OmpInstalled:    m.hasBinary("omp"),
		Mode:            "none",
		Flow:            m.flowSnapshot("claude"),
	}
	if envErr != nil {
		out.Error = envErr.Error()
	}
	claudeKey := strings.TrimSpace(envMap["ANTHROPIC_API_KEY"])
	out.APIKeySet = claudeKey != ""
	out.APIKeyMask = envfile.MaskSecret(claudeKey)
	cfgDir := strings.TrimSpace(envMap["CLAUDE_CONFIG_DIR"])
	if cfgDir == "" && realHome != "" {
		defaultCfg := filepath.Join(realHome, ".config", "t12", "claude")
		if dirExists(defaultCfg) {
			cfgDir = defaultCfg
		}
	}
	out.ConfigDir = cfgDir
	out.OmpPresent = ompHostAuthPresent(realHome, resolveOmpProfile(envMap))
	if out.ClaudeInstalled {
		oauthOK, account := m.probeClaudeAuth(ctx, envMap, cfgDir)
		out.OAuthPresent = oauthOK
		out.Account = account
	}
	claudeMode := strings.ToLower(strings.TrimSpace(envMap[ccrpc.AuthModeEnv]))
	switch {
	case claudeMode == "api_key":
		out.Mode = "api_key"
		out.Connected = out.APIKeySet
		if !out.Connected && out.Error == "" {
			out.Error = "Claude API key mode is active, but ANTHROPIC_API_KEY is missing."
		}
	case out.OAuthPresent:
		out.Mode = "oauth"
		out.Connected = true
	case out.OmpPresent:
		out.Mode = "omp"
		out.Connected = true
	case out.APIKeySet:
		if out.Error == "" {
			out.Error = "ANTHROPIC_API_KEY is saved, but API key mode is not enabled."
		}
	case !out.ClaudeInstalled && !out.OmpInstalled && out.Error == "":
		out.Error = "Neither `claude` nor `omp` is installed on this host."
	}
	return out
}

func (m *Manager) ompStatus(envMap map[string]string, envErr error) OmpSetupStatus {
	realHome := m.realHome()
	prof := resolveOmpProfile(envMap)
	label := prof
	if label == "" {
		label = "default"
	}
	out := OmpSetupStatus{
		Installed:   m.hasBinary("omp"),
		Profile:     label,
		AuthPresent: ompHostAuthPresent(realHome, prof),
		Flow:        m.flowSnapshot("omp"),
	}
	if envErr != nil {
		out.Error = envErr.Error()
	}
	out.Connected = out.Installed && out.AuthPresent
	if !out.Installed && out.Error == "" {
		out.Error = "`omp` CLI is not installed on this host."
	}
	return out
}

func (m *Manager) Status(ctx context.Context) StatusResponse {
	envMap, envErr := m.envMap()
	if envErr != nil {
		envMap = map[string]string{}
	}
	secrets := knownSecrets(envMap)
	res := StatusResponse{
		EnvFile: m.envPath(),
		GitHub:  m.githubStatus(ctx, secrets),
		Agy:     m.agyStatus(envMap, envErr),
		Omp:     m.ompStatus(envMap, envErr),
		Claude:  m.claudeStatus(ctx, envMap, envErr),
	}
	res.NeedsSetup = !res.GitHub.Connected || (!res.Agy.Connected && !res.Omp.Connected && !res.Claude.Connected)
	return res
}

func (m *Manager) HarnessStatus(ctx context.Context) map[string]HarnessAvailability {
	envMap, envErr := m.envMap()
	if envErr != nil {
		envMap = map[string]string{}
	}
	agy := m.agyStatus(envMap, envErr)
	omp := m.ompStatus(envMap, envErr)
	cCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	claude := m.claudeStatus(cCtx, envMap, envErr)

	reasonOr := func(errStr, fallback string) string {
		if strings.TrimSpace(errStr) != "" {
			return errStr
		}
		return fallback
	}
	out := map[string]HarnessAvailability{
		"agy": {
			Connected: agy.Connected,
			Installed: agy.Installed,
		},
		"omp": {
			Connected: omp.Connected,
			Installed: omp.Installed,
		},
		"claude": {
			Connected: claude.Connected,
			Installed: claude.ClaudeInstalled || claude.OmpInstalled,
		},
	}
	if !agy.Connected {
		item := out["agy"]
		item.Reason = reasonOr(agy.Error, "Connect agy in Connections.")
		out["agy"] = item
	}
	if !omp.Connected {
		item := out["omp"]
		item.Reason = reasonOr(omp.Error, "Connect omp in Connections.")
		out["omp"] = item
	}
	if !claude.Connected {
		item := out["claude"]
		item.Reason = reasonOr(claude.Error, "Connect Claude Code in Connections.")
		out["claude"] = item
	}
	return out
}

func (m *Manager) probeClaudeAuth(ctx context.Context, envMap map[string]string, cfgDir string) (bool, string) {
	cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	env := ccrpc.Environ(envSliceFromMap(envMap))
	if cfgDir != "" {
		env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "CLAUDE_CONFIG_DIR=") })
		env = append(env, "CLAUDE_CONFIG_DIR="+cfgDir)
	}
	stdout, stderr, err := m.runCmd(cCtx, "claude", []string{"auth", "status", "--json"}, env)
	trimmed := strings.TrimSpace(stdout)
	if trimmed != "" {
		var parsed struct {
			LoggedIn bool   `json:"loggedIn"`
			Email    string `json:"email"`
		}
		if jErr := json.Unmarshal([]byte(trimmed), &parsed); jErr == nil {
			return parsed.LoggedIn, strings.TrimSpace(parsed.Email)
		}
	}
	if err != nil {
		return false, ""
	}
	if strings.Contains(strings.ToLower(stdout+stderr), "logged in") {
		return true, ""
	}
	return false, ""
}
