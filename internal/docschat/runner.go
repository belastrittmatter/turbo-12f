package docschat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/procgroup"
)

const (
	defaultGeminiBaseURL = "https://generativelanguage.googleapis.com"
	maxStderrBytes       = 64 << 10
)

var (
	ErrRateLimited = errors.New("upstream rate limited")
	rateLimitedRe  = regexp.MustCompile(`(?i)\b(?:429|529)\b|resource_exhausted|rate[ _-]?limit|overloaded|too many requests|quota exceeded`)
)

type Runner interface {
	Provider() string
	Run(ctx context.Context, model, thinking, prompt string) (string, error)
}

type geminiThinkingConfig struct {
	ThinkingLevel string `json:"thinkingLevel"`
}

type geminiGenConfig struct {
	ResponseMimeType string                `json:"responseMimeType"`
	ResponseSchema   json.RawMessage       `json:"responseSchema"`
	ThinkingConfig   *geminiThinkingConfig `json:"thinkingConfig,omitempty"`
}

type geminiPart struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	Contents         []geminiContent `json:"contents"`
	GenerationConfig geminiGenConfig `json:"generationConfig"`
}

type geminiErrorResponse struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

type geminiGenerateResponse struct {
	Candidates []struct {
		Content geminiContent `json:"content"`
	} `json:"candidates"`
}

type agyUserMessage struct {
	Event   string `json:"event"`
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}

type agyResult struct {
	Status           string          `json:"status"`
	Error            string          `json:"error"`
	Response         string          `json:"response"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

type agyFrame struct {
	Event  string     `json:"event"`
	Result *agyResult `json:"result"`
}

type cappedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	cap int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.cap - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = b.buf.Write(p[:rem])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type GeminiRunner struct {
	APIKey  string
	BaseURL string
	Client  *http.Client
}

func (r *GeminiRunner) Provider() string { return "gemini" }

func (r *GeminiRunner) Run(ctx context.Context, model, thinking, prompt string) (string, error) {
	if strings.TrimSpace(r.APIKey) == "" {
		return "", errors.New("missing Gemini API key")
	}
	if strings.TrimSpace(model) == "" {
		model = DefaultModel
	}
	base := strings.TrimRight(strings.TrimSpace(r.BaseURL), "/")
	if base == "" {
		base = defaultGeminiBaseURL
	}
	genCfg := geminiGenConfig{
		ResponseMimeType: "application/json",
		ResponseSchema:   replySchemaRaw,
	}
	if level := strings.ToUpper(strings.TrimSpace(thinking)); level != "" {
		genCfg.ThinkingConfig = &geminiThinkingConfig{ThinkingLevel: level}
	}
	payload := geminiRequest{
		Contents: []geminiContent{
			{
				Role:  "user",
				Parts: []geminiPart{{Text: prompt}},
			},
		},
		GenerationConfig: genCfg,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", base, url.PathEscape(model))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", r.APIKey)

	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 529 {
		return "", fmt.Errorf("%w: status %d", ErrRateLimited, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errResp geminiErrorResponse
		_ = json.Unmarshal(respBytes, &errResp)
		if rateLimitedRe.MatchString(errResp.Error.Message) {
			return "", fmt.Errorf("%w: %s", ErrRateLimited, errResp.Error.Message)
		}
		if strings.TrimSpace(errResp.Error.Message) == "" && rateLimitedRe.Match(respBytes) {
			return "", fmt.Errorf("%w: status %d", ErrRateLimited, resp.StatusCode)
		}
		return "", fmt.Errorf("gemini status %d", resp.StatusCode)
	}
	var out geminiGenerateResponse
	if err := json.Unmarshal(respBytes, &out); err != nil {
		return "", fmt.Errorf("decode gemini response: %w", err)
	}
	if len(out.Candidates) == 0 {
		return "", errors.New("empty candidates from gemini")
	}
	var text strings.Builder
	for _, part := range out.Candidates[0].Content.Parts {
		if part.Thought {
			continue
		}
		text.WriteString(part.Text)
	}
	res := strings.TrimSpace(text.String())
	if res == "" {
		return "", errors.New("empty text from gemini")
	}
	return res, nil
}

type AgyRunner struct {
	AgyCmd   []string
	BunBin   string
	RealHome string
	Environ  []string
	Warn     io.Writer
}

func (r *AgyRunner) Provider() string { return "agy" }

func (r *AgyRunner) Run(ctx context.Context, model, thinking, prompt string) (string, error) {
	if strings.TrimSpace(model) == "" {
		model = DefaultModel
	}
	bun := strings.TrimSpace(r.BunBin)
	if bun == "" {
		var err error
		if bun, err = exec.LookPath("bun"); err != nil {
			return "", errors.New("agy docs chat requires bun on PATH for guard hook")
		}
	}
	tmpDir, err := os.MkdirTemp("", "t12-docschat-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	ws := filepath.Join(tmpDir, "ws")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		return "", err
	}
	hookPath, err := extractAgyGuard(tmpDir)
	if err != nil {
		return "", err
	}
	schemaPath := filepath.Join(tmpDir, "schema.json")
	if err := os.WriteFile(schemaPath, replySchemaRaw, 0o600); err != nil {
		return "", err
	}

	envSrc := r.Environ
	if envSrc == nil {
		envSrc = os.Environ()
	}
	scratchHome := filepath.Join(tmpDir, "home")
	sessionEnv, err := agyrpc.PrepareSession(agyrpc.HomeSpec{
		ScratchHome:   scratchHome,
		RealHome:      r.RealHome,
		BunBin:        bun,
		GuardHookPath: hookPath,
		Warn:          r.Warn,
	}, envSrc, map[string]string{
		"T12_ROLE_KIND": "analyzer",
		"T12_WORKTREE":  ws,
	})
	if err != nil {
		return "", err
	}

	cmdParts := r.AgyCmd
	if len(cmdParts) == 0 {
		cmdParts = []string{"agy"}
	}
	argv := make([]string, 0, len(cmdParts)+14)
	argv = append(argv, cmdParts...)
	argv = append(argv,
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--json-schema", schemaPath,
		"--disable-slash-commands",
		"--settings", agyrpc.Settings(nil, nil),
		"--model", model,
	)
	if effort := agyrpc.Effort(thinking); effort != "" {
		argv = append(argv, "--effort", effort)
	}
	argv = append(argv, "-p=")

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = ws
	cmd.Env = sessionEnv
	cmd.WaitDelay = 2 * time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderrBuf := &cappedBuffer{cap: maxStderrBytes}
	cmd.Stderr = stderrBuf

	msg := agyUserMessage{Event: "user"}
	msg.Message.Content = prompt
	userMsg, err := json.Marshal(msg)
	if err != nil {
		return "", err
	}

	if err := cmd.Start(); err != nil {
		return "", err
	}
	pid := cmd.Process.Pid
	procgroup.Track(pid)

	writeErrCh := make(chan error, 1)
	go func() {
		_, wErr := stdin.Write(append(userMsg, '\n'))
		cErr := stdin.Close()
		if wErr == nil {
			wErr = cErr
		}
		writeErrCh <- wErr
	}()

	var resultText string
	var resultErr string
	br := bufio.NewReader(stdout)
	for {
		line, readErr := br.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			var frame agyFrame
			if json.Unmarshal([]byte(trimmed), &frame) == nil && frame.Event == "result" && frame.Result != nil {
				if frame.Result.Status == "ERROR" {
					resultErr = strings.TrimSpace(frame.Result.Error)
				} else if s := decodeStructuredOutput(frame.Result.StructuredOutput); s != "" {
					resultText = s
				} else if frame.Result.Response != "" {
					resultText = strings.TrimSpace(frame.Result.Response)
				}
			}
		}
		if readErr != nil {
			break
		}
	}

	waitErr := cmd.Wait()
	procgroup.Untrack(pid)
	writeErr := <-writeErrCh
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	stderrText := strings.TrimSpace(stderrBuf.String())
	if resultErr != "" {
		if rateLimitedRe.MatchString(resultErr) || rateLimitedRe.MatchString(stderrText) {
			return "", fmt.Errorf("%w: %s", ErrRateLimited, resultErr)
		}
		return "", errors.New(resultErr)
	}
	if resultText != "" {
		return resultText, nil
	}
	if rateLimitedRe.MatchString(stderrText) {
		return "", fmt.Errorf("%w: %s", ErrRateLimited, stderrText)
	}
	if waitErr != nil {
		return "", waitErr
	}
	if writeErr != nil {
		return "", writeErr
	}
	return "", errors.New("agy returned no result")
}

func extractAgyGuard(tmpDir string) (string, error) {
	guardDir := filepath.Join(tmpDir, "guard")
	hookPath := filepath.Join(guardDir, "agy", "guard-hook.ts")
	files := [][2]string{
		{"adapters/omp/guard.ts", filepath.Join(guardDir, "omp", "guard.ts")},
		{"adapters/agy/guard-hook.ts", hookPath},
	}
	for _, entry := range files {
		text, err := fs.ReadFile(factory.Files, entry[0])
		if err != nil {
			return "", fmt.Errorf("read %s: %w", entry[0], err)
		}
		if err := os.MkdirAll(filepath.Dir(entry[1]), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(entry[1], text, 0o600); err != nil {
			return "", err
		}
	}
	return hookPath, nil
}

func decodeStructuredOutput(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s)
	}
	return string(trimmed)
}

func NewDefaultRunner() Runner {
	return newRunnerFromEnv(os.Environ(), exec.LookPath)
}

func newRunnerFromEnv(environ []string, lookPath func(string) (string, error)) Runner {
	envMap := environMap(environ)
	provider := strings.ToLower(strings.TrimSpace(envMap["T12_DOCS_CHAT_PROVIDER"]))
	key := strings.TrimSpace(envMap["GEMINI_API_KEY"])
	baseURL := strings.TrimSpace(envMap["GOOGLE_GEMINI_BASE_URL"])
	switch provider {
	case "off", "disabled", "none":
		return nil
	case "agy":
		return defaultAgyRunner(envMap, lookPath, false)
	case "gemini":
		if key != "" {
			return &GeminiRunner{APIKey: key, BaseURL: baseURL}
		}
		return nil
	default:
		if key != "" {
			return &GeminiRunner{APIKey: key, BaseURL: baseURL}
		}
		return defaultAgyRunner(envMap, lookPath, true)
	}
}

func defaultAgyRunner(envMap map[string]string, lookPath func(string) (string, error), requireAuth bool) Runner {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	agyPath, err := lookPath("agy")
	if err != nil || agyPath == "" {
		return nil
	}
	bunPath, err := lookPath("bun")
	if err != nil || bunPath == "" {
		return nil
	}
	realHome := strings.TrimSpace(envMap["HOME"])
	if requireAuth && !hasAgyAuth(realHome, envMap) {
		return nil
	}
	return &AgyRunner{
		AgyCmd:   []string{agyPath},
		BunBin:   bunPath,
		RealHome: realHome,
	}
}

func hasAgyAuth(realHome string, envMap map[string]string) bool {
	if realHome != "" {
		for _, p := range []string{
			filepath.Join(realHome, ".gemini", "antigravity-cli", "antigravity-oauth-token"),
			filepath.Join(realHome, ".config", "antigravity", "credential-user-scope"),
		} {
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return true
			}
		}
		if strings.TrimSpace(envMap["GEMINI_API_KEY"]) != "" && settingsUseGemini(filepath.Join(realHome, ".gemini", "antigravity-cli", "settings.json")) {
			return true
		}
	}
	adc := strings.TrimSpace(envMap["AGY_ADC_AUTH"])
	if strings.EqualFold(adc, "true") || adc == "1" {
		if strings.TrimSpace(envMap["GOOGLE_APPLICATION_CREDENTIALS"]) != "" {
			return true
		}
		if realHome != "" {
			adcFile := filepath.Join(realHome, ".config", "gcloud", "application_default_credentials.json")
			if info, err := os.Stat(adcFile); err == nil && !info.IsDir() {
				return true
			}
		}
	}
	return false
}

func settingsUseGemini(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var cfg struct {
		ModelProvider string `json:"modelProvider"`
	}
	return json.Unmarshal(data, &cfg) == nil && cfg.ModelProvider == "gemini"
}

func environMap(environ []string) map[string]string {
	m := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}
