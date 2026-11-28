package analyzer_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeclaude"
)

func TestTheAnalyzerSessionLogsASessionEvent(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := f.input()
	in.Harness, in.Model = "omp", "m1"
	in.Session = func(spec omprpc.Spec) omprpc.Outcome {
		f.accepts(answer(analyzer.ToolPlan, goodPlan(), f.accepts)(spec))
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 2, Usage: []omprpc.ModelUsage{{Model: "m1", Input: 10, Output: 5, Reasoning: 1, CostUSD: 0.02}},
			ToolCalls: []omprpc.ToolCall{}}
	}
	if _, err := analyzer.Run(in); err != nil {
		t.Fatal(err)
	}
	events, err := f.home.Sessions(req)
	if err != nil || len(events) != 1 {
		t.Fatalf("%d session events, %v", len(events), err)
	}
	var s record.Session
	raw, _ := json.Marshal(events[0].Detail)
	_ = json.Unmarshal(raw, &s)
	e := events[0]
	if e.Lane != "l1" || e.Role != analyzer.Role || e.Step != analyzer.Step || s.ID != "analyzer-l1" || s.Harness != "omp" || s.Model != "m1" ||
		len(s.Usage) != 1 || s.Usage[0].Reasoning != 1 || s.Usage[0].CostUSD == nil || *s.Usage[0].CostUSD != 0.02 || s.Tools == nil || len(s.Tools) != 0 {
		t.Errorf("session %+v %+v", e, s)
	}
}

// A claude Analyzer session is Claude Code with the role's tools under the guard hook, the guard policy and the
// lane cage in its environment, and its session event names the claude harness.
func TestAClaudeAnalyzerSessionRunsClaudeCodeUnderTheGuardHookAndTheCage(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	started := fakeclaude.Install(t)
	f := newFixture(t)
	in := f.input()
	in.Session, in.Harness, in.Model = nil, "claude", "claude-sonnet-5-5"
	in.Cage = &sandbox.Lane{Backend: "docker", Name: "lane"}
	in.Environ = []string{"PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=/cc", "CLAUDECODE=1"}
	_, _ = analyzer.Run(in)
	argv, env := started()
	if argv[slices.Index(argv, "--tools")+1] != "Read,Grep,Glob,Write,Bash" || !slices.Contains(argv, "--settings") ||
		argv[slices.Index(argv, "--model")+1] != "claude-sonnet-5-5" {
		t.Errorf("argv %q", argv)
	}
	if env["T12_GUARD_POLICY"] == "" || !strings.Contains(env["T12_CAGE_EXEC"], `"lane"`) || env["T12_WORKTREE"] != f.worktree ||
		env["CLAUDE_CONFIG_DIR"] != "/cc" || env["CLAUDECODE"] != "" {
		t.Errorf("env %v", env)
	}
	events, err := f.home.Sessions(req)
	if err != nil || len(events) != 1 {
		t.Fatalf("%d session events, %v", len(events), err)
	}
	var s record.Session
	raw, _ := json.Marshal(events[0].Detail)
	if err := json.Unmarshal(raw, &s); err != nil || s.Harness != "claude" || s.Model != "claude-sonnet-5-5" {
		t.Errorf("session %+v (%v)", s, err)
	}
}

func TestAnAgyAnalyzerSessionPassesSplitModelAndEffortMedium(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	dir := t.TempDir()
	script := dir + "/agy"
	if err := exefile.Write(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+dir+"/argv'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	in := f.input()
	in.Session, in.AgyCmd = nil, []string{script}
	in.Cage = &sandbox.Lane{Backend: "docker", Name: "lane"}
	in.RealHome = t.TempDir()
	_, _ = analyzer.Run(in)
	raw, err := os.ReadFile(dir + "/argv")
	if err != nil {
		t.Fatalf("fake agy never ran: %v", err)
	}
	argv := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	mi, ei := slices.Index(argv, "--model"), slices.Index(argv, "--effort")
	if mi < 0 || mi+1 >= len(argv) || argv[mi+1] != "gemini-4-neon" || ei < 0 || ei+1 >= len(argv) || argv[ei+1] != "medium" {
		t.Errorf("argv = %q, want --model gemini-4-neon and --effort medium", argv)
	}
}

func TestAnAgyAnalyzerSessionForwardsGeminiAPIKeyWhenConfigured(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	dir := t.TempDir()
	script := dir + "/agy"
	dump := "#!/bin/sh\nprintf 'GEMINI=%s\\nBASE=%s\\nADC=%s\\nADC_CREDS=%s\\nQUOTA=%s\\nLOC=%s\\nGH=%s\\n' " +
		"\"$GEMINI_API_KEY\" \"$GOOGLE_GEMINI_BASE_URL\" \"$AGY_ADC_AUTH\" \"$GOOGLE_APPLICATION_CREDENTIALS\" " +
		"\"$GOOGLE_CLOUD_QUOTA_PROJECT\" \"$GOOGLE_CLOUD_LOCATION\" \"$GITHUB_TOKEN\" > '" + dir + "/env'\n"
	if err := os.WriteFile(script, []byte(dump), 0o755); err != nil {
		t.Fatal(err)
	}
	realHome := t.TempDir()
	cliDir := realHome + "/.gemini/antigravity-cli"
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cliDir+"/settings.json", []byte(`{"modelProvider":"gemini"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	in := f.input()
	in.Session, in.AgyCmd = nil, []string{script}
	in.Cage = &sandbox.Lane{Backend: "docker", Name: "lane"}
	in.RealHome = realHome
	in.Environ = []string{
		"PATH=" + os.Getenv("PATH"),
		"GEMINI_API_KEY=gem-secret",
		"GOOGLE_GEMINI_BASE_URL=https://gem.test",
		"AGY_ADC_AUTH=true",
		"GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
		"GOOGLE_CLOUD_LOCATION=us-central1",
		"GITHUB_TOKEN=gh-secret",
	}
	_, _ = analyzer.Run(in)
	got, err := os.ReadFile(dir + "/env")
	if err != nil {
		t.Fatalf("fake agy never ran: %v", err)
	}
	want := "GEMINI=gem-secret\nBASE=https://gem.test\nADC=true\nADC_CREDS=/adc.json\nQUOTA=qp-1\nLOC=us-central1\nGH=\n"
	if string(got) != want {
		t.Fatalf("agy env = %q, want %q", got, want)
	}

	_ = os.Remove(dir + "/env")
	inUnconfigured := f.input()
	inUnconfigured.Session, inUnconfigured.AgyCmd = nil, []string{script}
	inUnconfigured.Cage = &sandbox.Lane{Backend: "docker", Name: "lane"}
	inUnconfigured.RealHome = t.TempDir()
	inUnconfigured.Environ = []string{
		"PATH=" + os.Getenv("PATH"),
		"GEMINI_API_KEY=gem-secret",
		"GOOGLE_GEMINI_BASE_URL=https://gem.test",
		"AGY_ADC_AUTH=false",
		"GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
		"GOOGLE_CLOUD_LOCATION=us-central1",
	}
	_, _ = analyzer.Run(inUnconfigured)
	gotUnconfigured, err := os.ReadFile(dir + "/env")
	if err != nil {
		t.Fatalf("fake agy unconfigured never ran: %v", err)
	}
	wantEmpty := "GEMINI=\nBASE=\nADC=\nADC_CREDS=\nQUOTA=\nLOC=\nGH=\n"
	if string(gotUnconfigured) != wantEmpty {
		t.Fatalf("unconfigured agy env = %q, want %q", gotUnconfigured, wantEmpty)
	}
}

func TestAnAnalyzerSessionGuardPolicyPopulatesAllowedTools(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := dir + "/omp"
	guardCopy := dir + "/guard.json"
	if err := exefile.Write(script, []byte("#!/bin/sh\ncp \"$T12_GUARD_POLICY\" '"+guardCopy+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	in := f.input()
	in.Session, in.Harness, in.OmpCmd = nil, "omp", []string{script}
	in.Cage = &sandbox.Lane{Backend: "docker", Name: "lane"}
	_, _ = analyzer.Run(in)
	raw, err := os.ReadFile(guardCopy)
	if err != nil {
		t.Fatalf("guard policy copy missing: %v", err)
	}
	var policy map[string]any
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	want := []any{analyzer.ToolPlan, analyzer.ToolEscalate}
	if got, _ := policy["allowed_tools"].([]any); !slices.Equal(got, want) {
		t.Fatalf("analyzer guard allowed_tools = %v, want %v", policy["allowed_tools"], want)
	}
}
