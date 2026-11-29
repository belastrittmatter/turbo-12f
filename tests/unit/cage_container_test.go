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
	repos    map[string]string // state home -> the repository its config binds it to
	homeErr  error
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

func (h *cageHost) HomeRepo(dir string) (string, error) { return h.repos[dir], h.homeErr }

func (h *cageHost) GitConfig(key string) string { return h.git[key] }
func (h *cageHost) Cwd() string                 { return h.cwd }

func newCageHost() *cageHost {
	return &cageHost{image: true, cwd: "/work", git: map[string]string{},
		kinds: map[string]container.Kind{"/work": container.Dir, "/opt/t12": container.Dir},
		links: map[string]string{}, repos: map[string]string{}}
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
	d.Docker = func([]string) (int, error) { pulled = true; return 0, nil }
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
	d.Docker = func(argv []string) (int, error) { got = argv; return 0, errors.New("docker: not found") }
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
		h.repos["/state"] = "/project/repo"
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

func TestCageContainerRefusesWhenTheHomesConfigCannotBeRead(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	h.homeErr = errors.New("database unreachable")
	if _, err := container.Argv(h.deps(), []string{"status", "--home", "/state"}); err == nil || !strings.Contains(err.Error(), "database unreachable") {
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

func TestCageContainerRunsTheDatabaseBrokerForTheContainerAndReturnsDockersExit(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	var got []string
	stopped := false
	d := h.deps()
	d.Broker = func() (string, func(), error) { return "/run/t12-broker-x", func() { stopped = true }, nil }
	d.Docker = func(argv []string) (int, error) {
		if stopped {
			t.Error("the broker was stopped before docker ended")
		}
		got = argv
		return 7, nil
	}
	var stderr bytes.Buffer
	if code := container.Main([]string{"status"}, &stderr, d); code != 7 || stderr.Len() != 0 {
		t.Fatalf("exit %d, stderr %q, want docker's exit 7", code, stderr.String())
	}
	if !stopped {
		t.Error("the broker is still running after docker ended")
	}
	mounts, env := cageMounts(got), cageEnvFlags(got)
	if !slices.Contains(mounts, "/run/t12-broker-x:/run/t12-broker-x") || !slices.Contains(env, "T12_DB_BROKER=/run/t12-broker-x/db.sock") {
		t.Errorf("mounts %v, env %v: want the broker folder mounted and T12_DB_BROKER pointing into it", mounts, env)
	}
	for _, e := range env {
		if strings.HasPrefix(e, "DATABASE_URL") {
			t.Errorf("the container got %q: the connection string must stay on the host", e)
		}
	}
	if !slices.Contains(got, "none") {
		t.Errorf("argv %v lost --network none", got)
	}
}

func TestCageContainerStopsWhenTheBrokerCannotStart(t *testing.T) {
	t.Parallel()
	h := newCageHost()
	d := h.deps()
	ran := false
	d.Broker = func() (string, func(), error) { return "", nil, errors.New("DATABASE_URL is not set") }
	d.Docker = func([]string) (int, error) { ran = true; return 0, nil }
	var stderr bytes.Buffer
	if code := container.Main([]string{"status"}, &stderr, d); code != 1 || ran || !strings.Contains(stderr.String(), "t12-container: DATABASE_URL is not set") {
		t.Errorf("exit %d, stderr %q, docker ran %t", code, stderr.String(), ran)
	}
}
