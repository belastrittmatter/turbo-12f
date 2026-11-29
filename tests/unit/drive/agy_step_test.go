package drive_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

func TestAgyHarnessWorkerStepUsesSchemaModeIsolatesHomeRetriesRejectionAndLogsRuns(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	realHome := filepath.Join(t.TempDir(), "real-home")
	if err := os.MkdirAll(filepath.Join(realHome, ".gemini", "antigravity-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(realHome, ".gemini", "config", "plugins", "superpowers"), 0o755); err != nil {
		t.Fatal(err)
	}
	runsDir := filepath.Join(t.TempDir(), "runs-manifest")

	r.d.Harness = "agy"
	r.d.AgyCmd = []string{"/usr/local/bin/agy"}
	r.d.Omp.Model = "gemini-4-carbon-medium"
	r.d.BunBin = "/usr/local/bin/bun"
	r.d.AgyGuardHook = "/scratch/agy/guard-hook.ts"
	r.d.AgyPrompt = "# agy worker prompt\n"
	r.d.RealHome = realHome
	r.d.RunsDir = runsDir

	r.writeRun("gh-43", obj{"source": obj{"ref": "All-Chat-Bridge-for-CRM/ConvoRelay#43"}})
	r.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
		switch argv[1] {
		case "context":
			return r.defaultHandle(argv, dir)
		case "tool-schema":
			if has(argv, "--host-tools") {
				t.Errorf("agy harness must not request --host-tools: %v", argv)
			}
			return drive.Result{Stdout: `{"type":"object","required":["tool","args"]}`}, nil
		case "act":
			return r.act(argv[2:]), nil
		}
		return drive.Result{Stdout: "ok\n"}, nil
	}

	actCalls := 0
	var parsedBys []string
	r.act = func(args []string) drive.Result {
		actCalls++
		if how, ok := flagValue(args, "--parsed-by"); ok {
			parsedBys = append(parsedBys, how)
		}
		if actCalls == 1 {
			return drive.Result{Stderr: "engineer_done: missing required field: summary\n", Code: 1}
		}
		return drive.Result{Stdout: "tdd: engineer done\n", Code: 0}
	}

	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		env := envOf(spec)
		if env["T12_ROLE_KIND"] != "engineer" || env["T12_WORKTREE"] != r.worktree {
			t.Errorf("unexpected worker env: %v", env)
		}
		if env["HOME"] == "" || env["HOME"] == realHome {
			t.Errorf("worker HOME was not isolated: %q", env["HOME"])
		}
		if _, err := os.Stat(filepath.Join(env["HOME"], ".gemini", "config", "plugins", "superpowers")); !os.IsNotExist(err) {
			t.Errorf("superpowers leaked into isolated HOME")
		}
		if _, err := os.Stat(filepath.Join(env["HOME"], ".gemini", "config", "plugins", "t12-worker", "hooks.json")); err != nil {
			t.Errorf("t12-worker hooks.json missing: %v", err)
		}
		schemaPath, ok := flagValue(spec.Argv, "--json-schema")
		if !ok || schemaPath == "" {
			t.Errorf("missing --json-schema in argv: %v", spec.Argv)
		}
		// Simulate first rejected call, then accepted retry.
		ok1, msg1, final1 := spec.OnCall("engineer_done", map[string]any{"question": "wrong"})
		if ok1 || final1 || !strings.Contains(msg1, "missing required field: summary") {
			t.Errorf("first OnCall = (%v, %q, %v)", ok1, msg1, final1)
		}
		ok2, msg2, final2 := spec.OnCall("engineer_done", map[string]any{"summary": "done", "tests": []any{}})
		if !ok2 || !final2 || msg2 != "tdd: engineer done" {
			t.Errorf("second OnCall = (%v, %q, %v)", ok2, msg2, final2)
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Detail: msg2, Turns: 2}
	}

	res := r.d.Step(drive.Row{TaskID: "gh-43", Phase: "tdd", Next: "engineer: engineer", TimeLeftS: new(120.0)})
	if res.Line != "tdd: engineer done" {
		t.Fatalf("Step line = %q, want 'tdd: engineer done'", res.Line)
	}
	if !reflect.DeepEqual(parsedBys, []string{"schema", "schema"}) {
		t.Fatalf("--parsed-by calls = %v, want [schema schema]", parsedBys)
	}

	runnerLog, err := os.ReadFile(filepath.Join(runsDir, "runner.log"))
	if err != nil {
		t.Fatalf("missing runner.log in RunsDir: %v", err)
	}
	if !strings.Contains(string(runnerLog), "dispatch lane=engineer issue=#43 pid=1") ||
		!strings.Contains(string(runnerLog), "pid=1 accepted") {
		t.Errorf("unexpected runner.log:\n%s", string(runnerLog))
	}
}

func TestAnAgyWorkerRefusesAWorktreeWithAgentsAndStartsNoSession(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.d.Harness = "agy"
	r.d.AgyCmd = []string{"agy"}
	r.d.RealHome = t.TempDir()
	r.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
		if argv[1] == "tool-schema" {
			return drive.Result{Stdout: `{"type":"object"}`}, nil
		}
		return r.defaultHandle(argv, dir)
	}
	if err := os.MkdirAll(filepath.Join(r.worktree, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.worktree, ".agents", "mcp_config.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	line := r.d.Step(row("red: red")).Line
	if !strings.HasPrefix(line, "red step refused: "+filepath.Join(r.worktree, ".agents")+" exists") || len(r.specs) != 0 {
		t.Errorf("line %q, %d sessions started", line, len(r.specs))
	}
}

func TestAnOmpWorkerStillStartsInAWorktreeWithAgents(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	if err := os.MkdirAll(filepath.Join(r.worktree, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.d.Step(row("red: red"))
	if spec := r.onlySpec(); spec.Dir != r.worktree {
		t.Errorf("dir %q", spec.Dir)
	}
}

func TestAgyDriveWorkerForwardsAuthEnvOnlyWhenConfigured(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	realHome := filepath.Join(t.TempDir(), "real-home")
	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(`{"modelProvider":"gemini"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.writeRun("demo-1", nil)
	r.d.Harness = "agy"
	r.d.AgyCmd = []string{"agy"}
	r.d.BunBin = "/usr/local/bin/bun"
	r.d.AgyGuardHook = "/scratch/agy/guard-hook.ts"
	r.d.AgyPrompt = "# agy worker prompt\n"
	r.d.RealHome = realHome
	r.d.Environ = []string{
		"PATH=/usr/bin",
		"GEMINI_API_KEY=gem-secret",
		"GOOGLE_GEMINI_BASE_URL=https://gem.test",
		"AGY_ADC_AUTH=true",
		"GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
		"GOOGLE_CLOUD_LOCATION=us-central1",
		"GITHUB_TOKEN=gh-secret",
	}
	r.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
		if argv[1] == "tool-schema" {
			return drive.Result{Stdout: `{"type":"object"}`}, nil
		}
		return r.defaultHandle(argv, dir)
	}
	var gotEnv map[string]string
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		gotEnv = envOf(spec)
		return omprpc.Outcome{Status: omprpc.StatusNoCall}
	}
	res := r.d.Step(row("red: red"))
	if gotEnv["HOME"] == "" || gotEnv["HOME"] == realHome {
		t.Fatalf("expected isolated HOME (step=%q), got %q", res.Line, gotEnv["HOME"])
	}
	if strings.HasPrefix(gotEnv["HOME"], r.d.Scratch) || strings.HasPrefix(gotEnv["HOME"], r.d.Home.Dir) {
		t.Fatalf("expected temp HOME outside scratch/home, got %q", gotEnv["HOME"])
	}
	if _, err := os.Lstat(gotEnv["HOME"]); !os.IsNotExist(err) {
		t.Errorf("expected temp HOME %q to be deleted after Step, got err=%v", gotEnv["HOME"], err)
	}
	if _, leaked := gotEnv["GITHUB_TOKEN"]; leaked {
		t.Fatalf("GITHUB_TOKEN leaked into drive agy env: %v", gotEnv)
	}
	for k, want := range map[string]string{
		"GEMINI_API_KEY":                 "gem-secret",
		"GOOGLE_GEMINI_BASE_URL":         "https://gem.test",
		"AGY_ADC_AUTH":                   "true",
		"GOOGLE_APPLICATION_CREDENTIALS": "/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT":     "qp-1",
		"GOOGLE_CLOUD_LOCATION":          "us-central1",
	} {
		if gotEnv[k] != want {
			t.Errorf("configured drive env[%s] = %q, want %q", k, gotEnv[k], want)
		}
	}

	rUn := newRig(t)
	rUn.writeRun("demo-1", nil)
	rUn.d.Harness = "agy"
	rUn.d.AgyCmd = []string{"agy"}
	rUn.d.BunBin = "/usr/local/bin/bun"
	rUn.d.AgyGuardHook = "/scratch/agy/guard-hook.ts"
	rUn.d.AgyPrompt = "# agy worker prompt\n"
	rUn.d.RealHome = t.TempDir()
	rUn.d.Environ = []string{
		"PATH=/usr/bin",
		"GEMINI_API_KEY=gem-secret",
		"GOOGLE_GEMINI_BASE_URL=https://gem.test",
		"AGY_ADC_AUTH=false",
		"GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
		"GOOGLE_CLOUD_LOCATION=us-central1",
		"GITHUB_TOKEN=gh-secret",
	}
	rUn.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
		if argv[1] == "tool-schema" {
			return drive.Result{Stdout: `{"type":"object"}`}, nil
		}
		return rUn.defaultHandle(argv, dir)
	}
	var gotUnconfigured map[string]string
	rUn.session = func(spec omprpc.Spec) omprpc.Outcome {
		gotUnconfigured = envOf(spec)
		return omprpc.Outcome{Status: omprpc.StatusNoCall}
	}
	resUn := rUn.d.Step(row("red: red"))
	if gotUnconfigured["HOME"] == "" {
		t.Fatalf("unconfigured drive run missing HOME (step=%q)", resUn.Line)
	}
	for _, key := range []string{
		"GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH",
		"GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_QUOTA_PROJECT", "GOOGLE_CLOUD_LOCATION",
		"GITHUB_TOKEN",
	} {
		if _, leaked := gotUnconfigured[key]; leaked {
			t.Errorf("unconfigured drive env leaked %s", key)
		}
	}
	if warn := rUn.err.String(); !strings.Contains(warn, "GEMINI_API_KEY") || !strings.Contains(warn, "modelProvider") {
		t.Errorf("expected GEMINI_API_KEY warning on d.Stderr, got %q", warn)
	}
}

func TestAgyDriveWorkerDeletesTempHomeOnPrepareFailure(t *testing.T) {
	isolatedTmp := filepath.Join(t.TempDir(), "tmp")
	if err := os.MkdirAll(isolatedTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", isolatedTmp)

	realHome := filepath.Join(t.TempDir(), "real-home")
	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "antigravity-oauth-token"), []byte("secret-tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(`{invalid`), 0o600); err != nil {
		t.Fatal(err)
	}

	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.d.Harness = "agy"
	r.d.AgyCmd = []string{"agy"}
	r.d.BunBin = "/usr/local/bin/bun"
	r.d.AgyGuardHook = "/scratch/agy/guard-hook.ts"
	r.d.AgyPrompt = "# agy worker prompt\n"
	r.d.RealHome = realHome
	r.d.Environ = []string{"PATH=/usr/bin", "GEMINI_API_KEY=gem-secret"}
	r.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
		if argv[1] == "tool-schema" {
			return drive.Result{Stdout: `{"type":"object"}`}, nil
		}
		return r.defaultHandle(argv, dir)
	}

	res := r.d.Step(row("red: red"))
	if !strings.HasPrefix(res.Line, "red step failed: agy session:") {
		t.Fatalf("Step line = %q, want prefix 'red step failed: agy session:'", res.Line)
	}
	entries, err := os.ReadDir(isolatedTmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("left temp dirs behind on PrepareSession error: %v", entries)
	}
	scratchEntries, err := os.ReadDir(r.d.Scratch)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range scratchEntries {
		if strings.HasPrefix(entry.Name(), "agy-home") {
			t.Errorf("unexpected agy-home entry inside Scratch: %s", entry.Name())
		}
	}
}
