package system

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

// sbxGone is true once pid no longer runs: reaped, or a zombie waiting for init.
func sbxGone(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true
	}
	rest := string(stat[strings.LastIndexByte(string(stat), ')')+1:])
	return strings.HasPrefix(strings.TrimSpace(rest), "Z")
}

func TestSbxRunReportsASignalAsANegativeExitCode(t *testing.T) {
	t.Parallel()
	obs, err := runner.Run(runner.Spec{Argv: []string{"sh", "-c", "kill -TERM $$"}, Dir: t.TempDir(), Timeout: 5 * time.Second})
	if err != nil || obs.ExitCode != -int(syscall.SIGTERM) || obs.TimedOut {
		t.Errorf("exit %d, timed out %t, err %v", obs.ExitCode, obs.TimedOut, err)
	}
}

func TestSbxRunLaunchFailureIsAnErrorNotAnObservation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, spec := range map[string]runner.Spec{
		"missing binary":        {Argv: []string{"t12-no-such-binary-anywhere"}, Dir: dir},
		"missing working dir":   {Argv: []string{"sh", "-c", "true"}, Dir: filepath.Join(dir, "gone")},
		"binary is a directory": {Argv: []string{dir}, Dir: dir},
	} {
		obs, err := runner.Run(spec)
		if err == nil || !strings.Contains(err.Error(), "cannot launch") {
			t.Errorf("%s: err = %v, want a launch error", name, err)
		}
		if obs.ExitCode != 0 || obs.Stdout != "" || obs.DurationS != 0 || obs.TimedOut {
			t.Errorf("%s: a launch failure looks like a run: %+v", name, obs)
		}
	}
}

func TestSbxRunRefusesABypassFlagWithoutLaunching(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	for _, flag := range []string{"--no-sandbox", "--bypass-sandbox", "--dangerously-skip-permissions", "--No-Sandbox=1"} {
		_, err := runner.Run(runner.Spec{Argv: []string{"sh", "-c", `touch "$1"`, "sh", marker, flag}, Dir: dir})
		if err == nil || !strings.Contains(err.Error(), "forbidden") {
			t.Errorf("%s: err = %v", flag, err)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("%s: the command ran", flag)
		}
	}
}

func TestSbxRunWithSandboxAdapterNoneIsNotCagedAndSaysSo(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	worktree := filepath.Join(root, "wt")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.txt")
	obs, err := runner.Run(runner.Spec{
		Argv: []string{"sh", "-c", `echo x > "$1"`, "sh", outside}, Dir: worktree, Timeout: 10 * time.Second,
		Sandbox: &runner.Sandbox{Worktree: worktree, VerifyHome: root, Adapter: "none"},
	})
	if err != nil || obs.ExitCode != 0 || obs.Sandbox != "none" || len(obs.ToolchainDirs) != 0 {
		t.Fatalf("obs = %+v, err = %v", obs, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("adapter none must not restrict the command")
	}
}

func TestSbxRunStripsSecretsFromTheCommandEnvironment(t *testing.T) {
	// Not parallel: the host environment is the process environment.
	t.Setenv("GITHUB_TOKEN", "ghp_canary")
	t.Setenv("MY_API_KEY", "canary")
	t.Setenv("SSH_AUTH_SOCK", "/run/canary")
	t.Setenv("T12_KEEP_ME", "kept")
	obs, err := runner.Run(runner.Spec{
		Argv: []string{"sh", "-c", `echo "[$GITHUB_TOKEN][$MY_API_KEY][$SSH_AUTH_SOCK][$GIT_ALLOW_PROTOCOL][$T12_KEEP_ME][$T12_X]"`},
		Dir:  t.TempDir(), Env: map[string]string{"T12_X": "v"}, Timeout: 10 * time.Second,
	})
	if err != nil || obs.Stdout != "[][][][none][kept][v]\n" {
		t.Errorf("stdout = %q, err = %v", obs.Stdout, err)
	}
}

// A fake `docker` on PATH records its argv, one argument per line, and prints a line.
func sbxFakeDocker(t *testing.T) (record string) {
	t.Helper()
	bin := t.TempDir()
	record = filepath.Join(bin, "argv.txt")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + record + "'\necho container-ran\n"
	if err := exefile.Write(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

func TestSbxRunDockerAdapterBuildsADockerRunArgvWithOnlyTheVerificationEnv(t *testing.T) {
	// Not parallel: the fake docker is found through the process PATH.
	record := sbxFakeDocker(t)
	t.Setenv("GITHUB_TOKEN", "ghp_canary")
	t.Setenv("MY_API_KEY", "canary")
	t.Setenv("T12_HOST_ONLY", "canary")
	root := t.TempDir()
	worktree, verifyHome, tempDir := filepath.Join(root, "wt"), filepath.Join(root, "vh"), filepath.Join(root, "tmp")
	env := map[string]string{"HOME": verifyHome, "TMPDIR": tempDir, "GIT_CONFIG_NOSYSTEM": "1"}
	obs, err := runner.Run(runner.Spec{
		Argv: []string{"go", "test", "./..."}, Dir: root, Env: env, Timeout: 10 * time.Second,
		Sandbox: &runner.Sandbox{Worktree: worktree, VerifyHome: verifyHome, TempDir: tempDir, Adapter: "docker", Image: "node:22-slim", ReadOnly: []string{"/opt/toolchain"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if obs.Sandbox != "docker" || obs.ExitCode != 0 || strings.TrimSpace(obs.Stdout) != "container-ran" || !slices.Equal(obs.Argv, []string{"go", "test", "./..."}) {
		t.Errorf("observation = %+v", obs)
	}
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("docker was not run: %v", err)
	}
	argv := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if !slices.Equal(argv[:5], []string{"run", "--rm", "--network", "none", "-v"}) {
		t.Errorf("docker args start %v", argv[:5])
	}
	for _, want := range []string{worktree + ":" + worktree + ":rw", verifyHome + ":" + verifyHome + ":rw", tempDir + ":" + tempDir + ":rw", "/opt/toolchain:/opt/toolchain:ro"} {
		if !slices.Contains(argv, want) {
			t.Errorf("docker args lack mount %s: %v", want, argv)
		}
	}
	if tail := argv[len(argv)-4:]; !slices.Equal(tail, []string{"node:22-slim", "go", "test", "./..."}) {
		t.Errorf("docker args end %v", tail)
	}
	got := map[string]string{}
	for i, a := range argv {
		if a == "-e" {
			k, v, _ := strings.Cut(argv[i+1], "=")
			got[k] = v
		}
	}
	want := runner.ContainerEnv(env)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("container env = %v, want exactly %v", got, want)
	}
	if strings.Contains(string(raw), "canary") {
		t.Errorf("a host variable rode into the container: %s", raw)
	}
}

func TestSbxRunDockerAdapterDefaultsTheImage(t *testing.T) {
	// Not parallel: the fake docker is found through the process PATH.
	record := sbxFakeDocker(t)
	root := t.TempDir()
	if _, err := runner.Run(runner.Spec{Argv: []string{"true"}, Dir: root, Sandbox: &runner.Sandbox{Worktree: root, VerifyHome: root, Adapter: "docker"}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(record)
	if !strings.Contains(string(raw), "\ngolang:1.27\ntrue\n") {
		t.Errorf("docker args: %s", raw)
	}
}

func TestSbxRunDockerAdapterUsesSubdirectoryUnderWorktreeAsContainerWorkingDir(t *testing.T) {
	// Not parallel: the fake docker is found through the process PATH.
	record := sbxFakeDocker(t)
	worktree := t.TempDir()
	pkgDir := filepath.Join(worktree, "factory", "tests", "unit", "core")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(runner.Spec{
		Argv:    []string{"/tmp/0.test"},
		Dir:     pkgDir,
		Sandbox: &runner.Sandbox{Worktree: worktree, VerifyHome: worktree, Adapter: "docker"},
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	wIdx := slices.Index(argv, "-w")
	if wIdx < 0 || wIdx+1 >= len(argv) || argv[wIdx+1] != pkgDir {
		t.Fatalf("-w = %v, want %s (argv=%v)", argv, pkgDir, argv)
	}
}
