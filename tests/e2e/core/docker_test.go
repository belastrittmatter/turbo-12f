package core

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/probe"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

const canary = "canary-secret-value"

// fakeDockerRepo is a shell toy whose task asks for the docker sandbox, with the fake docker
// client first on PATH and a host credential in the environment that must never reach a container.
func fakeDockerRepo(t *testing.T, task map[string]any) (r *toyrepo.Repo, dockerLog string) {
	t.Helper()
	dockerLog = filepath.Join(t.TempDir(), "docker.log")
	r = newRepo(t, shGreet, task, "PATH="+fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITHUB_TOKEN="+canary, "FAKE_DOCKER_LOG="+dockerLog)
	return r, dockerLog
}

// dockerCalls are the argv of every call the fake docker logged.
func dockerCalls(t *testing.T, path string) [][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fake docker logged nothing: %v", err)
	}
	var calls [][]string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var argv []string
		if err := json.Unmarshal([]byte(line), &argv); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, argv)
	}
	return calls
}

func contains(argv []string, want string) bool {
	return slices.Contains(argv, want)
}

// Python DockerCase.test_docker_end_to_end: a run under the docker adapter reaches local-verified;
// every container has no network, mounts only the worktree or the candidate's checkout read-write,
// carries the image, and sees no host credential; the candidate's checkout is gone afterwards.
func TestDockerEndToEnd(t *testing.T) {
	t.Parallel()
	if !sandbox.LandlockAvailable() {
		t.Skip("the fake docker stands in for confinement with Landlock")
	}
	cagehost.SkipUnlessUnixSocketsDenied(t)
	const image = "python:3.12-slim"
	r, dockerLog := fakeDockerRepo(t, map[string]any{"sandbox_adapter": "docker", "sandbox_image": image})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	probed := r.Must(append([]string{"probe"}, r.Flags()...)...)
	if !strings.Contains(probed.Stdout, "sandbox adapter: docker") {
		t.Errorf("probe said %q", probed.Stdout)
	}
	if err := toVerified(r, shGreet); err != nil {
		t.Fatal(err)
	}

	run := r.Run()
	if run["sandbox_adapter"] != "docker" || run["sandbox_image"] != image {
		t.Errorf("the run's sandbox is %v / %v", run["sandbox_adapter"], run["sandbox_image"])
	}
	if !probe.PassedRecorded(run["probes"]) {
		t.Errorf("probes: %v", run["probes"])
	}
	var probes struct{ Adapter string }
	if err := json.Unmarshal([]byte(r.Evidence("probes.json")), &probes); err != nil || probes.Adapter != "docker" {
		t.Errorf("probes.json adapter %q, %v", probes.Adapter, err)
	}
	status := r.Status()
	if status["phase"] != "local-verified" || status["sandbox_adapter"] != "docker" || status["sandbox_image"] != image {
		t.Errorf("status: phase %v, adapter %v, image %v", status["phase"], status["sandbox_adapter"], status["sandbox_image"])
	}
	if manifest := r.Evidence("manifest.txt"); !strings.Contains(manifest, "docker (image "+image+")") {
		t.Errorf("the manifest does not name the docker image:\n%s", manifest)
	}

	checkout := model.VerifyCheckoutDir(r.Home, r.ID)
	var runs [][]string
	var flat []string
	for _, call := range dockerCalls(t, dockerLog) {
		flat = append(flat, strings.Join(call, " "))
		if call[0] == "run" {
			runs = append(runs, call)
		}
	}
	if len(runs) == 0 {
		t.Fatal("no docker run invocations recorded")
	}
	inCheckout := false
	for _, call := range runs {
		network := -1
		for i, a := range call {
			if a == "--network" {
				network = i
			}
		}
		if network < 0 || call[network+1] != "none" {
			t.Errorf("a container with a network: %v", call)
		}
		worktree, candidate := r.Worktree+":"+r.Worktree+":rw", checkout+":"+checkout+":rw"
		if !contains(call, worktree) && !contains(call, candidate) {
			t.Errorf("unexpected mounts: %v", call)
		}
		inCheckout = inCheckout || contains(call, candidate)
		if !contains(call, image) {
			t.Errorf("a container without the image: %v", call)
		}
	}
	if !inCheckout {
		t.Error("the tdd and QC runs did not run in the candidate checkout")
	}
	if _, err := os.Stat(checkout); err == nil {
		t.Error("the candidate checkout was not removed")
	}
	if strings.Contains(strings.Join(flat, "\n"), canary) {
		t.Error("a host credential reached a docker argument")
	}
	r.Must(append([]string{"verify"}, r.Flags()...)...)
}

// Python DockerCase.test_docker_image_defaults: a task that asks for docker and names no image
// gets the default image, and the run record says so.
func TestDockerImageDefaults(t *testing.T) {
	t.Parallel()
	r, _ := fakeDockerRepo(t, map[string]any{"sandbox_adapter": "docker"})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	run := r.Run()
	if run["sandbox_adapter"] != "docker" || run["sandbox_image"] != sandbox.DefaultDockerImage {
		t.Errorf("sandbox %v / %v, want docker / %s", run["sandbox_adapter"], run["sandbox_image"], sandbox.DefaultDockerImage)
	}
	if sandbox.DefaultDockerImage != "golang:1.27" {
		t.Errorf("the default image is %s; container/Dockerfile builds on golang:1.27", sandbox.DefaultDockerImage)
	}
}

// realDockerImage is the image the real-docker test runs the toy in; it needs `sh` and a glibc
// that runs the static t12 the test builds. T12_REAL_DOCKER_IMAGE names another.
func realDockerImage() string {
	if image := os.Getenv("T12_REAL_DOCKER_IMAGE"); image != "" {
		return image
	}
	return "debian:stable-slim"
}

// Python RealDockerCase.test_real_docker_end_to_end: with a Docker daemon and the image present, a
// run under the docker adapter reaches local-verified, its probes pass, and every file the
// container made in the worktree belongs to the host user.
func TestRealDockerEndToEnd(t *testing.T) {
	t.Parallel()
	image := realDockerImage()
	if !sandbox.OSHost.DockerAvailable() || !sandbox.OSHost.DockerImagePresent(image) {
		t.Skipf("needs a Docker daemon and the %s image", image)
	}
	static := filepath.Join(t.TempDir(), "t12")
	build := exec.Command("go", "build", "-o", static, "github.com/huyle-gradion/turbo-12f/cmd/t12")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building a static t12: %v\n%s", err, out)
	}
	r := newRepoWith(t, static, shGreet, map[string]any{"sandbox_adapter": "docker", "sandbox_image": image})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	r.Must(append([]string{"probe"}, r.Flags()...)...)
	if err := toVerified(r, shGreet); err != nil {
		t.Fatal(err)
	}
	run := r.Run()
	if run["sandbox_adapter"] != "docker" || !probe.PassedRecorded(run["probes"]) {
		t.Errorf("sandbox %v, probes %v", run["sandbox_adapter"], run["probes"])
	}
	if phase := r.Status()["phase"]; phase != "local-verified" {
		t.Errorf("phase %v", phase)
	}
	err := filepath.Walk(r.Worktree, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != os.Getuid() {
			t.Errorf("%s is not owned by the host user", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The fake's two switches, through the real `prepare`: a daemon that does not answer and an image
// that is not present each refuse the docker adapter at admission (Python
// test_docker_daemon_down_refuses_prepare and test_docker_missing_image_refuses_prepare).
func TestPrepareRefusesDockerWhenTheDaemonIsDownOrTheImageIsMissing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		env  string
		task map[string]any
		want string
	}{
		"daemon down":   {"FAKE_DOCKER_INFO_OK=0", map[string]any{"sandbox_adapter": "docker"}, "Docker is unavailable"},
		"missing image": {"FAKE_DOCKER_IMAGE_MISSING=missing:latest", map[string]any{"sandbox_adapter": "docker", "sandbox_image": "missing:latest"}, "not present locally"},
	} {
		r := newRepo(t, shGreet, c.task, "PATH="+fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"), c.env)
		res := r.Prepare()
		if res.Code != 1 || !strings.Contains(res.Stderr, c.want) {
			t.Errorf("%s: exit %d, %q; want a refusal saying %q", name, res.Code, res.Stderr, c.want)
		}
		if _, err := os.Stat(filepath.Join(r.Home, "runs", r.ID+".json")); err == nil {
			t.Errorf("%s: a refused task left a run record", name)
		}
	}
}
