package unit

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "t12c-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func listenUnixSocket(t *testing.T, sockPath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix %s: %v", sockPath, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
}

func staleUnixSocket(t *testing.T, sockPath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix %s: %v", sockPath, err)
	}
	if ul, ok := ln.(*net.UnixListener); ok {
		ul.SetUnlinkOnClose(false)
	}
	if err := ln.Close(); err != nil {
		t.Fatalf("close unix %s: %v", sockPath, err)
	}
}

func copyScript(t *testing.T, srcName, dstPath string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(factoryScriptsDir(t), srcName))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exefile.Write(dstPath, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeExec(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exefile.Write(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func gitExec(t *testing.T, repo string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", repo}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v (%s)", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func setupContainerSeedRepo(t *testing.T) (seedDir, commitSHA string) {
	t.Helper()
	seedDir = filepath.Join(t.TempDir(), "seed")
	if err := os.MkdirAll(filepath.Join(seedDir, "factory", "container"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, "factory", "container", "factory.Dockerfile"), []byte("FROM scratch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, "factory", "docker-compose.yml"), []byte("name: t12\nservices:\n  factory:\n    image: t12-factory:current\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	copyScript(t, "autoupdate.sh", filepath.Join(seedDir, "factory", "scripts", "autoupdate.sh"))
	copyScript(t, "autoupdate-docker.sh", filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh"))
	copyScript(t, "container-engine.sh", filepath.Join(seedDir, "factory", "scripts", "container-engine.sh"))

	gitExec(t, seedDir, "init", "-q")
	gitExec(t, seedDir, "config", "user.name", "t12-test")
	gitExec(t, seedDir, "config", "user.email", "t12-test@example.com")
	gitExec(t, seedDir, "add", ".")
	gitExec(t, seedDir, "commit", "-q", "-m", "init")
	return seedDir, gitExec(t, seedDir, "rev-parse", "HEAD")
}

func setupColimaStubBin(t *testing.T, preSock, colimaLog, started string) string {
	t.Helper()
	binDir := t.TempDir()
	writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Darwin\n")
	writeExec(t, filepath.Join(binDir, "colima"), `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "`+colimaLog+`"
profile="t12"
if [ "${1:-}" = "start" ] && [ -n "${2:-}" ]; then
  case "$2" in
    -*) ;;
    *) profile="$2" ;;
  esac
fi
mkdir -p "$HOME/.colima/$profile"
ln -sfn "`+preSock+`" "$HOME/.colima/$profile/docker.sock"
: > "`+started+`"
exit 0
`)
	writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
case "${1:-} ${2:-}" in
  "info ")
    [ -f "`+started+`" ] && [ "${DOCKER_HOST:-}" = "unix://$HOME/.colima/${T12_COLIMA_PROFILE:-t12}/docker.sock" ] && exit 0
    exit 1
    ;;
  "image inspect") exit 1 ;;
  "build "*|"tag "*) exit 0 ;;
esac
exit 0
`)
	return binDir
}

func TestColimaDockerHostResolution(t *testing.T) {
	t.Parallel()
	staleColimaHome := shortTempDir(t)
	staleT12Sock := filepath.Join(staleColimaHome, "t12", "docker.sock")
	home := shortTempDir(t)
	t12Sock := filepath.Join(home, ".colima", "t12", "docker.sock")
	defaultSock := filepath.Join(home, ".colima", "default", "docker.sock")
	customProfileSock := filepath.Join(home, ".colima", "dev", "docker.sock")
	customColimaHome := shortTempDir(t)
	customSock := filepath.Join(customColimaHome, "custom", "docker.sock")
	xdgHome := shortTempDir(t)
	xdgSock := filepath.Join(xdgHome, "colima", "xdgprof", "docker.sock")
	notASock := filepath.Join(home, ".colima", "regular", "docker.sock")
	onlyDefaultHome := shortTempDir(t)
	onlyDefaultSock := filepath.Join(onlyDefaultHome, ".colima", "default", "docker.sock")
	onlyDevSock := filepath.Join(onlyDefaultHome, ".colima", "dev", "docker.sock")

	staleUnixSocket(t, staleT12Sock)
	listenUnixSocket(t, t12Sock)
	listenUnixSocket(t, defaultSock)
	listenUnixSocket(t, customProfileSock)
	listenUnixSocket(t, customSock)
	listenUnixSocket(t, xdgSock)
	listenUnixSocket(t, onlyDefaultSock)
	listenUnixSocket(t, onlyDevSock)
	if err := os.MkdirAll(filepath.Dir(notASock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(notASock, []byte("plain"), 0o644); err != nil {
		t.Fatal(err)
	}

	getenv := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}

	if got := sandbox.ResolveDockerHost(getenv(map[string]string{
		"HOME":                 home,
		"DOCKER_HOST":          "unix:///explicit.sock",
		"T12_CONTAINER_ENGINE": "docker",
	}), os.Stat, nil); got != "unix:///explicit.sock" {
		t.Fatalf("explicit DOCKER_HOST = %q, want unix:///explicit.sock", got)
	}

	if got := sandbox.ResolveDockerHost(getenv(map[string]string{
		"HOME":                 home,
		"T12_CONTAINER_ENGINE": "docker",
		"T12_COLIMA_PROFILE":   "t12",
	}), os.Stat, nil); got != "" {
		t.Fatalf("T12_CONTAINER_ENGINE=docker returned %q, want empty", got)
	}

	if got := sandbox.ResolveDockerHost(getenv(map[string]string{
		"HOME":                 home,
		"T12_CONTAINER_ENGINE": "auto",
		"T12_COLIMA_PROFILE":   "t12",
	}), os.Stat, func(host string) bool {
		return host == ""
	}); got != "" {
		t.Fatalf("auto with T12_COLIMA_PROFILE=t12 and working default daemon = %q, want empty", got)
	}

	probeCalls := 0
	if got := sandbox.ResolveDockerHost(getenv(map[string]string{
		"HOME":                 shortTempDir(t),
		"T12_CONTAINER_ENGINE": "auto",
	}), os.Stat, func(string) bool {
		probeCalls++
		return true
	}); got != "" || probeCalls != 0 {
		t.Fatalf("auto with no Colima sockets got=%q probeCalls=%d, want empty and 0 probes", got, probeCalls)
	}

	cands := sandbox.ColimaSocketCandidates(getenv(map[string]string{
		"COLIMA_HOME": staleColimaHome,
		"HOME":        home,
	}), os.Stat)
	if !slices.Equal(cands, []string{staleT12Sock, t12Sock}) {
		t.Fatalf("ColimaSocketCandidates = %v, want [%s %s]", cands, staleT12Sock, t12Sock)
	}
	if slices.Contains(cands, defaultSock) || slices.Contains(cands, customProfileSock) {
		t.Fatalf("ColimaSocketCandidates unexpectedly included default/dev profiles: %v", cands)
	}

	if got := sandbox.ResolveDockerHost(getenv(map[string]string{
		"COLIMA_HOME":          staleColimaHome,
		"HOME":                 home,
		"T12_CONTAINER_ENGINE": "colima",
	}), os.Stat, func(host string) bool {
		return host == "unix://"+t12Sock
	}); got != "unix://"+t12Sock {
		t.Fatalf("stale COLIMA_HOME t12 fallback = %q, want %q", got, "unix://"+t12Sock)
	}

	for _, engine := range []string{"auto", "colima"} {
		if got := sandbox.ResolveDockerHost(getenv(map[string]string{
			"HOME":                 onlyDefaultHome,
			"T12_CONTAINER_ENGINE": engine,
		}), os.Stat, func(host string) bool {
			return host != ""
		}); got != "" {
			t.Fatalf("%s without T12_COLIMA_PROFILE picked %q, want empty", engine, got)
		}
	}

	if got := sandbox.ResolveDockerHost(getenv(map[string]string{
		"HOME":                 onlyDefaultHome,
		"T12_CONTAINER_ENGINE": "colima",
		"T12_COLIMA_PROFILE":   "default",
	}), os.Stat, func(host string) bool {
		return host == "unix://"+onlyDefaultSock
	}); got != "unix://"+onlyDefaultSock {
		t.Fatalf("explicit T12_COLIMA_PROFILE=default = %q, want %q", got, "unix://"+onlyDefaultSock)
	}

	if got := sandbox.ResolveDockerHost(getenv(map[string]string{
		"HOME":                 home,
		"COLIMA_HOME":          customColimaHome,
		"T12_CONTAINER_ENGINE": "colima",
		"T12_COLIMA_PROFILE":   "custom",
	}), os.Stat, nil); got != "unix://"+customSock {
		t.Fatalf("COLIMA_HOME custom profile = %q, want %q", got, "unix://"+customSock)
	}

	if got := sandbox.ResolveDockerHost(getenv(map[string]string{
		"HOME":                 home,
		"XDG_CONFIG_HOME":      xdgHome,
		"T12_CONTAINER_ENGINE": "colima",
		"T12_COLIMA_PROFILE":   "xdgprof",
	}), os.Stat, nil); got != "unix://"+xdgSock {
		t.Fatalf("XDG_CONFIG_HOME profile = %q, want %q", got, "unix://"+xdgSock)
	}

	for _, env := range []map[string]string{
		{"HOME": home, "T12_CONTAINER_ENGINE": "colima", "T12_COLIMA_PROFILE": "regular"},
		{"HOME": home, "T12_CONTAINER_ENGINE": "colima", "T12_COLIMA_PROFILE": "missing"},
		{"HOME": home, "T12_CONTAINER_ENGINE": "colima", "T12_COLIMA_PROFILE": "../escape"},
		{"HOME": home, "T12_CONTAINER_ENGINE": "bogus"},
	} {
		if got := sandbox.ResolveDockerHost(getenv(env), os.Stat, nil); got != "" {
			t.Fatalf("ResolveDockerHost(%v) = %q, want empty", env, got)
		}
	}

	updated := sandbox.WithDockerHost([]string{
		"PATH=/usr/bin",
		"DOCKER_HOST=unix:///old.sock",
		"DOCKER_CONTEXT=colima-old",
		"FOO=bar",
	}, "unix://"+defaultSock)
	joined := strings.Join(updated, "\n")
	if strings.Contains(joined, "DOCKER_CONTEXT=") || strings.Contains(joined, "/old.sock") {
		t.Fatalf("WithDockerHost failed to strip old DOCKER_HOST/DOCKER_CONTEXT:\n%s", joined)
	}
	if !strings.Contains(joined, "DOCKER_HOST=unix://"+defaultSock) || !strings.Contains(joined, "FOO=bar") {
		t.Fatalf("WithDockerHost missing expected entries:\n%s", joined)
	}

	baseEnv := sandbox.DockerClientEnv([]string{
		"DOCKER_HOST=unix:///base.sock",
		"DOCKER_CONTEXT=colima-t12",
		"FOO=bar",
	})
	baseJoined := strings.Join(baseEnv, "\n")
	if !strings.Contains(baseJoined, "DOCKER_HOST=unix:///base.sock") || strings.Contains(baseJoined, "DOCKER_CONTEXT=") {
		t.Fatalf("DockerClientEnv fast-path unexpected result:\n%s", baseJoined)
	}
}

func TestColimaResolveOSDockerHostLiveSocketFallback(t *testing.T) {
	t.Run("stale COLIMA_HOME t12 falls through to live HOME t12 instead of default", func(t *testing.T) {
		staleColimaHome := shortTempDir(t)
		staleUnixSocket(t, filepath.Join(staleColimaHome, "t12", "docker.sock"))

		home := shortTempDir(t)
		liveT12Sock := filepath.Join(home, ".colima", "t12", "docker.sock")
		liveDefSock := filepath.Join(home, ".colima", "default", "docker.sock")
		listenUnixSocket(t, liveT12Sock)
		listenUnixSocket(t, liveDefSock)

		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
if [ "${1:-}" = "info" ] && { [ "${DOCKER_HOST:-}" = "unix://`+liveT12Sock+`" ] || [ "${DOCKER_HOST:-}" = "unix://`+liveDefSock+`" ]; }; then
  exit 0
fi
exit 1
`)
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("HOME", home)
		t.Setenv("COLIMA_HOME", staleColimaHome)
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("DOCKER_HOST", "")
		t.Setenv("T12_CONTAINER_ENGINE", "auto")
		t.Setenv("T12_COLIMA_PROFILE", "")

		if got := sandbox.ResolveOSDockerHost(); got != "unix://"+liveT12Sock {
			t.Fatalf("ResolveOSDockerHost() = %q, want %q", got, "unix://"+liveT12Sock)
		}
	})

	t.Run("ignores default profile unless T12_COLIMA_PROFILE is set", func(t *testing.T) {
		onlyDefaultHome := shortTempDir(t)
		onlyDefSock := filepath.Join(onlyDefaultHome, ".colima", "default", "docker.sock")
		listenUnixSocket(t, onlyDefSock)

		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
if [ "${1:-}" = "info" ] && [ "${DOCKER_HOST:-}" = "unix://`+onlyDefSock+`" ]; then
  exit 0
fi
exit 1
`)
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("HOME", onlyDefaultHome)
		t.Setenv("COLIMA_HOME", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("DOCKER_HOST", "")
		t.Setenv("T12_CONTAINER_ENGINE", "auto")
		t.Setenv("T12_COLIMA_PROFILE", "")

		if got := sandbox.ResolveOSDockerHost(); got != "" {
			t.Fatalf("auto without t12 socket = %q, want empty", got)
		}

		t.Setenv("T12_COLIMA_PROFILE", "default")
		if got := sandbox.ResolveOSDockerHost(); got != "unix://"+onlyDefSock {
			t.Fatalf("auto with T12_COLIMA_PROFILE=default = %q, want %q", got, "unix://"+onlyDefSock)
		}
	})
}

func TestColimaResolveOSDockerHostPinsAutoDecisionPerProcess(t *testing.T) {
	t.Run("pins default daemon even if later probes fail", func(t *testing.T) {
		home := shortTempDir(t)
		t12Sock := filepath.Join(home, ".colima", "t12", "docker.sock")
		listenUnixSocket(t, t12Sock)

		tmp := t.TempDir()
		countFile := filepath.Join(tmp, "info.count")
		failDefault := filepath.Join(tmp, "fail-default")
		binDir := filepath.Join(tmp, "bin")
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
if [ "${1:-}" = "info" ]; then
  echo x >> "`+countFile+`"
  if [ -z "${DOCKER_HOST:-}" ]; then
    [ -f "`+failDefault+`" ] && exit 1
    exit 0
  fi
  [ "${DOCKER_HOST:-}" = "unix://`+t12Sock+`" ] && exit 0
fi
exit 1
`)
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("HOME", home)
		t.Setenv("COLIMA_HOME", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("DOCKER_HOST", "")
		t.Setenv("T12_CONTAINER_ENGINE", "")
		t.Setenv("T12_COLIMA_PROFILE", "")

		if got := sandbox.ResolveOSDockerHost(); got != "" {
			t.Fatalf("initial ResolveOSDockerHost() = %q, want empty", got)
		}
		if lines := countFileLines(t, countFile); lines != 1 {
			t.Fatalf("initial probe count = %d, want 1", lines)
		}

		if err := os.WriteFile(failDefault, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := sandbox.ResolveOSDockerHost(); got != "" {
			t.Fatalf("after default failure, ResolveOSDockerHost() = %q, want pinned empty", got)
		}
		if lines := countFileLines(t, countFile); lines != 1 {
			t.Fatalf("after pinned default, probe count = %d, want 1", lines)
		}
	})

	t.Run("pins Colima fallback even if Colima socket stops and default recovers", func(t *testing.T) {
		home := shortTempDir(t)
		t12Sock := filepath.Join(home, ".colima", "t12", "docker.sock")
		if err := os.MkdirAll(filepath.Dir(t12Sock), 0o755); err != nil {
			t.Fatal(err)
		}
		ln, err := net.Listen("unix", t12Sock)
		if err != nil {
			t.Fatalf("listen unix %s: %v", t12Sock, err)
		}
		closed := false
		t.Cleanup(func() {
			if !closed {
				_ = ln.Close()
			}
		})

		tmp := t.TempDir()
		countFile := filepath.Join(tmp, "info.count")
		defaultReady := filepath.Join(tmp, "default-ready")
		binDir := filepath.Join(tmp, "bin")
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
if [ "${1:-}" = "info" ]; then
  echo x >> "`+countFile+`"
  if [ -z "${DOCKER_HOST:-}" ]; then
    [ -f "`+defaultReady+`" ] && exit 0
    exit 1
  fi
  [ "${DOCKER_HOST:-}" = "unix://`+t12Sock+`" ] && exit 0
fi
exit 1
`)
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("HOME", home)
		t.Setenv("COLIMA_HOME", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("DOCKER_HOST", "")
		t.Setenv("T12_CONTAINER_ENGINE", "")
		t.Setenv("T12_COLIMA_PROFILE", "")

		if got := sandbox.ResolveOSDockerHost(); got != "unix://"+t12Sock {
			t.Fatalf("initial ResolveOSDockerHost() = %q, want %q", got, "unix://"+t12Sock)
		}
		n1 := countFileLines(t, countFile)
		if n1 == 0 {
			t.Fatalf("expected initial probes > 0")
		}

		_ = ln.Close()
		closed = true
		if err := os.WriteFile(defaultReady, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := sandbox.ResolveOSDockerHost(); got != "unix://"+t12Sock {
			t.Fatalf("after Colima stop + default recovery, ResolveOSDockerHost() = %q, want pinned %q", got, "unix://"+t12Sock)
		}
		if n2 := countFileLines(t, countFile); n2 != n1 {
			t.Fatalf("probe count changed from %d to %d after pinning Colima host", n1, n2)
		}
	})
}

func countFileLines(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return 0
	}
	return len(strings.Split(trimmed, "\n"))
}

func TestRunnerDockerClientKeepsDockerHostOutsideContainer(t *testing.T) {
	binDir := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "docker.log")
	writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
printf 'DOCKER_HOST=%s\nDOCKER_CONTEXT=%s\nARGS=%s\n' "${DOCKER_HOST:-}" "${DOCKER_CONTEXT:-}" "$*" >> "`+logFile+`"
exit 0
`)

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "unix:///tmp/colima.sock")
	t.Setenv("DOCKER_CONTEXT", "colima-t12")

	wt := t.TempDir()
	vh := t.TempDir()
	obs, err := runner.Run(runner.Spec{
		Argv:    []string{"echo", "hi"},
		Sandbox: &runner.Sandbox{Worktree: wt, VerifyHome: vh, Adapter: "docker", Image: "img:1"},
	})
	if err != nil {
		t.Fatalf("runner.Run failed: %v", err)
	}
	if obs.ExitCode != 0 {
		t.Fatalf("obs exit = %d, want 0", obs.ExitCode)
	}

	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(logged)
	if !strings.Contains(text, "DOCKER_HOST=unix:///tmp/colima.sock\n") {
		t.Fatalf("host docker client missing DOCKER_HOST:\n%s", text)
	}
	if !strings.Contains(text, "DOCKER_CONTEXT=\n") {
		t.Fatalf("host docker client should have DOCKER_CONTEXT unset:\n%s", text)
	}
	if strings.Contains(text, "-e DOCKER_HOST=") {
		t.Fatalf("DOCKER_HOST leaked into container -e args:\n%s", text)
	}
}

func TestLaneDockerEndpointHonorsDockerHost(t *testing.T) {
	binDir := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "lane-docker.log")
	writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
printf 'CTX=%s ARGS=%s\n' "${DOCKER_CONTEXT:-}" "$*" >> "`+logFile+`"
if [ "${1:-}" = "context" ]; then
  echo "unexpected docker context inspect" >&2
  exit 1
fi
if [ "${1:-}" = "--host" ] && [ "${2:-}" = "unix:///tmp/lane-colima.sock" ]; then
  if [ "${3:-}" = "ps" ]; then
    echo "Warning: DOCKER_HOST environment variable overrides context" >&2
    printf 'cid1\ncid2\n'
    exit 0
  fi
  if [ "${3:-}" = "rm" ]; then
    exit 0
  fi
fi
exit 1
`)

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "unix:///tmp/lane-colima.sock")
	t.Setenv("DOCKER_CONTEXT", "colima-t12")

	if err := sandbox.RemoveLanes("demo"); err != nil {
		t.Fatalf("RemoveLanes returned error: %v", err)
	}
	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(logged)
	if strings.Contains(text, "context inspect") {
		t.Fatalf("lane called docker context inspect despite DOCKER_HOST:\n%s", text)
	}
	if !strings.Contains(text, "CTX= ARGS=--host unix:///tmp/lane-colima.sock rm -f cid1 cid2\n") {
		t.Fatalf("lane did not pass clean rm args or strip DOCKER_CONTEXT:\n%s", text)
	}
}

func TestDockerHostDiscoveryMatchesBetweenGoAndContainerEngineScript(t *testing.T) {
	t.Parallel()
	cePath := filepath.Join(factoryScriptsDir(t), "container-engine.sh")
	home := shortTempDir(t)
	staleColimaHome := shortTempDir(t)
	staleUnixSocket(t, filepath.Join(staleColimaHome, "t12", "docker.sock"))
	t12Sock := filepath.Join(home, ".colima", "t12", "docker.sock")
	customSock := filepath.Join(home, ".colima", "dev", "docker.sock")
	defSock := filepath.Join(home, ".colima", "default", "docker.sock")
	listenUnixSocket(t, t12Sock)
	listenUnixSocket(t, customSock)
	listenUnixSocket(t, defSock)

	for _, tc := range []struct {
		name        string
		osName      string
		engine      string
		profile     string
		colimaHome  string
		dockerHost  string
		defaultOK   bool
		wantHost    string
		wantBashErr bool
	}{
		{
			name:       "macos colima stale COLIMA_HOME falls through to live HOME t12",
			osName:     "Darwin",
			engine:     "colima",
			colimaHome: staleColimaHome,
			wantHost:   "unix://" + t12Sock,
		},
		{
			name:     "macos colima custom dev profile",
			osName:   "Darwin",
			engine:   "colima",
			profile:  "dev",
			wantHost: "unix://" + customSock,
		},
		{
			name:      "macos docker desktop answering on auto",
			osName:    "Darwin",
			engine:    "auto",
			defaultOK: true,
			wantHost:  "",
		},
		{
			name:      "linux docker explicit mode",
			osName:    "Linux",
			engine:    "docker",
			defaultOK: true,
			wantHost:  "",
		},
		{
			name:       "linux explicit DOCKER_HOST wins",
			osName:     "Linux",
			engine:     "docker",
			dockerHost: "unix://" + t12Sock,
			defaultOK:  true,
			wantHost:   "unix://" + t12Sock,
		},
		{
			name:        "invalid backslash profile rejected by both",
			osName:      "Linux",
			engine:      "colima",
			profile:     `bad\prof`,
			wantHost:    "",
			wantBashErr: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			envMap := map[string]string{
				"HOME":                 home,
				"COLIMA_HOME":          tc.colimaHome,
				"DOCKER_HOST":          tc.dockerHost,
				"T12_CONTAINER_ENGINE": tc.engine,
				"T12_COLIMA_PROFILE":   tc.profile,
			}
			goHost := sandbox.ResolveDockerHost(func(k string) string { return envMap[k] }, os.Stat, func(host string) bool {
				if host == "" {
					return tc.defaultOK
				}
				return host == "unix://"+t12Sock || host == "unix://"+customSock || host == "unix://"+defSock
			})
			if goHost != tc.wantHost {
				t.Fatalf("ResolveDockerHost = %q, want %q", goHost, tc.wantHost)
			}

			binDir := t.TempDir()
			writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho "+tc.osName+"\n")
			defaultInfo := "exit 1"
			if tc.defaultOK {
				defaultInfo = "exit 0"
			}
			writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
if [ "${1:-}" = "info" ]; then
  case "${DOCKER_HOST:-}" in
    "") `+defaultInfo+` ;;
    "unix://`+t12Sock+`"|"unix://`+customSock+`"|"unix://`+defSock+`") exit 0 ;;
  esac
fi
exit 1
`)
			cmd := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; t12_ensure_container_engine parity 0; printf '%s' "${DOCKER_HOST:-}"`, "_", cePath)
			cmd.Env = []string{
				"PATH=" + binDir + ":/usr/bin:/bin",
				"HOME=" + home,
				"COLIMA_HOME=" + tc.colimaHome,
				"DOCKER_HOST=" + tc.dockerHost,
				"T12_CONTAINER_ENGINE=" + tc.engine,
				"T12_COLIMA_PROFILE=" + tc.profile,
			}
			out, err := cmd.CombinedOutput()
			if tc.wantBashErr {
				if err == nil {
					t.Fatalf("expected bash validation error, got output %q", out)
				}
				return
			}
			if err != nil {
				t.Fatalf("container-engine.sh failed: %v\n%s", err, out)
			}
			if string(out) != tc.wantHost {
				t.Fatalf("bash DOCKER_HOST = %q, want %q (Go got %q)", string(out), tc.wantHost, goHost)
			}
		})
	}
}
