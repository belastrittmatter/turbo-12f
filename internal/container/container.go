// Package container runs t12 inside a Docker container. Paths are mounted at
// their host locations, because run records and git worktree links store
// absolute paths; a state home stays usable from the host and from the
// container.
package container

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// DefaultImage is the image used when T12_IMAGE is not set.
const DefaultImage = "turbo-12f"

// Kind is what a path is.
type Kind int

const (
	Missing Kind = iota
	Dir
	File    // a regular file
	Special // anything else that exists
)

// Host is what the argv builder asks the machine.
type Host interface {
	ImagePresent(image string) bool
	MkdirAll(path string) error
	// Kind follows symlinks.
	Kind(path string) Kind
	// Physical is the path with symlinks resolved; false when it cannot be entered.
	Physical(dir string) (string, bool)
	ReadFile(path string) ([]byte, error)
	// GitConfig is `git config key`, empty when unset.
	GitConfig(key string) string
	Cwd() string
}

// Deps is everything Main touches.
type Deps struct {
	Host   Host
	Root   string // the factory root: bin/t12 lives under it
	Image  string
	UID    int
	GID    int
	Docker func(args []string) error // replaces this process with docker; returns only on failure
}

// Argv is the docker command line (without the leading `docker`) that runs
// `ROOT/bin/t12 args...` in the image. It creates the --home directory.
func Argv(d Deps, args []string) ([]string, error) {
	h := d.Host
	if !h.ImagePresent(d.Image) {
		return nil, fmt.Errorf("image %s is not present locally; build it with: docker build -t turbo-12f %s (or set T12_IMAGE; no implicit pulls)",
			d.Image, filepath.Join(d.Root, "container"))
	}
	mounts := []string{d.Root}
	add := func(path string) {
		if real, ok := h.Physical(path); ok && !slices.Contains(mounts, real) {
			mounts = append(mounts, real)
		}
	}
	home, prev := "", ""
	for _, arg := range args {
		value := arg
		if strings.HasPrefix(arg, "--") && strings.Contains(arg, "=") {
			name, v, _ := strings.Cut(arg, "=")
			value, prev = v, name
		}
		if prev == "--home" {
			if err := h.MkdirAll(value); err != nil {
				return nil, fmt.Errorf("cannot create %s: %v", value, err)
			}
			home = value
		}
		switch h.Kind(value) {
		case Dir:
			add(value)
		case File, Special:
			add(filepath.Dir(value))
		}
		prev = arg
	}
	cwd := h.Cwd()
	add(cwd)
	if home != "" && h.Kind(filepath.Join(home, "config.json")) == File {
		if data, err := h.ReadFile(filepath.Join(home, "config.json")); err == nil {
			var config struct {
				Repo string `json:"repo"`
			}
			if json.Unmarshal(data, &config) == nil && config.Repo != "" {
				add(config.Repo)
			}
		}
	}
	physicalCwd, ok := h.Physical(cwd)
	if !ok {
		physicalCwd = cwd
	}
	out := []string{
		"run", "--rm",
		"--network", "none",
		"--read-only", "--tmpfs", "/tmp",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--user", strconv.Itoa(d.UID) + ":" + strconv.Itoa(d.GID),
		"-e", "HOME=/tmp",
		"-v", d.Root + ":" + d.Root + ":ro",
		"-w", physicalCwd,
	}
	for _, m := range mounts[1:] {
		out = append(out, "-v", m+":"+m)
	}
	for _, key := range []string{"name", "email"} {
		if value := h.GitConfig("user." + key); value != "" {
			upper := strings.ToUpper(key)
			out = append(out, "-e", "GIT_AUTHOR_"+upper+"="+value, "-e", "GIT_COMMITTER_"+upper+"="+value)
		}
	}
	out = append(out, d.Image, filepath.Join(d.Root, "bin", "t12"))
	return append(out, args...), nil
}

// Main is t12-container: it hands over to docker and returns only when that
// fails or the image is missing.
func Main(args []string, stderr io.Writer, d Deps) int {
	argv, err := Argv(d, args)
	if err == nil {
		err = d.Docker(argv)
	}
	fmt.Fprintf(stderr, "t12-container: %v\n", err)
	return 1
}

type osHost struct{}

func (osHost) ImagePresent(image string) bool {
	cmd := exec.Command("docker", "image", "inspect", image)
	cmd.Env = sandbox.DockerClientEnv(os.Environ())
	return cmd.Run() == nil
}

func (osHost) MkdirAll(path string) error { return os.MkdirAll(path, 0o777) }

func (osHost) Kind(path string) Kind {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return Missing
	case info.IsDir():
		return Dir
	case info.Mode().IsRegular():
		return File
	}
	return Special
}

func (osHost) Physical(dir string) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return "", false
	}
	return real, true
}

func (osHost) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

func (osHost) GitConfig(key string) string {
	out, err := exec.Command("git", "config", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (osHost) Cwd() string {
	cwd, _ := os.Getwd()
	return cwd
}

// Real is the machine this process runs on. The factory root is the folder
// above the directory this binary lives in.
func Real() (Deps, error) {
	exe, err := os.Executable()
	if err != nil {
		return Deps{}, err
	}
	image := os.Getenv("T12_IMAGE")
	if image == "" {
		image = DefaultImage
	}
	return Deps{
		Host: osHost{}, Root: filepath.Dir(filepath.Dir(exe)), Image: image,
		UID: os.Getuid(), GID: os.Getgid(),
		Docker: func(args []string) error {
			path, err := exec.LookPath("docker")
			if err != nil {
				return err
			}
			return syscall.Exec(path, append([]string{"docker"}, args...), sandbox.DockerClientEnv(os.Environ()))
		},
	}, nil
}
