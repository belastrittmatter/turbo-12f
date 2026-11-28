package unit

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// ---- bypass flags (test_sandbox.FlagTest) ----

func TestSbxForbiddenFlagsAreBlocked(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{
		{"agy", "--dangerously-skip-permissions"},
		{"agy", "--no-sandbox"},
		{"agy", "--bypass-sandbox"},
		{"agy", "--dangerously-skip-permissions=true"},
		{"agy", "--Dangerously-Skip-Permissions"},
		{"agy", "  --no-sandbox  "},
		{"--bypass-sandbox", "agy"},
	} {
		if err := sandbox.CheckCommand(argv); err == nil {
			t.Errorf("CheckCommand(%q) allowed a bypass flag", argv)
		}
	}
}

func TestSbxLegitimateCommandsPass(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{
		{"git", "status", "--porcelain"},
		{"python3", "-m", "unittest", "discover", "-s", "tests", "-q"},
		{"python3", "-c", "print('hello')"},
		{"npm", "test"},
		// A flag inside another token (a path, a code string) is not the flag.
		{"ls", "/tmp/--no-sandbox/dir"},
		{"python3", "-c", "print('--no-sandbox')"},
		{"agy", "--no-sandbox-extra"},
	} {
		if err := sandbox.CheckCommand(argv); err != nil {
			t.Errorf("CheckCommand(%q) = %v, want nil", argv, err)
		}
	}
}

func TestSbxRunnerRefusesForbiddenCommandBeforeLaunch(t *testing.T) {
	t.Parallel()
	// The binary does not exist: if the flag check ran after the launch, the
	// error would be "cannot launch", not the policy refusal.
	obs, err := runner.Run(runner.Spec{Argv: []string{"/nonexistent/t12-tool", "--no-sandbox"}, Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("err = %v, want the bypass-flag refusal", err)
	}
	if len(obs.Argv) != 0 || obs.Sandbox != "" {
		t.Errorf("a refused command produced an observation: %+v", obs)
	}
}

func TestSbxRunnerRefusesEmptyArgv(t *testing.T) {
	t.Parallel()
	if _, err := runner.Run(runner.Spec{}); err == nil {
		t.Fatal("Run accepted an empty argv")
	}
}

func TestSbxRunnerReportsAMissingBinaryAsAnErrorNotAnObservation(t *testing.T) {
	t.Parallel()
	obs, err := runner.Run(runner.Spec{Argv: []string{"t12-no-such-binary-anywhere"}, Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "cannot launch") {
		t.Fatalf("err = %v, want a launch error", err)
	}
	if obs.ExitCode != 0 || obs.Stdout != "" || obs.DurationS != 0 {
		t.Errorf("a launch failure must not look like a run: %+v", obs)
	}
}

// ---- environment (test_sandbox.EnvTest) ----

func TestSbxForbiddenEnvKeys(t *testing.T) {
	t.Parallel()
	for _, key := range []string{
		"GITHUB_TOKEN", "MY_TOKEN", "AWS_SECRET_ACCESS_KEY", "DATABASE_URL",
		"PYTHONPATH", "OPENAI_API_KEY", "PRODUCTION_DATABASE_URL", "SSH_AUTH_SOCK",
		"GIT_DIR", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "DOCKER_HOST",
		"GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH",
		"GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_QUOTA_PROJECT", "GOOGLE_CLOUD_LOCATION",
		// the pattern rules, not only the exact list
		"MY_API_KEY", "db_password", "PROD_REGION", "REGION_PROD", "TURBO_REDIS_URL",
		"SLACK_WEBHOOK", "GIT_CONFIG_KEY_0", "service_pat", "T12_PROBE_SECRET", "ld_preload",
	} {
		if !sandbox.IsForbiddenEnvKey(key) {
			t.Errorf("%s is not withheld", key)
		}
	}
	for _, key := range []string{
		"PATH", "HOME", "USER", "LANG", "MY_SETTING",
		// a word inside a longer word is not the word
		"PATHOLOGY", "PRODUCT_NAME", "TOKENIZER", "SECRETARY", "TURBO_MODE",
		// the word must stand alone between underscores, as in the Python factory
		"TOPSECRET", "MYTOKEN", "HOMEPROD",
	} {
		if sandbox.IsForbiddenEnvKey(key) {
			t.Errorf("%s is withheld but is harmless", key)
		}
	}
}

func TestSbxSanitizedEnvStripsSecrets(t *testing.T) {
	t.Parallel()
	environ := []string{
		"GITHUB_TOKEN=ghp_x", "T12_PROBE_SECRET=canary", "MY_API_KEY=k",
		"GEMINI_API_KEY=gem_x", "GOOGLE_GEMINI_BASE_URL=https://gem.test",
		"AGY_ADC_AUTH=true", "GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT=qp", "GOOGLE_CLOUD_LOCATION=us-central1",
		"SSH_AUTH_SOCK=/run/agent", "GIT_DIR=/elsewhere/.git",
		"PATH=/usr/bin:/bin", "HOME=/home/h", "EMPTY=", "WITH_EQ=a=b",
	}
	clean := map[string]string{}
	for _, kv := range runner.FilterEnv(environ, map[string]string{"HOME": "/verify", "EXTRA": "1"}) {
		k, v, _ := strings.Cut(kv, "=")
		clean[k] = v
	}
	for _, key := range []string{
		"GITHUB_TOKEN", "T12_PROBE_SECRET", "MY_API_KEY",
		"GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH",
		"GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_QUOTA_PROJECT", "GOOGLE_CLOUD_LOCATION",
		"SSH_AUTH_SOCK", "GIT_DIR",
	} {
		if _, there := clean[key]; there {
			t.Errorf("%s reached the command", key)
		}
	}
	want := map[string]string{
		"GIT_ALLOW_PROTOCOL": "none", "PATH": "/usr/bin:/bin",
		"HOME": "/verify", "EXTRA": "1", "EMPTY": "", "WITH_EQ": "a=b",
	}
	if !reflect.DeepEqual(clean, want) {
		t.Errorf("env = %v, want %v", clean, want)
	}
}

func TestSbxWithEnvStripsForbiddenAndOverridesDeterministically(t *testing.T) {
	t.Parallel()
	environ := []string{
		"GITHUB_TOKEN=ghp_x",
		"GEMINI_API_KEY=old_gem",
		"AGY_ADC_AUTH=true",
		"SSH_AUTH_SOCK=/run/agent",
		"PATH=/usr/bin:/bin",
		"LANG=C.UTF-8",
		"FOO=old",
		"HOME=/real",
	}
	set := map[string]string{
		"Z_VAR":          "z",
		"GEMINI_API_KEY": "explicit_gem",
		"FOO":            "",
		"HOME":           "/scratch",
	}
	got := sandbox.WithEnv(environ, set)
	want := []string{
		"PATH=/usr/bin:/bin",
		"LANG=C.UTF-8",
		"FOO=",
		"GEMINI_API_KEY=explicit_gem",
		"HOME=/scratch",
		"Z_VAR=z",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("WithEnv = %v, want %v", got, want)
	}
}

func TestSbxContainerEnvIsOnlyTheVerificationEnvAndTwoFixedVariables(t *testing.T) {
	t.Parallel()
	got := runner.ContainerEnv(map[string]string{"HOME": "/vh", "TMPDIR": "/vh/.tmp"})
	want := map[string]string{"GIT_ALLOW_PROTOCOL": "none", "PYTHONDONTWRITEBYTECODE": "1", "HOME": "/vh", "TMPDIR": "/vh/.tmp"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ContainerEnv = %v, want %v", got, want)
	}
}

// ---- verify home (test_sandbox.VerifyHomeTest) ----

func TestSbxVerifyHomeIsEmptyAndPrivate(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	t.Cleanup(func() { _ = sandbox.RemoveTempDir(home, "demo-1"); _ = sandbox.RemoveTempDir(home, "demo-2") })
	env, err := sandbox.VerificationEnv(home, "demo-1")
	if err != nil {
		t.Fatal(err)
	}
	if env["HOME"] != sandbox.VerifyHome(home, "demo-1") || !strings.HasPrefix(env["HOME"], home) {
		t.Errorf("HOME = %q, want the task's verify-home under %s", env["HOME"], home)
	}
	if env["GIT_CONFIG_NOSYSTEM"] != "1" {
		t.Errorf("GIT_CONFIG_NOSYSTEM = %q", env["GIT_CONFIG_NOSYSTEM"])
	}
	for _, key := range []string{"HOME", "TMPDIR", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"} {
		info, err := os.Stat(env[key])
		if err != nil || !info.IsDir() {
			t.Errorf("%s = %q is not a directory (%v)", key, env[key], err)
			continue
		}
		if info.Mode().Perm() != 0o700 {
			t.Errorf("%s is %o, want 700", key, info.Mode().Perm())
		}
		if key != "HOME" && key != "TMPDIR" && !strings.HasPrefix(env[key], env["HOME"]+string(filepath.Separator)) {
			t.Errorf("%s = %q escapes the verify-home", key, env[key])
		}
	}
	entries, _ := os.ReadDir(env["HOME"])
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			t.Errorf("verify-home starts with %q; it must start empty of user files", e.Name())
		}
	}
	if again, err := sandbox.VerificationEnv(home, "demo-1"); err != nil || !reflect.DeepEqual(again, env) {
		t.Errorf("a second call changed the env or failed: %v", err)
	}
	other, _ := sandbox.VerificationEnv(home, "demo-2")
	if other["HOME"] == env["HOME"] {
		t.Error("two tasks share one verify-home")
	}
}

// ---- toolchain dirs (test_sandbox.LandlockTest.test_toolchain_dirs_refuse_home_and_relative_paths) ----

func sbxGetenv(value string) func(string) string {
	return func(key string) string {
		if key == "T12_TOOLCHAIN_DIRS" {
			return value
		}
		return ""
	}
}

func TestSbxToolchainDirsRefuseHomeRootAndRelativePaths(t *testing.T) {
	t.Parallel()
	userHome := t.TempDir()
	link := filepath.Join(t.TempDir(), "looks-harmless")
	if err := os.Symlink(userHome, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{
		"home":                userHome,
		"home through a link": link,
		"root":                "/",
		"relative":            "relative/dir",
		"dot":                 ".",
		"missing":             filepath.Join(userHome, "no-such-dir"),
		"a file":              file,
		"good then root":      t.TempDir() + string(os.PathListSeparator) + "/",
	} {
		if dirs, err := sandbox.ToolchainDirs(sbxGetenv(value), userHome); err == nil {
			t.Errorf("%s: %q was accepted: %v", name, value, dirs)
		}
	}
}

func TestSbxToolchainDirsAcceptDeclaredDirectoriesAsRealPaths(t *testing.T) {
	t.Parallel()
	userHome := t.TempDir()
	a, b := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link-to-a")
	if err := os.Symlink(a, link); err != nil {
		t.Fatal(err)
	}
	realA, _ := filepath.EvalSymlinks(a)
	realB, _ := filepath.EvalSymlinks(b)
	sep := string(os.PathListSeparator)
	dirs, err := sandbox.ToolchainDirs(sbxGetenv(link+sep+sep+b), userHome)
	if err != nil || !slices.Equal(dirs, []string{realA, realB}) {
		t.Errorf("dirs = %v, %v; want %v", dirs, err, []string{realA, realB})
	}
	if dirs, err := sandbox.ToolchainDirs(sbxGetenv(""), userHome); err != nil || len(dirs) != 0 {
		t.Errorf("nothing declared gave %v, %v", dirs, err)
	}
}

// ---- docker (test_sandbox.DockerTest) ----

type sbxHost struct {
	env              map[string]string
	os               string
	mac              int
	landlock, docker bool
	images           map[string]bool
}

func (h *sbxHost) Getenv(key string) string { return h.env[key] }
func (h *sbxHost) GOOS() string {
	if h.os == "" {
		return "linux"
	}
	return h.os
}
func (h *sbxHost) MacOSMajor() (int, error)         { return h.mac, nil }
func (h *sbxHost) LandlockAvailable() bool          { return h.landlock }
func (h *sbxHost) DockerAvailable() bool            { return h.docker }
func (h *sbxHost) DockerImagePresent(i string) bool { return h.images[i] }

func TestSbxDockerRunArgv(t *testing.T) {
	t.Parallel()
	command := []string{"python3", "-m", "unittest", "tests.test_greet", "-q"}
	argv := sandbox.DockerRunArgv("t12-verify-x", "python:3.12-slim", "/wt", "/vh", "/tmp/t12-ab12cd34-demo", "",
		map[string]string{"HOME": "/vh", "TMPDIR": "/tmp/t12-ab12cd34-demo", "GIT_CONFIG_NOSYSTEM": "1"},
		command, []string{"/opt/toolchain"})
	if !slices.Equal(argv[:5], []string{"docker", "run", "--rm", "--network", "none"}) {
		t.Errorf("argv starts %v", argv[:5])
	}
	for _, want := range []string{"/wt:/wt:rw", "/vh:/vh:rw", "/tmp/t12-ab12cd34-demo:/tmp/t12-ab12cd34-demo:rw", "/opt/toolchain:/opt/toolchain:ro", "HOME=/vh", "TMPDIR=/tmp/t12-ab12cd34-demo", "GIT_CONFIG_NOSYSTEM=1"} {
		if !slices.Contains(argv, want) {
			t.Errorf("argv lacks %s: %v", want, argv)
		}
	}
	at := func(flag string) string {
		i := slices.Index(argv, flag)
		if i < 0 {
			t.Fatalf("argv lacks %s: %v", flag, argv)
		}
		return argv[i+1]
	}
	if at("-w") != "/wt" {
		t.Errorf("workdir = %q", at("-w"))
	}
	if at("--name") != "t12-verify-x" || at("--cap-drop") != "ALL" || at("--security-opt") != "no-new-privileges" || at("--pids-limit") != strconv.Itoa(sandbox.ProcessHeadroom) {
		t.Errorf("the container is not named and hardened: %v", argv)
	}
	wantUser := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	if runtime.GOOS == "darwin" {
		wantUser = "0:0"
	}
	if at("--user") != wantUser {
		t.Errorf("user = %q, want %q", at("--user"), wantUser)
	}
	if strings.Contains(strings.Join(argv, " "), "GITHUB_TOKEN") {
		t.Error("a secret name rides in the argv")
	}
	if tail := argv[len(argv)-6:]; !slices.Equal(tail, append([]string{"python:3.12-slim"}, command...)) {
		t.Errorf("argv ends %v", tail)
	}
	// every -e carries exactly one env pair
	envPairs := 0
	for i, a := range argv {
		if a == "-e" {
			envPairs++
			if !strings.Contains(argv[i+1], "=") {
				t.Errorf("-e %q is not KEY=value", argv[i+1])
			}
		}
	}
	if envPairs != 3 {
		t.Errorf("%d -e flags, want 3", envPairs)
	}
}

// A VM that shares only real host directories (Colima) mounts an empty directory for a path through a
// link (/var/folders on macOS), so the source is the resolved path and the target the path as given.
func TestSbxDockerRunArgvMountsTheRealDirectoryAtThePathAsGiven(t *testing.T) {
	t.Parallel()
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	argv := sandbox.DockerRunArgv("n", "img", "/wt", "/vh", link, "", map[string]string{}, []string{"true"}, nil)
	if want := resolved + ":" + link + ":rw"; !slices.Contains(argv, want) {
		t.Fatalf("argv lacks %s: %v", want, argv)
	}
}

func TestSbxResolveAdapterDocker(t *testing.T) {
	t.Parallel()
	host := &sbxHost{docker: true, images: map[string]bool{"golang:1.27": true, "node:22-slim": true, "python:3.12-slim": true}}
	adapter, image, err := sandbox.ResolveAdapter(host, "docker", "")
	if err != nil || adapter != "docker" || image != "golang:1.27" {
		t.Errorf("default image: %q %q %v", adapter, image, err)
	}
	adapter, image, err = sandbox.ResolveAdapter(host, "docker", "node:22-slim")
	if err != nil || adapter != "docker" || image != "node:22-slim" {
		t.Errorf("task image: %q %q %v", adapter, image, err)
	}
	host.env = map[string]string{"T12_SANDBOX_IMAGE": "node:22-slim"}
	if _, image, err := sandbox.ResolveAdapter(host, "docker", ""); err != nil || image != "node:22-slim" {
		t.Errorf("env image: %q %v", image, err)
	}
	host.env["T12_SANDBOX_IMAGE"] = "node:22-slim"
	if _, image, _ := sandbox.ResolveAdapter(host, "docker", "python:3.12-slim"); image != "python:3.12-slim" {
		t.Errorf("the task's image lost to the environment: %q", image)
	}
}

func TestSbxResolveAdapterFailsClosed(t *testing.T) {
	t.Parallel()
	noDocker := &sbxHost{landlock: true}
	if _, _, err := sandbox.ResolveAdapter(noDocker, "docker", ""); err == nil || !strings.Contains(err.Error(), "Docker is unavailable") {
		t.Errorf("docker without a daemon: %v", err)
	}
	noImage := &sbxHost{docker: true, images: map[string]bool{}}
	if _, _, err := sandbox.ResolveAdapter(noImage, "docker", ""); err == nil || !strings.Contains(err.Error(), "docker pull golang:1.27") {
		t.Errorf("docker without the image: %v", err)
	}
	if _, _, err := sandbox.ResolveAdapter(&sbxHost{docker: true}, "bogus", ""); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("unknown adapter: %v", err)
	}
	if _, _, err := sandbox.ResolveAdapter(&sbxHost{}, "landlock", ""); err == nil {
		t.Error("landlock requested on a kernel without it did not fail")
	}
	// an unknown adapter named by the environment fails the same way
	if _, _, err := sandbox.ResolveAdapter(&sbxHost{env: map[string]string{"T12_SANDBOX_ADAPTER": "bogus"}}, "", ""); err == nil {
		t.Error("an unknown T12_SANDBOX_ADAPTER was accepted")
	}
}

// macOS has no Landlock: `auto` must pick Docker or refuse, never run a worker unwrapped, and a macOS
// older than the supported one is refused whatever adapter was asked for.
func TestSbxResolveAdapterOnMacOSNeedsDockerAndAModernMacOS(t *testing.T) {
	t.Parallel()
	ready := map[string]bool{"golang:1.27": true}
	if adapter, image, err := sandbox.ResolveAdapter(&sbxHost{os: "darwin", mac: 26, docker: true, images: ready}, "", ""); err != nil || adapter != "docker" || image != "golang:1.27" {
		t.Errorf("macOS 26 with Docker and the image: %q %q %v", adapter, image, err)
	}
	if _, _, err := sandbox.ResolveAdapter(&sbxHost{os: "darwin", mac: 26}, "", ""); err == nil || !strings.Contains(err.Error(), "Docker is unavailable") {
		t.Errorf("macOS without a Docker daemon did not refuse: %v", err)
	}
	if _, _, err := sandbox.ResolveAdapter(&sbxHost{os: "darwin", mac: 26, docker: true}, "", ""); err == nil || !strings.Contains(err.Error(), "docker pull") {
		t.Errorf("macOS without the image did not refuse: %v", err)
	}
	for _, request := range []string{"", "docker"} {
		if _, _, err := sandbox.ResolveAdapter(&sbxHost{os: "darwin", mac: 15, docker: true, images: ready}, request, ""); err == nil || !strings.Contains(err.Error(), "macOS 26 or later") {
			t.Errorf("macOS 15 (request %q) was not refused: %v", request, err)
		}
	}
	// Linux without Landlock still gets `none`: the old behaviour, recorded by the probes.
	if adapter, _, err := sandbox.ResolveAdapter(&sbxHost{}, "", ""); err != nil || adapter != "none" {
		t.Errorf("Linux without Landlock: %q %v", adapter, err)
	}
}

func TestSbxResolveAdapterEnvOverrideAndAuto(t *testing.T) {
	t.Parallel()
	host := &sbxHost{docker: true, landlock: true, images: map[string]bool{"golang:1.27": true},
		env: map[string]string{"T12_SANDBOX_ADAPTER": "docker"}}
	if adapter, _, err := sandbox.ResolveAdapter(host, "", ""); err != nil || adapter != "docker" {
		t.Errorf("env override: %q %v", adapter, err)
	}
	if adapter, _, _ := sandbox.ResolveAdapter(host, "landlock", ""); adapter != "landlock" {
		t.Errorf("the task's adapter lost to the environment: %q", adapter)
	}
	for _, c := range []struct {
		landlock bool
		want     string
	}{{true, "landlock"}, {false, "none"}} {
		adapter, image, err := sandbox.ResolveAdapter(&sbxHost{landlock: c.landlock}, "", "")
		if err != nil || adapter != c.want || image != "" {
			t.Errorf("auto with landlock=%t: %q %q %v, want %q and no image", c.landlock, adapter, image, err, c.want)
		}
	}
	if adapter, _, _ := sandbox.ResolveAdapter(&sbxHost{landlock: true}, "auto", ""); adapter != "landlock" {
		t.Errorf("explicit auto: %q", adapter)
	}
}

func TestSbxToolchainDirsRefuseADirectoryThatContainsHome(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	userHome := filepath.Join(parent, "me")
	if err := os.Mkdir(userHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(parent, "toolchain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.ToolchainDirs(sbxGetenv(parent), userHome); err == nil || !strings.Contains(err.Error(), "T12_TOOLCHAIN_DIRS") {
		t.Errorf("a parent of home is a toolchain dir: err = %v", err)
	}
	dirs, err := sandbox.ToolchainDirs(sbxGetenv(filepath.Join(parent, "toolchain")), userHome)
	if err != nil || len(dirs) != 1 {
		t.Errorf("a sibling of home is refused: %v, %v", dirs, err)
	}
}

func TestSbxContainerUserRespectsOverride(t *testing.T) {
	wantDefault := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	if runtime.GOOS == "darwin" {
		wantDefault = "0:0"
	}
	for _, invalid := range []string{"", "root", "--privileged", "0:0 extra", ":0", "0:", "-1:0", "0:1:2", "4294967296:0", "+1000:0"} {
		t.Setenv("T12_CONTAINER_USER", invalid)
		if got := sandbox.ContainerUser(); got != wantDefault {
			t.Fatalf("ContainerUser() for %q = %q, want %q", invalid, got, wantDefault)
		}
	}
	t.Setenv("T12_CONTAINER_USER", "0")
	if got := sandbox.ContainerUser(); got != "0" {
		t.Fatalf("ContainerUser() = %q, want 0", got)
	}
	t.Setenv("T12_CONTAINER_USER", "65534:65534")
	if got := sandbox.ContainerUser(); got != "65534:65534" {
		t.Fatalf("ContainerUser() = %q, want 65534:65534", got)
	}
	t.Setenv("T12_CONTAINER_USER", "0:0")
	argv := sandbox.DockerRunArgv("t12-verify-x", "python:3.12-slim", "/wt", "/vh", "/tmp/t12-ab12cd34-demo", "",
		map[string]string{}, []string{"true"}, nil)
	i := slices.Index(argv, "--user")
	if i < 0 || argv[i+1] != "0:0" {
		t.Fatalf("DockerRunArgv --user = %v, want 0:0", argv)
	}
	t.Setenv("T12_CONTAINER_USER", "1001:1001")
	if got := sandbox.ContainerUser(); got != "1001:1001" {
		t.Fatalf("ContainerUser() = %q, want 1001:1001", got)
	}
}
