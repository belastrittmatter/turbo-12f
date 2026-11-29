package omprpc

import (
	"os"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// DisabledProviders are the omp discovery providers a worker session switches off: every one that
// reads instructions (AGENTS.md, CLAUDE.md, GEMINI.md, copilot-instructions.md, SYSTEM.md), rules,
// MCP servers, plugins, hooks, tools or commands from the project repo or from the user's own
// files. omp's ids are the ones in its context-files doc; `ssh-json` (ssh hosts, no tool of a
// worker reads them) and `builtin-defaults` (omp's own rules, neither the repo's nor the user's)
// stay. The setting is a whole-provider switch: what a provider contributes besides context files
// goes with it.
var DisabledProviders = []string{
	"native", "omp-plugins", "claude", "agent-plugins", "codex", "agents", "claude-plugins", "gemini",
	"opencode", "cursor", "windsurf", "cline", "github", "vscode", "agents-md", "claude-md",
	"custom-context", "mcp-json",
}

// skillProviders are the omp skill sources that could add a skill the profile did not pin.
var skillProviders = []string{"enableAgentsUser", "enableAgentsProject", "enableClaudeUser",
	"enableClaudeProject", "enablePiUser", "enablePiProject"}

// Skills are the pinned skills a session mounts: where each is mounted and its name.
type Skills struct {
	Dirs, Names []string
}

// Overlay is the one omp `--config` overlay of a session. It always turns the providers of
// DisabledProviders off and lets the guard's tool_call handler wait for a command approval.
// With skills it also loads exactly those and turns every skill source off; without, the
// session passes --no-skills. omp replaces an array a higher layer sets, so a second overlay
// would drop one of the two lists: there is one file. JSON strings and lists are valid YAML.
func Overlay(skills *Skills) ([]byte, error) {
	providers, err := store.Canonical(DisabledProviders)
	if err != nil {
		return nil, err
	}
	lines := []string{"disabledProviders: " + string(providers), "extensionHandlers:",
		"  toolCallTimeoutMs: " + strconv.FormatInt(approvals.HookTimeout.Milliseconds(), 10)}
	if skills != nil {
		dirs, err := store.Canonical(skills.Dirs)
		if err != nil {
			return nil, err
		}
		names, err := store.Canonical(skills.Names)
		if err != nil {
			return nil, err
		}
		lines = append(lines, "skills:", "  customDirectories: "+string(dirs), "  includeSkills: "+string(names))
		for _, key := range skillProviders {
			lines = append(lines, "  "+key+": false")
		}
	}
	return []byte(strings.Join(lines, "\n") + "\n"), nil
}

// WriteOverlay writes Overlay(skills) to path.
func WriteOverlay(path string, skills *Skills) error {
	text, err := Overlay(skills)
	if err != nil {
		return err
	}
	return os.WriteFile(path, text, 0o600)
}
