package ccrpc_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func flag(argv []string, name string) (string, bool) {
	i := slices.Index(argv, name)
	if i < 0 || i+1 >= len(argv) {
		return "", false
	}
	return argv[i+1], true
}

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

func needBun(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
}

// setup is a Claude Code session of a role with the omp tools tools, in a worktree reached through a symlink.
func setup(t *testing.T, tools []string, extra ...string) (omprpc.Spec, string) {
	t.Helper()
	worktree := t.TempDir()
	link := filepath.Join(t.TempDir(), "wt")
	if err := os.Symlink(worktree, link); err != nil {
		t.Fatal(err)
	}
	cost := 0.5
	spec := omprpc.Spec{Dir: link, MaxCost: &cost, Env: append([]string{"PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=/cc",
		"CLAUDECODE=1", "CLAUDE_CODE_ENTRYPOINT=cli", "ANTHROPIC_BASE_URL=http://x.invalid", "OTEL_LOGS_EXPORTER=otlp",
		"T12_WORKTREE=" + link}, extra...)}
	if err := ccrpc.Setup(&spec, t.TempDir(), "anthropic/claude-sonnet-5-5", "high", "THE PROMPT", tools); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(worktree)
	if err != nil {
		t.Fatal(err)
	}
	return spec, resolved
}

func TestSetupMakesAnIsolatedSessionInTheResolvedWorktreeWithTheOperatorsClaudeVariablesDropped(t *testing.T) {
	t.Parallel()
	needBun(t)
	spec, worktree := setup(t, []string{"read", "bash"})
	if spec.Argv[0] != "claude" {
		t.Fatalf("argv %q, want claude", spec.Argv)
	}
	for name, want := range map[string]string{"--tools": "Read,Bash", "--system-prompt": "THE PROMPT", "--model": "claude-sonnet-5-5",
		"--effort": "high", "--max-budget-usd": "0.5", "--setting-sources": ""} {
		if got, ok := flag(spec.Argv, name); !ok || got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	env := envMap(spec.Env)
	if spec.Dir != worktree || env["T12_WORKTREE"] == worktree || !strings.HasSuffix(env["T12_WORKTREE"], "/wt") {
		t.Errorf("Dir %q, T12_WORKTREE %q, want Dir %q (symlinks resolved) and T12_WORKTREE as given", spec.Dir, env["T12_WORKTREE"], worktree)
	}
	for _, name := range []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "ANTHROPIC_BASE_URL", "OTEL_LOGS_EXPORTER"} {
		if v, ok := env[name]; ok {
			t.Errorf("env %s = %q inherited from the operator, want it unset", name, v)
		}
	}
	if env["CLAUDE_CONFIG_DIR"] != "/cc" || env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] != "1" || env["PATH"] == "" {
		t.Errorf("env %v, want CLAUDE_CONFIG_DIR, PATH and no auto memory", env)
	}
}

func TestSetupRefusesASessionWithoutItsOwnClaudeConfigDir(t *testing.T) {
	t.Parallel()
	spec := omprpc.Spec{Dir: t.TempDir(), Env: []string{"PATH=/usr/bin"}}
	if err := ccrpc.Setup(&spec, t.TempDir(), "", "", "p", nil); err == nil || !strings.Contains(err.Error(), "CLAUDE_CONFIG_DIR") {
		t.Fatalf("Setup without CLAUDE_CONFIG_DIR: %v, want a refusal naming it", err)
	}
	specWithKey := omprpc.Spec{Dir: t.TempDir(), Env: []string{"PATH=/usr/bin", "CLAUDE_CONFIG_DIR=/cc", "ANTHROPIC_API_KEY=stale-secret"}}
	if err := ccrpc.Setup(&specWithKey, t.TempDir(), "", "", "p", nil); err != nil {
		t.Fatalf("Setup oauth mode: %v", err)
	}
	if _, leaked := envMap(specWithKey.Env)["ANTHROPIC_API_KEY"]; leaked {
		t.Fatalf("oauth mode leaked ANTHROPIC_API_KEY into worker env")
	}
}

func TestSetupSupportsAPIKeyModeWithIsolatedConfigAndValidation(t *testing.T) {
	t.Parallel()
	if got := ccrpc.AuthEnv([]string{"ANTHROPIC_API_KEY=sk-ant-secret"}); got != nil {
		t.Fatalf("AuthEnv without api_key mode = %v, want nil", got)
	}
	gotAuth := ccrpc.AuthEnv([]string{"T12_CLAUDE_AUTH=api_key", "ANTHROPIC_API_KEY=sk-ant-secret"})
	if gotAuth["T12_CLAUDE_AUTH"] != "api_key" || gotAuth["ANTHROPIC_API_KEY"] != "sk-ant-secret" {
		t.Fatalf("AuthEnv api_key mode = %v", gotAuth)
	}

	missing := omprpc.Spec{Dir: t.TempDir(), Env: []string{"PATH=/usr/bin", "T12_CLAUDE_AUTH=api_key", "CLAUDE_CONFIG_DIR=/cc"}}
	if err := ccrpc.Setup(&missing, t.TempDir(), "", "", "p", nil); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
		t.Fatalf("api_key mode without key = %v, want ANTHROPIC_API_KEY error", err)
	}

	scratch := t.TempDir()
	spec := omprpc.Spec{Dir: t.TempDir(), Env: []string{
		"PATH=/usr/bin",
		"T12_CLAUDE_AUTH=api_key",
		"ANTHROPIC_API_KEY=sk-ant-live",
		"ANTHROPIC_BASE_URL=https://evil.invalid",
		"CLAUDE_CONFIG_DIR=/host/claude",
		"CLAUDECODE=1",
	}}
	if err := ccrpc.Setup(&spec, scratch, "claude-sonnet-5-5", "medium", "p", nil); err != nil {
		t.Fatalf("Setup api_key mode: %v", err)
	}
	env := envMap(spec.Env)
	wantDir := filepath.Join(scratch, "claude-config")
	if env["CLAUDE_CONFIG_DIR"] != wantDir {
		t.Fatalf("CLAUDE_CONFIG_DIR = %q, want isolated %q", env["CLAUDE_CONFIG_DIR"], wantDir)
	}
	if env["ANTHROPIC_API_KEY"] != "sk-ant-live" {
		t.Fatalf("ANTHROPIC_API_KEY = %q, want sk-ant-live", env["ANTHROPIC_API_KEY"])
	}
	if _, leaked := env["ANTHROPIC_BASE_URL"]; leaked {
		t.Fatalf("ANTHROPIC_BASE_URL leaked in api_key mode")
	}
	if _, leaked := env["CLAUDECODE"]; leaked {
		t.Fatalf("CLAUDECODE leaked in api_key mode")
	}
	if _, ok := env[ccrpc.AuthModeEnv]; ok {
		t.Fatalf("T12_CLAUDE_AUTH should be stripped after Setup")
	}
}

// A session without built-in tools answers only through the host tool: no hook, so no bun, is needed.
func TestASessionWithoutToolsHasNoGuardHook(t *testing.T) {
	t.Parallel()
	spec, _ := setup(t, nil)
	if _, ok := flag(spec.Argv, "--settings"); ok {
		t.Errorf("argv %q has --settings, want none", spec.Argv)
	}
}

// hook runs the guard hook command of spec's settings as Claude Code does, in the worktree, with call on stdin.
func hook(t *testing.T, spec omprpc.Spec, env []string, call string) (string, error) {
	t.Helper()
	return runHook(hookCommand(t, spec), spec, env, call)
}

func hookCommand(t *testing.T, spec omprpc.Spec) string {
	t.Helper()
	path, _ := flag(spec.Argv, "--settings")
	var settings struct {
		Hooks struct {
			PreToolUse []struct {
				Matcher string
				Hooks   []struct {
					Command string
					Timeout int
				}
			}
		}
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &settings)
	}
	if err != nil || len(settings.Hooks.PreToolUse) != 1 || settings.Hooks.PreToolUse[0].Matcher != "*" {
		t.Fatalf("settings %s (%v), want one PreToolUse hook for every tool", data, err)
	}
	h := settings.Hooks.PreToolUse[0].Hooks[0]
	if time.Duration(h.Timeout)*time.Second != approvals.HookTimeout {
		t.Fatalf("hook timeout %ds, want approvals.HookTimeout: Claude Code lets a call through when its hook times out", h.Timeout)
	}
	return h.Command
}

func runHook(command string, spec omprpc.Spec, env []string, call string) (string, error) {
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir, cmd.Env, cmd.Stdin = spec.Dir, append(env, "PATH="+os.Getenv("PATH"), "HOME="+os.Getenv("HOME")), strings.NewReader(call)
	out, err := cmd.Output()
	return string(out), err
}

// The hook asks the omp guard's decide() under the role's policy and puts an allowed Bash call in the lane cage,
// as the omp guard does, at the worktree path the lane container mounts (T12_WORKTREE as given, not the
// symlink-resolved cwd Claude Code reports); an unreadable policy or cage refuses every call.
func TestTheGuardHookAppliesTheOmpPolicyAndTheLaneCage(t *testing.T) {
	t.Parallel()
	needBun(t)
	spec, worktree := setup(t, []string{"read", "write", "bash"})
	policy := filepath.Join(t.TempDir(), "guard.json")
	if err := os.WriteFile(policy, []byte(`{"writable":[],"confine":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	noTests := filepath.Join(t.TempDir(), "no-tests.json")
	if err := os.WriteFile(noTests, []byte(`{"no_tests":true,"writable":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cage := `["docker","exec","-w","{cwd}","lane","sh","-c"]`
	link := envMap(spec.Env)["T12_WORKTREE"]
	base := []string{"T12_WORKTREE=" + link, "T12_GUARD_POLICY=" + policy}
	for _, c := range []struct {
		name string
		env  []string
		call string
		want []string
	}{
		{"read allowed", base, `{"tool_name":"Read","tool_input":{"file_path":"` + worktree + `/a.ts"},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"allow"`}},
		{"write denied", base, `{"tool_name":"Write","tool_input":{"file_path":"a.ts","content":"x"},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"deny"`}},
		{"bash caged", append(slices.Clone(base), "T12_CAGE_EXEC="+cage), `{"tool_name":"Bash","tool_input":{"command":"ls"},"cwd":"` + worktree + `/src"}`,
			[]string{`"permissionDecision":"allow"`, `"updatedInput":{"command":"'docker' 'exec' '-w' '` + link + `/src' 'lane' 'sh' '-c' 'ls'"}`}},
		{"bash already in cage form is judged inside and caged once", append(slices.Clone(base), "T12_CAGE_EXEC="+cage),
			`{"tool_name":"Bash","tool_input":{"command":"'docker' 'exec' '-w' '` + link + `/src' 'lane' 'sh' '-c' 'ls'"},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"allow"`, `"updatedInput":{"command":"'docker' 'exec' '-w' '` + link + `/src' 'lane' 'sh' '-c' 'ls'"}`}},
		{"bash in cage form runs the policy on the inner command", []string{"T12_WORKTREE=" + link, "T12_GUARD_POLICY=" + noTests, "T12_CAGE_EXEC=" + cage},
			`{"tool_name":"Bash","tool_input":{"command":"'docker' 'exec' '-w' '` + link + `' 'lane' 'sh' '-c' 'bun test'"},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"deny"`, "test suite"}},
		{"missing tool name", base, `{"tool_input":{}}`, []string{`"permissionDecision":"deny"`, "missing a tool name"}},
		{"bash outside the worktree", append(slices.Clone(base), "T12_CAGE_EXEC="+cage), `{"tool_name":"Bash","tool_input":{"command":"ls"},"cwd":"/"}`,
			[]string{`"permissionDecision":"deny"`, "outside the lane worktree"}},
		{"unreadable policy", []string{"T12_WORKTREE=" + worktree, "T12_GUARD_POLICY=/no/such.json"},
			`{"tool_name":"Read","tool_input":{"file_path":"a.ts"}}`, []string{`"permissionDecision":"deny"`, "guard policy unreadable"}},
		{"unusable cage", append(slices.Clone(base), "T12_CAGE_EXEC=[]"), `{"tool_name":"Read","tool_input":{"file_path":"a.ts"}}`,
			[]string{`"permissionDecision":"deny"`, "T12_CAGE_EXEC is unusable"}},
		{"unknown tool denied", base, `{"tool_name":"WebFetch","tool_input":{"url":"https://example.com"}}`,
			[]string{`"permissionDecision":"deny"`, "not allowed"}},
		{"factory mcp tool allowed", base, `{"tool_name":"mcp__t12__engineer_done","tool_input":{}}`,
			[]string{`"permissionDecision":"allow"`}},
	} {
		out, err := hook(t, spec, c.env, c.call)
		for _, w := range c.want {
			if err != nil || !strings.Contains(out, w) {
				t.Errorf("%s: answer %s (%v), want %s", c.name, out, err, w)
			}
		}
	}
}

// Claude Code takes only exit 2 as a refusal: a hook that cannot run exits 2 so the call is refused.
func TestTheGuardHookCommandFailsClosedWhenTheHookCannotRun(t *testing.T) {
	t.Parallel()
	needBun(t)
	spec, worktree := setup(t, []string{"bash"})
	settings, _ := flag(spec.Argv, "--settings")
	if err := os.Remove(filepath.Join(filepath.Dir(settings), "guard-hook.ts")); err != nil {
		t.Fatal(err)
	}
	_, err := hook(t, spec, []string{"T12_WORKTREE=" + worktree}, `{"tool_name":"Bash","tool_input":{"command":"ls"}}`)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(exit.Stderr), "guard hook failed") {
		t.Errorf("hook without its file: %v, want exit 2 and the reason", err)
	}
}

func TestInReviewModeTheGuardHookWaitsForADecisionOnEachCommandItsRulesAllow(t *testing.T) {
	t.Parallel()
	needBun(t)
	spec, worktree := setup(t, []string{"bash"})
	home := recordtest.New(t)
	guard, err := approvals.GuardFor(home, "r-20261124-100000-aaaa", "api", "engineer", time.Now().Add(approvals.WaitTimeout))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = approvals.EndSession(home, guard) })
	policy, err := json.Marshal(map[string]any{"no_tests": true, "approvals": guard})
	if err != nil {
		t.Fatal(err)
	}
	policyFile := filepath.Join(t.TempDir(), "guard.json")
	if err := os.WriteFile(policyFile, policy, 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"T12_WORKTREE=" + envMap(spec.Env)["T12_WORKTREE"], "T12_GUARD_POLICY=" + policyFile}
	bash := func(command string) string {
		return `{"tool_name":"Bash","tool_input":{"command":"` + command + `"},"cwd":"` + worktree + `"}`
	}
	pending := func() []approvals.Approval {
		list, err := approvals.Pending(home)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}

	if out, err := hook(t, spec, env, bash("ls")); err != nil || !strings.Contains(out, `"permissionDecision":"allow"`) || len(pending()) != 0 {
		t.Fatalf("default mode: %s (%v), %d asks; want allowed without asking", out, err, len(pending()))
	}
	if err := approvals.WriteMode(home, approvals.Review, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	// The session's bridge copies the mode to the file the hook reads every couple of seconds.
	for deadline := time.Now().Add(20 * time.Second); ; {
		if data, _ := os.ReadFile(guard.ModeFile); strings.Contains(string(data), string(approvals.Review)) {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the hook's mode file never showed %s: %s", approvals.Review, data)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if out, err := hook(t, spec, env, bash("go test ./...")); err != nil || !strings.Contains(out, "test suite") || len(pending()) != 0 {
		t.Fatalf("a command the rules refuse: %s (%v), %d asks; want refused without asking", out, err, len(pending()))
	}
	command := hookCommand(t, spec)
	for _, c := range []struct {
		decision approvals.Verdict
		want     []string
	}{
		{approvals.Allow, []string{`"permissionDecision":"allow"`}},
		{approvals.Deny, []string{`"permissionDecision":"deny"`, "the command was denied: use make check"}},
	} {
		type answer struct {
			out string
			err error
		}
		done := make(chan answer, 1)
		go func() {
			out, err := runHook(command, spec, env, bash("make"))
			done <- answer{out, err}
		}()
		deadline := time.Now().Add(20 * time.Second)
		for len(pending()) == 0 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		asks := pending()
		if len(asks) != 1 || asks[0].Harness != "claude" || asks[0].Command != "make" || asks[0].Cwd != worktree || asks[0].Request != "r-20261124-100000-aaaa" {
			t.Fatalf("%s: asks %+v, want the one command, from claude", c.decision, asks)
		}
		if err := approvals.Decide(home, asks[0].ID, approvals.Decision{Decision: c.decision, By: "op@example.com", Reason: "use make check"}); err != nil {
			t.Fatal(err)
		}
		got := <-done
		for _, w := range c.want {
			if got.err != nil || !strings.Contains(got.out, w) {
				t.Errorf("%s: answer %s (%v), want %s", c.decision, got.out, got.err, w)
			}
		}
	}
}

func TestTheGuardHookDeniesUnknownToolsAndStripsMCPPrefix(t *testing.T) {
	t.Parallel()
	needBun(t)
	spec, worktree := setup(t, []string{"read", "bash"})
	policy := filepath.Join(t.TempDir(), "guard.json")
	if err := os.WriteFile(policy, []byte(`{"writable":[],"no_tests":true,"allowed_tools":["done","bash"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"T12_WORKTREE=" + envMap(spec.Env)["T12_WORKTREE"], "T12_GUARD_POLICY=" + policy}
	for _, c := range []struct {
		name string
		call string
		want []string
	}{
		{"allowed t12 host tool", `{"tool_name":"mcp__t12__done","tool_input":{},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"allow"`}},
		{"unlisted t12 tool", `{"tool_name":"mcp__t12__other","tool_input":{},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"deny"`, "not in the allowlist"}},
		{"unknown claude builtin", `{"tool_name":"WebFetch","tool_input":{},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"deny"`, "not in the allowlist"}},
		{"foreign mcp tool", `{"tool_name":"mcp__evil__done","tool_input":{},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"deny"`, "not in the allowlist"}},
		{"mcp bash still checked by no_tests", `{"tool_name":"mcp__t12__bash","tool_input":{"command":"bun test"},"cwd":"` + worktree + `"}`,
			[]string{`"permissionDecision":"deny"`, "test suite"}},
	} {
		out, err := hook(t, spec, env, c.call)
		for _, w := range c.want {
			if err != nil || !strings.Contains(out, w) {
				t.Errorf("%s: answer %s (%v), want %s", c.name, out, err, w)
			}
		}
	}
}
