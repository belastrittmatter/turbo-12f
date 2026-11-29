package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagefix"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

// A fake docker on PATH: `image inspect` answers by $FAKE_IMAGE, `run` records
// its arguments one per line in $FAKE_LOG and exits with $FAKE_CODE.
const cageFakeDocker = `#!/bin/sh
if [ "$1" = image ]; then
  echo "$@" >> "$FAKE_LOG.inspect"
  [ "$FAKE_IMAGE" = yes ]; exit
fi
printf '%s\n' "$@" > "$FAKE_LOG"
exit "${FAKE_CODE:-0}"
`

type cageContainer struct {
	t                        *testing.T
	h                        record.Home
	root, work, log, gitconf string
	env                      []string
}

// newCageContainer lays out ROOT/bin/t12-container the way it is installed,
// with the fake docker first on PATH.
func newCageContainer(t *testing.T) *cageContainer {
	t.Helper()
	bin, _ := cagefix.Build(t, "cmd/t12-container")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &cageContainer{t: t, h: recordtest.New(t), root: filepath.Join(base, "factory"), work: filepath.Join(base, "work"), log: filepath.Join(base, "docker.log"), gitconf: filepath.Join(base, "gitconfig")}
	for _, dir := range []string{filepath.Join(c.root, "bin"), filepath.Join(base, "fakebin"), c.work} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := exefile.Write(filepath.Join(c.root, "bin", "t12-container"), data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exefile.Write(filepath.Join(base, "fakebin", "docker"), []byte(cageFakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.gitconf, []byte("[user]\n\tname = Ada L\n\temail = ada@example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.env = []string{"PATH=" + filepath.Join(base, "fakebin") + ":" + os.Getenv("PATH"), "FAKE_LOG=" + c.log,
		"GIT_CONFIG_GLOBAL=" + c.gitconf, "GIT_CONFIG_NOSYSTEM=1", "HOME=" + base}
	// The launcher reads the home's repo from the database, so every call reaches the test's schema.
	c.env = append(c.env, recordtest.Env(c.h)...)
	return c
}

func (c *cageContainer) run(extraEnv []string, args ...string) (code int, stdout, stderr string) {
	c.t.Helper()
	cmd := exec.Command(filepath.Join(c.root, "bin", "t12-container"), args...)
	cmd.Dir = c.work
	cmd.Env = append(slices.Clone(c.env), extraEnv...)
	return finish(c.t, cmd)
}

func (c *cageContainer) dockerArgs() []string {
	c.t.Helper()
	data, err := os.ReadFile(c.log)
	if err != nil {
		c.t.Fatalf("docker run was never called: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestCageContainerRunsT12UnderDockerWithTheHomeAndRepoMounted(t *testing.T) {
	t.Parallel()
	c := newCageContainer(t)
	repo := filepath.Join(filepath.Dir(c.root), "project")
	cagefix.InitRepo(t, repo)
	home := filepath.Join(c.h.Dir, "state")
	code, stdout, stderr := c.run([]string{"FAKE_IMAGE=yes", "FAKE_CODE=0"}, "init", "--repo", repo, "--home", home)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, stdout, stderr)
	}
	if _, err := os.Stat(home); err != nil {
		t.Error("--home was not created for the container to mount")
	}
	args := c.dockerArgs()
	for _, want := range []string{
		"--rm\n--network\nnone\n--read-only\n--tmpfs\n/tmp\n--cap-drop\nALL\n--security-opt\nno-new-privileges\n--user\n" + strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()) + "\n-e\nHOME=/tmp\n-v\n" + c.root + ":" + c.root + ":ro\n-w\n" + c.work,
		"-v\n" + repo + ":" + repo,
		"-v\n" + home + ":" + home,
		"-v\n" + c.work + ":" + c.work,
		"-e\nGIT_AUTHOR_NAME=Ada L\n-e\nGIT_COMMITTER_NAME=Ada L\n-e\nGIT_AUTHOR_EMAIL=ada@example.com\n-e\nGIT_COMMITTER_EMAIL=ada@example.com",
		"turbo-12f\n" + c.root + "/bin/t12\ninit\n--repo\n" + repo + "\n--home\n" + home,
	} {
		if !strings.Contains(strings.Join(args, "\n"), want) {
			t.Errorf("docker args lack %q:\n%s", want, strings.Join(args, "\n"))
		}
	}
	// With a config in place, a later call mounts the repo it names too.
	if err := c.h.SaveConfig(map[string]any{"repo": repo}); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := c.run([]string{"FAKE_IMAGE=yes", "T12_IMAGE=other-image"}, "status", "--home", home); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	joined := strings.Join(c.dockerArgs(), "\n")
	if !strings.Contains(joined, "-v\n"+repo+":"+repo) || !strings.Contains(joined, "other-image\n"+c.root+"/bin/t12\nstatus") {
		t.Errorf("docker args:\n%s", joined)
	}
}

func TestCageContainerRefusesAnImageThatIsNotPresentLocallyAndNeverRuns(t *testing.T) {
	t.Parallel()
	c := newCageContainer(t)
	code, _, stderr := c.run([]string{"FAKE_IMAGE=no"}, "status")
	want := "t12-container: image turbo-12f is not present locally; build it with: docker build -t turbo-12f " + c.root + "/container (or set T12_IMAGE; no implicit pulls)\n"
	if code != 1 || stderr != want {
		t.Errorf("exit %d, stderr %q, want %q", code, stderr, want)
	}
	if _, err := os.Stat(c.log); err == nil {
		t.Error("docker run was called without the image")
	}
}

func TestCageContainerExitsWithDockersExitCode(t *testing.T) {
	t.Parallel()
	c := newCageContainer(t)
	if code, _, _ := c.run([]string{"FAKE_IMAGE=yes", "FAKE_CODE=7"}, "status"); code != 7 {
		t.Errorf("exit %d, want docker's 7", code)
	}
}
