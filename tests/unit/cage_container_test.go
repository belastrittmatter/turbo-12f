package unit

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/container"
)

// cageHost is a machine with a fixed set of folders and files; nothing is real.
type cageHost struct {
	image    bool
	kinds    map[string]container.Kind
	links    map[string]string // folder -> its physical path
	files    map[string]string
	git      map[string]string
	cwd      string
	mkdirs   []string
	mkdirErr error
}

func (h *cageHost) ImagePresent(string) bool { return h.image }

func (h *cageHost) MkdirAll(p string) error {
	h.mkdirs = append(h.mkdirs, p)
	if h.mkdirErr == nil {
		h.kinds[p] = container.Dir
	}
	return h.mkdirErr
}

func (h *cageHost) Kind(p string) container.Kind { return h.kinds[p] }

func (h *cageHost) Physical(dir string) (string, bool) {
	if h.kinds[dir] != container.Dir {
		return "", false
	}
	if real, ok := h.links[dir]; ok {
		return real, true
	}
	return dir, true
}

func (h *cageHost) ReadFile(p string) ([]byte, error) {
	if text, ok := h.files[p]; ok {
		return []byte(text), nil
	}
	return nil, errors.New("no such file")
}

func (h *cageHost) GitConfig(key string) string { return h.git[key] }
func (h *cageHost) Cwd() string                 { return h.cwd }

func newCageHost() *cageHost {
	return &cageHost{image: true, cwd: "/work", git: map[string]string{},
		kinds: map[string]container.Kind{"/work": container.Dir, "/opt/t12": container.Dir},
		links: map[string]string{}, files: map[string]string{}}
}

func (h *cageHost) deps() container.Deps {
	return container.Deps{Host: h, Root: "/opt/t12", Image: "turbo-12f", UID: 1000, GID: 100}
}

func cageMounts(argv []string) []string {
	var out []string
	for i, a := range argv {
		if a == "-v" {
			out = append(out, argv[i+1])
		}
	}
	return out
}

func cageEnvFlags(argv []string) []string {
	var out []string
	for i, a := range argv {
		if a == "-e" {
			out = append(out, argv[i+1])
		}
	}
	return out
}

func TestCageContainerArgvHasEveryRestriction(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	argv, err := container.Argv(h.deps(), []string{"status", "--task-id", "demo-1"})
	if err != nil {
		t.Fatal(err)
	}
	head := []string{"run", "--rm", "--network", "none", "--read-only", "--tmpfs", "/tmp",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", "1000:100", "-e", "HOME=/tmp",
		"-v", "/opt/t12:/opt/t12:ro", "-w", "/work"}
	if !slices.Equal(argv[:len(head)], head) {
		t.Errorf("argv starts %v, want %v", argv[:len(head)], head)
	}
	tail := []string{"turbo-12f", "/opt/t12/bin/t12", "status", "--task-id", "demo-1"}
	if !slices.Equal(argv[len(argv)-len(tail):], tail) {
		t.Errorf("argv ends %v, want %v", argv[len(argv)-len(tail):], tail)
	}
}

func TestCageContainerRefusesAnImageThatIsNotPresentLocally(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	h.image = false
	var stderr bytes.Buffer
	pulled := false
	d := h.deps()
	d.Docker = func([]string) error { pulled = true; return nil }
	code := container.Main([]string{"status"}, &stderr, d)
	want := "t12-container: image turbo-12f is not present locally; build it with: docker build -t turbo-12f /opt/t12/container (or set T12_IMAGE; no implicit pulls)\n"
	if code != 1 || stderr.String() != want || pulled {
		t.Errorf("exit %d, stderr %q, docker run %t", code, stderr.String(), pulled)
	}
}

func TestCageContainerHandsOverToDockerWithTheArgv(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	var got []string
	d := h.deps()
	d.Docker = func(argv []string) error { got = argv; return errors.New("docker: not found") }
	var stderr bytes.Buffer
	code := container.Main([]string{"status"}, &stderr, d)
	if code != 1 || !strings.Contains(stderr.String(), "t12-container: docker: not found") || got == nil || got[0] != "run" {
		t.Errorf("exit %d, stderr %q, argv %v", code, stderr.String(), got)
	}
}

func TestCageContainerMountsTheFoldersTheArgumentsNameAtTheirHostPaths(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	h.kinds["/data/repo"] = container.Dir
	h.kinds["/data/task.json"] = container.File
	h.kinds["/data/sock"] = container.Special
	h.kinds["/srv/other"] = container.Dir
	h.kinds["/data"] = container.Dir
	h.kinds["/srv"] = container.Dir
	h.kinds["/link"] = container.Dir
	h.links["/link"] = "/real/place"
	h.kinds["/real/place"] = container.Dir
	argv, err := container.Argv(h.deps(), []string{"init", "--repo", "/data/repo", "--task=/data/task.json", "/data/sock", "/srv/other", "/data/repo", "/link", "/nope", "plain-word"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/opt/t12:/opt/t12:ro", "/data/repo:/data/repo", "/data:/data", "/srv/other:/srv/other", "/real/place:/real/place", "/work:/work"}
	if got := cageMounts(argv); !slices.Equal(got, want) {
		t.Errorf("mounts %v, want %v", got, want)
	}
}

func TestCageContainerMountsTheWorkingDirectoryOnceAndAsItsPhysicalPath(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	h.cwd = "/via/link"
	h.kinds["/via/link"] = container.Dir
	h.links["/via/link"] = "/real/work"
	argv, err := container.Argv(h.deps(), []string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	if got := cageMounts(argv); !slices.Equal(got, []string{"/opt/t12:/opt/t12:ro", "/real/work:/real/work"}) {
		t.Errorf("mounts %v", got)
	}
	if i := slices.Index(argv, "-w"); argv[i+1] != "/real/work" {
		t.Errorf("working dir %q", argv[i+1])
	}
}

func TestCageContainerCreatesTheHomeAndMountsTheRepoItsConfigNames(t *testing.T) {
	t.Parallel()
	for _, form := range [][]string{{"--home", "/state"}, {"--home=/state"}} {
		h := newCageHost()
		h.kinds["/state/config.json"] = container.File
		h.files["/state/config.json"] = `{"version": 4, "repo": "/project/repo", "trunk": "main"}`
		h.kinds["/project/repo"] = container.Dir
		// the home does not exist yet; the container needs it mounted
		argv, err := container.Argv(h.deps(), append([]string{"status"}, form...))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(h.mkdirs, []string{"/state"}) {
			t.Errorf("%v: created %v", form, h.mkdirs)
		}
		want := []string{"/opt/t12:/opt/t12:ro", "/state:/state", "/work:/work", "/project/repo:/project/repo"}
		if got := cageMounts(argv); !slices.Equal(got, want) {
			t.Errorf("%v: mounts %v, want %v", form, got, want)
		}
	}
}

func TestCageContainerFailsWhenTheHomeCannotBeCreated(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	h.mkdirErr = errors.New("read-only file system")
	if _, err := container.Argv(h.deps(), []string{"init", "--home", "/state"}); err == nil || !strings.Contains(err.Error(), "read-only file system") {
		t.Errorf("err %v", err)
	}
}

func TestCageContainerPassesTheGitIdentityToAuthorAndCommitter(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	h.git["user.name"], h.git["user.email"] = "Ada L", "ada@example.com"
	argv, err := container.Argv(h.deps(), []string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"GIT_AUTHOR_NAME=Ada L", "GIT_COMMITTER_NAME=Ada L", "GIT_AUTHOR_EMAIL=ada@example.com", "GIT_COMMITTER_EMAIL=ada@example.com"} {
		if !slices.Contains(cageEnvFlags(argv), want) {
			t.Errorf("missing -e %s in %v", want, cageEnvFlags(argv))
		}
	}
	h.git = map[string]string{}
	argv, _ = container.Argv(h.deps(), []string{"status"})
	if got := cageEnvFlags(argv); !slices.Equal(got, []string{"HOME=/tmp"}) {
		t.Errorf("no git identity, yet env %v", got)
	}
}
