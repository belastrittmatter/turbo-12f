package llm

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

func TestGeminiSessionRejectThenAcceptAndImages(t *testing.T) {
	calls := 0
	var seenInlineMime string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(raw, &req)
		if calls == 1 {
			contents := req["contents"].([]any)
			parts := contents[0].(map[string]any)["parts"].([]any)
			seenInlineMime = parts[0].(map[string]any)["inlineData"].(map[string]any)["mimeType"].(string)
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"context_turn","args":{"bad":true}}}]}}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5}}`))
			return
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"context_turn","args":{"ok":true}}}]}}],"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":8}}`))
	}))
	defer srv.Close()

	run := NewSession(Config{Provider: "gemini", Model: "gemini-2.5-pro", APIKey: "k", BaseURL: srv.URL})
	out := run(omprpc.Spec{
		SystemPrompt: "sys",
		Prompt:       "hi",
		Images:       []omprpc.Image{{Name: "shot.png", MIMEType: "image/png", Data: []byte("pngbytes")}},
		HostTools: []map[string]any{{
			"name":        "context_turn",
			"description": "turn",
			"parameters":  map[string]any{"type": "object", "additionalProperties": false},
		}},
		MaxTurns:      4,
		MaxRejections: 3,
		OnCall: func(name string, args map[string]any) (bool, string, bool) {
			if args["ok"] == true {
				return true, "accepted", true
			}
			return false, "fix field", false
		},
	})
	if out.Status != omprpc.StatusAccepted || out.Turns != 2 || len(out.Calls) != 2 {
		t.Fatalf("out = %+v", out)
	}
	if seenInlineMime != "image/png" {
		t.Fatalf("seenInlineMime = %q", seenInlineMime)
	}
	if len(out.Usage) != 2 || out.Usage[0].CostUSD <= 0 || out.Usage[1].CostUSD <= 0 {
		t.Fatalf("expected positive estimated CostUSD on gemini usage, got %+v", out.Usage)
	}
}

func TestAnthropicSessionAcceptAndRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("x-api-key"), "limit") {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_error"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"model":"claude-sonnet-4-5","content":[{"type":"tool_use","id":"tu_1","name":"context_turn","input":{"message":"hello"}}],"usage":{"input_tokens":12,"output_tokens":7}}`))
	}))
	defer srv.Close()

	run := NewSession(Config{Provider: "anthropic", Model: "claude-sonnet-4-5", APIKey: "ok", BaseURL: srv.URL})
	out := run(omprpc.Spec{
		Prompt:    "build a blog",
		HostTools: []map[string]any{{"name": "context_turn", "description": "turn", "parameters": map[string]any{"type": "object"}}},
		OnCall:    func(name string, args map[string]any) (bool, string, bool) { return true, "accepted", true },
	})
	if out.Status != omprpc.StatusAccepted || out.Usage[0].Input != 12 || out.Usage[0].CostUSD <= 0 {
		t.Fatalf("out = %+v", out)
	}

	limited := NewSession(Config{Provider: "anthropic", Model: "claude-sonnet-4-5", APIKey: "limit", BaseURL: srv.URL})(omprpc.Spec{Prompt: "hi"})
	if limited.Status != omprpc.StatusRateLimited {
		t.Fatalf("limited = %+v", limited)
	}
}
