package drive

import (
	"fmt"
	"sort"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// ContextMarker ends the prompt text of `t12 context`; the context JSON follows on the next lines.
const ContextMarker = "--- context (JSON) ---"

// Context is the decoded JSON of `t12 context` (numbers are json.Number).
type Context = map[string]any

// ContextJSON is the context JSON after the last marker line. The marker must end the line: a
// context string (a carried patch, a prompt quoting this code) can hold the marker text, but JSON
// escapes its newlines, so only the real marker line is followed by a raw one.
func ContextJSON(stdout string) (Context, error) {
	i := strings.LastIndex(stdout, ContextMarker+"\n")
	if i < 0 {
		return nil, fmt.Errorf("no %q line in the context output", ContextMarker)
	}
	var v any
	if err := store.Decode([]byte(stdout[i+len(ContextMarker)+1:]), &v); err != nil {
		return nil, fmt.Errorf("context JSON: %w", err)
	}
	ctx, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("context JSON is not an object")
	}
	return ctx, nil
}

// BlindHiddenFields are what a blind worker's prompt leaves out of the context.
var BlindHiddenFields = []string{"test_globs", "protected_paths", "worktree"}

// BlindPrompt is the prompt text with the context JSON minus BlindHiddenFields (2-space
// indent, keys in sorted order, non-ASCII escaped as Python's json.dumps writes it).
func BlindPrompt(stdout string, context Context) (string, error) {
	head := stdout
	if i := strings.LastIndex(stdout, ContextMarker+"\n"); i >= 0 {
		head = stdout[:i]
	}
	shown := make(map[string]any, len(context))
	for k, v := range context {
		shown[k] = v
	}
	for _, k := range BlindHiddenFields {
		delete(shown, k)
	}
	text, err := common.IndentASCII(shown)
	if err != nil {
		return "", err
	}
	return head + ContextMarker + "\n" + string(text) + "\n", nil
}

// Guard is a guard policy as the guard extension reads it from T12_GUARD_POLICY.
type Guard = map[string]any

// Policy is what one role kind may use: the built-in tools omp mounts, the turn cap, the guard
// policy the context yields, and for a role that works in a scratch worktree the one host tool
// that carries its patch. A Blind role's worktree lacks the test files and its patch is the whole
// change; the other's has every file and its patch is the change inside the context's skill folders.
type Policy struct {
	Tools     []string
	MaxTurns  int
	PatchTool string
	Blind     bool
	Guard     func(Context) Guard
}

// GuardJSON is the guard policy file for one session: the role's guard for the context, with
// the skill mounts (when there are any) readable under confine, optional host tool names in the
// allowlist, and, when the role runs commands, where its commands ask for approval.
func (p Policy) GuardJSON(ctx Context, mounts []string, ask approvals.Guard, toolNames ...string) ([]byte, error) {
	guard := p.Guard(ctx)
	if len(mounts) > 0 {
		guard["allow_read"] = mounts
	}
	if len(toolNames) > 0 {
		guard["allowed_tools"] = toolNames
	}
	if guard["bash"] != "deny" {
		guard["approvals"] = ask
	}
	return store.Canonical(guard)
}

var (
	editorTools  = []string{"read", "grep", "glob", "edit", "write"}
	checkerTools = []string{"read", "grep", "glob", "bash"}
)

// stringList reads a context list of text; anything else is an empty list.
func stringList(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// protected is each protected path and everything under it.
func protected(ctx Context) []string {
	out := []string{}
	for _, p := range stringList(ctx["protected_paths"]) {
		out = append(out, p, strings.TrimRight(p, "/")+"/**")
	}
	return out
}

// testCommands are the commands of the context's tiers, as the argv lists the guard refuses a worker.
func testCommands(ctx Context) [][]string {
	tiers, _ := ctx["tiers"].(map[string]any)
	names := make([]string, 0, len(tiers))
	for name := range tiers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := [][]string{}
	for _, name := range names {
		tier, _ := tiers[name].(map[string]any)
		if command := stringList(tier["command"]); len(command) > 0 {
			out = append(out, command)
		}
	}
	return out
}

// noTests keeps a worker with a shell from running the test suite itself: the core runs the whole
// unit tier, timed, after the step, and a worker's own run competes with that timed run.
func noTests(ctx Context, guard Guard) Guard {
	guard["no_tests"], guard["test_commands"] = true, testCommands(ctx)
	return guard
}

func blindGuard(ctx Context) Guard {
	readOnly := append(stringList(ctx["test_globs"]), protected(ctx)...)
	return Guard{"read_only": readOnly, "bash": "deny", "confine": true}
}

// RolePolicy is the policy of each role kind.
var RolePolicy = map[string]Policy{
	"analyzer": {Tools: []string{}, MaxTurns: 4,
		Guard: func(Context) Guard { return Guard{"writable": []string{}, "bash": "deny"} }},
	"red": {Tools: append(append([]string{}, editorTools...), "bash"), MaxTurns: 20,
		Guard: func(ctx Context) Guard { return noTests(ctx, Guard{"read_only": protected(ctx)}) }},
	"green":    {Tools: editorTools, MaxTurns: 20, Guard: blindGuard, PatchTool: "green_ready", Blind: true},
	"refactor": {Tools: editorTools, MaxTurns: 15, Guard: blindGuard, PatchTool: "refactor_done", Blind: true},
	// The deep Engineer works in the run's own worktree with every file visible and may run the
	// project's tests itself: no `no_tests`. Protected paths stay read-only and writes stay in the worktree.
	"engineer": {Tools: append(append([]string{}, editorTools...), "bash"), MaxTurns: 60,
		Guard: func(ctx Context) Guard { return Guard{"read_only": protected(ctx), "confine": true} }},
	"verifier": {Tools: append(append([]string{}, editorTools...), "bash"), MaxTurns: 40, PatchTool: "verification_done",
		Guard: func(ctx Context) Guard {
			writable := []string{}
			for _, folder := range stringList(ctx["skill_folders"]) {
				writable = append(writable, folder+"/**")
			}
			return noTests(ctx, Guard{"writable": writable, "confine": true})
		}},
	"review": {Tools: checkerTools, MaxTurns: 30,
		Guard: func(ctx Context) Guard { return noTests(ctx, Guard{"writable": []string{}}) }},
}
