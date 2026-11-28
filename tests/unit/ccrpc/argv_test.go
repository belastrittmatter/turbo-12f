package ccrpc_test

import (
	"reflect"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
)

func TestTheArgvMapsTheRoleToolsAndDropsTheProviderPrefix(t *testing.T) {
	t.Parallel()
	got := ccrpc.Argv([]string{"claude"}, ccrpc.Options{
		Model: "anthropic/claude-opus-5-5", Effort: "high", SystemPrompt: "be terse",
		MaxBudgetUSD: "2.5", Settings: "/s/settings.json", Tools: []string{"read", "grep", "find", "glob", "edit", "write", "bash"}})
	want := []string{"claude", "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--setting-sources", "", "--strict-mcp-config", "--tools", "Read,Grep,Glob,Edit,Write,Bash", "--allowedTools", "mcp__t12", "--disable-slash-commands",
		"--system-prompt", "be terse", "--model", "claude-opus-5-5", "--effort", "high",
		"--max-budget-usd", "2.5", "--settings", "/s/settings.json"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("argv\n%q\nwant\n%q", got, want)
	}
}

func TestASessionWithoutToolsGetsNoBuiltInTools(t *testing.T) {
	t.Parallel()
	none := ccrpc.Argv(nil, ccrpc.Options{})
	if want := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--setting-sources", "", "--strict-mcp-config", "--tools", "", "--allowedTools", "mcp__t12", "--disable-slash-commands"}; !reflect.DeepEqual(none, want) {
		t.Errorf("argv without tools %q, want %q", none, want)
	}
}

func TestOnlyClaudeCodesEffortLevelsPass(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"high": "high", "max": "max", "off": "", "minimal": "", "": ""} {
		if got := ccrpc.Effort(in); got != want {
			t.Errorf("Effort(%q) = %q, want %q", in, got, want)
		}
	}
}
