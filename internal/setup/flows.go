package setup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/procgroup"
)

var (
	ansiRe       = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	deviceCodeRe = regexp.MustCompile(`\b([A-Z0-9]{4}-[A-Z0-9]{4})\b`)
	httpsURLRe   = regexp.MustCompile(`https://[^\s"'<>]+`)
	ompProfileRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

func (m *Manager) runCmd(ctx context.Context, name string, args []string, env []string) (string, string, error) {
	if m.RunCmd != nil {
		return m.RunCmd(ctx, name, args, env)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return stdout.String(), stderr.String(), ctx.Err()
	}
	return stdout.String(), stderr.String(), err
}

func (m *Manager) startFlowCmd(ctx context.Context, name string, args []string, env []string, stdin string) (io.ReadCloser, io.ReadCloser, func() error, error) {
	if m.StartFlowCmd != nil {
		return m.StartFlowCmd(ctx, name, args, env, stdin)
	}
	return osStartFlowCmd(ctx, name, args, env, stdin)
}

func osStartFlowCmd(ctx context.Context, name string, args []string, env []string, stdin string) (io.ReadCloser, io.ReadCloser, func() error, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, nil, nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		return nil, nil, nil, err
	}
	cmd := exec.Command(name, args...)
	if env != nil {
		cmd.Env = env
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		errR.Close()
		errW.Close()
		return nil, nil, nil, err
	}
	inR.Close()
	outW.Close()
	errW.Close()
	procgroup.Track(cmd.Process.Pid)
	if stdin != "" {
		_, _ = io.WriteString(inW, stdin)
	}
	_ = inW.Close()
	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		case <-stopWatch:
		}
	}()
	wait := func() error {
		wErr := cmd.Wait()
		close(stopWatch)
		procgroup.Untrack(cmd.Process.Pid)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return wErr
	}
	return outR, errR, wait, nil
}

func (m *Manager) setFlow(provider string, af *activeFlow) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.flows == nil {
		m.flows = map[string]*activeFlow{}
	}
	prev := m.flows[provider]
	var prevCancel context.CancelFunc
	if prev != nil && prev.view.State == FlowPending && prev.cancel != nil {
		prev.cancelled = true
		prevCancel = prev.cancel
	}
	m.nextGen++
	af.gen = m.nextGen
	m.flows[provider] = af
	if prevCancel != nil {
		go prevCancel()
	}
	return af.gen
}

func (m *Manager) updateFlow(provider string, gen uint64, fn func(v *FlowView)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	af := m.flows[provider]
	if af == nil || af.gen != gen {
		return
	}
	fn(&af.view)
	af.view.UpdatedAt = m.now().UTC().Format(time.RFC3339)
}

func (m *Manager) isCancelled(provider string, gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	af := m.flows[provider]
	return af != nil && af.gen == gen && af.cancelled
}

func (m *Manager) CancelFlow(provider string) FlowView {
	m.mu.Lock()
	af := m.flows[provider]
	if af == nil {
		m.mu.Unlock()
		return FlowView{Provider: provider, State: FlowIdle}
	}
	var cancel context.CancelFunc
	if af.view.State == FlowPending {
		af.cancelled = true
		cancel = af.cancel
		af.view.State = FlowCancelled
		af.view.Message = "Sign-in cancelled."
		af.view.Error = ""
		af.view.UpdatedAt = m.now().UTC().Format(time.RFC3339)
	}
	cp := af.view
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return cp
}

func parseLineTokens(rawLine string) (urlStr, code string) {
	clean := ansiRe.ReplaceAllString(rawLine, "")
	if m := deviceCodeRe.FindStringSubmatch(clean); m != nil {
		code = m[1]
	}
	if u := httpsURLRe.FindString(clean); u != "" {
		urlStr = strings.TrimRight(u, ".,);]}`")
	}
	return urlStr, code
}

func stripEnvKeys(env []string, drop ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(drop, k)
	})
}

func withoutSSH(env []string) []string {
	return stripEnvKeys(env, "SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY")
}

type flowResult struct {
	summary string
	err     error
}

func (m *Manager) watchFlowPipes(provider string, gen uint64, stdout, stderr io.Reader, wait func() error, secrets []string) <-chan flowResult {
	var tailMu sync.Mutex
	var lines []string
	var readWG sync.WaitGroup
	consume := func(r io.Reader) {
		defer readWG.Done()
		if r == nil {
			return
		}
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			line := sc.Text()
			clean := strings.TrimSpace(ansiRe.ReplaceAllString(line, ""))
			if clean != "" {
				tailMu.Lock()
				if len(lines) >= 40 {
					lines = lines[1:]
				}
				lines = append(lines, clean)
				tailMu.Unlock()
			}
			urlStr, code := parseLineTokens(line)
			if urlStr != "" || code != "" {
				m.updateFlow(provider, gen, func(v *FlowView) {
					if v.State != FlowPending {
						return
					}
					if code != "" && v.UserCode == "" {
						v.UserCode = code
					}
					if urlStr != "" && v.VerificationURL == "" {
						v.VerificationURL = urlStr
					}
				})
			}
		}
	}
	readWG.Add(2)
	go consume(stdout)
	go consume(stderr)

	doneCh := make(chan flowResult, 1)
	go func() {
		readWG.Wait()
		wErr := wait()
		tailMu.Lock()
		summary := RedactSecrets(strings.Join(lines, "\n"), secrets...)
		tailMu.Unlock()
		doneCh <- flowResult{summary: summary, err: wErr}
	}()
	return doneCh
}

func (m *Manager) finishFlowFailure(provider string, gen uint64, flowCtx context.Context, res flowResult, expiredMsg string, secrets []string) {
	lower := strings.ToLower(res.summary + " " + res.err.Error())
	state := FlowFailed
	errMsg := RedactSecrets(res.err.Error(), secrets...)
	if res.summary != "" {
		errMsg = res.summary
	}
	if errors.Is(res.err, context.DeadlineExceeded) || errors.Is(flowCtx.Err(), context.DeadlineExceeded) ||
		strings.Contains(lower, "expired") || strings.Contains(lower, "timed out") {
		state = FlowExpired
		errMsg = expiredMsg
	}
	m.updateFlow(provider, gen, func(v *FlowView) {
		if v.State == FlowCancelled {
			return
		}
		v.State = state
		v.Error = errMsg
		v.Message = ""
	})
}

func (m *Manager) markFlowSucceeded(provider string, gen uint64, msg string) {
	m.updateFlow(provider, gen, func(v *FlowView) {
		if v.State == FlowCancelled {
			return
		}
		v.State = FlowSucceeded
		v.Error = ""
		v.Message = msg
	})
}

func (m *Manager) requireBinary(bin string) error {
	if _, err := m.lookPath(bin); err != nil {
		return fmt.Errorf("%w: `%s` is not installed on this host", ErrUnavailable, bin)
	}
	return nil
}

func (m *Manager) startFlow(provider, bin, commandHint, initialMsg string) (context.Context, context.CancelFunc, uint64, error) {
	if err := m.requireBinary(bin); err != nil {
		return nil, nil, 0, err
	}
	flowCtx, cancel := context.WithTimeout(context.Background(), m.flowTimeout())
	nowStr := m.now().UTC().Format(time.RFC3339)
	af := &activeFlow{
		view: FlowView{
			Provider:  provider,
			State:     FlowPending,
			Command:   commandHint,
			Message:   initialMsg,
			StartedAt: nowStr,
			UpdatedAt: nowStr,
		},
		cancel: cancel,
	}
	gen := m.setFlow(provider, af)
	return flowCtx, cancel, gen, nil
}

func (m *Manager) failFlowStart(provider string, gen uint64, cancel context.CancelFunc, err error, secrets []string) (FlowView, error) {
	cancel()
	msg := RedactSecrets(err.Error(), secrets...)
	m.updateFlow(provider, gen, func(v *FlowView) {
		v.State = FlowFailed
		v.Error = msg
		v.Message = ""
	})
	return *m.flowSnapshot(provider), fmt.Errorf("start %s sign-in: %w", provider, err)
}

func (m *Manager) streamFlow(provider, bin string, args, env []string, stdin string, commandHint, initialMsg string, onSuccess func(context.Context) string, secrets []string) (FlowView, error) {
	flowCtx, cancel, gen, err := m.startFlow(provider, bin, commandHint, initialMsg)
	if err != nil {
		return FlowView{}, err
	}
	stdout, stderr, wait, err := m.startFlowCmd(flowCtx, bin, args, env, stdin)
	if err != nil {
		return m.failFlowStart(provider, gen, cancel, err, secrets)
	}
	doneCh := m.watchFlowPipes(provider, gen, stdout, stderr, wait, secrets)
	go func() {
		defer cancel()
		res := <-doneCh
		if m.isCancelled(provider, gen) {
			return
		}
		if res.err == nil {
			msg := "Connected."
			if onSuccess != nil {
				if custom := strings.TrimSpace(onSuccess(context.Background())); custom != "" {
					msg = custom
				}
			}
			m.markFlowSucceeded(provider, gen, msg)
			return
		}
		m.finishFlowFailure(provider, gen, flowCtx, res, "Sign-in code or browser session expired. Retry to start a fresh sign-in.", secrets)
	}()

	return *m.flowSnapshot(provider), nil
}

func (m *Manager) StartGitHubOAuth() (FlowView, error) {
	envMap, err := m.envMap()
	if err != nil {
		return FlowView{}, err
	}
	secrets := knownSecrets(envMap)
	env := stripEnvKeys(envSliceFromMap(envMap), "GH_TOKEN", "GITHUB_TOKEN", "BROWSER", "GH_BROWSER")
	env = append(env, "BROWSER=false", "GH_BROWSER=false")
	return m.streamFlow(
		"github",
		"gh",
		[]string{"auth", "login", "--hostname", "github.com", "--git-protocol", "https", "--web"},
		env,
		"\n",
		"gh auth login --hostname github.com --git-protocol https --web",
		"Copy the one-time code, open github.com/login/device, and approve access.",
		func(ctx context.Context) string {
			setupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			_, _, _ = m.runCmd(setupCtx, "gh", []string{"auth", "setup-git"}, env)
			return "GitHub connected."
		},
		secrets,
	)
}

type fileStamp struct {
	exists  bool
	size    int64
	modNano int64
	sha     string
}

func statStamp(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return fileStamp{}
	}
	data, _ := os.ReadFile(path)
	sum := sha256.Sum256(data)
	return fileStamp{
		exists:  true,
		size:    info.Size(),
		modNano: info.ModTime().UnixNano(),
		sha:     hex.EncodeToString(sum[:]),
	}
}

func snapshotPaths(paths []string) map[string]fileStamp {
	out := make(map[string]fileStamp, len(paths))
	for _, p := range paths {
		out[p] = statStamp(p)
	}
	return out
}

func snapshotAgyTokens(realHome string) map[string]fileStamp {
	return snapshotPaths(agyTokenPaths(realHome))
}

func ompAuthPaths(realHome, profile string) []string {
	base := ompProfileDir(realHome, profile)
	if base == "" {
		return nil
	}
	return []string{
		filepath.Join(base, "auth.json"),
		filepath.Join(base, "agent.db"),
	}
}

func ompAuthChanged(realHome, profile string, before map[string]fileStamp) bool {
	base := ompProfileDir(realHome, profile)
	if base == "" {
		return false
	}
	authPath := filepath.Join(base, "auth.json")
	if cur := statStamp(authPath); cur.exists && cur != before[authPath] {
		return true
	}
	dbPath := filepath.Join(base, "agent.db")
	curDB := statStamp(dbPath)
	return curDB.exists && curDB.size > 0 && curDB != before[dbPath]
}

func agyTokensChanged(realHome string, before map[string]fileStamp) bool {
	for _, p := range agyTokenPaths(realHome) {
		cur := statStamp(p)
		if cur.exists && cur != before[p] {
			return true
		}
	}
	return false
}

func (m *Manager) StartAgyOAuth() (FlowView, error) {
	realHome := m.realHome()
	if realHome == "" {
		return FlowView{}, errors.New("could not locate user home directory for agy credentials")
	}
	if err := m.requireBinary("agy"); err != nil {
		return FlowView{}, err
	}
	before := snapshotAgyTokens(realHome)
	if err := m.SetAgyMode("oauth"); err != nil {
		return FlowView{}, err
	}
	envMap, err := m.envMap()
	if err != nil {
		return FlowView{}, err
	}
	secrets := knownSecrets(envMap)
	env := withoutSSH(stripEnvKeys(envSliceFromMap(envMap), "GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL"))
	flowCtx, cancel, gen, err := m.startFlow(
		"agy",
		"agy",
		"env -u SSH_CONNECTION -u SSH_CLIENT -u SSH_TTY agy",
		"Complete Google sign-in for agy in your browser (or run the SSH-safe command in a terminal on this machine).",
	)
	if err != nil {
		return FlowView{}, err
	}
	stdout, stderr, wait, err := m.startFlowCmd(flowCtx, "agy", []string{}, env, "")
	if err != nil {
		return m.failFlowStart("agy", gen, cancel, err, secrets)
	}
	doneCh := m.watchFlowPipes("agy", gen, stdout, stderr, wait, secrets)

	go func() {
		defer cancel()
		ticker := time.NewTicker(m.agyPollInterval())
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if m.isCancelled("agy", gen) {
					return
				}
				if agyTokensChanged(realHome, before) {
					m.markFlowSucceeded("agy", gen, "agy OAuth credentials active.")
					return
				}
			case res := <-doneCh:
				if m.isCancelled("agy", gen) {
					return
				}
				if agyTokensChanged(realHome, before) || (res.err == nil && agyOAuthFilesPresent(realHome)) {
					m.markFlowSucceeded("agy", gen, "agy OAuth credentials active.")
					return
				}
				if res.err == nil {
					m.markFlowSucceeded("agy", gen, "agy sign-in finished.")
					return
				}
				m.finishFlowFailure("agy", gen, flowCtx, res, "agy sign-in timed out. Run the SSH-safe command in a terminal or retry.", secrets)
				return
			}
		}
	}()

	return *m.flowSnapshot("agy"), nil
}

func (m *Manager) resolvedClaudeConfigDir(envMap map[string]string) (string, error) {
	if d := strings.TrimSpace(envMap["CLAUDE_CONFIG_DIR"]); d != "" {
		return d, nil
	}
	home := m.realHome()
	if home == "" {
		return "", errors.New("could not locate user home directory for CLAUDE_CONFIG_DIR")
	}
	return filepath.Join(home, ".config", "t12", "claude"), nil
}

func (m *Manager) StartClaudeOAuth() (FlowView, error) {
	if err := m.requireBinary("claude"); err != nil {
		return FlowView{}, err
	}
	if err := m.SetClaudeMode("oauth"); err != nil {
		return FlowView{}, err
	}
	envMap, err := m.envMap()
	if err != nil {
		return FlowView{}, err
	}
	cfgDir, err := m.resolvedClaudeConfigDir(envMap)
	if err != nil {
		return FlowView{}, err
	}
	secrets := knownSecrets(envMap)
	env := ccrpc.Environ(envSliceFromMap(envMap))
	env = stripEnvKeys(env, "CLAUDE_CONFIG_DIR")
	env = append(env, "CLAUDE_CONFIG_DIR="+cfgDir)
	return m.streamFlow(
		"claude",
		"claude",
		[]string{"auth", "login"},
		env,
		"",
		fmt.Sprintf("CLAUDE_CONFIG_DIR=%s claude auth login", cfgDir),
		"Open the Claude sign-in link in your browser to connect your Anthropic account.",
		func(ctx context.Context) string {
			return "Claude OAuth connected."
		},
		secrets,
	)
}

func validateSecretInput(label, raw string) (string, error) {
	val := strings.TrimSpace(raw)
	if val == "" {
		return "", fmt.Errorf("%w: %s is required", ErrBadInput, label)
	}
	if strings.ContainsAny(val, " \t\n\r\x00") {
		return "", fmt.Errorf("%w: %s cannot contain spaces or newlines", ErrBadInput, label)
	}
	if strings.Contains(val, `"`) && strings.Contains(val, `'`) {
		return "", fmt.Errorf("%w: %s contains unsupported quotes", ErrBadInput, label)
	}
	return val, nil
}

func (m *Manager) SaveAgyAPIKey(apiKey, baseURL string) error {
	key, err := validateSecretInput("Gemini API key", apiKey)
	if err != nil {
		return err
	}
	trimmedURL := strings.TrimSpace(baseURL)
	if trimmedURL != "" {
		u, uErr := url.Parse(trimmedURL)
		if uErr != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(trimmedURL, " \t\n\r\x00") {
			return fmt.Errorf("%w: Gemini base URL must be a valid https:// URL", ErrBadInput)
		}
	}
	realHome := m.realHome()
	if realHome == "" {
		return errors.New("could not locate user home directory for agy settings")
	}
	m.CancelFlow("agy")
	setVars := map[string]string{"GEMINI_API_KEY": key}
	var unsetVars []string
	if trimmedURL != "" {
		setVars["GOOGLE_GEMINI_BASE_URL"] = trimmedURL
	} else {
		unsetVars = append(unsetVars, "GOOGLE_GEMINI_BASE_URL")
	}
	if err := envfile.Update(m.envPath(), setVars, unsetVars); err != nil {
		return err
	}
	if err := m.syncProcess(setVars, unsetVars); err != nil {
		return err
	}
	return agyrpc.SetModelProvider(realHome, "gemini")
}

func (m *Manager) SetAgyMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "oauth" {
		return fmt.Errorf("%w: agy mode switch only accepts oauth (save an API key to use api_key mode)", ErrBadInput)
	}
	realHome := m.realHome()
	if realHome == "" {
		return errors.New("could not locate user home directory for agy settings")
	}
	m.CancelFlow("agy")
	unsetVars := []string{"GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL"}
	if err := envfile.Update(m.envPath(), nil, unsetVars); err != nil {
		return err
	}
	if err := m.syncProcess(nil, unsetVars); err != nil {
		return err
	}
	return agyrpc.SetModelProvider(realHome, "")
}

func (m *Manager) SaveClaudeAPIKey(apiKey string) error {
	key, err := validateSecretInput("Anthropic API key", apiKey)
	if err != nil {
		return err
	}
	m.CancelFlow("claude")
	setVars := map[string]string{
		ccrpc.AuthModeEnv:   "api_key",
		"ANTHROPIC_API_KEY": key,
	}
	if err := envfile.Update(m.envPath(), setVars, nil); err != nil {
		return err
	}
	return m.syncProcess(setVars, nil)
}

func (m *Manager) SetOmpProfile(profile string) error {
	p := strings.TrimSpace(profile)
	if p == "" {
		p = omprpc.WorkerProfile
	}
	if !ompProfileRe.MatchString(p) {
		return fmt.Errorf("%w: omp profile name must use letters, digits, ., _, or -", ErrBadInput)
	}
	m.CancelFlow("omp")
	var setVars map[string]string
	var unsetVars []string
	if p == omprpc.WorkerProfile {
		unsetVars = []string{"T12_OMP_PROFILE"}
	} else {
		setVars = map[string]string{"T12_OMP_PROFILE": p}
	}
	if err := envfile.Update(m.envPath(), setVars, unsetVars); err != nil {
		return err
	}
	return m.syncProcess(setVars, unsetVars)
}

func (m *Manager) StartOmpLogin() (FlowView, error) {
	realHome := m.realHome()
	if realHome == "" {
		return FlowView{}, errors.New("could not locate user home directory for omp credentials")
	}
	envMap, err := m.envMap()
	if err != nil {
		return FlowView{}, err
	}
	prof := resolveOmpProfile(envMap)
	cmdHint := "omp"
	if prof != "" {
		cmdHint = "omp --profile " + prof
	}
	before := snapshotPaths(ompAuthPaths(realHome, prof))
	flowCtx, cancel, gen, err := m.startFlow(
		"omp",
		"omp",
		cmdHint,
		fmt.Sprintf("Run `%s` in a terminal, type `/login`, and sign in. Status updates once credentials are saved.", cmdHint),
	)
	if err != nil {
		return FlowView{}, err
	}
	go func() {
		defer cancel()
		ticker := time.NewTicker(m.agyPollInterval())
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if m.isCancelled("omp", gen) {
					return
				}
				if ompAuthChanged(realHome, prof, before) {
					m.markFlowSucceeded("omp", gen, "omp credentials active.")
					return
				}
			case <-flowCtx.Done():
				if m.isCancelled("omp", gen) {
					return
				}
				if ompAuthChanged(realHome, prof, before) {
					m.markFlowSucceeded("omp", gen, "omp credentials active.")
					return
				}
				m.updateFlow("omp", gen, func(v *FlowView) {
					if v.State == FlowCancelled {
						return
					}
					v.State = FlowExpired
					v.Error = "omp sign-in timed out. Run `" + cmdHint + "`, use /login, or retry."
					v.Message = ""
				})
				return
			}
		}
	}()
	return *m.flowSnapshot("omp"), nil
}

func (m *Manager) SetClaudeMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "oauth" {
		return fmt.Errorf("%w: claude mode switch only accepts oauth (save an API key to use api_key mode)", ErrBadInput)
	}
	envMap, err := m.envMap()
	if err != nil {
		return err
	}
	cfgDir, err := m.resolvedClaudeConfigDir(envMap)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		return fmt.Errorf("create CLAUDE_CONFIG_DIR: %w", err)
	}
	m.CancelFlow("claude")
	setVars := map[string]string{
		ccrpc.AuthModeEnv:   "oauth",
		"CLAUDE_CONFIG_DIR": cfgDir,
	}
	unsetVars := []string{"ANTHROPIC_API_KEY"}
	if err := envfile.Update(m.envPath(), setVars, unsetVars); err != nil {
		return err
	}
	return m.syncProcess(setVars, unsetVars)
}

func cmdFailure(provider, stdout, stderr string, err error, secrets []string) TestResult {
	detail := strings.TrimSpace(stderr)
	if detail == "" {
		detail = strings.TrimSpace(stdout)
	}
	if detail == "" {
		detail = err.Error()
	}
	return TestResult{Provider: provider, OK: false, Error: RedactSecrets(detail, secrets...)}
}

func (m *Manager) TestProvider(ctx context.Context, provider string) (TestResult, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	envMap, envErr := m.envMap()
	if envErr != nil {
		return TestResult{Provider: provider, OK: false, Error: envErr.Error()}, nil
	}
	secrets := knownSecrets(envMap)

	switch provider {
	case "github":
		ghCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		gh := m.githubStatus(ghCtx, secrets)
		if !gh.Connected {
			msg := gh.Error
			if msg == "" {
				msg = "GitHub is not connected yet."
			}
			return TestResult{Provider: "github", OK: false, Error: RedactSecrets(msg, secrets...)}, nil
		}
		suffix := ""
		if gh.RepoCountTrim {
			suffix = "+"
		}
		return TestResult{
			Provider: "github",
			OK:       true,
			Message:  fmt.Sprintf("Connected as @%s (%d%s repositories visible).", gh.Login, gh.RepoCount, suffix),
		}, nil

	case "agy":
		agy := m.agyStatus(envMap, nil)
		if !agy.Installed {
			return TestResult{Provider: "agy", OK: false, Error: "`agy` is not installed on this host."}, nil
		}
		if !agy.Connected {
			msg := agy.Error
			if msg == "" {
				msg = "agy has no active OAuth or Gemini API key configuration."
			}
			return TestResult{Provider: "agy", OK: false, Error: RedactSecrets(msg, secrets...)}, nil
		}
		aCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		env := withoutSSH(envSliceFromMap(envMap))
		stdout, stderr, err := m.runCmd(aCtx, "agy", []string{"--model", "gemini-4-neon", "--effort", "low", "-p", "Reply with the single word: ready"}, env)
		if err != nil {
			return cmdFailure("agy", stdout, stderr, err, secrets), nil
		}
		return TestResult{Provider: "agy", OK: true, Message: "agy responded cleanly using " + agy.Mode + "."}, nil

	case "omp":
		omp := m.ompStatus(envMap, nil)
		if !omp.Installed {
			return TestResult{Provider: "omp", OK: false, Error: "`omp` is not installed on this host."}, nil
		}
		if !omp.Connected {
			msg := omp.Error
			if msg == "" {
				msg = fmt.Sprintf("omp has no saved credentials for profile %s.", omp.Profile)
			}
			return TestResult{Provider: "omp", OK: false, Error: RedactSecrets(msg, secrets...)}, nil
		}
		oCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		args := []string{"-p", "--model", "anthropic/claude-sonnet-5-5", "Reply with the single word: ready"}
		if prof := resolveOmpProfile(envMap); prof != "" {
			args = append([]string{"--profile", prof}, args...)
		}
		stdout, stderr, err := m.runCmd(oCtx, "omp", args, envSliceFromMap(envMap))
		if err != nil {
			return cmdFailure("omp", stdout, stderr, err, secrets), nil
		}
		return TestResult{Provider: "omp", OK: true, Message: "omp responded cleanly using profile " + omp.Profile + "."}, nil

	case "claude":
		claude := m.claudeStatus(ctx, envMap, nil)
		if !claude.Connected {
			msg := claude.Error
			if msg == "" {
				msg = "Claude has no active OAuth, API key, or omp session."
			}
			return TestResult{Provider: "claude", OK: false, Error: RedactSecrets(msg, secrets...)}, nil
		}
		cCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		if claude.ClaudeInstalled && (claude.Mode == "api_key" || claude.Mode == "oauth") {
			env := ccrpc.Environ(envSliceFromMap(envMap))
			if claude.Mode == "api_key" {
				scratch, err := os.MkdirTemp("", "t12-claude-test-")
				if err != nil {
					return TestResult{Provider: "claude", OK: false, Error: err.Error()}, nil
				}
				defer os.RemoveAll(scratch)
				env = stripEnvKeys(env, "CLAUDE_CONFIG_DIR")
				env = append(env, "CLAUDE_CONFIG_DIR="+scratch, "ANTHROPIC_API_KEY="+envMap["ANTHROPIC_API_KEY"])
			} else if claude.ConfigDir != "" {
				env = stripEnvKeys(env, "CLAUDE_CONFIG_DIR")
				env = append(env, "CLAUDE_CONFIG_DIR="+claude.ConfigDir)
			}
			stdout, stderr, err := m.runCmd(cCtx, "claude", []string{"-p", "Reply with the single word: ready", "--output-format", "text", "--max-turns", "1"}, env)
			if err != nil {
				return cmdFailure("claude", stdout, stderr, err, secrets), nil
			}
			return TestResult{Provider: "claude", OK: true, Message: "Claude Code responded cleanly using " + claude.Mode + "."}, nil
		}
		if claude.OmpInstalled && claude.OmpPresent {
			args := []string{"-p", "--model", "anthropic/claude-sonnet-5-5", "Reply with the single word: ready"}
			if prof := resolveOmpProfile(envMap); prof != "" {
				args = append([]string{"--profile", prof}, args...)
			}
			stdout, stderr, err := m.runCmd(cCtx, "omp", args, envSliceFromMap(envMap))
			if err != nil {
				return cmdFailure("claude", stdout, stderr, err, secrets), nil
			}
			return TestResult{Provider: "claude", OK: true, Message: "omp responded cleanly with Claude."}, nil
		}
		return TestResult{Provider: "claude", OK: false, Error: "No compatible `claude` or `omp` binary found to test."}, nil

	default:
		return TestResult{}, fmt.Errorf("%w: unknown provider %q", ErrBadInput, provider)
	}
}
