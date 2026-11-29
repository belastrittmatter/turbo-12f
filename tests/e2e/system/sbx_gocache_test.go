package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// A second task of a project builds on what the first left: the standard library is compiled once
// into the project's cache, not once per task. `go build -x` prints a compile line for every
// package it actually builds, so the second task shows none for the runtime.
func TestSbxGoTierBuildsIntoTheProjectCacheAndTheNextTaskStartsWarm(t *testing.T) {
	// Not parallel: the cage reads T12_TOOLCHAIN_DIRS from the process environment.
	if !sandbox.LandlockAvailable() {
		t.Skip("Landlock unavailable on this kernel")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go on PATH")
	}
	goroot, err := exec.Command(goBin, "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("T12_TOOLCHAIN_DIRS", strings.TrimSpace(string(goroot)))
	home := t.TempDir()
	cache, err := sandbox.GoCache(home, "web")
	if err != nil {
		t.Fatal(err)
	}
	tier := func(taskID string) (runner.TierResult, string) {
		t.Helper()
		dir := t.TempDir()
		for name, content := range map[string]string{
			"go.mod":      "module example.com/m\n\ngo 1.21\n",
			"m.go":        "package m\n\nimport \"fmt\"\n\nfunc A() string { return fmt.Sprint(1) }\n",
			"m_test.go":   "package m\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif A() != \"1\" {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
			"unused/u.go": "package unused\n",
		} {
			file := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		env, err := sandbox.VerificationEnv(home, taskID)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sandbox.RemoveTempDir(home, taskID) })
		env["GOTOOLCHAIN"] = "local"
		res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}}.RunTier(runner.TierSpec{
			Tier: "unit", Dir: dir, Env: env, BuildTimeoutS: 600, GoCache: cache,
			BuildCommand: []string{"go", "build", "-x", "./..."},
			Command:      []string{"go", "test", "-json", "./..."},
			Sandbox:      &runner.Sandbox{Worktree: dir, VerifyHome: env["HOME"], TempDir: env["TMPDIR"]},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.BuildFailed() || res.Test.ExitCode != 0 || !strings.Contains(res.Test.Stdout, `"Action":"pass"`) {
			t.Fatalf("task %s: build %+v, test %+v", taskID, res.Build, res.Test)
		}
		return res, env["HOME"]
	}
	cold, coldHome := tier("task-1")
	if !strings.Contains(cold.Build.Stderr, " -p runtime ") {
		t.Fatalf("the first task did not compile the standard library, so the cache was not cold: %.400s", cold.Build.Stderr)
	}
	warm, warmHome := tier("task-2")
	if strings.Contains(warm.Build.Stderr, " -p runtime ") {
		t.Errorf("the second task compiled the standard library again: %.400s", warm.Build.Stderr)
	}
	t.Logf("build step of the first task (cold cache) %.1fs, of the second (warm cache) %.1fs", cold.Build.DurationS, warm.Build.DurationS)
	if n := countFiles(cache); n < 100 {
		t.Errorf("the project cache holds %d files after two tasks, want the standard library's", n)
	}
	for _, vh := range []string{coldHome, warmHome} {
		if _, err := os.Stat(filepath.Join(vh, ".cache", "go-build")); err == nil {
			t.Errorf("a build step used the per-task cache %s/.cache/go-build instead of the project's", vh)
		}
	}
}

func countFiles(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}
