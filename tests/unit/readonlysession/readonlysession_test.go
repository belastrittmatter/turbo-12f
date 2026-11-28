package readonlysession_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
)

func repo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "app"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func run(t *testing.T, dir string, session func(omprpc.Spec) omprpc.Outcome) error {
	t.Helper()
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = readonlysession.Run(readonlysession.Spec{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Role: "code-review", ID: "x",
		Prompt: "look", Tool: "answer", Args: schema.Object(map[string]any{}), Check: func(map[string]any) string { return "" }},
		readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"})
	return err
}

// A read-only session that changes the worktree through its shell (the cage mounts it read-write) is an error
// that names the paths, and the tree is back as it was.
func TestASessionThatWritesTheWorktreeIsAnErrorAndTheTreeIsRestored(t *testing.T) {
	t.Parallel()
	dir := repo(t)
	err := run(t, dir, func(omprpc.Spec) omprpc.Outcome {
		_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x\n"), 0o644)
		return omprpc.Outcome{}
	})
	if err == nil || !strings.Contains(err.Error(), "a.txt") || !strings.Contains(err.Error(), "new.txt") {
		t.Fatalf("error %v, want one naming a.txt and new.txt", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "one\n" {
		t.Errorf("a.txt is %q, want it restored", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); err == nil {
		t.Error("new.txt is still there")
	}
}

func TestASessionOnADirtyTreeKeepsTheUncommittedWorkAndErrorsOnlyWhenItAddsChanges(t *testing.T) {
	t.Parallel()
	dir := repo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("candidate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(t, dir, func(omprpc.Spec) omprpc.Outcome { return omprpc.Outcome{} }); err != nil {
		t.Fatalf("a session that changed nothing on a dirty tree: %v", err)
	}
	err := run(t, dir, func(omprpc.Spec) omprpc.Outcome {
		_ = os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x\n"), 0o644)
		return omprpc.Outcome{}
	})
	if err == nil || !strings.Contains(err.Error(), "new.txt") {
		t.Fatalf("error %v, want one naming new.txt", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "candidate\n" {
		t.Errorf("a.txt is %q, want the candidate's uncommitted work kept", data)
	}
}

func TestCostNormalizesCombinedAgyUsageAndIgnoresUnknownModel(t *testing.T) {
	t.Parallel()
	now := time.Now()
	got := readonlysession.Cost(readonlysession.Options{Harness: "agy", Model: "gemini-4-neon", Thinking: "medium"},
		omprpc.Outcome{Usage: []omprpc.ModelUsage{{Model: "gemini-4-neon-high", Input: 10, Output: 5}}}, now)
	if got.Model != "gemini-4-neon" || got.Thinking != "medium" || got.Tokens != 15 {
		t.Errorf("combined agy usage = %+v, want model gemini-4-neon + thinking medium", got)
	}
	unknown := readonlysession.Cost(readonlysession.Options{Harness: "agy", Model: "gemini-4-neon", Thinking: "high"},
		omprpc.Outcome{Usage: []omprpc.ModelUsage{{Model: "unknown", Input: 5}}}, now)
	if unknown.Model != "gemini-4-neon" || unknown.Thinking != "high" {
		t.Errorf("unknown usage overwrote model: %+v", unknown)
	}
}

func TestAgyReadOnlySessionForwardsAuthEnvOnlyWhenConfigured(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	dir := repo(t)
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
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

	envMap := func(kvs []string) map[string]string {
		out := map[string]string{}
		for _, kv := range kvs {
			k, v, _ := strings.Cut(kv, "=")
			out[k] = v
		}
		return out
	}

	var gotEnv []string
	var policy map[string]any
	called := false
	_, _, _, err = readonlysession.Run(
		readonlysession.Spec{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Role: "code-review", ID: "x",
			Prompt: "look", Tool: "answer", Args: schema.Object(map[string]any{}), Check: func(map[string]any) string { return "" },
			AllowRead: []string{"/tmp/allowed"}},
		readonlysession.Options{
			Harness:    "agy",
			NoCommands: true,
			RealHome:   realHome,
			Environ: []string{
				"PATH=" + os.Getenv("PATH"),
				"GEMINI_API_KEY=gem-secret",
				"GOOGLE_GEMINI_BASE_URL=https://gem.test",
				"AGY_ADC_AUTH=true",
				"GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
				"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
				"GOOGLE_CLOUD_LOCATION=us-central1",
				"GITHUB_TOKEN=gh-secret",
			},
			Session: func(s omprpc.Spec) omprpc.Outcome {
				called = true
				gotEnv = s.Env
				m := envMap(s.Env)
				if raw, rerr := os.ReadFile(m["T12_GUARD_POLICY"]); rerr == nil {
					_ = json.Unmarshal(raw, &policy)
				}
				return omprpc.Outcome{}
			},
		},
	)
	if err != nil || !called {
		t.Fatalf("configured run failed: called=%v err=%v", called, err)
	}
	got := envMap(gotEnv)
	if got["HOME"] == "" {
		t.Fatal("configured run missing HOME")
	}
	if _, leaked := got["GITHUB_TOKEN"]; leaked {
		t.Fatalf("GITHUB_TOKEN leaked into spec.Env: %v", got)
	}
	for k, want := range map[string]string{
		"GEMINI_API_KEY":                 "gem-secret",
		"GOOGLE_GEMINI_BASE_URL":         "https://gem.test",
		"AGY_ADC_AUTH":                   "true",
		"GOOGLE_APPLICATION_CREDENTIALS": "/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT":     "qp-1",
		"GOOGLE_CLOUD_LOCATION":          "us-central1",
	} {
		if got[k] != want {
			t.Errorf("configured env[%s] = %q, want %q", k, got[k], want)
		}
	}
	if policy["confine"] != true || !reflect.DeepEqual(policy["allow_read"], []any{"/tmp/allowed"}) ||
		!reflect.DeepEqual(policy["allowed_tools"], []any{"answer"}) {
		t.Fatalf("guard policy = %v, want confine=true, allow_read=[/tmp/allowed], and allowed_tools=[answer]", policy)
	}

	gotEnv = nil
	called = false
	_, _, _, err = readonlysession.Run(
		readonlysession.Spec{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Role: "code-review", ID: "y",
			Prompt: "look", Tool: "answer", Args: schema.Object(map[string]any{}), Check: func(map[string]any) string { return "" }},
		readonlysession.Options{
			Harness:    "agy",
			NoCommands: true,
			RealHome:   t.TempDir(),
			Environ: []string{
				"PATH=" + os.Getenv("PATH"),
				"GEMINI_API_KEY=gem-secret",
				"GOOGLE_GEMINI_BASE_URL=https://gem.test",
				"AGY_ADC_AUTH=false",
				"GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
				"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
				"GOOGLE_CLOUD_LOCATION=us-central1",
				"GITHUB_TOKEN=gh-secret",
			},
			Session: func(s omprpc.Spec) omprpc.Outcome {
				called = true
				gotEnv = s.Env
				return omprpc.Outcome{}
			},
		},
	)
	if err != nil || !called {
		t.Fatalf("unconfigured run failed: called=%v err=%v", called, err)
	}
	gotUnconfigured := envMap(gotEnv)
	if gotUnconfigured["HOME"] == "" {
		t.Fatal("unconfigured run missing HOME")
	}
	for _, key := range []string{
		"GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH",
		"GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_QUOTA_PROJECT", "GOOGLE_CLOUD_LOCATION",
		"GITHUB_TOKEN",
	} {
		if _, leaked := gotUnconfigured[key]; leaked {
			t.Errorf("unconfigured spec.Env leaked %s", key)
		}
	}
}

func TestReadOnlySessionUsesReadOnlyWorkerPromptsWithoutEscalateOrDevScript(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun not installed")
	}
	dir := repo(t)
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	flagValue := func(argv []string, name string) string {
		if i := slices.Index(argv, name); i >= 0 && i+1 < len(argv) {
			return argv[i+1]
		}
		return ""
	}
	envValue := func(envs []string, key string) string {
		for _, kv := range envs {
			if k, v, ok := strings.Cut(kv, "="); ok && k == key {
				return v
			}
		}
		return ""
	}

	for _, harness := range []string{"agy", "omp", "claude"} {
		t.Run(harness, func(t *testing.T) {
			var captured string
			var promptPath string
			opts := readonlysession.Options{
				Harness:    harness,
				NoCommands: true,
				RealHome:   t.TempDir(),
				Environ:    []string{"PATH=" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=" + t.TempDir()},
				Session: func(s omprpc.Spec) omprpc.Outcome {
					switch harness {
					case "agy":
						p := filepath.Join(envValue(s.Env, "HOME"), ".gemini", "config", "plugins", "t12-worker", "rules", "AGENTS.md")
						raw, rerr := os.ReadFile(p)
						if rerr != nil {
							t.Fatalf("read %s: %v", p, rerr)
						}
						captured = string(raw)
					case "omp":
						promptPath = flagValue(s.Argv, "--system-prompt")
						raw, rerr := os.ReadFile(promptPath)
						if rerr != nil {
							t.Fatalf("read %s: %v", promptPath, rerr)
						}
						captured = string(raw)
					case "claude":
						captured = flagValue(s.Argv, "--system-prompt")
					}
					return omprpc.Outcome{}
				},
			}
			if _, _, _, err := readonlysession.Run(readonlysession.Spec{
				Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Role: "code-review", ID: harness,
				Prompt: "look", Tool: "answer", Args: schema.Object(map[string]any{}), Check: func(map[string]any) string { return "" },
			}, opts); err != nil {
				t.Fatalf("Run(%s): %v", harness, err)
			}
			if captured == "" {
				t.Fatalf("%s captured empty worker prompt", harness)
			}
			if strings.Contains(strings.ToLower(captured), "escalate") {
				t.Errorf("%s worker prompt mentions escalate:\n%s", harness, captured)
			}
			if strings.Contains(captured, "t12v.sh") {
				t.Errorf("%s worker prompt leaks t12v.sh:\n%s", harness, captured)
			}
			if harness == "omp" && filepath.Base(promptPath) != "omp-readonly-worker.md" {
				t.Errorf("omp system-prompt = %q, want omp-readonly-worker.md", promptPath)
			}
			if (harness == "omp" || harness == "claude") && !strings.Contains(captured, "context7 tools") {
				t.Errorf("%s worker prompt missing context7 guidance:\n%s", harness, captured)
			}
		})
	}
}

func TestAgySessionWiresMaxCostAndMaxTokens(t *testing.T) {
	t.Parallel()
	dir := repo(t)
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	var gotSpec omprpc.Spec
	_, _, _, err = readonlysession.Run(
		readonlysession.Spec{Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Role: "code-review", ID: "cap",
			Prompt: "look", Tool: "answer", Args: schema.Object(map[string]any{}), Check: func(map[string]any) string { return "" }},
		readonlysession.Options{
			Harness:    "agy",
			NoCommands: true,
			MaxCostUSD: 0.75,
			MaxTokens:  12345,
			BunBin:     "/usr/bin/bun",
			RealHome:   t.TempDir(),
			Environ:    []string{"PATH=" + os.Getenv("PATH")},
			Session: func(s omprpc.Spec) omprpc.Outcome {
				gotSpec = s
				return omprpc.Outcome{}
			},
		},
	)
	if err != nil {
		t.Fatalf("agy readonlysession failed: %v", err)
	}
	if gotSpec.MaxCost == nil || *gotSpec.MaxCost != 0.75 || gotSpec.MaxTokens != 12345 {
		t.Fatalf("agy spec MaxCost=%v MaxTokens=%d, want 0.75 and 12345", gotSpec.MaxCost, gotSpec.MaxTokens)
	}
}

func TestRepeatedSessionsWithSameIDPreserveBothTranscriptsAndHashThem(t *testing.T) {
	t.Parallel()
	dir := repo(t)
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	writeSession := func(payload string) (readonlysession.Info, error) {
		_, _, info, err := readonlysession.Run(
			readonlysession.Spec{
				Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Role: "code-review", ID: "abc123",
				Prompt: "look", Tool: "answer", Args: schema.Object(map[string]any{}),
				Check: func(map[string]any) string { return "" },
			},
			readonlysession.Options{
				NoCommands: true,
				Session: func(s omprpc.Spec) omprpc.Outcome {
					if err := os.WriteFile(s.Transcript, []byte(payload), 0o600); err != nil {
						t.Fatalf("write transcript: %v", err)
					}
					return omprpc.Outcome{Status: omprpc.StatusAccepted}
				},
			},
		)
		return info, err
	}

	info1, err := writeSession(`{"turn":1}` + "\n")
	if err != nil {
		t.Fatal(err)
	}
	info2, err := writeSession(`{"turn":2}` + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if info1.Transcript == info2.Transcript {
		t.Fatalf("repeated session reused path %s", info1.Transcript)
	}
	if filepath.Base(info1.Transcript) != "transcript-abc123.jsonl" || filepath.Base(info2.Transcript) != "transcript-abc123-2.jsonl" {
		t.Fatalf("unexpected paths: %s, %s", info1.Transcript, info2.Transcript)
	}
	got1, err := os.ReadFile(info1.Transcript)
	if err != nil || string(got1) != `{"turn":1}`+"\n" {
		t.Fatalf("first transcript = %q (%v)", got1, err)
	}
	got2, err := os.ReadFile(info2.Transcript)
	if err != nil || string(got2) != `{"turn":2}`+"\n" {
		t.Fatalf("second transcript = %q (%v)", got2, err)
	}
	if info1.TranscriptRef == nil || info2.TranscriptRef == nil {
		t.Fatalf("expected hashed TranscriptRef on both runs: %+v %+v", info1.TranscriptRef, info2.TranscriptRef)
	}
	if info1.TranscriptRef.SHA256 == info2.TranscriptRef.SHA256 {
		t.Fatalf("expected distinct hashes: %s", info1.TranscriptRef.SHA256)
	}
	if problems := home.Verify("r-1"); len(problems) > 0 {
		t.Fatalf("home.Verify problems: %v", problems)
	}
}

func TestOversizedTranscriptCutsOnLineBoundaryKeepingValidJSONL(t *testing.T) {
	t.Parallel()
	dir := repo(t)
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	const limit = 8 << 20
	var b strings.Builder
	b.Grow(limit + 1024)
	pad := strings.Repeat("a", 50)
	lineCount := 0
	for b.Len() <= limit+37 {
		lineCount++
		b.WriteString(`{"dir":"in","pad":"`)
		b.WriteString(pad)
		b.WriteString(`","seq":`)
		b.WriteString(string(rune('0' + lineCount%10)))
		b.WriteString("}\n")
	}
	lastLine := `{"dir":"out","final":true}`
	b.WriteString(lastLine + "\n")
	payload := b.String()

	_, _, info, err := readonlysession.Run(
		readonlysession.Spec{
			Home: home, Request: "r-1", Lane: "t1", Worktree: dir, Role: "code-review", ID: "big",
			Prompt: "look", Tool: "answer", Args: schema.Object(map[string]any{}),
			Check: func(map[string]any) string { return "" },
		},
		readonlysession.Options{
			NoCommands: true,
			Session: func(s omprpc.Spec) omprpc.Outcome {
				if err := os.WriteFile(s.Transcript, []byte(payload), 0o600); err != nil {
					t.Fatalf("write transcript: %v", err)
				}
				return omprpc.Outcome{Status: omprpc.StatusAccepted}
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if info.TranscriptRef == nil {
		t.Fatal("expected TranscriptRef")
	}
	saved, err := home.ReadBlob("r-1", *info.TranscriptRef)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(saved)), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected meta line plus kept transcript lines, got %d lines", len(lines))
	}
	if !strings.Contains(lines[0], `"dir":"meta"`) {
		t.Fatalf("first line = %q, want meta note", lines[0])
	}
	for i, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatalf("line %d is invalid JSON: %q", i+1, line)
		}
	}
	if lines[len(lines)-1] != lastLine {
		t.Fatalf("last line = %q, want %q", lines[len(lines)-1], lastLine)
	}

	exact := omprpc.TrimTranscript([]byte("{\"a\":1}\n{\"b\":2}\n"), 8)
	if got, want := string(exact), "{\"dir\":\"meta\",\"note\":\"transcript cut to its last 8 MiB\"}\n{\"b\":2}\n"; got != want {
		t.Fatalf("exact line boundary cut = %q, want %q", got, want)
	}
	noNewline := omprpc.TrimTranscript([]byte(`{"huge":"`+strings.Repeat("x", 32)+`"}`), 16)
	if got, want := string(noNewline), "{\"dir\":\"meta\",\"note\":\"transcript cut to its last 8 MiB\"}\n"; got != want {
		t.Fatalf("single giant line cut = %q, want %q", got, want)
	}
}
