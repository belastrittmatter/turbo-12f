// Package agyrpc drives one `agy --input-format stream-json --output-format stream-json`
// worker session over NDJSON on stdin/stdout, reusing omprpc's Spec and Outcome contract.
package agyrpc

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/docs"
)

type Options struct {
	Model      string
	Thinking   string
	SchemaPath string
	Settings   string
	// LogFile is where agy writes its own log (--log-file). The driver reads the model API errors agy retries
	// silently from it; "" leaves agy's default log.
	LogFile string
}

// Settings is a session's `--settings` JSON. agy runs a shell command only when the guard hook
// rewrote it into the lane cage: the one allow rule is `command` for the cage's program (exec[0],
// absolute), so a raw command is refused headless. agy never matches an `unsandboxed` rule, so the
// hook's BypassSandbox rewrite rests on that `command` rule. toolPermission is set because the
// operator's own settings.json may say `always-proceed`, which loosens agy's sandbox. denyWrite are
// paths agy's file tools must not write (agy honours them for its in-process tools). `--settings`
// replaces only the lists it names, so all three are set. With no exec the session runs no command.
func Settings(exec []string, denyWrite []string) string {
	allow := []string{}
	if len(exec) > 0 {
		allow = append(allow, "command(regex:^"+regexp.QuoteMeta(shellSingleQuote(exec[0]))+` [\s\S]*)`)
	}
	deny := []string{}
	for _, p := range denyWrite {
		deny = append(deny, "write_file("+p+")")
	}
	b, _ := json.Marshal(map[string]any{
		"toolPermission": "request-review",
		"permissions":    map[string]any{"allow": allow, "deny": deny, "ask": []string{}},
	})
	return string(b)
}

const DocsTimeoutSeconds = 20

const DocsEnv = "T12_DOCS"

// WithDocs readies a session's settings (Settings' output) and env for the docs forwarder at socket: the docs
// tools are allowed (agy asks before an MCP tool no rule covers, and a headless session cannot answer) and the
// guard is told to let them through. With no socket nothing changes.
func WithDocs(socket, settings string, env map[string]string) (string, error) {
	if socket == "" {
		return settings, nil
	}
	var s map[string]any
	if err := json.Unmarshal([]byte(settings), &s); err != nil {
		return "", fmt.Errorf("agy settings: %w", err)
	}
	perms, _ := s["permissions"].(map[string]any)
	if perms == nil {
		return "", fmt.Errorf("agy settings have no permissions")
	}
	allow, _ := perms["allow"].([]any)
	perms["allow"] = append(allow, "mcp("+docs.Server+"/*)")
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	env[DocsEnv] = docs.Server
	return string(b), nil
}

// Effort maps turbo-12f's thinking levels to `agy --effort` levels (low|medium|high|xhigh|max).
func Effort(thinking string) string {
	switch thinking {
	case "off", "minimal", "low":
		return "low"
	case "medium", "high", "xhigh", "max":
		return thinking
	default:
		return ""
	}
}

// Argv builds the agy command line for a headless stream-json worker session.
// `-p=` is passed with explicit `=` so Go's flag parser does not consume a following `--flag`.
// `--mode accept-edits` lets agy's file tools edit the workspace headless; commands follow opts.Settings.
func Argv(cmd []string, opts Options) []string {
	settings := opts.Settings
	if settings == "" {
		settings = Settings(nil, nil)
	}
	argv := append(slices.Clone(cmd),
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--json-schema", opts.SchemaPath,
		"--mode", "accept-edits",
		"--settings", settings,
		"--disable-slash-commands",
		"-p=",
	)
	if opts.Model != "" {
		argv = append(argv, "--model", opts.Model)
	}
	if effort := Effort(opts.Thinking); effort != "" {
		argv = append(argv, "--effort", effort)
	}
	if opts.LogFile != "" {
		argv = append(argv, "--log-file", opts.LogFile)
	}
	return argv
}
