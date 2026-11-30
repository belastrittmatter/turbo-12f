package docs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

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

// CallSocket asks the forwarder listening on socket to run one context7 tool and returns its text. The HTTP request
// is made by `t12-adapter context7 call`: the core links no HTTP client.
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
	in, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	adapter, err := adapterPath()
	if err != nil {
		return "", err
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, adapter, Server, "call", "--socket", socket, "--tool", tool)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(in), &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.String(), errors.New(msg)
		}
		return stdout.String(), fmt.Errorf("t12-adapter %s call: %w", Server, err)
	}
	return stdout.String(), nil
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
