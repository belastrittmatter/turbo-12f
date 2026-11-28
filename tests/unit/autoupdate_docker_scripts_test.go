package unit

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestAutoupdateDockerLockHealthPhaseAndRollback(t *testing.T) {
	t.Parallel()

	t.Run("flock skips concurrent docker updater and noflock recovers stale lock", func(t *testing.T) {
		t.Parallel()
		seedDir, commitSHA := setupContainerSeedRepo(t)
		fakeHome := shortTempDir(t)
		root := filepath.Join(fakeHome, "t12")
		if err := os.MkdirAll(root, 0o755); err != nil {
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
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
		env := []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"HOME=" + fakeHome,
			"T12_ROOT=" + root,
			"T12_CONTAINER_ENGINE=docker",
			"T12_UPDATE_DOCS=0",
			"T12_UPDATE_SKIP_TESTS=1",
		}

		if _, err := exec.LookPath("flock"); err == nil {
			hold := exec.Command("flock", "-x", filepath.Join(root, "updater-docker.lock"),
				"sh", "-c", "printf 'locked\\n'; exec sleep 30")
			stdout, err := hold.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := hold.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if hold.Process != nil {
					_ = hold.Process.Kill()
				}
				_ = hold.Wait()
			})
			line, err := bufio.NewReader(stdout).ReadString('\n')
			if err != nil || strings.TrimSpace(line) != "locked" {
				t.Fatalf("flock holder failed to signal lock (%q, %v)", line, err)
			}
			code, out := runAutoupdate(t, script, env, "--seed-from", seedDir, "--stage-only")
			if code != 0 || !strings.Contains(out, "another updater process is already running") {
				t.Fatalf("concurrent docker autoupdate = (%d, %q), want skip", code, out)
			}
			_ = hold.Process.Kill()
			_ = hold.Wait()
		}

		noFlockBin := makeNoFlockBin(t, binDir)
		lockDir := filepath.Join(root, "updater-docker.lock.d")
		if err := os.MkdirAll(lockDir, 0o755); err != nil {
			t.Fatal(err)
		}
		noFlockEnv := replaceEnv(env, "PATH", noFlockBin)
		code, out := runAutoupdate(t, script, noFlockEnv, "--seed-from", seedDir, "--stage-only", "--link-current")
		if code != 0 {
			t.Fatalf("noflock docker stage failed (%d):\n%s", code, out)
		}
		if got, err := os.ReadFile(filepath.Join(root, "current-docker-commit")); err != nil || strings.TrimSpace(string(got)) != commitSHA {
			t.Fatalf("current-docker-commit = %q (err=%v), want %q", strings.TrimSpace(string(got)), err, commitSHA)
		}
		if _, err := os.Lstat(lockDir); !os.IsNotExist(err) {
			t.Fatalf("stale updater-docker.lock.d remained: %v", err)
		}
	})

	setupDockerRollbackRig := func(t *testing.T, v1Healthy, fallbackOnly bool) (seedDir, root, v1, v2, tagFile string, env []string) {
		t.Helper()
		seedDir, v1 = setupContainerSeedRepo(t)
		if err := os.WriteFile(filepath.Join(seedDir, "v2.txt"), []byte("v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitExec(t, seedDir, "add", "v2.txt")
		gitExec(t, seedDir, "commit", "-q", "-m", "v2")
		v2 = gitExec(t, seedDir, "rev-parse", "HEAD")

		fakeHome := shortTempDir(t)
		root = filepath.Join(fakeHome, "t12")
		tagFile = filepath.Join(t.TempDir(), "active-tag")
		if err := os.WriteFile(tagFile, []byte(v1), 0o644); err != nil {
			t.Fatal(err)
		}
		v1Curl := "exit 0"
		if !v1Healthy {
			v1Curl = "exit 1"
		}
		inspectPrev := `"t12-factory:` + v1 + `"|"t12-factory:` + v2 + `"|"t12-factory:current"`
		currentCommit := v1
		rbHealthTag := v1
		rbStatusJSON := `printf '{"commit":"` + v1 + `","phase":"serving","idle":true}\n'`
		if fallbackOnly {
			inspectPrev = `"t12-factory:` + v2 + `"|"t12-factory:rollback"|"t12-factory:current"`
			currentCommit = strings.Repeat("0", 40)
			rbHealthTag = "rollback"
			rbStatusJSON = `printf '{"commit":"` + strings.Repeat("a", 40) + `","phase":"serving","idle":true}\n'`
		}
		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Linux\n")
		writeExec(t, filepath.Join(binDir, "docker"), `#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in
  compose)
    shift
    while [ $# -gt 0 ]; do
      case "$1" in
        -p|-f|--env-file) shift 2 ;;
        *) break ;;
      esac
    done
    case "${1:-}" in
      version|config|up) exit 0 ;;
      ps) echo "cid-factory"; exit 0 ;;
      exec)
        shift
        [ "${1:-}" = "-T" ] && shift
        shift
        tag="$(cat "`+tagFile+`" 2>/dev/null || true)"
        case "${1:-}" in
          *t12-ui)
            case "$*" in
              *--status*)
                if [ "$tag" = "`+rbHealthTag+`" ]; then
                  `+rbStatusJSON+`
                else
                  printf '{"commit":"`+v2+`","phase":"draining","idle":true}\n'
                fi
                ;;
              *--drain*|*--check-activity*) exit 0 ;;
            esac
            ;;
          curl)
            if [ "$tag" = "`+rbHealthTag+`" ]; then
              `+v1Curl+`
            fi
            exit 1
            ;;
        esac
        exit 0
        ;;
    esac
    ;;
  info|build) exit 0 ;;
  inspect) echo "true"; exit 0 ;;
  image)
    if [ "${2:-}" = "inspect" ]; then
      case "${3:-}" in
        `+inspectPrev+`) exit 0 ;;
      esac
    fi
    exit 1
    ;;
  tag)
    if [ "${3:-}" = "t12-factory:current" ]; then
      printf '%s' "${2#t12-factory:}" > "`+tagFile+`"
    fi
    exit 0
    ;;
esac
exit 0
`)
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "current-docker-commit"), []byte(currentCommit+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		env = []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"HOME=" + fakeHome,
			"T12_ROOT=" + root,
			"T12_CONTAINER_ENGINE=docker",
			"T12_UPDATE_DOCS=0",
			"T12_UPDATE_SKIP_TESTS=1",
			"T12_HEALTH_ATTEMPTS=2",
			"T12_ROLLBACK_HEALTH_ATTEMPTS=2",
			"T12_HEALTH_INTERVAL=0",
		}
		return seedDir, root, v1, v2, tagFile, env
	}

	t.Run("non-serving phase triggers rollback and passes when v1 serves", func(t *testing.T) {
		t.Parallel()
		seedDir, root, v1, v2, tagFile, env := setupDockerRollbackRig(t, true, false)
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir)
		if code != 1 {
			t.Fatalf("rollback exit = %d, want 1\n%s", code, out)
		}
		if !strings.Contains(out, "rollback to "+v1+" recovered health") {
			t.Fatalf("expected rollback recovery log, got:\n%s", out)
		}
		if failed, err := os.ReadFile(filepath.Join(root, "failed-docker-commits")); err != nil || !strings.Contains(string(failed), v2) {
			t.Fatalf("failed-docker-commits missing %s: %q (%v)", v2, failed, err)
		}
		if cur, err := os.ReadFile(filepath.Join(root, "current-docker-commit")); err != nil || strings.TrimSpace(string(cur)) != v1 {
			t.Fatalf("current-docker-commit = %q (err=%v), want %q", strings.TrimSpace(string(cur)), err, v1)
		}
		if tag, err := os.ReadFile(tagFile); err != nil || string(tag) != v1 {
			t.Fatalf("restored active tag = %q (err=%v), want %q", string(tag), err, v1)
		}
	})

	t.Run("rollback tag fallback succeeds when current_sha image and commit are absent", func(t *testing.T) {
		t.Parallel()
		seedDir, root, _, v2, tagFile, env := setupDockerRollbackRig(t, true, true)
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
		code, out := runAutoupdate(t, script, env, "--seed-from", seedDir)
		if code != 1 {
			t.Fatalf("fallback rollback exit = %d, want 1\n%s", code, out)
		}
		if !strings.Contains(out, "rollback to rollback recovered health") {
			t.Fatalf("expected rollback tag recovery log, got:\n%s", out)
		}
		if failed, err := os.ReadFile(filepath.Join(root, "failed-docker-commits")); err != nil || !strings.Contains(string(failed), v2) {
			t.Fatalf("failed-docker-commits missing %s: %q (%v)", v2, failed, err)
		}
		if tag, err := os.ReadFile(tagFile); err != nil || string(tag) != "rollback" {
			t.Fatalf("restored active tag = %q (err=%v), want rollback", string(tag), err)
		}
	})

	t.Run("failed rollback fails loudly on stderr with exit 4", func(t *testing.T) {
		t.Parallel()
		seedDir, _, _, _, _, env := setupDockerRollbackRig(t, false, false)
		script := filepath.Join(seedDir, "factory", "scripts", "autoupdate-docker.sh")
		cmd := exec.Command("bash", script, "--seed-from", seedDir)
		cmd.Env = env
		var stdout, stderr strings.Builder
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 4 {
			t.Fatalf("failed docker rollback exit = (%v, stdout=%q, stderr=%q), want exit 4", err, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "ERROR:") || !strings.Contains(stderr.String(), "not serving") {
			t.Fatalf("failed rollback stderr missing loud error: %q", stderr.String())
		}
	})

	t.Run("upgrade from pre-PR3 scripts heals autoupdate.sh from verified commit instead of src tree", func(t *testing.T) {
		t.Parallel()
		seedDir, v1 := setupContainerSeedRepo(t)
		fakeHome := shortTempDir(t)
		root := filepath.Join(fakeHome, "t12")
		stagedScripts := filepath.Join(root, "scripts")
		if err := os.MkdirAll(stagedScripts, 0o755); err != nil {
			t.Fatal(err)
		}
		copyScript(t, "autoupdate-docker.sh", filepath.Join(stagedScripts, "autoupdate-docker.sh"))
		copyScript(t, "container-engine.sh", filepath.Join(stagedScripts, "container-engine.sh"))
		if err := os.WriteFile(filepath.Join(root, "current-docker-commit"), []byte(v1+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitExec(t, seedDir, "clone", "-q", seedDir, filepath.Join(root, "src"))
		writeExec(t, filepath.Join(root, "src", "factory", "scripts", "autoupdate.sh"), "#!/usr/bin/env bash\nexit 99\n")

		binDir := t.TempDir()
		writeExec(t, filepath.Join(binDir, "uname"), "#!/usr/bin/env bash\necho Linux\n")
		writeExec(t, filepath.Join(binDir, "docker"), "#!/usr/bin/env bash\nexit 0\n")
		env := []string{
			"PATH=" + binDir + ":/usr/bin:/bin",
			"HOME=" + fakeHome,
			"T12_ROOT=" + root,
			"T12_CONTAINER_ENGINE=docker",
			"T12_UPDATE_DOCS=0",
			"T12_UPDATE_SKIP_TESTS=1",
		}
		code, out := runAutoupdate(t, filepath.Join(stagedScripts, "autoupdate-docker.sh"), env, "--seed-from", seedDir, "--stage-only")
		if code != 0 {
			t.Fatalf("self-healing wrapper exited %d, want 0\n%s", code, out)
		}
		if _, err := os.Stat(filepath.Join(stagedScripts, "autoupdate.sh")); err != nil {
			t.Fatalf("staged autoupdate.sh missing after self-heal: %v", err)
		}
	})

	t.Run("standalone autoupdate-docker.sh without sibling autoupdate.sh exits 2", func(t *testing.T) {
		t.Parallel()
		isolated := t.TempDir()
		wrapper := filepath.Join(isolated, "autoupdate-docker.sh")
		data, err := os.ReadFile(filepath.Join(factoryScriptsDir(t), "autoupdate-docker.sh"))
		if err != nil {
			t.Fatal(err)
		}
		if err := exefile.Write(wrapper, data, 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", wrapper)
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 || !strings.Contains(string(out), "expected ") {
			t.Fatalf("standalone wrapper = (%v, %q), want exit 2 with expected path error", err, out)
		}
	})
}
