package ccrpc

import (
	"slices"
	"strings"
)

var toolNames = map[string]string{"read": "Read", "grep": "Grep", "find": "Glob", "glob": "Glob",
	"edit": "Edit", "write": "Write", "bash": "Bash"}

type Options struct {
	Model, Effort, SystemPrompt, MaxBudgetUSD, Settings string
	Tools                                               []string
}

// Argv allows the host tools (mcp__t12__*) always: -p has no one to ask, and the host judges each call itself.
func Argv(cmd []string, o Options) []string {
	var tools []string
	for _, t := range o.Tools {
		if name, ok := toolNames[t]; ok && !slices.Contains(tools, name) {
			tools = append(tools, name)
		}
	}
	argv := append(slices.Clone(cmd), "-p", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--setting-sources", "", "--strict-mcp-config", "--tools", strings.Join(tools, ","),
		"--allowedTools", "mcp__"+Server, "--disable-slash-commands")
	for _, flag := range []struct{ name, value string }{
		{"--system-prompt", o.SystemPrompt}, {"--model", strings.TrimPrefix(o.Model, "anthropic/")},
		{"--effort", o.Effort}, {"--max-budget-usd", o.MaxBudgetUSD}, {"--settings", o.Settings},
	} {
		if flag.value != "" {
			argv = append(argv, flag.name, flag.value)
		}
	}
	return argv
}

func Effort(thinking string) string {
	if slices.Contains([]string{"low", "medium", "high", "xhigh", "max"}, thinking) {
		return thinking
	}
	return ""
}
