package system

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func TestLaneCageRunsAgentCommandsInTheWorktreeWithNoNetwork(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a docker container")
	}
	if !sandbox.OSHost.DockerAvailable() || !sandbox.OSHost.DockerImagePresent(sandbox.DefaultDockerImage) {
		t.Skipf("docker or the image %s is not available", sandbox.DefaultDockerImage)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wt, common, home := filepath.Join(root, "wt"), filepath.Join(root, "git"), filepath.Join(root, "home")
	for _, d := range []string{wt, common, home} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	label := "r-lane-test-" + filepath.Base(root)
	lane, err := sandbox.StartLane(sandbox.LaneSpec{Label: label, Image: sandbox.DefaultDockerImage, Worktree: wt, VerifyHome: home,
		Env: map[string]string{"HOME": home}, ReadOnly: []string{common}})
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = lane.Stop()
		}
	}()
	if lane.Backend != "docker" || lane.Version == "" || !strings.Contains(lane.String(), lane.Name) {
		t.Fatalf("lane: %+v", lane)
	}
	script := `pwd; echo made > out.txt; touch ` + common + `/x 2>/dev/null && echo GIT_WRITABLE; (getent hosts example.com >/dev/null && echo NET_OPEN) || echo NET_CLOSED; echo "home=$HOME"`
	var argv []string
	for _, a := range lane.Exec() {
		if a == "{cwd}" {
			a = wt
		}
		argv = append(argv, a)
	}
	out, err := exec.Command(argv[0], append(argv[1:], script)...).CombinedOutput()
	if err != nil {
		t.Fatalf("exec in the lane cage: %v\n%s", err, out)
	}
	got := string(out)
	if !strings.HasPrefix(got, wt+"\n") || strings.Contains(got, "GIT_WRITABLE") || !strings.Contains(got, "NET_CLOSED") || !strings.Contains(got, "home="+home) {
		t.Fatalf("lane cage output:\n%s", got)
	}
	if data, err := os.ReadFile(filepath.Join(wt, "out.txt")); err != nil || string(data) != "made\n" {
		t.Fatalf("the worktree write did not reach the host: %q %v", data, err)
	}
	other, err := sandbox.StartLane(sandbox.LaneSpec{Label: label, Image: sandbox.DefaultDockerImage, Worktree: wt, VerifyHome: home})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Stop() }()
	if err := lane.Stop(); err != nil {
		t.Fatal(err)
	}
	stopped = true
	if err := exec.Command(argv[0], append(argv[1:], "true")...).Run(); err == nil {
		t.Fatal("the container still runs after Stop")
	}
	if err := sandbox.RemoveLanes(label); err != nil {
		t.Fatal(err)
	}
	out, _ = exec.Command(argv[0], argv[1], argv[2], "ps", "-aq", "--filter", "name="+other.Name).Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("RemoveLanes left the lane %s of a killed run", other.Name)
	}
}
