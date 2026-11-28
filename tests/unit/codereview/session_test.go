package codereview_test

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
)

// The read-only session path (Code review, Deslop, Strategist, Red team, Explorer, SRE triage) logs one session
// event per session under the role and step of the role's report, and a re-review of the same commit gets its own id.
func TestEveryReviewSessionLogsASessionEvent(t *testing.T) {
	in := newInput(t, nil)
	var spec omprpc.Spec
	run := answering(&spec, review("approve", nil))
	opt := options(func(s omprpc.Spec) omprpc.Outcome {
		out := run(s)
		out.Usage = []omprpc.ModelUsage{{Model: "m1", Input: 10, Output: 4, CacheRead: 100, CacheWrite: 7, Reasoning: 2, CostUSD: 0.5},
			{Model: "m2", Input: 1, Output: 1}}
		out.ToolCalls = []omprpc.ToolCall{{Name: "bash", Failed: true, Started: time.Unix(5, 0), Duration: 1500 * time.Millisecond}}
		return out
	})
	opt.Harness, opt.Model = "omp", "m1"
	for range 2 {
		if _, err := codereview.Run(in, opt); err != nil {
			t.Fatal(err)
		}
	}
	events, err := in.Home.Sessions(req)
	if err != nil || len(events) != 2 {
		t.Fatalf("%d session events, %v", len(events), err)
	}
	var s [2]record.Session
	for i, e := range events {
		if e.Lane != "lane-1" || e.Role != "code-review" || e.Step != "code-review" {
			t.Errorf("event %d: lane %q role %q step %q", i, e.Lane, e.Role, e.Step)
		}
		raw, _ := json.Marshal(e.Detail)
		_ = json.Unmarshal(raw, &s[i])
	}
	if s[0].ID == s[1].ID || s[1].ID != s[0].ID+"-2" {
		t.Errorf("ids %q %q", s[0].ID, s[1].ID)
	}
	got := s[0]
	if got.Harness != "omp" || got.Model != "m1" || got.Status != omprpc.StatusAccepted || got.Turns != 2 || got.Started == 0 || got.Ended < got.Started {
		t.Errorf("session %+v", got)
	}
	u := got.Usage
	if len(u) != 2 || u[0].Input != 10 || u[0].Output != 4 || u[0].CacheRead != 100 || u[0].CacheWrite != 7 || u[0].Reasoning != 2 ||
		u[0].CostUSD == nil || *u[0].CostUSD != 0.5 || u[1].CostUSD != nil {
		t.Errorf("usage %+v", u)
	}
	if len(got.Tools) != 1 || got.Tools[0] != (record.SessionTool{Name: "bash", Failed: true, At: 5, MS: 1500}) {
		t.Errorf("tools %+v", got.Tools)
	}
	if reps := reports(t, in); reps[0].Cost.USD != 0.5 {
		t.Errorf("report cost %+v", reps[0].Cost)
	}
}

// A claude review is a Claude Code session with the read-only tools under the guard hook, the review host tool
// and the cost cap as --max-budget-usd; its session event names the claude harness.
func TestAClaudeReviewRunsClaudeCodeUnderTheGuardHook(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	in := newInput(t, nil)
	var spec omprpc.Spec
	opt := options(answering(&spec, review("approve", nil)))
	opt.Harness, opt.Model = "claude", "claude-sonnet-5-5"
	opt.Environ = append(opt.Environ, "CLAUDE_CONFIG_DIR=/cc")
	if res, err := codereview.Run(in, opt); err != nil || res.Verdict != codereview.Approve {
		t.Fatalf("%v %+v", err, res)
	}
	flag := func(name string) string {
		i := slices.Index(spec.Argv, name)
		if i < 0 {
			return "<none>"
		}
		return spec.Argv[i+1]
	}
	if spec.Argv[0] != "claude" || flag("--tools") != "Read,Grep,Glob,Bash" || flag("--settings") == "<none>" ||
		flag("--max-budget-usd") != strconv.FormatFloat(codereview.DefaultMaxCostUSD, 'f', -1, 64) || flag("--model") != "claude-sonnet-5-5" {
		t.Errorf("argv %q", spec.Argv)
	}
	if len(spec.HostTools) != 1 || spec.HostTools[0]["name"] != codereview.ToolName || !slices.ContainsFunc(spec.Env, func(kv string) bool {
		return strings.HasPrefix(kv, "T12_GUARD_POLICY=")
	}) {
		t.Errorf("host tools %v env %v", spec.HostTools, spec.Env)
	}
	events, err := in.Home.Sessions(req)
	if err != nil || len(events) != 1 {
		t.Fatalf("%d session events, %v", len(events), err)
	}
	var s record.Session
	raw, _ := json.Marshal(events[0].Detail)
	if err := json.Unmarshal(raw, &s); err != nil || s.Harness != "claude" || s.Model != "claude-sonnet-5-5" {
		t.Errorf("session %+v (%v)", s, err)
	}
}
