package unit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutoupdateDockerColimaAutoDetectsSocketAndDefaultsDarwinRoot(t *testing.T) {
	t.Parallel()
	seedDir, commitSHA := setupContainerSeedRepo(t)
	fakeHome := shortTempDir(t)
	sock := filepath.Join(fakeHome, ".colima", "t12", "docker.sock")
	listenUnixSocket(t, sock)

	binDir := t.TempDir()
	builtStamp := filepath.Join(t.TempDir(), "built")
	writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Darwin\n")
	writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
set -euo pipefail
if [ "${DOCKER_HOST:-}" != "unix://`+sock+`" ]; then
  exit 1
fi
case "${1:-} ${2:-}" in
  "info ") exit 0 ;;
  "image inspect")
    if [ "${3:-}" = "t12-factory:`+commitSHA+`" ] && [ -f "`+builtStamp+`" ]; then
      exit 0
    fi
    exit 1
    ;;
  "build "*)
    : > "`+builtStamp+`"
    exit 0
    ;;
  "tag "*) exit 0 ;;
esac
exit 0
`)

	env := []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + fakeHome,
		"T12_UPDATE_DOCS=0",
		"T12_UPDATE_SKIP_TESTS=1",
	}
	script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
	code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only", "--link-current")
	if code != 0 {
		t.Fatalf("autoupdate-docker.sh exited %d:\n%s", code, out)
	}
	got, err := os.ReadFile(filepath.Join(fakeHome, "t12", "current-docker-commit"))
	if err != nil || strings.TrimSpace(string(got)) != commitSHA {
		t.Fatalf("current-docker-commit = %q (err=%v), want %q\n%s", strings.TrimSpace(string(got)), err, commitSHA, out)
	}
	for _, name := range []string{"autoupdate.sh", "autoupdate-docker.sh", "container-engine.sh"} {
		if _, err := os.Stat(filepath.Join(fakeHome, "t12", "scripts", name)); err != nil {
			t.Fatalf("missing staged updater script %s: %v", name, err)
		}
	}
}

func TestAutoupdateDockerColimaAutostartsFreshAndExistingProfiles(t *testing.T) {
	t.Parallel()
	seedDir, _ := setupContainerSeedRepo(t)
	script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
	preSock := filepath.Join(shortTempDir(t), "live.sock")
	listenUnixSocket(t, preSock)

	t.Run("fresh profile starts with Darwin virtiofs defaults and real socket", func(t *testing.T) {
		t.Parallel()
		fakeHome := shortTempDir(t)
		colimaLog := filepath.Join(t.TempDir(), "colima.log")
		started := filepath.Join(t.TempDir(), "started")
		binDir := setupColimaStubBin(t, preSock, colimaLog, started)

		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
			"T12_CONTAINER_ENGINE=colima",
			"T12_UPDATE_DOCS=0",
			"T12_UPDATE_SKIP_TESTS=1",
		}
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only")
		if code != 0 {
			t.Fatalf("autoupdate-docker.sh exited %d:\n%s", code, out)
		}
		logged, err := os.ReadFile(colimaLog)
		if err != nil {
			t.Fatal(err)
		}
		line := string(logged)
		for _, want := range []string{
			"start t12 --runtime docker --vm-type vz --mount-type virtiofs",
			"--mount " + fakeHome + ":w",
			"--mount /private/var/folders:w",
		} {
			if !strings.Contains(line, want) {
				t.Fatalf("colima call missing %q:\n%s", want, line)
			}
		}
	})

	t.Run("existing colima.yaml preserves user VM settings", func(t *testing.T) {
		t.Parallel()
		fakeHome := shortTempDir(t)
		cfgPath := filepath.Join(fakeHome, ".colima", "custom", "colima.yaml")
		if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgPath, []byte("cpu: 2\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		colimaLog := filepath.Join(t.TempDir(), "colima.log")
		started := filepath.Join(t.TempDir(), "started")
		binDir := setupColimaStubBin(t, preSock, colimaLog, started)

		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
			"T12_CONTAINER_ENGINE=colima",
			"T12_COLIMA_PROFILE=custom",
			"T12_UPDATE_DOCS=0",
			"T12_UPDATE_SKIP_TESTS=1",
		}
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only")
		if code != 0 {
			t.Fatalf("autoupdate-docker.sh exited %d:\n%s", code, out)
		}
		logged, err := os.ReadFile(colimaLog)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(logged)); got != "start custom" {
			t.Fatalf("colima args = %q, want %q", got, "start custom")
		}
	})

	t.Run("start without socket fails instead of falling back to ambient docker", func(t *testing.T) {
		t.Parallel()
		fakeHome := shortTempDir(t)
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Darwin\n")
		writeExec(t, filepath.Join(binDir, "colima"), "#!/usr/bin/env bash\nexit 0\n")
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
if [ "${1:-}" = "info" ] && [ -z "${DOCKER_HOST:-}" ]; then
  exit 0
fi
exit 1
`)
		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
			"T12_CONTAINER_ENGINE=colima",
			"T12_UPDATE_DOCS=0",
			"T12_UPDATE_SKIP_TESTS=1",
		}
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only")
		if code == 0 {
			t.Fatalf("expected failure when colima start creates no socket, got:\n%s", out)
		}
	})
}

func TestAutoupdateDockerFailsFastWithoutRecordingCommitFailure(t *testing.T) {
	t.Parallel()
	seedDir, _ := setupContainerSeedRepo(t)
	script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")

	t.Run("containerd-only Colima profile gives colima delete guidance", func(t *testing.T) {
		t.Parallel()
		fakeHome := shortTempDir(t)
		root := filepath.Join(fakeHome, "t12")
		listenUnixSocket(t, filepath.Join(fakeHome, ".colima", "t12", "containerd.sock"))

		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Darwin\n")
		writeExec(t, filepath.Join(binDir, "docker"), "#!/usr/bin/env bash\nexit 1\n")

		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
			"T12_ROOT=" + root,
			"T12_CONTAINER_ENGINE=colima",
		}
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only")
		if code == 0 {
			t.Fatalf("expected non-zero exit for containerd-only profile:\n%s", out)
		}
		if !strings.Contains(out, "containerd") || !strings.Contains(out, "colima delete t12") || !strings.Contains(out, "--runtime docker") {
			t.Fatalf("expected containerd / colima delete / --runtime docker guidance, got:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(root, "failed-docker-commits")); !os.IsNotExist(err) {
			t.Fatalf("failed-docker-commits should not exist when daemon check fails")
		}
	})

	t.Run("unreachable Docker daemon does not burn commit failure budget", func(t *testing.T) {
		t.Parallel()
		fakeHome := shortTempDir(t)
		root := filepath.Join(fakeHome, "t12")
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "docker"), "#!/usr/bin/env bash\nexit 1\n")

		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
			"T12_ROOT=" + root,
			"T12_CONTAINER_ENGINE=docker",
		}
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only")
		if code == 0 {
			t.Fatalf("expected non-zero exit for unreachable daemon:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(root, "failed-docker-commits")); !os.IsNotExist(err) {
			t.Fatalf("failed-docker-commits should not exist when daemon check fails")
		}
	})
}

func TestAutoupdateDockerComposeFallbackAndDockerSockNormalization(t *testing.T) {
	t.Parallel()
	seedDir, commitSHA := setupContainerSeedRepo(t)
	fakeHome := shortTempDir(t)
	root := filepath.Join(fakeHome, "t12")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(fakeHome, ".colima", "t12", "docker.sock")
	listenUnixSocket(t, sock)

	envFile := filepath.Join(root, "compose.env")
	if err := os.WriteFile(envFile, []byte(
		"T12_ROOT="+root+"\n"+
			"T12_CONTAINER_ENGINE=colima\n"+
			"DOCKER_SOCK="+sock+"\n"+
			"T12_UPDATE_DOCS=0\n"+
			"T12_UPDATE_SKIP_TESTS=1\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}

	binDir := t.TempDir()
	builtStamp := filepath.Join(t.TempDir(), "built")
	composeLog := filepath.Join(t.TempDir(), "compose.log")

	writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Darwin\n")
	writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in
  compose) exit 1 ;;
  info)
    [ "${DOCKER_HOST:-}" = "unix://`+sock+`" ] && exit 0
    exit 1
    ;;
  image)
    if [ "${2:-}" = "inspect" ] && [ "${3:-}" = "t12-factory:`+commitSHA+`" ] && [ -f "`+builtStamp+`" ]; then
      exit 0
    fi
    exit 1
    ;;
  build)
    : > "`+builtStamp+`"
    exit 0
    ;;
  tag|run|rmi) exit 0 ;;
esac
exit 0
`)
	writeExec(t, filepath.Join(binDir, "docker-compose"), `#!/usr/bin/env bash
set -euo pipefail
printf 'HOST=%s SOCK=%s ARGS=%s\n' "${DOCKER_HOST:-}" "${DOCKER_SOCK:-}" "$*" >> "`+composeLog+`"
while [ $# -gt 0 ]; do
  case "$1" in
    -p|-f|--env-file) shift 2 ;;
    *) break ;;
  esac
done
case "${1:-}" in
  ps|config|up) exit 0 ;;
  exec)
    shift
    [ "${1:-}" = "-T" ] && shift
    shift
    case "${1:-}" in
      *t12-ui)
        printf '{"commit":"`+commitSHA+`","phase":"serving","idle":true}\n'
        exit 0
        ;;
      curl) exit 0 ;;
    esac
    exit 0
    ;;
esac
exit 0
`)

	env := []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + fakeHome,
	}
	script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
	code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--env-file", envFile)
	if code != 0 {
		t.Fatalf("autoupdate-docker.sh exited %d:\n%s", code, out)
	}
	if !strings.Contains(out, "using /var/run/docker.sock inside the Colima VM") {
		t.Fatalf("expected DOCKER_SOCK normalization warning in output:\n%s", out)
	}
	logged, err := os.ReadFile(composeLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "HOST=unix://"+sock+" SOCK=/var/run/docker.sock") {
		t.Fatalf("docker-compose did not receive normalized DOCKER_SOCK and DOCKER_HOST:\n%s", logged)
	}
	got, err := os.ReadFile(filepath.Join(root, "current-docker-commit"))
	if err != nil || strings.TrimSpace(string(got)) != commitSHA {
		t.Fatalf("current-docker-commit = %q (err=%v), want %q", strings.TrimSpace(string(got)), err, commitSHA)
	}
	if _, err := os.Stat(filepath.Join(root, "scripts", "autoupdate-docker.sh")); err != nil {
		t.Fatalf("missing staged autoupdate-docker.sh after live switch: %v", err)
	}
}

func TestAutoupdateDockerReviewRegressions(t *testing.T) {
	t.Parallel()

	t.Run("copied .env.compose.example works on Linux Docker host without colima", func(t *testing.T) {
		t.Parallel()
		seedDir, commitSHA := setupContainerSeedRepo(t)
		fakeHome := shortTempDir(t)
		root := filepath.Join(fakeHome, "t12")

		examplePath := filepath.Clean(filepath.Join(factoryScriptsDir(t), "..", ".env.compose.example"))
		exampleBytes, err := os.ReadFile(examplePath)
		if err != nil {
			t.Fatal(err)
		}
		envBody := strings.Replace(string(exampleBytes), "T12_ROOT=/var/lib/t12", "T12_ROOT="+root, 1)
		envBody += "\nT12_UPDATE_DOCS=0\nT12_UPDATE_SKIP_TESTS=1\n"
		envFile := filepath.Join(t.TempDir(), "compose.env")
		if err := os.WriteFile(envFile, []byte(envBody), 0o600); err != nil {
			t.Fatal(err)
		}

		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Linux\n")
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
case "${1:-} ${2:-}" in
  "info "|"build "*|"tag "*) exit 0 ;;
  "image inspect") exit 1 ;;
esac
exit 0
`)
		env := []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"HOME=" + fakeHome,
		}
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only", "--link-current", "--env-file", envFile)
		if code != 0 {
			t.Fatalf("autoupdate-docker with .env.compose.example failed (%d):\n%s", code, out)
		}
		got, err := os.ReadFile(filepath.Join(root, "current-docker-commit"))
		if err != nil || strings.TrimSpace(string(got)) != commitSHA {
			t.Fatalf("current-docker-commit = %q (err=%v), want %q", strings.TrimSpace(string(got)), err, commitSHA)
		}
	})

	t.Run("Linux auto mode does not autostart colima when docker is stopped", func(t *testing.T) {
		t.Parallel()
		seedDir, _ := setupContainerSeedRepo(t)
		fakeHome := shortTempDir(t)
		binDir := t.TempDir()
		colimaLog := filepath.Join(t.TempDir(), "colima.log")
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Linux\n")
		writeExec(t, filepath.Join(binDir, "docker"), "#!/usr/bin/env bash\nexit 1\n")
		writeExec(t, filepath.Join(binDir, "colima"), `#!/usr/bin/env bash
printf '%s\n' "$*" >> "`+colimaLog+`"
exit 1
`)
		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
			"T12_ROOT=" + filepath.Join(fakeHome, "t12"),
			"T12_CONTAINER_ENGINE=auto",
		}
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only")
		if code == 0 {
			t.Fatalf("expected failure when Linux docker is stopped:\n%s", out)
		}
		if _, err := os.Stat(colimaLog); !os.IsNotExist(err) {
			t.Fatalf("Linux auto mode unexpectedly invoked colima start")
		}
	})

	t.Run("compose.env expands $HOME and no-op poll skips colima start", func(t *testing.T) {
		t.Parallel()
		seedDir, commitSHA := setupContainerSeedRepo(t)
		fakeHome := shortTempDir(t)
		envFile := filepath.Join(t.TempDir(), "compose.env")
		if err := os.WriteFile(envFile, []byte(
			"T12_ROOT=$HOME/t12\nT12_CONTAINER_ENGINE=colima\nT12_UPDATE_DOCS=0\nT12_UPDATE_SKIP_TESTS=1\n",
		), 0o600); err != nil {
			t.Fatal(err)
		}

		sock := filepath.Join(fakeHome, ".colima", "t12", "docker.sock")
		listenUnixSocket(t, sock)
		binDir := t.TempDir()
		colimaLog := filepath.Join(t.TempDir(), "colima.log")
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Darwin\n")
		writeExec(t, filepath.Join(binDir, "colima"), `#!/usr/bin/env bash
printf '%s\n' "$*" >> "`+colimaLog+`"
exit 0
`)
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
case "${1:-} ${2:-}" in
  "info ") [ "${DOCKER_HOST:-}" = "unix://`+sock+`" ] && exit 0; exit 1 ;;
  "image inspect") exit 1 ;;
  "build "*|"tag "*) exit 0 ;;
esac
exit 0
`)
		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
		}
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only", "--link-current", "--env-file", envFile)
		if code != 0 {
			t.Fatalf("T12_ROOT=$HOME/t12 failed (%d):\n%s", code, out)
		}
		got, err := os.ReadFile(filepath.Join(fakeHome, "t12", "current-docker-commit"))
		if err != nil || strings.TrimSpace(string(got)) != commitSHA {
			t.Fatalf("current-docker-commit = %q (err=%v), want %q", strings.TrimSpace(string(got)), err, commitSHA)
		}

		if err := os.Remove(sock); err != nil {
			t.Fatal(err)
		}
		code2, out2 := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only", "--env-file", envFile)
		if code2 != 0 {
			t.Fatalf("no-op poll failed (%d):\n%s", code2, out2)
		}
		if _, err := os.Stat(colimaLog); !os.IsNotExist(err) {
			t.Fatalf("no-op poll woke stopped colima")
		}
	})

	t.Run("failed build restores src and staged script survives broken commit", func(t *testing.T) {
		t.Parallel()
		seedDir, v1 := setupContainerSeedRepo(t)
		fakeHome := shortTempDir(t)
		root := filepath.Join(fakeHome, "t12")
		sock := filepath.Join(fakeHome, ".colima", "t12", "docker.sock")
		listenUnixSocket(t, sock)

		failFile := filepath.Join(t.TempDir(), "fail-build")
		writeExec(t, failFile, "")
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Darwin\n")
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
case "${1:-} ${2:-}" in
  "info ") [ "${DOCKER_HOST:-}" = "unix://`+sock+`" ] && exit 0; exit 1 ;;
  "image inspect")
    if [ "${3:-}" = "t12-factory:`+v1+`" ] || [ "${3:-}" = "t12-factory:current" ]; then
      exit 0
    fi
    exit 1
    ;;
  "build "*) [ -f "`+failFile+`" ] && exit 1; exit 0 ;;
  "tag "*) exit 0 ;;
esac
exit 0
`)
		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
			"T12_ROOT=" + root,
			"T12_CONTAINER_ENGINE=colima",
			"T12_UPDATE_DOCS=0",
			"T12_UPDATE_SKIP_TESTS=1",
		}
		seedScript := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
		_ = os.Remove(failFile)
		if code, out := runAutoupdate(t, seedScript, env, "--seed-from", seedDir, "--stage-only", "--link-current"); code != 0 {
			t.Fatalf("v1 stage failed (%d):\n%s", code, out)
		}

		stagedScript := filepath.Join(root, "scripts", "autoupdate-docker.sh")
		if err := os.WriteFile(filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh"), []byte("#!/usr/bin/env bash\nif then\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		gitExec(t, seedDir, "add", ".")
		gitExec(t, seedDir, "commit", "-q", "-m", "v2 broken")

		writeExec(t, failFile, "")
		if code, out := runAutoupdate(t, stagedScript, env, "--seed-from", seedDir, "--stage-only"); code == 0 {
			t.Fatalf("v2 broken commit unexpectedly succeeded:\n%s", out)
		}
		if srcHead := gitExec(t, filepath.Join(root, "src"), "rev-parse", "HEAD"); srcHead != v1 {
			t.Fatalf("failed build left $SRC at %s, want restored %s", srcHead, v1)
		}

		copyScript(t, "autoupdate-docker.sh", filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh"))
		gitExec(t, seedDir, "add", ".")
		gitExec(t, seedDir, "commit", "-q", "-m", "v3 fixed")
		v3 := gitExec(t, seedDir, "rev-parse", "HEAD")

		_ = os.Remove(failFile)
		if code, out := runAutoupdate(t, stagedScript, env, "--seed-from", seedDir, "--stage-only", "--link-current"); code != 0 {
			t.Fatalf("v3 recovery run using staged script failed (%d):\n%s", code, out)
		}
		got, err := os.ReadFile(filepath.Join(root, "current-docker-commit"))
		if err != nil || strings.TrimSpace(string(got)) != v3 {
			t.Fatalf("current-docker-commit = %q (err=%v), want %q", strings.TrimSpace(string(got)), err, v3)
		}
	})
}

func TestContainerEngineScriptEdgeCases(t *testing.T) {
	t.Parallel()
	cePath := filepath.Join(factoryScriptsDir(t), "container-engine.sh")

	t.Run("fallback ignores default and other profiles unless T12_COLIMA_PROFILE is set", func(t *testing.T) {
		t.Parallel()
		fakeHome := shortTempDir(t)
		defSock := filepath.Join(fakeHome, ".colima", "default", "docker.sock")
		otherSock := filepath.Join(fakeHome, ".colima", "other", "docker.sock")
		listenUnixSocket(t, defSock)
		listenUnixSocket(t, otherSock)

		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
if [ "${1:-}" = "info" ] && { [ "${DOCKER_HOST:-}" = "unix://`+defSock+`" ] || [ "${DOCKER_HOST:-}" = "unix://`+otherSock+`" ]; }; then
  exit 0
fi
exit 1
`)
		for _, engine := range []string{"auto", "colima"} {
			cmd := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; t12_ensure_container_engine test 0`, "_", cePath)
			cmd.Env = []string{
				"PATH=" + binDir + ":/usr/bin:/bin",
				"HOME=" + fakeHome,
				"T12_CONTAINER_ENGINE=" + engine,
			}
			if out, err := cmd.CombinedOutput(); err == nil {
				t.Fatalf("engine=%s without T12_COLIMA_PROFILE unexpectedly succeeded:\n%s", engine, out)
			}
		}

		cmd := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; t12_ensure_container_engine test 0; printf 'ENGINE=%s PROFILE=%s HOST=%s\n' "$T12_ACTIVE_ENGINE" "$T12_ACTIVE_COLIMA_PROFILE" "$DOCKER_HOST"`, "_", cePath)
		cmd.Env = []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"HOME=" + fakeHome,
			"T12_CONTAINER_ENGINE=colima",
			"T12_COLIMA_PROFILE=default",
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("explicit T12_COLIMA_PROFILE=default failed: %v\n%s", err, out)
		}
		want := "ENGINE=colima PROFILE=default HOST=unix://" + defSock
		if !strings.Contains(string(out), want) {
			t.Fatalf("got:\n%s\nwant substring:\n%s", out, want)
		}
	})

	t.Run("stale t12 socket in COLIMA_HOME falls through to live t12 socket in HOME", func(t *testing.T) {
		t.Parallel()
		colimaHome := shortTempDir(t)
		staleUnixSocket(t, filepath.Join(colimaHome, "t12", "docker.sock"))
		fakeHome := shortTempDir(t)
		liveT12Sock := filepath.Join(fakeHome, ".colima", "t12", "docker.sock")
		listenUnixSocket(t, liveT12Sock)

		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
[ "${1:-}" = "info" ] && [ "${DOCKER_HOST:-}" = "unix://`+liveT12Sock+`" ] && exit 0
exit 1
`)
		cmd := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; t12_ensure_container_engine test 0; printf 'ENGINE=%s PROFILE=%s HOST=%s\n' "$T12_ACTIVE_ENGINE" "$T12_ACTIVE_COLIMA_PROFILE" "$DOCKER_HOST"`, "_", cePath)
		cmd.Env = []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"COLIMA_HOME=" + colimaHome,
			"HOME=" + fakeHome,
			"T12_CONTAINER_ENGINE=colima",
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("stale COLIMA_HOME t12 fallback failed: %v\n%s", err, out)
		}
		want := "ENGINE=colima PROFILE=t12 HOST=unix://" + liveT12Sock
		if !strings.Contains(string(out), want) {
			t.Fatalf("got:\n%s\nwant substring:\n%s", out, want)
		}
	})

	t.Run("invalid T12_CONTAINER_ENGINE returns 2 without killing caller", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; rc=0; t12_ensure_container_engine test 0 >/dev/null 2>&1 || rc=$?; echo "SURVIVED=$rc"`, "_", cePath)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "T12_CONTAINER_ENGINE=bogus"}
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "SURVIVED=2" {
			t.Fatalf("got (%v, %q), want SURVIVED=2", err, out)
		}
	})

	t.Run("explicit DOCKER_HOST precedence and auto context isolation", func(t *testing.T) {
		t.Parallel()
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
case "${1:-} ${2:-}" in
  "info ") exit 0 ;;
  "context show") echo "colima-t12"; exit 0 ;;
esac
exit 0
`)
		cmd1 := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; t12_ensure_container_engine test 0; printf 'ENGINE=%s HOST=%s\n' "$T12_ACTIVE_ENGINE" "$DOCKER_HOST"`, "_", cePath)
		cmd1.Env = []string{"PATH=" + binDir + ":/usr/bin:/bin", "T12_CONTAINER_ENGINE=colima", "DOCKER_HOST=unix:///custom.sock"}
		out1, err := cmd1.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out1)) != "ENGINE=docker HOST=unix:///custom.sock" {
			t.Fatalf("explicit DOCKER_HOST in colima mode = (%v, %q)", err, out1)
		}

		cmd2 := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; t12_ensure_container_engine test 0; printf 'ENGINE=%s HOST=%s\n' "$T12_ACTIVE_ENGINE" "$DOCKER_HOST"`, "_", cePath)
		cmd2.Env = []string{"PATH=" + binDir + ":/usr/bin:/bin", "T12_CONTAINER_ENGINE=auto", "DOCKER_HOST=unix:///var/run/docker.sock"}
		out2, err := cmd2.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out2)) != "ENGINE=docker HOST=unix:///var/run/docker.sock" {
			t.Fatalf("explicit non-colima DOCKER_HOST in auto mode = (%v, %q)", err, out2)
		}
	})

	t.Run("custom COLIMA_HOME without colima substring normalizes DOCKER_SOCK", func(t *testing.T) {
		t.Parallel()
		vmHome := filepath.Join(shortTempDir(t), "myvm")
		sock := filepath.Join(vmHome, "t12", "docker.sock")
		listenUnixSocket(t, sock)
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
[ "${1:-}" = "info" ] && [ "${DOCKER_HOST:-}" = "unix://`+sock+`" ] && exit 0
exit 1
`)
		cmd := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; t12_ensure_container_engine test 0; printf 'ENGINE=%s SOCK=%s\n' "$T12_ACTIVE_ENGINE" "$DOCKER_SOCK"`, "_", cePath)
		cmd.Env = []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"COLIMA_HOME=" + vmHome,
			"DOCKER_SOCK=" + sock,
			"T12_CONTAINER_ENGINE=colima",
		}
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "ENGINE=colima SOCK=/var/run/docker.sock") {
			t.Fatalf("custom COLIMA_HOME normalization = (%v, %q)", err, out)
		}
	})

	t.Run("empty PATH and unset HOME are safe under set -u", func(t *testing.T) {
		t.Parallel()
		cmd := exec.Command("bash", "-c", `set -euo pipefail; source "$1"; PATH=""; t12_append_standard_paths; root="$(t12_default_root)"; printf 'ROOT=%s PATH_HEAD=%s\n' "$root" "${PATH:0:1}"`, "_", cePath)
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), "PATH_HEAD=:") {
			t.Fatalf("empty PATH / unset HOME = (%v, %q)", err, out)
		}
	})
}

func TestBootstrapCagesColimaAndDarwinDefaultUser(t *testing.T) {
	t.Parallel()

	setupBootstrap := func(t *testing.T, osName, sock string) (repoDir, osvCache, dockerLog, binDir string) {
		t.Helper()
		repoDir = t.TempDir()
		copyScript(t, "bootstrap-cages.sh", filepath.Join(repoDir, "factory", "scripts", "bootstrap-cages.sh"))
		copyScript(t, "container-engine.sh", filepath.Join(repoDir, "factory", "scripts", "container-engine.sh"))
		lockPath := filepath.Join(repoDir, "factory", "catalogue", "templates", "web-react", "package-lock.json")
		if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(lockPath, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		osvCache = filepath.Join(t.TempDir(), "osv")
		binDir = t.TempDir()
		dockerLog = filepath.Join(t.TempDir(), "docker.log")
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho "+osName+"\n")
		hostCheck := ""
		if sock != "" {
			hostCheck = `if [ "${DOCKER_HOST:-}" != "unix://` + sock + `" ]; then exit 1; fi`
		}
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
set -euo pipefail
`+hostCheck+`
printf 'HOST=%s ARGS=%s\n' "${DOCKER_HOST:-}" "$*" >> "`+dockerLog+`"
case "${1:-}" in
  info|image) exit 0 ;;
  run)
    osv_dir=""
    prev=""
    for arg in "$@"; do
      if [ "$prev" = "-v" ]; then
        case "$arg" in
          *:/osv) osv_dir="${arg%:/osv}" ;;
        esac
      fi
      prev="$arg"
    done
    mkdir -p "$osv_dir/osv-scalibr/npm"
    printf 'zip' > "$osv_dir/osv-scalibr/npm/all.zip"
    exit 0
    ;;
esac
exit 0
`)
		return repoDir, osvCache, dockerLog, binDir
	}

	t.Run("Darwin defaults to 0:0 and respects T12_CONTAINER_USER", func(t *testing.T) {
		t.Parallel()
		fakeHome := shortTempDir(t)
		sock := filepath.Join(fakeHome, ".colima", "t12", "docker.sock")
		listenUnixSocket(t, sock)

		repoDir, osvCache, dockerLog, binDir := setupBootstrap(t, "Darwin", sock)
		script := filepath.Join(repoDir, "factory", "scripts", "bootstrap-cages.sh")
		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
		}
		if code, out := runAutoupdate(t, script, env, "--repo-dir", repoDir, "--osv-cache", osvCache); code != 0 {
			t.Fatalf("bootstrap-cages.sh exited %d:\n%s", code, out)
		}
		logged, err := os.ReadFile(dockerLog)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(logged), "HOST=unix://"+sock+" ARGS=run --rm --user 0:0 ") {
			t.Fatalf("expected Colima DOCKER_HOST and --user 0:0:\n%s", logged)
		}

		osv2 := filepath.Join(t.TempDir(), "osv2")
		env2 := append(append([]string(nil), env...), "T12_CONTAINER_USER=1000:1000")
		if code, out := runAutoupdate(t, script, env2, "--repo-dir", repoDir, "--osv-cache", osv2); code != 0 {
			t.Fatalf("bootstrap-cages.sh override exited %d:\n%s", code, out)
		}
		logged2, err := os.ReadFile(dockerLog)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(logged2), "ARGS=run --rm --user 1000:1000 ") {
			t.Fatalf("expected T12_CONTAINER_USER override:\n%s", logged2)
		}
	})

	t.Run("Linux without --root defaults OSV_CACHE to HOME/t12/cache/osv", func(t *testing.T) {
		t.Parallel()
		fakeHome := shortTempDir(t)
		repoDir, _, dockerLog, binDir := setupBootstrap(t, "Linux", "")
		script := filepath.Join(repoDir, "factory", "scripts", "bootstrap-cages.sh")
		env := []string{
			"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"HOME=" + fakeHome,
		}
		if code, out := runAutoupdate(t, script, env, "--repo-dir", repoDir); code != 0 {
			t.Fatalf("Linux bootstrap-cages.sh exited %d:\n%s", code, out)
		}
		logged, err := os.ReadFile(dockerLog)
		if err != nil {
			t.Fatal(err)
		}
		wantMount := "-v " + fakeHome + "/t12/cache/osv:/osv "
		if !strings.Contains(string(logged), wantMount) {
			t.Fatalf("expected %q in docker run:\n%s", wantMount, logged)
		}
	})
}

func TestInstallLaunchAgentsContainerMode(t *testing.T) {
	t.Parallel()
	binDir := t.TempDir()
	writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Darwin\n")
	writeExec(t, filepath.Join(binDir, "mise"), "#!/usr/bin/env bash\nexit 0\n")

	script := filepath.Join(factoryScriptsDir(t), "install-launchagents.sh")

	for _, badArgs := range [][]string{
		{"--engine", "bogus"},
		{"--colima-profile", "-bad"},
		{"--colima-profile", "a/b"},
	} {
		code, out := runAutoupdate(t, script, []string{"PATH=" + binDir + ":/usr/bin:/bin"}, badArgs...)
		if code != 2 {
			t.Fatalf("%v exited %d (%s), want 2", badArgs, code, out)
		}
	}

	fakeHome := t.TempDir()
	root := t.TempDir()
	workDir := t.TempDir()
	env := []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + fakeHome,
		"MISE_BIN=" + filepath.Join(binDir, "mise"),
	}

	if code, out := runAutoupdate(t, script, env, "--container", "--root", root); code != 1 || !strings.Contains(out, "compose.env not found") {
		t.Fatalf("expected exit 1 on missing compose.env with reload enabled, got (%d, %q)", code, out)
	}
	envExisting := filepath.Join(root, "compose.env")
	if err := os.WriteFile(envExisting, []byte("T12_CONTAINER_ENGINE=colima\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := runAutoupdate(t, script, env, "--container", "--root", root, "--env-file", envExisting); code != 1 || !strings.Contains(out, "scripts/autoupdate-docker.sh not found") {
		t.Fatalf("expected exit 1 on missing staged scripts with reload enabled, got (%d, %q)", code, out)
	}

	cmd := exec.Command("bash", script,
		"--container",
		"--root", root,
		"--env-file", "./missing.env",
		"--engine", "colima",
		"--colima-profile", "t12",
		"--no-reload",
	)
	cmd.Dir = workDir
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("install-launchagents.sh --container failed: %v\n%s", err, out)
	}

	agentsDir := filepath.Join(fakeHome, "Library", "LaunchAgents")
	updaterPlist, err := os.ReadFile(filepath.Join(agentsDir, "com.t12.updater.plist"))
	if err != nil {
		t.Fatalf("missing com.t12.updater.plist: %v", err)
	}
	plist := string(updaterPlist)
	resolvedRoot, _ := filepath.EvalSymlinks(root)
	resolvedWork, _ := filepath.EvalSymlinks(workDir)
	resolvedEnv := filepath.Join(resolvedWork, "missing.env")
	for _, want := range []string{
		resolvedRoot + "/scripts/autoupdate-docker.sh",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<key>T12_COMPOSE_ENV_FILE</key>\n\t\t<string>" + resolvedEnv + "</string>",
		"<key>T12_CONTAINER_ENGINE</key>\n\t\t<string>colima</string>",
		"<key>T12_COLIMA_PROFILE</key>\n\t\t<string>t12</string>",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("updater plist missing %q:\n%s", want, plist)
		}
	}
	for _, forbidden := range []string{"<key>T12_HOME</key>", "<key>T12_UPDATE_BRANCH</key>"} {
		if strings.Contains(plist, forbidden) {
			t.Fatalf("container plist should omit default %s when unset:\n%s", forbidden, plist)
		}
	}
	for _, forbidden := range []string{"com.t12.ui.plist", "com.t12.docs.plist"} {
		if _, err := os.Stat(filepath.Join(agentsDir, forbidden)); !os.IsNotExist(err) {
			t.Fatalf("%s should not be written in --container mode", forbidden)
		}
	}

	code, out := runAutoupdate(t, script, env,
		"--root", root,
		"--engine", "colima",
		"--colima-profile", "custom",
		"--no-docs",
		"--no-reload",
	)
	if code != 0 {
		t.Fatalf("native mode with --engine failed (%d):\n%s", code, out)
	}
	uiPlist, err := os.ReadFile(filepath.Join(agentsDir, "com.t12.ui.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(uiPlist), "<key>T12_CONTAINER_ENGINE</key>\n\t\t<string>colima</string>") ||
		!strings.Contains(string(uiPlist), "<key>T12_COLIMA_PROFILE</key>\n\t\t<string>custom</string>") {
		t.Fatalf("native ui plist missing engine env keys:\n%s", uiPlist)
	}
}

func TestSetupScriptDoesNotMutateGlobalDockerContext(t *testing.T) {
	t.Parallel()
	cePath := filepath.Join(factoryScriptsDir(t), "container-engine.sh")
	setupPath := filepath.Join(factoryScriptsDir(t), "setup.sh")

	setupData, err := os.ReadFile(setupPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(setupData), "docker context use") {
		t.Fatalf("setup.sh must not mutate the user's global docker context via 'docker context use'")
	}

	fakeHome := shortTempDir(t)
	t12Sock := filepath.Join(fakeHome, ".colima", "t12", "docker.sock")
	listenUnixSocket(t, t12Sock)

	binDir := t.TempDir()
	ctxLog := filepath.Join(t.TempDir(), "context.log")
	writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
case "${1:-} ${2:-}" in
  "info ") [ "${DOCKER_HOST:-}" = "unix://`+t12Sock+`" ] && exit 0; exit 1 ;;
  "context use") printf '%s\n' "${3:-}" >> "`+ctxLog+`"; exit 1 ;;
esac
exit 0
`)
	cmd := exec.Command("bash", "-c", `set -euo pipefail
source "$1"
t12_ensure_container_engine setup 0
printf 'HOST=%s CTX=%s\n' "${DOCKER_HOST:-}" "${DOCKER_CONTEXT:-}"`, "_", cePath)
	cmd.Env = []string{
		"PATH=" + binDir + ":/usr/bin:/bin",
		"HOME=" + fakeHome,
		"T12_CONTAINER_ENGINE=colima",
		"DOCKER_CONTEXT=desktop-linux",
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("t12_ensure_container_engine setup failed: %v\n%s", err, out)
	}
	want := "HOST=unix://" + t12Sock + " CTX="
	if strings.TrimSpace(string(out)) != want {
		t.Fatalf("got %q, want %q", strings.TrimSpace(string(out)), want)
	}
	if data, err := os.ReadFile(ctxLog); err == nil && len(data) > 0 {
		t.Fatalf("unexpected docker context use calls:\n%s", data)
	}
}
