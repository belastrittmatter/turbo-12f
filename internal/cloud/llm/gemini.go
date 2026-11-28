package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

const defaultGeminiBase = "https://generativelanguage.googleapis.com"

func sanitizeGeminiSchema(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			switch k {
			case "additionalProperties", "$schema":
				continue
			case "minItems", "maxItems":
				if n, ok := val.(int); ok && n == 0 {
					continue
				}
				if f, ok := val.(float64); ok && f == 0 {
					continue
				}
			}
			out[k] = sanitizeGeminiSchema(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = sanitizeGeminiSchema(item)
		}
		return out
	default:
		return v
	}
}

func callGemini(ctx context.Context, client *http.Client, cfg Config, spec omprpc.Spec, history []any) (providerResponse, []any, error) {
	if len(history) == 0 {
		parts := make([]map[string]any, 0, 1+len(spec.Images))
		for _, img := range spec.Images {
			parts = append(parts, map[string]any{
				"inlineData": map[string]any{
					"mimeType": img.MIMEType,
					"data":     base64.StdEncoding.EncodeToString(img.Data),
				},
			})
		}
		parts = append(parts, map[string]any{"text": spec.Prompt})
		history = append(history, map[string]any{"role": "user", "parts": parts})
	}

	decls := make([]map[string]any, 0, len(spec.HostTools))
	allowed := make([]string, 0, len(spec.HostTools))
	for _, t := range spec.HostTools {
		name, _ := t["name"].(string)
		allowed = append(allowed, name)
		decls = append(decls, map[string]any{
			"name":        name,
			"description": t["description"],
			"parameters":  sanitizeGeminiSchema(t["parameters"]),
		})
	}

	payload := map[string]any{
		"contents": history,
	}
	if spec.SystemPrompt != "" {
		payload["systemInstruction"] = map[string]any{
			"parts": []map[string]any{{"text": spec.SystemPrompt}},
		}
	}
	if len(decls) > 0 {
		payload["tools"] = []map[string]any{{"functionDeclarations": decls}}
		payload["toolConfig"] = map[string]any{
			"functionCallingConfig": map[string]any{
				"mode":                 "ANY",
				"allowedFunctionNames": allowed,
			},
		}
	}

	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = defaultGeminiBase
	}
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent?key=%s",
		base, url.PathEscape(cfg.Model), url.QueryEscape(cfg.APIKey))

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return providerResponse{}, history, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return providerResponse{}, history, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return providerResponse{}, history, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return providerResponse{}, history, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		return providerResponse{}, history, fmt.Errorf("%w: gemini HTTP %d: %s", errRateLimited, resp.StatusCode, string(raw))
	}
	if resp.StatusCode >= 400 {
		return providerResponse{}, history, fmt.Errorf("gemini HTTP %d: %s", resp.StatusCode, string(raw))
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Role  string           `json:"role"`
				Parts []map[string]any `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount        int `json:"promptTokenCount"`
			CandidatesTokenCount    int `json:"candidatesTokenCount"`
			CachedContentTokenCount int `json:"cachedContentTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return providerResponse{}, history, err
	}

	usage := omprpc.ModelUsage{
		Model:     cfg.Model,
		Input:     parsed.UsageMetadata.PromptTokenCount,
		Output:    parsed.UsageMetadata.CandidatesTokenCount,
		CacheRead: parsed.UsageMetadata.CachedContentTokenCount,
	}
	usage.CostUSD = omprpc.EstimateCostUSD(usage)
	out := providerResponse{
		rawFrame: json.RawMessage(raw),
		usage:    usage,
	}
	if len(parsed.Candidates) > 0 {
		content := parsed.Candidates[0].Content
		if content.Role == "" {
			content.Role = "model"
		}
		history = append(history, map[string]any{"role": content.Role, "parts": content.Parts})
		for _, part := range content.Parts {
			if txt, ok := part["text"].(string); ok {
				out.text += txt
			}
			if fc, ok := part["functionCall"].(map[string]any); ok && out.toolName == "" {
				out.toolName, _ = fc["name"].(string)
				out.toolArgs, _ = fc["args"].(map[string]any)
			}
		}
	}
	return out, history, nil
}
