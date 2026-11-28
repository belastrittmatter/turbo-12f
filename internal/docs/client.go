package docs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

func HostTools() []map[string]any {
	return []map[string]any{
		{
			"name":        "resolve-library-id",
			"label":       "resolve-library-id",
			"description": "Resolve a library or package name into a context7 library ID before calling query-docs.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"libraryName": map[string]any{"type": "string", "description": "Library or package name to look up."},
					"query":       map[string]any{"type": "string", "description": "Optional question or topic to rank matches."},
				},
				"required": []string{"libraryName"},
			},
		},
		{
			"name":        "query-docs",
			"label":       "query-docs",
			"description": "Fetch current documentation for a resolved context7 library ID.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"libraryId": map[string]any{"type": "string", "description": "Exact context7 library ID (e.g. /honojs/hono)."},
					"query":     map[string]any{"type": "string", "description": "Specific API, symbol, or usage question."},
				},
				"required": []string{"libraryId", "query"},
			},
		},
	}
}

func IsTool(name string) bool {
	return slices.Contains(Tools, name)
}

func CallSocket(ctx context.Context, socket, tool string, args map[string]any) (string, error) {
	if socket == "" {
		return "", errors.New("context7 socket path is empty")
	}
	if !IsTool(tool) {
		return "", fmt.Errorf("unsupported context7 tool %q", tool)
	}
	if args == nil {
		args = map[string]any{}
	}
	reqBody, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  map[string]any{"name": tool, "arguments": args},
	})
	if err != nil {
		return "", err
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(dctx, "unix", socket)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 30 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+Server+"/mcp", bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("context7 request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", fmt.Errorf("reading context7 reply: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return "", fmt.Errorf("context7 HTTP %d: %s", resp.StatusCode, msg)
	}
	msg, err := decodeRPCMessage(body, resp.Header.Get("Content-Type"))
	if err != nil {
		return "", err
	}
	if len(msg.Error) > 0 && string(msg.Error) != "null" {
		var rpcErr struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(msg.Error, &rpcErr) == nil && rpcErr.Message != "" {
			return "", errors.New(rpcErr.Message)
		}
		return "", errors.New(string(msg.Error))
	}
	var res struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(msg.Result, &res); err != nil {
		return string(msg.Result), nil
	}
	var texts []string
	for _, c := range res.Content {
		if c.Type == "text" && c.Text != "" {
			texts = append(texts, c.Text)
		}
	}
	text := strings.Join(texts, "\n")
	if text == "" {
		text = string(msg.Result)
	}
	if res.IsError {
		return text, errors.New(text)
	}
	return text, nil
}

type rpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

func decodeRPCMessage(body []byte, ctype string) (rpcResponse, error) {
	if !strings.HasPrefix(ctype, "text/event-stream") {
		var out rpcResponse
		if err := json.Unmarshal(bytes.TrimSpace(body), &out); err != nil {
			return rpcResponse{}, fmt.Errorf("invalid context7 JSON: %w", err)
		}
		return out, nil
	}
	var last rpcResponse
	found := false
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimRight(line, "\r")
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}
		var msg rpcResponse
		if err := json.Unmarshal([]byte(data), &msg); err == nil {
			last = msg
			found = true
		}
	}
	if !found {
		return rpcResponse{}, errors.New("context7 event stream had no JSON-RPC payload")
	}
	return last, nil
}

func Attach(spec *omprpc.Spec, socket string) {
	if spec == nil || socket == "" {
		return
	}
	tools := HostTools()
	combined := make([]map[string]any, 0, len(spec.HostTools)+len(tools))
	combined = append(combined, spec.HostTools...)
	combined = append(combined, tools...)
	spec.HostTools = combined

	prev := spec.OnCall
	spec.OnCall = func(name string, args map[string]any) (bool, string, bool) {
		if IsTool(name) {
			text, err := CallSocket(context.Background(), socket, name, args)
			if err != nil {
				return true, "context7 error: " + err.Error(), false
			}
			return true, text, false
		}
		if prev == nil {
			return false, "unknown tool " + name, false
		}
		return prev(name, args)
	}
}
