package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

type Config struct {
	Provider string
	Model    string
	Thinking string
	APIKey   string
	BaseURL  string
	HTTP     *http.Client
}

type providerResponse struct {
	toolName  string
	toolArgs  map[string]any
	toolID    string
	text      string
	usage     omprpc.ModelUsage
	rawFrame  any
}

type turnFeedback struct {
	callID  string
	name    string
	ok      bool
	message string
}

var errRateLimited = errors.New("rate limited")

func ResolveConfig(cfg Config) Config {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		switch {
		case strings.TrimSpace(os.Getenv("T12_CLOUD_LLM_PROVIDER")) != "":
			provider = strings.ToLower(strings.TrimSpace(os.Getenv("T12_CLOUD_LLM_PROVIDER")))
		case strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")) != "" && strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) == "":
			provider = "anthropic"
		case strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "":
			provider = "gemini"
		case strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")) != "":
			provider = "anthropic"
		}
	}
	cfg.Provider = provider
	if cfg.APIKey == "" {
		switch provider {
		case "anthropic":
			cfg.APIKey = strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
		case "gemini":
			cfg.APIKey = strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
		}
	}
	if cfg.Model == "" {
		cfg.Model = strings.TrimSpace(os.Getenv("T12_CLOUD_LLM_MODEL"))
	}
	if cfg.Model == "" {
		switch provider {
		case "anthropic":
			cfg.Model = "claude-sonnet-4-5"
		case "gemini":
			cfg.Model = "gemini-2.5-pro"
		}
	}
	return cfg
}

func NewSession(cfg Config) func(omprpc.Spec) omprpc.Outcome {
	cfg = ResolveConfig(cfg)
	return func(spec omprpc.Spec) omprpc.Outcome {
		if cfg.Provider == "" || cfg.APIKey == "" {
			return omprpc.Outcome{
				Status: omprpc.StatusError,
				Detail: "no cloud LLM API key is configured (set GEMINI_API_KEY or ANTHROPIC_API_KEY)",
			}
		}
		timeout := spec.Timeout
		if timeout <= 0 {
			timeout = 55 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		maxTurns := spec.MaxTurns
		if maxTurns <= 0 {
			maxTurns = 8
		}
		maxRejections := spec.MaxRejections
		if maxRejections <= 0 {
			maxRejections = omprpc.DefaultMaxRejections
		}
		nudge := spec.Nudge
		if nudge == "" {
			nudge = omprpc.DefaultNudge
		}

		client := cfg.HTTP
		if client == nil {
			client = &http.Client{Timeout: timeout}
		}

		var out omprpc.Outcome
		var nudged bool
		var rejections int
		var history []any

		for turn := 1; turn <= maxTurns; turn++ {
			out.Turns = turn
			var resp providerResponse
			var err error
			switch cfg.Provider {
			case "anthropic":
				resp, history, err = callAnthropic(ctx, client, cfg, spec, history)
			case "gemini":
				resp, history, err = callGemini(ctx, client, cfg, spec, history)
			default:
				return omprpc.Outcome{Status: omprpc.StatusError, Detail: "unsupported cloud LLM provider: " + cfg.Provider}
			}
			appendTranscript(spec.Transcript, "in", resp.rawFrame)
			if err != nil {
				if errors.Is(err, errRateLimited) {
					out.Status = omprpc.StatusRateLimited
					out.Detail = err.Error()
					return out
				}
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					out.Status = omprpc.StatusTimeout
					out.Detail = ctx.Err().Error()
					return out
				}
				out.Status = omprpc.StatusError
				out.Detail = err.Error()
				return out
			}
			if resp.usage.Model != "" {
				out.Usage = append(out.Usage, resp.usage)
			}
			if resp.toolName == "" {
				if !nudged {
					nudged = true
					history = appendUserText(cfg.Provider, history, nudge)
					continue
				}
				out.Status = omprpc.StatusNoCall
				out.Detail = strings.TrimSpace(resp.text)
				return out
			}

			ok, msg, final := true, "accepted", true
			if spec.OnCall != nil {
				ok, msg, final = spec.OnCall(resp.toolName, resp.toolArgs)
			}
			out.Calls = append(out.Calls, omprpc.Call{
				Tool:    resp.toolName,
				Args:    resp.toolArgs,
				OK:      ok,
				Message: msg,
			})
			if ok && final {
				out.Status = omprpc.StatusAccepted
				return out
			}
			if !ok && final {
				out.Status = omprpc.StatusRejected
				out.Detail = msg
				return out
			}
			if !ok {
				rejections++
				if rejections >= maxRejections {
					out.Status = omprpc.StatusRejected
					out.Detail = msg
					return out
				}
			}
			fb := turnFeedback{callID: resp.toolID, name: resp.toolName, ok: ok, message: msg}
			history = appendToolResult(cfg.Provider, history, fb)
		}
		out.Status = omprpc.StatusTurnCap
		return out
	}
}

func appendTranscript(path, dir string, frame any) {
	if path == "" || frame == nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	line, err := json.Marshal(map[string]any{"dir": dir, "frame": frame})
	if err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
}
