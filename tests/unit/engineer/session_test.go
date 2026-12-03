package engineer_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeclaude"
)

// The first session and each fix attempt log one session event; agy reports no cost and its client no tools.
func TestEachEngineerSessionLogsASessionEvent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := map[string]string{"src/slug.ts": "export const slugify = 1;\n", "src/slug.test.ts": "no requirement here\n"}
	in := w.input(session(w, files, "src/slug.test.ts"), session(w, files, "src/slug.test.ts"), session(w, files, "src/slug.test.ts"))
	res, err := engineer.Run(in)
	if err != nil || res.Sessions != 3 {
		t.Fatalf("%v, %d sessions", err, res.Sessions)
	}
	events, err := w.Home.Sessions(w.Request)
	if err != nil || len(events) != 3 {
		t.Fatalf("%d session events, %v", len(events), err)
	}
	for i, e := range events {
		var s record.Session
		raw, _ := json.Marshal(e.Detail)
		_ = json.Unmarshal(raw, &s)
		want := []string{"engineer-lane1-1", "engineer-lane1-2", "engineer-lane1-3"}[i]
		if e.Lane != "lane1" || e.Role != engineer.Role || e.Step != engineer.Step || s.ID != want || s.Harness != "agy" || s.Model != "fake-model" ||
			s.Turns != 3 || len(s.Usage) != 1 || s.Usage[0].Input != 100 || s.Usage[0].CacheRead != 25 || s.Usage[0].CostUSD != nil || s.Tools != nil {
			t.Errorf("session %d: %+v %+v", i, e, s)
		}
	}
	if problems := w.Home.Verify(w.Request); len(problems) != 0 {
		t.Fatal(problems)
	}
}

// A claude Engineer session is Claude Code with the role's tools (edits included) under the guard hook, the
// guard policy and the lane cage in its environment, and its session event names the claude harness.
func TestAClaudeEngineerSessionRunsClaudeCodeUnderTheGuardHookAndTheCage(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	started := fakeclaude.Install(t)
	w := newWorld(t)
	in := w.input()
	in.Session, in.Harness, in.Model, in.FixAttempts = nil, "claude", "claude-sonnet-5-5", -1
	in.Cage = &sandbox.Lane{Backend: "docker", Name: "lane"}
	in.Environ = []string{"PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=/cc", "CLAUDECODE=1"}
	_, _ = engineer.Run(in)
	argv, env := started()
	tools := argv[slices.Index(argv, "--tools")+1]
	if tools != "Read,Grep,Glob,Edit,Write,Bash" || !slices.Contains(argv, "--settings") || argv[slices.Index(argv, "--model")+1] != "claude-sonnet-5-5" {
		t.Errorf("argv %q", argv)
	}
	if env["T12_GUARD_POLICY"] == "" || !strings.Contains(env["T12_CAGE_EXEC"], `"lane"`) || env["T12_WORKTREE"] != w.Worktree ||
		env["CLAUDE_CONFIG_DIR"] != "/cc" || env["CLAUDECODE"] != "" {
		t.Errorf("env %v", env)
	}
	events, err := w.Home.Sessions(w.Request)
	if err != nil || len(events) == 0 {
		t.Fatalf("%d session events, %v", len(events), err)
	}
	var s record.Session
	raw, _ := json.Marshal(events[0].Detail)
	if err := json.Unmarshal(raw, &s); err != nil || s.Harness != "claude" || s.Model != "claude-sonnet-5-5" {
		t.Errorf("session %+v (%v)", s, err)
	}
}

func TestAnAgyEngineerSessionPassesSplitModelAndEffortMedium(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "agy")
	if err := exefile.Write(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+filepath.Join(dir, "argv")+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := newWorld(t)
	in := w.input()
	in.Session, in.Model, in.AgyCmd, in.FixAttempts = nil, "", []string{script}, -1
	in.Cage = &sandbox.Lane{Backend: "docker", Name: "lane"}
	in.RealHome = t.TempDir()
	_, _ = engineer.Run(in)
	raw, err := os.ReadFile(filepath.Join(dir, "argv"))
	if err != nil {
		t.Fatalf("fake agy never ran: %v", err)
	}
	argv := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	mi, ei := slices.Index(argv, "--model"), slices.Index(argv, "--effort")
	if mi < 0 || mi+1 >= len(argv) || argv[mi+1] != "gemini-4-neon" || ei < 0 || ei+1 >= len(argv) || argv[ei+1] != "medium" {
		t.Errorf("argv = %q, want --model gemini-4-neon and --effort medium", argv)
	}
}

func TestAnAgyEngineerSessionForwardsGeminiAPIKeyWhenConfigured(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "agy")
	envOut := filepath.Join(dir, "env")
	dump := "#!/bin/sh\nprintf 'GEMINI=%s\\nBASE=%s\\nADC=%s\\nADC_CREDS=%s\\nQUOTA=%s\\nLOC=%s\\nGH=%s\\n' " +
		"\"$GEMINI_API_KEY\" \"$GOOGLE_GEMINI_BASE_URL\" \"$AGY_ADC_AUTH\" \"$GOOGLE_APPLICATION_CREDENTIALS\" " +
		"\"$GOOGLE_CLOUD_QUOTA_PROJECT\" \"$GOOGLE_CLOUD_LOCATION\" \"$GITHUB_TOKEN\" > '" + envOut + "'\n"
	if err := os.WriteFile(script, []byte(dump), 0o755); err != nil {
		t.Fatal(err)
	}
	realHome := t.TempDir()
	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(`{"modelProvider":"gemini"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w := newWorld(t)
	in := w.input()
	in.Session, in.AgyCmd, in.FixAttempts = nil, []string{script}, -1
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
	_, _ = engineer.Run(in)
	got, err := os.ReadFile(envOut)
	if err != nil {
		t.Fatalf("fake agy never ran: %v", err)
	}
	want := "GEMINI=gem-secret\nBASE=https://gem.test\nADC=true\nADC_CREDS=/adc.json\nQUOTA=qp-1\nLOC=us-central1\nGH=\n"
	if string(got) != want {
		t.Fatalf("agy env = %q, want %q", got, want)
	}

	_ = os.Remove(envOut)
	inUnconfigured := w.input()
	inUnconfigured.Session, inUnconfigured.AgyCmd, inUnconfigured.FixAttempts = nil, []string{script}, -1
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
	_, _ = engineer.Run(inUnconfigured)
	gotUnconfigured, err := os.ReadFile(envOut)
	if err != nil {
		t.Fatalf("fake agy unconfigured never ran: %v", err)
	}
	wantEmpty := "GEMINI=\nBASE=\nADC=\nADC_CREDS=\nQUOTA=\nLOC=\nGH=\n"
	if string(gotUnconfigured) != wantEmpty {
		t.Fatalf("unconfigured agy env = %q, want %q", gotUnconfigured, wantEmpty)
	}
}

func TestAnEngineerSessionGuardPolicyPopulatesAllowedTools(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := filepath.Join(dir, "omp")
	guardCopy := filepath.Join(dir, "guard.json")
	if err := exefile.Write(script, []byte("#!/bin/sh\ncp \"$T12_GUARD_POLICY\" '"+guardCopy+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	w := newWorld(t)
	in := w.input()
	in.Session, in.Harness, in.OmpCmd, in.FixAttempts = nil, "omp", []string{script}, -1
	in.Cage = &sandbox.Lane{Backend: "docker", Name: "lane"}
	_, _ = engineer.Run(in)
	raw, err := os.ReadFile(guardCopy)
	if err != nil {
		t.Fatalf("guard policy copy missing: %v", err)
	}
	var policy map[string]any
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	got, _ := policy["allowed_tools"].([]any)
	want := []any{engineer.ToolDone, engineer.ToolEscalate}
	if !slices.Equal(got, want) {
		t.Fatalf("engineer guard allowed_tools = %v, want %v", policy["allowed_tools"], want)
	}
}

func TestEngineerSessionSelectsUISkillsConditionally(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		patch  func(*engineer.Input)
		wantUI bool
	}{
		{"non-ui backend files", func(in *engineer.Input) {
			in.PlannedFiles = []string{"internal/api/server.go", "cmd/main.py"}
		}, false},
		{"ui via screens", func(in *engineer.Input) {
			in.Screens = []string{"home"}
		}, true},
		{"ui via risk_tags", func(in *engineer.Input) {
			in.RiskTags = []string{"ui"}
		}, true},
		{"ui via planned tsx extension", func(in *engineer.Input) {
			in.PlannedFiles = []string{"web/src/App.tsx"}
		}, true},
		{"ui via planned vue extension", func(in *engineer.Input) {
			in.PlannedFiles = []string{"web/src/Card.vue"}
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			var prompt string
			in := w.input(func(spec omprpc.Spec) omprpc.Outcome {
				prompt = spec.Prompt
				return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: "stop"}
			})
			in.FixAttempts = -1
			tc.patch(&in)
			_, _ = engineer.Run(in)
			for _, uiSkill := range []string{"### Skill: frontend-design", "### Skill: pick-ui-library"} {
				has := strings.Contains(prompt, uiSkill)
				if has != tc.wantUI {
					t.Errorf("prompt has %q = %v, want %v", uiSkill, has, tc.wantUI)
				}
			}
			if !strings.Contains(prompt, "### Skill: engineer") || !strings.Contains(prompt, "### Skill: testing-principles") {
				t.Errorf("prompt missing base engineer/testing skills")
			}
		})
	}
}

func TestEngineerSessionPreservesResumeNoteAcrossGateRetries(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := map[string]string{"src/slug.ts": "export const slugify = 1;\n", "src/slug.test.ts": "no requirement here\n"}
	var prompts []string
	rec := func(next func(omprpc.Spec) omprpc.Outcome) func(omprpc.Spec) omprpc.Outcome {
		return func(spec omprpc.Spec) omprpc.Outcome {
			prompts = append(prompts, spec.Prompt)
			return next(spec)
		}
	}
	in := w.input(rec(session(w, files, "src/slug.test.ts")), rec(session(w, files, "src/slug.test.ts")))
	in.Resume = "A person looked at why the lane stopped and left this note on how to fix it:\nKeep the slug lowercase."
	in.FixAttempts = 1
	_, _ = engineer.Run(in)
	if len(prompts) < 2 {
		t.Fatalf("got %d engineer sessions, want at least 2", len(prompts))
	}
	retryPrompt := prompts[1]
	if !strings.Contains(retryPrompt, "Keep the slug lowercase.") {
		t.Fatalf("retry prompt dropped Resume user note:\n%s", retryPrompt)
	}
	if !strings.Contains(retryPrompt, "## The script refused your last attempt") {
		t.Fatalf("retry prompt missing gate failure section:\n%s", retryPrompt)
	}
}
