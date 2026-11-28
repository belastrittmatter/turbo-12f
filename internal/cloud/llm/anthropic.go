package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

const defaultAnthropicBase = "https://api.anthropic.com"

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicBlock struct {
	Type      string         `json:"type"`
	Text      string         `json:"text,omitempty"`
	ID        string         `json:"id,omitempty"`
	Name      string         `json:"name,omitempty"`
	Input     map[string]any `json:"input,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
	Content   string         `json:"content,omitempty"`
	IsError   bool           `json:"is_error,omitempty"`
	Source    *struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source,omitempty"`
}

func callAnthropic(ctx context.Context, client *http.Client, cfg Config, spec omprpc.Spec, history []any) (providerResponse, []any, error) {
	if len(history) == 0 {
		blocks := make([]anthropicBlock, 0, 1+len(spec.Images))
		for _, img := range spec.Images {
			blocks = append(blocks, anthropicBlock{
				Type: "image",
				Source: &struct {
					Type      string `json:"type"`
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				}{
					Type:      "base64",
					MediaType: img.MIMEType,
					Data:      base64.StdEncoding.EncodeToString(img.Data),
				},
			})
		}
		blocks = append(blocks, anthropicBlock{Type: "text", Text: spec.Prompt})
		history = append(history, anthropicMessage{Role: "user", Content: blocks})
	}

	tools := make([]map[string]any, 0, len(spec.HostTools))
	for _, t := range spec.HostTools {
		tools = append(tools, map[string]any{
			"name":         t["name"],
			"description":  t["description"],
			"input_schema": t["parameters"],
		})
	}
	payload := map[string]any{
		"model":      cfg.Model,
		"max_tokens": 8192,
		"messages":   history,
	}
	if spec.SystemPrompt != "" {
		payload["system"] = spec.SystemPrompt
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		if len(tools) == 1 {
			payload["tool_choice"] = map[string]any{"type": "tool", "name": tools[0]["name"]}
		} else {
			payload["tool_choice"] = map[string]any{"type": "any"}
		}
	}

	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = defaultAnthropicBase
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return providerResponse{}, history, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(bodyBytes))
	if err != nil {
		return providerResponse{}, history, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", cfg.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := client.Do(req)
	if err != nil {
		return providerResponse{}, history, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return providerResponse{}, history, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 529 {
		return providerResponse{}, history, fmt.Errorf("%w: anthropic HTTP %d: %s", errRateLimited, resp.StatusCode, string(raw))
	}
	if resp.StatusCode >= 400 {
		return providerResponse{}, history, fmt.Errorf("anthropic HTTP %d: %s", resp.StatusCode, string(raw))
	}

	var parsed struct {
		Model   string           `json:"model"`
		Content []anthropicBlock `json:"content"`
		Usage   struct {
			InputTokens              int `json:"input_tokens"`
			OutputTokens             int `json:"output_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return providerResponse{}, history, err
	}

	history = append(history, anthropicMessage{Role: "assistant", Content: parsed.Content})
	usage := omprpc.ModelUsage{
		Model:      parsed.Model,
		Input:      parsed.Usage.InputTokens,
		Output:     parsed.Usage.OutputTokens,
		CacheRead:  parsed.Usage.CacheReadInputTokens,
		CacheWrite: parsed.Usage.CacheCreationInputTokens,
	}
	usage.CostUSD = omprpc.EstimateCostUSD(usage)
	out := providerResponse{
		rawFrame: json.RawMessage(raw),
		usage:    usage,
	}
	for _, blk := range parsed.Content {
		switch blk.Type {
		case "text":
			out.text += blk.Text
		case "tool_use":
			if out.toolName == "" {
				out.toolName = blk.Name
				out.toolArgs = blk.Input
				out.toolID = blk.ID
			}
		}
	}
	return out, history, nil
}

func appendUserText(provider string, history []any, text string) []any {
	switch provider {
	case "anthropic":
		return append(history, anthropicMessage{Role: "user", Content: text})
	case "gemini":
		return append(history, map[string]any{
			"role":  "user",
			"parts": []map[string]any{{"text": text}},
		})
	default:
		return history
	}
}

func appendToolResult(provider string, history []any, fb turnFeedback) []any {
	switch provider {
	case "anthropic":
		return append(history, anthropicMessage{
			Role: "user",
			Content: []anthropicBlock{{
				Type:      "tool_result",
				ToolUseID: fb.callID,
				Content:   fb.message,
				IsError:   !fb.ok,
			}},
		})
	case "gemini":
		return append(history, map[string]any{
			"role": "user",
			"parts": []map[string]any{{
				"functionResponse": map[string]any{
					"name": fb.name,
					"response": map[string]any{
						"ok":      fb.ok,
						"message": fb.message,
					},
				},
			}},
		})
	default:
		return history
	}
}
