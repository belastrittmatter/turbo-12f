package sandbox

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDockerOKEnvAndDockerCPUsNoTimeoutRace(t *testing.T) {
	binDir := t.TempDir()
	dockerStub := filepath.Join(binDir, "docker")
	body := `#!/usr/bin/env bash
if [ "${1:-}" = "info" ] && [ "${2:-}" = "--format" ]; then
  echo "4"
  exit 0
fi
sleep 0.02
exit 0
`
	if err := os.WriteFile(dockerStub, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("T12_CONTAINER_ENGINE", "docker")

	for i := range 25 {
		if dockerOKEnv(100*time.Microsecond, os.Environ(), "info") {
			t.Fatalf("iteration %d: sleeping docker unexpectedly succeeded within 100us", i)
		}
	}

	if cpus := DockerCPUs(); cpus != 4 {
		t.Fatalf("DockerCPUs() = %d, want 4", cpus)
	}
}

func TestResolveOSDockerHostPinsAutoDecisionConcurrently(t *testing.T) {
	home, err := os.MkdirTemp("", "t12c-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })

	t12Sock := filepath.Join(home, ".colima", "t12", "docker.sock")
	if err := os.MkdirAll(filepath.Dir(t12Sock), 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", t12Sock)
	if err != nil {
		t.Fatalf("listen unix %s: %v", t12Sock, err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	tmp := t.TempDir()
	countFile := filepath.Join(tmp, "info.count")
	failDefault := filepath.Join(tmp, "fail-default")
	binDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dockerStub := filepath.Join(binDir, "docker")
	body := `#!/usr/bin/env bash
if [ "${1:-}" = "info" ]; then
  echo x >> "` + countFile + `"
  if [ -z "${DOCKER_HOST:-}" ]; then
    [ -f "` + failDefault + `" ] && exit 1
    sleep 0.05
    exit 0
  fi
  [ "${DOCKER_HOST:-}" = "unix://` + t12Sock + `" ] && exit 0
fi
exit 1
`
	if err := os.WriteFile(dockerStub, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", home)
	t.Setenv("COLIMA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("T12_CONTAINER_ENGINE", "")
	t.Setenv("T12_COLIMA_PROFILE", "")

	const workers = 8
	results := make([]string, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx] = ResolveOSDockerHost()
		}(i)
	}
	close(start)
	wg.Wait()

	for i, got := range results {
		if got != "" {
			t.Fatalf("worker %d ResolveOSDockerHost() = %q, want empty", i, got)
		}
	}
	countBytes, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if lines := len(strings.Split(strings.TrimSpace(string(countBytes)), "\n")); lines != 1 {
		t.Fatalf("concurrent docker info probe count = %d, want 1", lines)
	}

	if err := os.WriteFile(failDefault, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ResolveOSDockerHost(); got != "" {
		t.Fatalf("after default failure, ResolveOSDockerHost() = %q, want pinned empty", got)
	}
	countBytes, err = os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if lines := len(strings.Split(strings.TrimSpace(string(countBytes)), "\n")); lines != 1 {
		t.Fatalf("after pinned default, docker info probe count = %d, want 1", lines)
	}
}
