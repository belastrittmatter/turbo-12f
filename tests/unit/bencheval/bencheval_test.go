package bencheval_test

import (
	"bytes"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/bencheval"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func approxEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestPassAtKAndPassPowK(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name            string
		n, c, k         int
		wantAt, wantPow float64
	}{
		{"zero_n", 0, 0, 1, 0, 0},
		{"negative_n", -2, 1, 1, 0, 0},
		{"zero_k", 3, 2, 0, 0, 0},
		{"k_exceeds_n", 2, 2, 3, 0, 1},
		{"zero_pass", 3, 0, 2, 0, 0},
		{"all_pass", 3, 3, 3, 1, 1},
		{"c_exceeds_n", 3, 5, 2, 1, 1},
		{"n_minus_c_lt_k", 3, 2, 2, 1, 4.0 / 9.0},
		{"single_pass_k1", 3, 1, 1, 1.0 / 3.0, 1.0 / 3.0},
		{"single_pass_k2", 3, 1, 2, 2.0 / 3.0, 1.0 / 9.0},
		{"single_pass_k3", 3, 1, 3, 1.0, 1.0 / 27.0},
		{"two_of_five_k2", 5, 2, 2, 0.7, 0.16},
		{"large_n_no_overflow", 100, 1, 50, 0.5, math.Pow(0.01, 50)},
		{"single_trial_pass", 1, 1, 1, 1, 1},
		{"single_trial_fail", 1, 0, 1, 0, 0},
	}
	for _, tc := range cases {
		gotAt := bencheval.PassAtK(tc.n, tc.c, tc.k)
		if math.IsNaN(gotAt) || !approxEqual(gotAt, tc.wantAt, 1e-9) {
			t.Errorf("%s PassAtK(%d,%d,%d) = %v, want %v", tc.name, tc.n, tc.c, tc.k, gotAt, tc.wantAt)
		}
		gotPow := bencheval.PassPowK(tc.n, tc.c, tc.k)
		if math.IsNaN(gotPow) || !approxEqual(gotPow, tc.wantPow, 1e-9) {
			t.Errorf("%s PassPowK(%d,%d,%d) = %v, want %v", tc.name, tc.n, tc.c, tc.k, gotPow, tc.wantPow)
		}
	}
}

func TestSpread(t *testing.T) {
	t.Parallel()
	empty := bencheval.Spread(nil)
	if empty.Count != 0 || empty.Median != 0 || empty.IQR != 0 {
		t.Fatalf("empty Spread = %+v, want zero", empty)
	}
	single := bencheval.Spread([]float64{42.5})
	if single.Count != 1 || single.Median != 42.5 || single.P25 != 42.5 || single.P75 != 42.5 || single.IQR != 0 {
		t.Fatalf("single Spread = %+v, want median=42.5 iqr=0", single)
	}
	multi := bencheval.Spread([]float64{30, 10, 20, math.NaN()})
	if multi.Count != 3 || !approxEqual(multi.Median, 20, 1e-9) || !approxEqual(multi.P25, 15, 1e-9) || !approxEqual(multi.P75, 25, 1e-9) || !approxEqual(multi.IQR, 10, 1e-9) {
		t.Fatalf("multi Spread = %+v, want med=20 p25=15 p75=25 iqr=10", multi)
	}
}

// putLog replaces the request's event log with the lines of data, as a log that predates hash chaining.
func putLog(t *testing.T, h record.Home, req string, data []byte) {
	t.Helper()
	dbtest.RewriteEvents(t, h.DB, record.RequestStream(req), bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")))
}

func TestSumRequestTokens(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	lines := strings.Join([]string{
		`{"seq":1,"type":"request-opened","detail":{"title":"x"}}`,
		`{"seq":2,"type":"session","detail":{"id":"s1","usage":[{"model":"m","input":100,"output":50,"cache_read":200,"cache_write":30,"reasoning":40}]}}`,
		`{"seq":3,"type":"merged","lane":"t1"}`,
		`{"seq":4,"type":"session","detail":{"id":"s2","usage":[{"model":"m","input":10,"output":20},{"model":"m","cache_read":5,"cache_write":15,"reasoning":99}]}}`,
	}, "\n") + "\n"
	putLog(t, h, "r-1", []byte(lines))
	got, err := bencheval.SumRequestTokens(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	want := (100 + 50 + 200 + 30) + (10 + 20) + (5 + 15)
	if got != want {
		t.Fatalf("SumRequestTokens = %d, want %d (must not double-count reasoning)", got, want)
	}
	putLog(t, h, "r-bad", []byte(`{"seq":1,"type":"session","detail":{"usage":"not-a-list"}}`+"\n"))
	if _, err := bencheval.SumRequestTokens(h, "r-bad"); err == nil {
		t.Fatal("expected error for a session event whose usage is malformed")
	}

	real, err := os.ReadFile(filepath.Join("..", "benchreport", "testdata", "request.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	putLog(t, h, "r-real", real)
	realTokens, err := bencheval.SumRequestTokens(h, "r-real")
	if err != nil || realTokens <= 0 {
		t.Fatalf("SumRequestTokens(real log) = %d, %v", realTokens, err)
	}
}

func TestParseAndSummarizeBaselineLog(t *testing.T) {
	t.Parallel()
	logText := strings.Join([]string{
		"arm: t12-omp-r1  harness: omp",
		"bench: pass arm=t12-omp-r1 task=plant-sitting request=r-1 lanes=1/1 paused=0 blocked=0 elapsed=10s tokens=1000 home=/tmp/h1",
		"bench: pass arm=t12-omp-r2 task=plant-sitting request=r-2 lanes=1/1 paused=0 blocked=0 elapsed=20s tokens=1500 home=/tmp/h2",
		"bench: fail arm=t12-omp-r3 task=plant-sitting request=r-3 lanes=1/1 paused=0 blocked=0 elapsed=30s tokens=2000 hidden-check=bad home=/tmp/h3",
		"bench: fail arm=t12-omp-r1 task=bike-hours request=r-4 lanes=1/1 paused=0 blocked=0 elapsed=40s tokens=3000 flow-exit=1 home=/tmp/h4",
		"bench: fail arm=t12-omp-r2 task=bike-hours request=r-5 lanes=1/1 paused=0 blocked=0 elapsed=50s tokens=3500 flow-exit=1 home=/tmp/h5",
		"bench: fail arm=t12-omp-r3 task=bike-hours request=r-6 lanes=1/1 paused=0 blocked=0 elapsed=60s tokens=4000 flow-exit=1 home=/tmp/h6",
		"bench: not-run arm=t12-claude-r1 task=/tmp/tasks/bike-hours.json (bench.sh stopped before the flow)",
	}, "\n")
	runs, err := bencheval.ParseBaselineLog(strings.NewReader(logText))
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 7 {
		t.Fatalf("parsed %d runs, want 7", len(runs))
	}
	sum := bencheval.Summarize(runs)
	if sum.K != 3 || sum.Overall.Trials != 6 || sum.Overall.Passed != 2 || sum.Overall.NotRun != 1 {
		t.Fatalf("unexpected overall summary: %+v", sum.Overall)
	}
	if !approxEqual(sum.Overall.PassAt1, 1.0/3.0, 1e-9) {
		t.Fatalf("overall PassAt1 = %v, want 1/3", sum.Overall.PassAt1)
	}
	if !approxEqual(sum.Overall.PassAtK, 0.5, 1e-9) {
		t.Fatalf("overall PassAtK = %v, want 0.5 (macro mean across tasks)", sum.Overall.PassAtK)
	}
	if !approxEqual(sum.Overall.PassPowK, (8.0/27.0)/2.0, 1e-9) {
		t.Fatalf("overall PassPowK = %v, want %v", sum.Overall.PassPowK, (8.0/27.0)/2.0)
	}
	if !approxEqual(sum.Overall.Elapsed.Median, 35, 1e-9) || !approxEqual(sum.Overall.Elapsed.IQR, 25, 1e-9) {
		t.Fatalf("overall elapsed spread = %+v, want median=35 iqr=25", sum.Overall.Elapsed)
	}
	if !approxEqual(sum.Overall.Tokens.Median, 2500, 1e-9) || !approxEqual(sum.Overall.Tokens.IQR, 1750, 1e-9) {
		t.Fatalf("overall token spread = %+v, want median=2500 iqr=1750", sum.Overall.Tokens)
	}
	formatted := bencheval.FormatSummary(sum)
	for _, want := range []string{"plant-sitting", "bike-hours", "pass@3", "pass^3", "overall", "not-run: 1"} {
		if !strings.Contains(formatted, want) {
			t.Errorf("FormatSummary missing %q:\n%s", want, formatted)
		}
	}

	singleRuns, err := bencheval.ParseBaselineLog(strings.NewReader(
		"bench: pass arm=t12-omp-r1 task=plant-sitting request=r-1 lanes=1/1 paused=0 blocked=0 elapsed=12s tokens=500 home=/tmp/h\n",
	))
	if err != nil {
		t.Fatal(err)
	}
	singleSum := bencheval.Summarize(singleRuns)
	if singleSum.K != 1 || singleSum.Overall.PassAt1 != 1 || singleSum.Overall.PassAtK != 1 || singleSum.Overall.PassPowK != 1 || singleSum.Overall.Elapsed.IQR != 0 || singleSum.Overall.Tokens.IQR != 0 {
		t.Fatalf("single-repeat summary invalid: %+v", singleSum)
	}
}

func makeProjectRepo(t *testing.T) (repoDir, mainSHA string) {
	t.Helper()
	repoDir = filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-q", "-b", "main")
	runGit("config", "user.name", "test")
	runGit("config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repoDir, "server.mjs"), []byte("console.log('base')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "-A")
	runGit("-c", "commit.gpgsign=false", "commit", "-q", "-m", "initial")
	mainSHA = runGit("rev-parse", "refs/heads/main")

	runGit("checkout", "-q", "-b", "staging")
	if err := os.MkdirAll(filepath.Join(repoDir, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	projectJSON := `{
  "schema": 1,
  "name": "demo-brownfield",
  "type": "web-app",
  "stack": "Node.js",
  "cage_image": "t12-web-blog:2",
  "serve_url": "http://127.0.0.1:8787",
  "branches": { "main": "main", "staging": "staging" },
  "delivery": { "target": "cloudflare-workers" },
  "commands": {
    "install": ["true"],
    "build": ["node", "--check", "server.mjs"],
    "lint": ["node", "--check", "server.mjs"],
    "typecheck": ["node", "--check", "server.mjs"],
    "unit": ["true"],
    "unit_files": ["node", "--test", "{files}"],
    "serve": ["node", "server.mjs"],
    "deploy_dry_run": ["node", "--check", "server.mjs"]
  },
  "globs": { "source": ["server.mjs"], "test": ["test/**/*.test.mjs"] }
}`
	if err := os.WriteFile(filepath.Join(repoDir, ".t12", "config.json"), []byte(projectJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".t12", "preferences.json"), []byte("{\"schema\":1}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "-f", ".t12/config.json", ".t12/preferences.json")
	runGit("-c", "commit.gpgsign=false", "commit", "-q", "-m", "adopt staging")
	runGit("checkout", "-q", "main")
	return repoDir, mainSHA
}

func TestGradePreFlightAndExecution(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	missingCheck := filepath.Join(tmp, "missing.sh")
	if _, err := bencheval.Grade(bencheval.GradeSpec{ScriptPath: missingCheck}); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected not-exist error for missing script, got %v", err)
	}
	nonExec := filepath.Join(tmp, "noexec.sh")
	if err := os.WriteFile(nonExec, []byte("#!/usr/bin/env bash\nexit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bencheval.Grade(bencheval.GradeSpec{ScriptPath: nonExec}); err == nil || !strings.Contains(err.Error(), "not executable") {
		t.Fatalf("expected non-executable error, got %v", err)
	}

	repoDir, mainSHA := makeProjectRepo(t)
	h := recordtest.New(t)
	workRoot := filepath.Join(tmp, "evals")

	inRepoCheck := filepath.Join(repoDir, "leak.sh")
	if err := os.WriteFile(inRepoCheck, []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := bencheval.Grade(bencheval.GradeSpec{Home: h, Request: "r-1", RepoDir: repoDir, ScriptPath: inRepoCheck}); err == nil || !strings.Contains(err.Error(), "outside project repo") {
		t.Fatalf("expected rejection for check inside project repo, got %v", err)
	}
	_ = os.Remove(inRepoCheck)

	checkPath := filepath.Join(tmp, "hidden-check.sh")
	checkBody := "#!/usr/bin/env bash\nset -euo pipefail\necho \"ASSERT_OK:$APP\"\n"
	if err := os.WriteFile(checkPath, []byte(checkBody), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := bencheval.Grade(bencheval.GradeSpec{
		Home:       h,
		Request:    "r-1",
		RepoDir:    repoDir,
		MainSHA:    "0000000000000000000000000000000000000000",
		ScriptPath: checkPath,
		Exec: func(runner.Spec) (runner.Observation, error) {
			t.Fatal("must not execute when main moved")
			return runner.Observation{}, nil
		},
	}); err == nil || !strings.Contains(err.Error(), "main branch main moved") {
		t.Fatalf("expected main moved error, got %v", err)
	}

	var capturedDir string
	var capturedSpec runner.Spec
	res, err := bencheval.Grade(bencheval.GradeSpec{
		Home:       h,
		Request:    "r-1",
		RepoDir:    repoDir,
		MainSHA:    mainSHA,
		ScriptPath: checkPath,
		Workdir:    workRoot,
		Exec: func(spec runner.Spec) (runner.Observation, error) {
			capturedSpec = spec
			capturedDir = spec.Dir
			if _, statErr := os.Stat(filepath.Join(spec.Dir, "hidden-check.sh")); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("hidden check script must not be copied into eval worktree %s", spec.Dir)
			}
			if _, statErr := os.Stat(filepath.Join(spec.Dir, ".t12", "config.json")); statErr != nil {
				t.Fatalf("eval worktree should check out staging with .t12/config.json: %v", statErr)
			}
			return runner.Observation{ExitCode: 0, Stdout: "checked ok"}, nil
		},
	})
	if err != nil || !res.Passed || res.Branch != "staging" || res.MainSHA != mainSHA {
		t.Fatalf("expected pass, got res=%+v err=%v", res, err)
	}
	if capturedDir == repoDir || !strings.HasPrefix(capturedDir, workRoot) {
		t.Fatalf("expected isolated eval worktree under %s, got %s", workRoot, capturedDir)
	}
	if capturedSpec.Sandbox == nil || capturedSpec.Sandbox.Adapter != "docker" || capturedSpec.Sandbox.Image != "t12-web-blog:2" {
		t.Fatalf("unexpected sandbox spec: %+v", capturedSpec.Sandbox)
	}
	if len(capturedSpec.Argv) < 3 || !strings.Contains(capturedSpec.Argv[2], "ASSERT_OK:$APP") || !strings.Contains(capturedSpec.Argv[2], "export APP='http://127.0.0.1:8787'") {
		t.Fatalf("unexpected command script: %v", capturedSpec.Argv)
	}
	if _, statErr := os.Stat(capturedDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected eval worktree %s to be removed on defer", capturedDir)
	}
	wtList, _ := exec.Command("git", "-C", repoDir, "worktree", "list", "--porcelain").CombinedOutput()
	if strings.Count(string(wtList), "worktree ") != 1 {
		t.Fatalf("stale git worktree left behind:\n%s", wtList)
	}

	longFailure := "ASSERTION_FAIL: " + strings.Repeat("x", 450) + " expected Gartenweg 5, 10115 Berlin"
	failRes, failErr := bencheval.Grade(bencheval.GradeSpec{
		Home:       h,
		Request:    "r-1",
		RepoDir:    repoDir,
		MainSHA:    mainSHA,
		ScriptPath: checkPath,
		Workdir:    workRoot,
		Exec: func(spec runner.Spec) (runner.Observation, error) {
			return runner.Observation{ExitCode: 1, Stderr: longFailure}, nil
		},
	})
	if failErr == nil || failRes.Passed || !strings.Contains(failRes.Failure, longFailure) || !strings.Contains(failErr.Error(), longFailure) {
		t.Fatalf("expected full assertion text on failure, got res=%+v err=%v", failRes, failErr)
	}
}
