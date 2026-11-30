package rolecontext_test

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// Every turn logs a session event under the step of the report it serves.
func TestEveryContextSessionLogsASessionEvent(t *testing.T) {
	h := newHome(t)
	completeConversation(t, h, "r-1")
	events, err := h.Sessions("r-1")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	var turn record.Session
	for _, e := range events {
		var s record.Session
		raw, _ := json.Marshal(e.Detail)
		_ = json.Unmarshal(raw, &s)
		if e.Lane != "" || e.Role != rolecontext.Role || s.Harness != "omp" || len(s.Usage) != 1 || s.Usage[0].Model != "fake" {
			t.Errorf("event %+v %+v", e, s)
		}
		if _, dup := got[s.ID]; dup {
			t.Errorf("id %s twice", s.ID)
		}
		got[s.ID] = e.Step
		if s.ID == "context-creator-001-turn" {
			turn = s
		}
	}
	want := map[string]string{"context-creator-001-turn": "turn-1", "context-creator-002-turn": "turn-2"}
	for id, step := range want {
		if got[id] != step {
			t.Errorf("session %s: step %q, want %q (all: %v)", id, got[id], step, slices.Sorted(maps.Keys(got)))
		}
	}
	if len(got) != len(want) || turn.Usage[0].Input != 100 || turn.Usage[0].CostUSD == nil || *turn.Usage[0].CostUSD != 0.01 || turn.Tools != nil {
		t.Errorf("%d sessions, first turn %+v", len(got), turn)
	}
}

// A claude turn is a Claude Code session with no built-in tool (so no guard hook) and the one host tool, and its
// session event names the claude harness.
func TestAClaudeTurnRunsClaudeCodeWithOnlyTheHostTool(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	o := f.opts(rolecontext.HarnessClaude)
	o.Environ = []string{"PATH=/usr/bin", "CLAUDE_CONFIG_DIR=/cc", "CLAUDECODE=1"}
	if _, err := rolecontext.Start(h, "r-1", request, o); err != nil {
		t.Fatal(err)
	}
	spec := f.specs[0]
	if spec.Argv[0] != "claude" || !slices.Contains(spec.Argv, "--tools") || slices.Contains(spec.Argv, "--settings") ||
		spec.Argv[slices.Index(spec.Argv, "--tools")+1] != "" || spec.Argv[slices.Index(spec.Argv, "--allowedTools")+1] != "mcp__t12" {
		t.Errorf("argv %q, want claude with no built-in tool, no hook and the host tools allowed", spec.Argv)
	}
	if len(spec.HostTools) != 1 || spec.HostTools[0]["name"] != rolecontext.ToolName || slices.Contains(spec.Env, "CLAUDECODE=1") {
		t.Errorf("host tools %v env %v", spec.HostTools, spec.Env)
	}
	events, err := h.Sessions("r-1")
	if err != nil || len(events) != 1 {
		t.Fatalf("sessions %v (%v)", events, err)
	}
	var s record.Session
	raw, _ := json.Marshal(events[0].Detail)
	if err := json.Unmarshal(raw, &s); err != nil || s.Harness != "claude" {
		t.Errorf("session %+v (%v), want harness claude", s, err)
	}
}

// The worker shows a conversation's progress lines while a turn runs: the sink in Options reaches the session's
// spec, so the harness driver can report from its first step.
func TestATurnsSessionGetsTheProgressSink(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	o := f.opts(rolecontext.HarnessOmp)
	var got []string
	o.Progress = func(line string) { got = append(got, line) }
	if _, err := rolecontext.Start(h, "r-1", request, o); err != nil {
		t.Fatal(err)
	}
	if len(f.specs) == 0 || f.specs[0].Progress == nil {
		t.Fatal("the session spec has no progress sink")
	}
	f.specs[0].Progress("Starting agy (Gemini API key)...")
	if len(got) != 1 || got[0] != "Starting agy (Gemini API key)..." {
		t.Fatalf("sink got %q", got)
	}
}
