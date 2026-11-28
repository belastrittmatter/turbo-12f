package unit

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func factoryScriptsDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "scripts"))
}

func TestInstallLaunchAgentsValidationAndXMLEscape(t *testing.T) {
	t.Parallel()
	script := filepath.Join(factoryScriptsDir(t), "install-launchagents.sh")

	for _, bad := range []string{"0", "abc", "-5"} {
		cmd := exec.Command("bash", script, "--interval", bad)
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
			t.Fatalf("--interval %q = (%v, %q), want exit 2", bad, err, out)
		}
	}

	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "uname"), []byte("#!/usr/bin/env bash\necho Darwin\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "mise"), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fakeHome := t.TempDir()
	root := filepath.Join(t.TempDir(), "t12-root")
	home := filepath.Join(root, "home")
	env := []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + fakeHome,
		"MISE_BIN=" + filepath.Join(binDir, "mise"),
	}

	rawURL := `https://ex.test/a?x=1&y=<tag>"q"'s'`
	wantLine := `<string>https://ex.test/a?x=1&amp;y=&lt;tag&gt;&quot;q&quot;&apos;s&apos;</string>`

	cmd1 := exec.Command("bash", script, "--root", root, "--home", home, "--url", rawURL, "--no-docs", "--no-reload")
	cmd1.Env = env
	if out, err := cmd1.CombinedOutput(); err != nil {
		t.Fatalf("install-launchagents run 1 failed: %v (%s)", err, out)
	}
	plistPath := filepath.Join(fakeHome, "Library", "LaunchAgents", "com.t12.ui.plist")
	plist1, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist1), wantLine) {
		t.Fatalf("plist run 1 missing %q in:\n%s", wantLine, plist1)
	}

	cmd2 := exec.Command("bash", script, "--root", root, "--home", home, "--no-docs", "--no-reload")
	cmd2.Env = env
	if out, err := cmd2.CombinedOutput(); err != nil {
		t.Fatalf("install-launchagents run 2 failed: %v (%s)", err, out)
	}
	plist2, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist2), wantLine) {
		t.Fatalf("plist run 2 corrupted escaped URL (want %q):\n%s", wantLine, plist2)
	}
}

func setupAutoupdateFixture(t *testing.T) (seedDir, binDir, commitSHA string, baseEnv []string) {
	t.Helper()
	scriptsDir := factoryScriptsDir(t)

	seedDir = filepath.Join(t.TempDir(), "seed")
	if err := os.MkdirAll(filepath.Join(seedDir, "factory", "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, "mise.toml"), []byte("[tools]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, "factory", "go.mod"), []byte("module example.com/test\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, "factory", "scripts", "build-ui.sh"), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"autoupdate.sh", "autoupdate-docker.sh", "container-engine.sh", "install-launchagents.sh"} {
		data, err := os.ReadFile(filepath.Join(scriptsDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(seedDir, "factory", "scripts", name), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	gitRun := func(args ...string) string {
		t.Helper()
		full := append([]string{"-C", seedDir}, args...)
		out, err := exec.Command("git", full...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	gitRun("init", "-q")
	gitRun("config", "user.name", "t12-test")
	gitRun("config", "user.email", "t12-test@example.com")
	gitRun("add", ".")
	gitRun("commit", "-q", "-m", "init")
	commitSHA = gitRun("rev-parse", "HEAD")

	binDir = filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeGo := `#!/usr/bin/env bash
set -euo pipefail
if [ "${1:-}" = "-C" ]; then
  cd "$2"
  shift 2
fi
cmd="${1:-}"
shift || true
case "$cmd" in
  list)
    printf 'example.com/test/tests/unit\n'
    ;;
  build)
    out_dir=""
    ldflags=""
    while [ $# -gt 0 ]; do
      case "$1" in
        -ldflags) ldflags="$2"; shift 2 ;;
        -o) out_dir="${2%/}"; shift 2 ;;
        *) shift ;;
      esac
    done
    commit=""
    for tok in $ldflags; do
      case "$tok" in
        main.buildCommit=*) commit="${tok#main.buildCommit=}" ;;
      esac
    done
    mkdir -p "$out_dir"
    cat >"$out_dir/t12-ui" <<EOF
#!/usr/bin/env bash
case "\$*" in
  *--status*) printf '{"commit":"$commit","phase":"serving","idle":true}\n' ;;
  *--drain*|*--shutdown*|*--check-activity*) exit 0 ;;
esac
EOF
    chmod +x "$out_dir/t12-ui"
    ;;
  test)
    if [ -n "${FAKE_GO_TEST_LOG:-}" ]; then
      printf '%s\n' "$*" >> "$FAKE_GO_TEST_LOG"
    fi
    if [ "${FAKE_GO_TEST_FAIL:-0}" = 1 ]; then
      exit 1
    fi
    ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "go"), []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, stub := range []string{"curl", "mise", "docker"} {
		if err := os.WriteFile(filepath.Join(binDir, stub), []byte("#!/usr/bin/env bash\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	fakeHome := t.TempDir()
	baseEnv = []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + fakeHome,
		"T12_UPDATE_DOCS=0",
		"T12_SERVICE_MANAGER=none",
		"T12_SKIP_MISE_INSTALL=1",
	}
	return seedDir, binDir, commitSHA, baseEnv
}

func makeNoFlockBin(t *testing.T, binDir string) string {
	t.Helper()
	noFlock := filepath.Join(t.TempDir(), "noflock-bin")
	if err := os.MkdirAll(noFlock, 0o755); err != nil {
		t.Fatal(err)
	}
	dirs := append([]string{binDir}, strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))...)
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == "flock" {
				continue
			}
			dst := filepath.Join(noFlock, name)
			if _, err := os.Lstat(dst); err == nil {
				continue
			}
			_ = os.Symlink(filepath.Join(dir, name), dst)
		}
	}
	return noFlock
}

func replaceEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			out = append(out, prefix+value)
			replaced = true
		} else {
			out = append(out, entry)
		}
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

func runAutoupdate(t *testing.T, script string, env []string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), string(out)
	}
	t.Fatalf("running autoupdate.sh %v: %v (%s)", args, err, out)
	return -1, string(out)
}

func TestAutoupdateScriptStagingAndSwap(t *testing.T) {
	t.Parallel()
	seedDir, binDir, sha, baseEnv := setupAutoupdateFixture(t)
	script := filepath.Join(seedDir, "factory", "scripts", "autoupdate.sh")

	t.Run("stage failure records failed commit without linking", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		testLog := filepath.Join(t.TempDir(), "go-test.log")
		env := append(append([]string(nil), baseEnv...),
			"T12_ROOT="+root,
			"T12_HOME="+filepath.Join(root, "home"),
			"FAKE_GO_TEST_LOG="+testLog,
			"FAKE_GO_TEST_FAIL=1",
		)
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only")
		if code == 0 {
			t.Fatalf("autoupdate succeeded on failing tests: %s", out)
		}
		if logBytes, err := os.ReadFile(testLog); err != nil || !strings.Contains(string(logBytes), "-short") {
			t.Fatalf("go test was not invoked during stage failure: %q err=%v (%s)", logBytes, err, out)
		}
		if _, err := os.Stat(filepath.Join(root, "releases", sha, ".ready")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected .ready file on failed stage: err=%v", err)
		}
		if _, err := os.Lstat(filepath.Join(root, "current")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected current symlink on failed stage: err=%v", err)
		}
		failed, err := os.ReadFile(filepath.Join(root, "failed-commits"))
		if err != nil || !strings.Contains(string(failed), sha) {
			t.Fatalf("failed-commits = (%q, %v), want %s", failed, err, sha)
		}
	})

	t.Run("force stage preserves active current release directory", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		env := append(append([]string(nil), baseEnv...),
			"T12_ROOT="+root,
			"T12_HOME="+filepath.Join(root, "home"),
			"FAKE_GO_TEST_FAIL=0",
		)
		if code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only", "--link-current"); code != 0 {
			t.Fatalf("--stage-only --link-current failed (%d): %s", code, out)
		}
		relDir := filepath.Join(root, "releases", sha)
		if _, err := os.Stat(filepath.Join(relDir, ".ready")); err != nil {
			t.Fatalf("initial .ready missing: %v", err)
		}
		curReal, err := filepath.EvalSymlinks(filepath.Join(root, "current"))
		relReal, err2 := filepath.EvalSymlinks(relDir)
		if err != nil || err2 != nil || curReal != relReal {
			t.Fatalf("current target = %q (err=%v), want %q (err=%v)", curReal, err, relReal, err2)
		}

		if code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only", "--force"); code != 0 {
			t.Fatalf("--stage-only --force failed (%d): %s", code, out)
		}
		if _, err := os.Stat(filepath.Join(relDir, ".ready")); err != nil {
			t.Fatalf("live release .ready removed by --force stage: %v", err)
		}
		curAfter, err := filepath.EvalSymlinks(filepath.Join(root, "current"))
		if err != nil || curAfter != relReal {
			t.Fatalf("current changed during --stage-only --force: got %q, want %q", curAfter, relReal)
		}
		extra, err := filepath.Glob(filepath.Join(root, "releases", sha+"-*", ".ready"))
		if err != nil || len(extra) != 1 {
			t.Fatalf("force-staged unique release .ready glob = (%v, %v), want 1 entry", extra, err)
		}
	})

	t.Run("empty admin socket and FD 9 closed in restart command", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		pidFile := filepath.Join(t.TempDir(), "bg.pid")
		env := append(append([]string(nil), baseEnv...),
			"T12_ROOT="+root,
			"T12_HOME="+filepath.Join(root, "home"),
			"T12_ADMIN_SOCKET=",
			"T12_UPDATE_SKIP_TESTS=1",
			`T12_RESTART_CMD=sleep 60 </dev/null >/dev/null 2>&1 & echo $! > "`+pidFile+`"`,
		)
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--force")
		pidBytes, readErr := os.ReadFile(pidFile)
		if readErr == nil {
			if pid, parseErr := strconv.Atoi(strings.TrimSpace(string(pidBytes))); parseErr == nil && pid > 0 {
				t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
			}
		}
		if code != 0 {
			t.Fatalf("autoupdate live switch failed (%d): %s", code, out)
		}
		if readErr != nil {
			t.Fatalf("missing restart background pid file: %v", readErr)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
		if err != nil || pid <= 0 {
			t.Fatalf("invalid background pid %q: %v", pidBytes, err)
		}
		if err := syscall.Kill(pid, 0); err != nil {
			t.Fatalf("background restart process %d not alive: %v", pid, err)
		}
		if _, err := exec.LookPath("flock"); err == nil {
			lockCmd := exec.Command("flock", "-n", filepath.Join(root, "updater.lock"), "true")
			if lockOut, err := lockCmd.CombinedOutput(); err != nil {
				t.Fatalf("updater.lock stayed held by restart child process: %v (%s)", err, lockOut)
			}
		}
	})

	t.Run("mkdir lock fallback recovers empty lock dir and stale recover dir", func(t *testing.T) {
		t.Parallel()
		noFlockBin := makeNoFlockBin(t, binDir)
		root := t.TempDir()
		lockDir := filepath.Join(root, "updater.lock.d")
		recoverDir := lockDir + ".recover"
		if err := os.MkdirAll(lockDir, 0o755); err != nil {
			t.Fatal(err)
		}

		env := append(replaceEnv(baseEnv, "PATH", noFlockBin),
			"T12_ROOT="+root,
			"T12_HOME="+filepath.Join(root, "home"),
			"T12_UPDATE_SKIP_TESTS=1",
		)
		if code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only"); code != 0 {
			t.Fatalf("empty updater.lock.d recovery failed (%d): %s", code, out)
		}
		if _, err := os.Stat(filepath.Join(root, "releases", sha, ".ready")); err != nil {
			t.Fatalf("staged .ready missing after empty lock dir recovery: %v", err)
		}

		dead := exec.Command("true")
		if err := dead.Run(); err != nil {
			t.Fatal(err)
		}
		deadPID := fmt.Sprintf("%d\n", dead.Process.Pid)
		if err := os.MkdirAll(lockDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(lockDir, "pid"), []byte(deadPID), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(recoverDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(recoverDir, "pid"), []byte(deadPID), 0o600); err != nil {
			t.Fatal(err)
		}

		if code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only", "--force"); code != 0 {
			t.Fatalf("stale recover dir recovery failed (%d): %s", code, out)
		}
		if _, err := os.Lstat(lockDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("updater.lock.d left behind after exit: err=%v", err)
		}
		if _, err := os.Lstat(recoverDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("updater.lock.d.recover left behind after exit: err=%v", err)
		}
	})
}

func TestAutoupdateNativeRollbackVerification(t *testing.T) {
	t.Parallel()

	setupBadV2 := func(t *testing.T, failRollbackCurl bool) (seedDir, root, v1, v2 string, env []string) {
		t.Helper()
		var binDir string
		var baseEnv []string
		seedDir, binDir, v1, baseEnv = setupAutoupdateFixture(t)
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate.sh")
		root = t.TempDir()
		customBin := filepath.Join(t.TempDir(), "bin")
		if err := os.MkdirAll(customBin, 0o755); err != nil {
			t.Fatal(err)
		}
		if entries, err := os.ReadDir(binDir); err == nil {
			for _, e := range entries {
				_ = os.Symlink(filepath.Join(binDir, e.Name()), filepath.Join(customBin, e.Name()))
			}
		}
		if err := os.Remove(filepath.Join(customBin, "curl")); err != nil {
			t.Fatal(err)
		}
		failFlag := "0"
		if failRollbackCurl {
			failFlag = "1"
		}
		curlScript := `#!/usr/bin/env bash
cur="$(cat "` + root + `/current/commit" 2>/dev/null || true)"
if [ "$cur" != "` + v1 + `" ]; then
  exit 1
fi
if [ "` + failFlag + `" = "1" ]; then
  exit 1
fi
exit 0
`
		if err := exefile.Write(filepath.Join(customBin, "curl"), []byte(curlScript), 0o755); err != nil {
			t.Fatal(err)
		}

		env = append(replaceEnv(baseEnv, "PATH", customBin+":/usr/bin:/bin"),
			"T12_ROOT="+root,
			"T12_HOME="+filepath.Join(root, "home"),
			"T12_UPDATE_SKIP_TESTS=1",
			"T12_HEALTH_ATTEMPTS=2",
			"T12_ROLLBACK_HEALTH_ATTEMPTS=2",
			"T12_HEALTH_INTERVAL=0",
		)
		if code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only", "--link-current"); code != 0 {
			t.Fatalf("seed v1 failed (%d): %s", code, out)
		}
		if err := os.WriteFile(filepath.Join(seedDir, "v2.txt"), []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"add", "v2.txt"}, {"commit", "-q", "-m", "v2"}} {
			out, err := exec.Command("git", append([]string{"-C", seedDir}, args...)...).CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v (%s)", args, err, out)
			}
		}
		v2Bytes, err := exec.Command("git", "-C", seedDir, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		v2 = strings.TrimSpace(string(v2Bytes))
		return seedDir, root, v1, v2, env
	}

	t.Run("rollback recovers v1 health and exits 1", func(t *testing.T) {
		t.Parallel()
		seedDir, root, v1, v2, env := setupBadV2(t, false)
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate.sh")
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir)
		if code != 1 {
			t.Fatalf("rollback recovery exit = %d, want 1\n%s", code, out)
		}
		if !strings.Contains(out, "rollback to "+v1+" recovered health") {
			t.Fatalf("missing rollback recovery message:\n%s", out)
		}
		cur, err := os.ReadFile(filepath.Join(root, "current", "commit"))
		if err != nil || strings.TrimSpace(string(cur)) != v1 {
			t.Fatalf("current/commit = %q (err=%v), want %q", strings.TrimSpace(string(cur)), err, v1)
		}
		failed, err := os.ReadFile(filepath.Join(root, "failed-commits"))
		if err != nil || !strings.Contains(string(failed), v2) {
			t.Fatalf("failed-commits missing %s: %q (%v)", v2, failed, err)
		}
	})

	t.Run("failed rollback fails loudly on stderr with exit 4", func(t *testing.T) {
		t.Parallel()
		seedDir, root, v1, _, env := setupBadV2(t, true)
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate.sh")
		cmd := exec.Command("bash", script, "--seed-from", seedDir)
		cmd.Env = env
		var stdout, stderr strings.Builder
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 4 {
			t.Fatalf("failed rollback exit = (%v, stdout=%q, stderr=%q), want exit 4", err, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "ERROR:") || !strings.Contains(stderr.String(), "not serving") {
			t.Fatalf("failed rollback stderr not loud enough: %q", stderr.String())
		}
		if cur, err := os.ReadFile(filepath.Join(root, "current", "commit")); err != nil || strings.TrimSpace(string(cur)) != v1 {
			t.Fatalf("current/commit = %q (err=%v), want %q", strings.TrimSpace(string(cur)), err, v1)
		}
	})
}
