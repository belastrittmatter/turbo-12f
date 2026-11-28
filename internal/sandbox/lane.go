package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type LaneSpec struct {
	Label      string
	Image      string
	Worktree   string
	VerifyHome string
	TempDir    string
	Env        map[string]string
	ReadOnly   []string
}

const laneLabel = "t12.lane"

type Lane struct {
	Backend string
	Version string
	Name    string
	docker  string
	host    string
}

func StartLane(spec LaneSpec) (*Lane, error) {
	docker, host, err := dockerEndpoint()
	if err != nil {
		return nil, err
	}
	version, err := dockerOutput(docker, "--host", host, "version", "--format", "{{.Server.Version}}")
	if err != nil {
		return nil, fmt.Errorf("the lane cage cannot reach the docker daemon at %s: %v", host, err)
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	l := &Lane{Backend: "docker", Version: version, Name: "t12-lane-" + hex.EncodeToString(b[:]), docker: docker, host: host}
	run := DockerRunArgv(l.Name, spec.Image, spec.Worktree, spec.VerifyHome, spec.TempDir, "", spec.Env, []string{"sleep", "infinity"}, spec.ReadOnly)
	argv := append([]string{"--host", host, "run", "-d", "--label", laneLabel + "=" + spec.Label}, run[2:]...)
	if _, err := dockerOutput(docker, argv...); err != nil {
		return nil, fmt.Errorf("the lane cage did not start: %v", err)
	}
	return l, nil
}

func RemoveLanes(label string) error {
	docker, host, err := dockerEndpoint()
	if err != nil {
		return err
	}
	ids, err := dockerOutput(docker, "--host", host, "ps", "-aq", "--filter", "label="+laneLabel+"="+label)
	if err != nil || ids == "" {
		return err
	}
	_, err = dockerOutput(docker, append([]string{"--host", host, "rm", "-f"}, strings.Fields(ids)...)...)
	return err
}

func dockerEndpoint() (string, string, error) {
	docker, err := exec.LookPath("docker")
	if err != nil {
		return "", "", fmt.Errorf("the lane cage needs docker: %v", err)
	}
	if docker, err = filepath.Abs(docker); err != nil {
		return "", "", err
	}
	if host := ResolveOSDockerHost(); host != "" {
		return docker, host, nil
	}
	host, err := dockerOutput(docker, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if err != nil {
		return "", "", fmt.Errorf("the lane cage cannot find the docker daemon: %v", err)
	}
	return docker, host, nil
}

func (l *Lane) Exec() []string {
	return []string{l.docker, "--host", l.host, "exec", "-w", "{cwd}", l.Name, "sh", "-c"}
}

func (l *Lane) String() string { return l.Backend + " " + l.Version + " (" + l.Name + ")" }

func (l *Lane) Stop() error {
	_, err := dockerOutput(l.docker, "--host", l.host, "rm", "-f", l.Name)
	return err
}

func dockerOutput(docker string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, docker, args...)
	if len(args) > 0 && args[0] == "--host" {
		cmd.Env = withoutEnvKey(os.Environ(), "DOCKER_CONTEXT")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	text := strings.TrimSpace(string(out))
	if err != nil {
		errText := strings.TrimSpace(stderr.String())
		if errText == "" {
			errText = text
		}
		return "", fmt.Errorf("%v: %s", err, errText)
	}
	return text, nil
}

func withoutEnvKey(env []string, key string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if k == key {
			continue
		}
		out = append(out, kv)
	}
	return out
}
