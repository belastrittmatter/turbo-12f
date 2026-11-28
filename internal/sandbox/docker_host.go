package sandbox

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

var dockerHostCache struct {
	mu       sync.Mutex
	key      string
	host     string
	resolved bool
}

func validColimaProfile(profile string) bool {
	if profile == "" || profile == "." || profile == ".." || strings.HasPrefix(profile, "-") {
		return false
	}
	return !strings.ContainsAny(profile, "/\\ \t\r\n")
}

func colimaDirs(getenv func(string) string) []string {
	var dirs []string
	addDir := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		d = filepath.Clean(d)
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	addDir(getenv("COLIMA_HOME"))
	home := strings.TrimSpace(getenv("HOME"))
	if home != "" {
		addDir(filepath.Join(home, ".colima"))
	}
	if xdg := strings.TrimSpace(getenv("XDG_CONFIG_HOME")); xdg != "" {
		addDir(filepath.Join(xdg, "colima"))
	} else if home != "" {
		addDir(filepath.Join(home, ".config", "colima"))
	}
	return dirs
}

func ColimaSocketCandidates(getenv func(string) string, stat func(string) (os.FileInfo, error)) []string {
	dirs := colimaDirs(getenv)
	if len(dirs) == 0 {
		return nil
	}
	profile := strings.TrimSpace(getenv("T12_COLIMA_PROFILE"))
	if profile != "" && !validColimaProfile(profile) {
		return nil
	}
	if profile == "" {
		profile = "t12"
	}

	var candidates []string
	for _, dir := range dirs {
		sock := filepath.Clean(filepath.Join(dir, profile, "docker.sock"))
		if slices.Contains(candidates, sock) {
			continue
		}
		info, err := stat(sock)
		if err == nil && info.Mode()&os.ModeSocket != 0 {
			candidates = append(candidates, sock)
		}
	}
	return candidates
}

func ResolveDockerHost(getenv func(string) string, stat func(string) (os.FileInfo, error), probe func(host string) bool) string {
	if host := strings.TrimSpace(getenv("DOCKER_HOST")); host != "" {
		return host
	}
	engine := strings.ToLower(strings.TrimSpace(getenv("T12_CONTAINER_ENGINE")))
	switch engine {
	case "docker":
		return ""
	case "colima":
		for _, sock := range ColimaSocketCandidates(getenv, stat) {
			host := "unix://" + sock
			if probe == nil || probe(host) {
				return host
			}
		}
		return ""
	case "", "auto":
		cands := ColimaSocketCandidates(getenv, stat)
		if len(cands) == 0 {
			return ""
		}
		if probe == nil || probe("") {
			return ""
		}
		for _, sock := range cands {
			host := "unix://" + sock
			if probe(host) {
				return host
			}
		}
		return ""
	default:
		return ""
	}
}

func WithDockerHost(env []string, host string) []string {
	if host == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		if key == "DOCKER_HOST" || key == "DOCKER_CONTEXT" {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "DOCKER_HOST="+host)
}

func unixSocketAlive(path string) bool {
	conn, err := net.DialTimeout("unix", path, 500*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func osDockerHostKey() string {
	return strings.Join([]string{
		os.Getenv("DOCKER_HOST"),
		os.Getenv("T12_CONTAINER_ENGINE"),
		os.Getenv("T12_COLIMA_PROFILE"),
		os.Getenv("COLIMA_HOME"),
		os.Getenv("HOME"),
		os.Getenv("XDG_CONFIG_HOME"),
		os.Getenv("DOCKER_CONTEXT"),
		os.Getenv("PATH"),
	}, "\x01")
}

func osDockerProbe(host string) bool {
	if host == "" {
		return dockerOKEnv(5*time.Second, os.Environ(), "info")
	}
	if sock, ok := strings.CutPrefix(host, "unix://"); ok && !unixSocketAlive(sock) {
		return false
	}
	return dockerOKEnv(5*time.Second, WithDockerHost(os.Environ(), host), "info")
}

func ResolveOSDockerHost() string {
	key := osDockerHostKey()
	dockerHostCache.mu.Lock()
	defer dockerHostCache.mu.Unlock()
	if dockerHostCache.resolved && dockerHostCache.key == key {
		return dockerHostCache.host
	}
	host := ResolveDockerHost(os.Getenv, os.Stat, osDockerProbe)
	dockerHostCache.key = key
	dockerHostCache.host = host
	dockerHostCache.resolved = true
	return host
}

func envLookup(env []string, name string) (string, bool) {
	var val string
	found := false
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok && k == name {
			val = v
			found = true
		}
	}
	return val, found
}

func DockerClientEnv(base []string) []string {
	if host, ok := envLookup(base, "DOCKER_HOST"); ok && strings.TrimSpace(host) != "" {
		return WithDockerHost(base, strings.TrimSpace(host))
	}
	return WithDockerHost(base, ResolveOSDockerHost())
}

func dockerOKEnv(timeout time.Duration, env []string, args ...string) bool {
	if _, err := exec.LookPath("docker"); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = env
	cmd.WaitDelay = time.Second
	return cmd.Run() == nil
}
