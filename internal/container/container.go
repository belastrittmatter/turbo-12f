package container

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

const DefaultImage = "turbo-12f"

type Kind int

const (
	Missing Kind = iota
	Dir
	File
	Special
)

type Host interface {
	ImagePresent(image string) bool
	MkdirAll(path string) error
	Kind(path string) Kind
	Physical(dir string) (string, bool)
	HomeRepo(dir string) (string, error)
	GitConfig(key string) string
	Cwd() string
}

type Deps struct {
	Host      Host
	Root      string
	Image     string
	UID       int
	GID       int
	Docker    func(args []string) (int, error)
	Broker    func() (dir string, stop func(), err error)
	BrokerDir string
}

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
	if home != "" {
		repo, err := h.HomeRepo(home)
		if err != nil {
			return nil, fmt.Errorf("cannot read the state home's config: %v", err)
		}
		if repo != "" {
			add(repo)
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
	if d.BrokerDir != "" {
		out = append(out, "-v", d.BrokerDir+":"+d.BrokerDir, "-e", db.EnvBroker+"="+db.BrokerSocket(d.BrokerDir))
		if schema := os.Getenv(db.EnvTestSchema); schema != "" {
			out = append(out, "-e", db.EnvTestSchema+"="+schema)
		}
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

func Main(args []string, stderr io.Writer, d Deps) int {
	if d.Broker != nil {
		dir, stop, err := d.Broker()
		if err != nil {
			fmt.Fprintf(stderr, "t12-container: %v\n", err)
			return 1
		}
		defer stop()
		d.BrokerDir = dir
	}
	argv, err := Argv(d, args)
	if err != nil {
		fmt.Fprintf(stderr, "t12-container: %v\n", err)
		return 1
	}
	code, err := d.Docker(argv)
	if err != nil {
		fmt.Fprintf(stderr, "t12-container: %v\n", err)
		return 1
	}
	return code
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

func (osHost) HomeRepo(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	client, err := schema.Open(context.Background())
	if err != nil {
		return "", err
	}
	home, err := record.Open(client, abs)
	if err != nil {
		return "", err
	}
	config, ok, err := home.Config()
	if err != nil || !ok {
		return "", err
	}
	repo, _ := config["repo"].(string)
	return repo, nil
}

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

func runDocker(args []string) (int, error) {
	path, err := exec.LookPath("docker")
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(path, args...)
	cmd.Env = sandbox.DockerClientEnv(os.Environ())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	go func() {
		for s := range sigs {
			_ = cmd.Process.Signal(s)
		}
	}()
	err = cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	return 0, err
}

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
		Docker: runDocker,
		Broker: func() (string, func(), error) {
			b, err := db.BrokerFromEnv()
			if err != nil {
				return "", nil, err
			}
			return b.Serve()
		},
	}, nil
}
