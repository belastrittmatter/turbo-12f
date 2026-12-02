package drive

import (
	"fmt"
	"sort"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const ContextMarker = "--- context (JSON) ---"

type Context = map[string]any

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

var BlindHiddenFields = []string{"test_globs", "protected_paths", "worktree"}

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

type Guard = map[string]any

type Policy struct {
	Tools     []string
	MaxTurns  int
	PatchTool string
	Blind     bool
	Guard     func(Context) Guard
}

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

func protected(ctx Context) []string {
	out := []string{}
	for _, p := range stringList(ctx["protected_paths"]) {
		out = append(out, p, strings.TrimRight(p, "/")+"/**")
	}
	return out
}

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

func noTests(ctx Context, guard Guard) Guard {
	guard["no_tests"], guard["test_commands"] = true, testCommands(ctx)
	return guard
}

func blindGuard(ctx Context) Guard {
	readOnly := append(stringList(ctx["test_globs"]), protected(ctx)...)
	return Guard{"read_only": readOnly, "bash": "deny", "confine": true}
}

var RolePolicy = map[string]Policy{
	"analyzer": {Tools: []string{}, MaxTurns: 4,
		Guard: func(Context) Guard { return Guard{"writable": []string{}, "bash": "deny"} }},
	"red": {Tools: append(append([]string{}, editorTools...), "bash"), MaxTurns: 20,
		Guard: func(ctx Context) Guard { return noTests(ctx, Guard{"read_only": protected(ctx)}) }},
	"green":    {Tools: editorTools, MaxTurns: 20, Guard: blindGuard, PatchTool: "green_ready", Blind: true},
	"refactor": {Tools: editorTools, MaxTurns: 15, Guard: blindGuard, PatchTool: "refactor_done", Blind: true},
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
