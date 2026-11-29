package devops_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

type fakeDockerCLI struct {
	log     string
	release string
}

func installFakeDocker(t *testing.T) *fakeDockerCLI {
	t.Helper()
	dir := t.TempDir()
	f := &fakeDockerCLI{log: filepath.Join(dir, "calls.log"), release: filepath.Join(dir, "release")}
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> '" + f.log + "'\n" +
		"if [ \"$1\" = run ] && mkdir '" + filepath.Join(dir, "held") + "' 2>/dev/null; then\n" +
		"  while [ ! -e '" + f.release + "' ]; do sleep 0.02; done\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("T12_SANDBOX_ADAPTER", "docker")
	t.Cleanup(func() { _ = os.WriteFile(f.release, nil, 0o600) })
	return f
}

func (f *fakeDockerCLI) runs(t *testing.T) []string {
	t.Helper()
	data, _ := os.ReadFile(f.log)
	var out []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "run ") {
			out = append(out, line)
		}
	}
	return out
}

func (f *fakeDockerCLI) waitForRuns(t *testing.T, n int) []string {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		if runs := f.runs(t); len(runs) >= n {
			return runs
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("docker run was not called %d times", n)
	return nil
}

func envOf(t *testing.T, run, key string) string {
	t.Helper()
	m := regexp.MustCompile(`-e ` + key + `=(\S+)`).FindStringSubmatch(run)
	if m == nil {
		t.Fatalf("no %s in %q", key, run)
	}
	return m[1]
}

func TestTheLanesOfOneRequestInstallInTempDirsOfTheirOwn(t *testing.T) {
	fake := installFakeDocker(t)
	home, req := newHome(t)
	dir := t.TempDir()
	install := func(lane string) error {
		_, err := devops.Install(home, devops.InstallSpec{Request: req, Lane: lane, Dir: dir, Command: []string{"npm", "ci"}, Image: "node:test"})
		return err
	}
	var wg sync.WaitGroup
	var errA error
	wg.Go(func() { errA = install("a") })
	tmpA := envOf(t, fake.waitForRuns(t, 1)[0], "TMPDIR")
	if _, err := os.Stat(tmpA); err != nil {
		t.Fatalf("lane a has no temp dir while its install runs: %v", err)
	}
	if err := install("b"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tmpA); err != nil {
		t.Errorf("lane b finishing deleted the temp dir lane a is still installing in: %v", err)
	}
	if tmpB := envOf(t, fake.runs(t)[1], "TMPDIR"); tmpB == tmpA {
		t.Errorf("lanes a and b of one request share the temp dir %s", tmpA)
	}
	if err := os.WriteFile(fake.release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if errA != nil {
		t.Fatal(errA)
	}
}

func TestAnInstallUnderDockerRunsInTheProjectsImageWithNetworkAndItsScriptsOn(t *testing.T) {
	fake := installFakeDocker(t)
	if err := os.WriteFile(fake.release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	home, req := newHome(t)
	if _, err := devops.Install(home, devops.InstallSpec{Request: req, Dir: t.TempDir(), Command: []string{"npm", "ci"}, Image: "node:test"}); err != nil {
		t.Fatal(err)
	}
	runs := fake.runs(t)
	if len(runs) != 1 {
		t.Fatalf("docker runs: %q", runs)
	}
	run := runs[0]
	if !strings.Contains(run, " node:test npm ci") {
		t.Errorf("the install did not run in the project's image: %q", run)
	}
	if strings.Contains(run, "--network none") {
		t.Errorf("the install, the one step with network, ran without it: %q", run)
	}
	if strings.Contains(run, "npm_config_ignore_scripts") {
		t.Errorf("the install in a container skipped package scripts, so native packages are not built for the image: %q", run)
	}
	cache, homeDir := envOf(t, run, "npm_config_cache"), envOf(t, run, "HOME")
	if !strings.HasPrefix(cache, homeDir+string(os.PathSeparator)) {
		t.Errorf("npm's cache %s is outside the verify-home %s, the only place besides the tree the container sees", cache, homeDir)
	}
}

func TestAnInstallThatTimesOutRunsAgainWithMoreTimeAndCanStillPass(t *testing.T) {
	fake := installFakeDocker(t)
	home, req := newHome(t)
	res, err := devops.Install(home, devops.InstallSpec{Request: req, Dir: t.TempDir(), Command: []string{"npm", "ci"}, Image: "node:test", Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	runs := fake.runs(t)
	if len(runs) != 2 || res.Verdict != "pass" || res.Command.TimedOut {
		t.Fatalf("verdict %s, timed out %v, docker runs %q: want the held first install to time out and the second to pass", res.Verdict, res.Command.TimedOut, runs)
	}
}
