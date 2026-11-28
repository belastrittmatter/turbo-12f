package system

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
)

// A cage fixture: a worktree and a verify-home next to each other under a
// temp dir. The cage grants /usr, /etc and the like read-only, never /tmp, so
// everything else the test makes under root is outside the cage until declared.
type sbxCage struct {
	root, worktree, verifyHome string
	sb                         *runner.Sandbox
}

func newSbxCage(t *testing.T) sbxCage {
	t.Helper()
	if !sandbox.LandlockAvailable() {
		t.Skip("Landlock unavailable on this kernel")
	}
	root := t.TempDir()
	c := sbxCage{root: root, worktree: filepath.Join(root, "wt"), verifyHome: filepath.Join(root, "vh")}
	for _, dir := range []string{c.worktree, c.verifyHome} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c.sb = &runner.Sandbox{Worktree: c.worktree, VerifyHome: c.verifyHome}
	return c
}

// run is the command inside the cage, in the worktree.
func (c sbxCage) run(t *testing.T, argv ...string) runner.Observation {
	t.Helper()
	obs, err := runner.Run(runner.Spec{Argv: argv, Dir: c.worktree, Timeout: 10 * time.Second, Sandbox: c.sb})
	if err != nil {
		t.Fatalf("run %v: %v", argv, err)
	}
	if obs.TimedOut {
		t.Fatalf("run %v timed out: %+v", argv, obs)
	}
	return obs
}

// loose is the same command with no sandbox: the negative control.
func (c sbxCage) loose(t *testing.T, argv ...string) runner.Observation {
	t.Helper()
	obs, err := runner.Run(runner.Spec{Argv: argv, Dir: c.worktree, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("run %v: %v", argv, err)
	}
	return obs
}

func sbxPython(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is needed to open sockets from inside the cage")
	}
}

func TestSbxCageWorktreeIsReadableAndWritable(t *testing.T) {
	t.Parallel()
	c := newSbxCage(t)
	if err := os.WriteFile(filepath.Join(c.worktree, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	obs := c.run(t, "cat", "a.txt")
	if obs.ExitCode != 0 || strings.TrimSpace(obs.Stdout) != "hello" || obs.Sandbox != "landlock" {
		t.Errorf("read in the worktree: %+v", obs)
	}
	if obs := c.run(t, "sh", "-c", "echo made > new.txt && echo kept > \"$1\"/kept.txt", "sh", c.verifyHome); obs.ExitCode != 0 {
		t.Errorf("write in the worktree and verify-home: %+v", obs)
	}
	for _, path := range []string{filepath.Join(c.worktree, "new.txt"), filepath.Join(c.verifyHome, "kept.txt")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("the cage did not let the command write %s", path)
		}
	}
}

func TestSbxCageDeniesWritesOutsideTheWorktree(t *testing.T) {
	t.Parallel()
	c := newSbxCage(t)
	outside := filepath.Join(c.root, "outside.txt")
	obs := c.run(t, "sh", "-c", "echo x > \"$1\"", "sh", outside)
	if obs.ExitCode == 0 || !strings.Contains(obs.Stderr, "ermission denied") {
		t.Errorf("a write outside the cage: %+v", obs)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("the file outside the cage was created")
	}
	// A sibling of the worktree sharing its prefix is outside too.
	sibling := c.worktree + "-sibling"
	if err := os.Mkdir(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	if obs := c.run(t, "touch", filepath.Join(sibling, "f")); obs.ExitCode == 0 {
		t.Errorf("a write in a sibling dir sharing the worktree's prefix: %+v", obs)
	}
	// Negative control: the same write with no sandbox goes through.
	if obs := c.loose(t, "sh", "-c", "echo x > \"$1\"", "sh", outside); obs.ExitCode != 0 || obs.Sandbox != "none" {
		t.Fatalf("control run without a sandbox: %+v", obs)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("without a sandbox the write should have created the file")
	}
}

// The cage's TMPDIR is the task's private temp dir on the host's temp file system: the command
// sees it as TMPDIR, may write there, and still may write nothing else beside it.
func TestSbxCageTempDirIsWritableAndNothingBesideItIs(t *testing.T) {
	t.Parallel()
	c := newSbxCage(t)
	home := filepath.Join(c.root, "state")
	env, err := sandbox.VerificationEnv(home, "temp-1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sandbox.RemoveTempDir(home, "temp-1") })
	tmp := env["TMPDIR"]
	box := &runner.Sandbox{Worktree: c.worktree, VerifyHome: env["HOME"], TempDir: tmp}
	sibling := tmp + "-sibling"
	if err := os.Mkdir(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sibling) })
	run := func(script string, args ...string) runner.Observation {
		t.Helper()
		obs, err := runner.Run(runner.Spec{Argv: append([]string{"sh", "-c", script, "sh"}, args...), Dir: c.worktree,
			Timeout: 10 * time.Second, Env: env, Sandbox: box})
		if err != nil || obs.TimedOut {
			t.Fatalf("run: %+v, %v", obs, err)
		}
		return obs
	}
	obs := run(`echo "$TMPDIR"; echo kept > "$TMPDIR/f" && mkdir "$TMPDIR/d" && echo deep > "$TMPDIR/d/g"`)
	if obs.ExitCode != 0 || obs.Sandbox != "landlock" || strings.TrimSpace(obs.Stdout) != tmp {
		t.Fatalf("write to TMPDIR: %+v (TMPDIR should be %s)", obs, tmp)
	}
	for _, path := range []string{filepath.Join(tmp, "f"), filepath.Join(tmp, "d", "g")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("the cage did not let the command write %s", path)
		}
	}
	for name, target := range map[string]string{
		"a sibling of TMPDIR":   filepath.Join(sibling, "f"),
		"beside the state home": filepath.Join(c.root, "outside.txt"),
		"the state home":        filepath.Join(home, "outside.txt"),
	} {
		if obs := run(`echo x > "$1"`, target); obs.ExitCode == 0 || !strings.Contains(obs.Stderr, "ermission denied") {
			t.Errorf("a write to %s was allowed: %+v", name, obs)
		}
		if _, err := os.Stat(target); err == nil {
			t.Errorf("%s was created", target)
		}
	}
}

func TestSbxCageDeniesReadingOutsideTheCageAndKeepsSystemAndDeclaredDirsReadable(t *testing.T) {
	t.Parallel()
	c := newSbxCage(t)
	secret := filepath.Join(c.root, "secret.txt")
	if err := os.WriteFile(secret, []byte("s3cret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if obs := c.run(t, "cat", secret); obs.ExitCode == 0 || strings.Contains(obs.Stdout, "s3cret") {
		t.Errorf("read a file outside the cage: %+v", obs)
	}
	if obs := c.loose(t, "cat", secret); strings.TrimSpace(obs.Stdout) != "s3cret" {
		t.Errorf("control run without a sandbox: %+v", obs)
	}
	if obs := c.run(t, "cat", "/etc/passwd"); obs.ExitCode != 0 || obs.Stdout == "" {
		t.Errorf("the system dirs must stay readable: %+v", obs)
	}
	// An extra read-only dir the caller declares is readable and not writable.
	extra := filepath.Join(c.root, "extra")
	if err := os.Mkdir(extra, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extra, "e.txt"), []byte("e\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.sb.ReadOnly = []string{extra}
	if obs := c.run(t, "cat", filepath.Join(extra, "e.txt")); strings.TrimSpace(obs.Stdout) != "e" {
		t.Errorf("a declared read-only dir was not readable: %+v", obs)
	}
	if obs := c.run(t, "touch", filepath.Join(extra, "new")); obs.ExitCode == 0 {
		t.Errorf("a declared read-only dir was writable: %+v", obs)
	}
}

func TestSbxCageToolchainDirsAreReadableOnlyWhenDeclared(t *testing.T) {
	// Not parallel: T12_TOOLCHAIN_DIRS is read from the process environment.
	c := newSbxCage(t)
	toolchain := filepath.Join(c.root, "toolchain")
	if err := os.Mkdir(toolchain, 0o755); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(toolchain, "tool.txt")
	if err := os.WriteFile(tool, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("T12_TOOLCHAIN_DIRS", "")
	denied := c.run(t, "cat", tool)
	if denied.ExitCode == 0 || len(denied.ToolchainDirs) != 0 {
		t.Fatalf("an undeclared dir was readable: %+v", denied)
	}
	t.Setenv("T12_TOOLCHAIN_DIRS", toolchain)
	obs := c.run(t, "cat", tool)
	realToolchain, _ := filepath.EvalSymlinks(toolchain)
	if obs.ExitCode != 0 || strings.TrimSpace(obs.Stdout) != "v1" {
		t.Errorf("a declared toolchain dir was not readable: %+v", obs)
	}
	if len(obs.ToolchainDirs) != 1 || obs.ToolchainDirs[0] != realToolchain {
		t.Errorf("observation toolchain_dirs = %v, want [%s]", obs.ToolchainDirs, realToolchain)
	}
	if obs := c.run(t, "sh", "-c", "echo x > \"$1\"", "sh", tool); obs.ExitCode == 0 {
		t.Errorf("a toolchain dir was writable: %+v", obs)
	}
	if obs := c.run(t, "touch", filepath.Join(toolchain, "new")); obs.ExitCode == 0 {
		t.Errorf("a file was created in a toolchain dir: %+v", obs)
	}
	if got, _ := os.ReadFile(tool); string(got) != "v1\n" {
		t.Errorf("the toolchain file changed to %q", got)
	}
}

func TestSbxCageRefusesToolchainDirsThatExposeTheHostBeforeLaunching(t *testing.T) {
	// Not parallel: T12_TOOLCHAIN_DIRS is read from the process environment.
	c := newSbxCage(t)
	home, _ := os.UserHomeDir()
	marker := filepath.Join(c.worktree, "ran")
	for _, value := range []string{home, "/", "relative/dir"} {
		t.Setenv("T12_TOOLCHAIN_DIRS", value)
		obs, err := runner.Run(runner.Spec{Argv: []string{"touch", marker}, Dir: c.worktree, Sandbox: c.sb})
		if err == nil || !strings.Contains(err.Error(), "T12_TOOLCHAIN_DIRS") {
			t.Errorf("T12_TOOLCHAIN_DIRS=%q: err = %v", value, err)
		}
		if obs.ExitCode != 0 || obs.Stdout != "" || obs.DurationS != 0 {
			t.Errorf("T12_TOOLCHAIN_DIRS=%q: a refused run left an observation %+v", value, obs)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("T12_TOOLCHAIN_DIRS=%q: the command ran anyway", value)
		}
	}
}

func TestSbxCageDeniesLoopbackTCPButNotWithoutSandbox(t *testing.T) {
	t.Parallel()
	cagehost.SkipInside(t, "its control run connects without a cage")
	sbxPython(t)
	c := newSbxCage(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot listen on loopback here: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	code := "import socket,sys; socket.create_connection(('127.0.0.1', int(sys.argv[1])), timeout=3); print('CONNECTED')"
	argv := []string{"python3", "-c", code, strconv.Itoa(port)}
	denied := c.run(t, argv...)
	if denied.ExitCode == 0 || strings.Contains(denied.Stdout, "CONNECTED") || denied.Sandbox != "landlock" {
		t.Errorf("loopback TCP from inside the cage: %+v", denied)
	}
	if !strings.Contains(denied.Stderr, "PermissionError") {
		t.Errorf("the connect failed for another reason: %q", denied.Stderr)
	}
	allowed := c.loose(t, argv...)
	if allowed.ExitCode != 0 || !strings.Contains(allowed.Stdout, "CONNECTED") {
		t.Errorf("control run without a sandbox: %+v", allowed)
	}
}

func TestSbxCageThatCannotBeBuiltIsALaunchErrorNotAnObservation(t *testing.T) {
	t.Parallel()
	c := newSbxCage(t)
	c.sb.ReadOnly = []string{filepath.Join(c.root, "does-not-exist")}
	marker := filepath.Join(c.worktree, "ran")
	obs, err := runner.Run(runner.Spec{Argv: []string{"touch", marker}, Dir: c.worktree, Sandbox: c.sb})
	if err == nil || !strings.Contains(err.Error(), "cannot launch") || !strings.Contains(err.Error(), "does-not-exist") {
		t.Fatalf("err = %v, want a launch error naming the missing path", err)
	}
	if obs.ExitCode != 0 || obs.Stdout != "" || obs.TimedOut {
		t.Errorf("a failed cage looks like a run: %+v", obs)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the command ran although its cage could not be built")
	}
}

func TestSbxCageThatCannotFindTheCommandIsALaunchError(t *testing.T) {
	t.Parallel()
	c := newSbxCage(t)
	_, err := runner.Run(runner.Spec{Argv: []string{"t12-no-such-binary-anywhere"}, Dir: c.worktree, Sandbox: c.sb})
	if err == nil || !strings.Contains(err.Error(), "cannot launch") {
		t.Fatalf("err = %v, want a launch error", err)
	}
}

// self runs one test of this very binary, the child, as a command: inside the cage when caged,
// and outside any cage of its own when not. The cage may read the binary's folder.
func (c sbxCage) self(t *testing.T, child string, env map[string]string, caged bool) runner.Observation {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c.sb.ReadOnly = []string{filepath.Dir(self)}
	argv := []string{self, "-test.run=^" + child + "$"}
	if testing.CoverMode() != "" {
		// A coverage build (the TIA map) writes its counters at exit, and the cage has only c.verifyHome to write them to.
		argv = append(argv, "-test.gocoverdir="+c.verifyHome)
	}
	spec := runner.Spec{Argv: argv, Dir: c.worktree, Env: env, Timeout: 60 * time.Second}
	if caged {
		spec.Sandbox = c.sb
	}
	obs, err := runner.Run(spec)
	if err != nil || obs.TimedOut || obs.ExitCode != 0 {
		t.Fatalf("%s did not finish: %+v (%v)", child, obs, err)
	}
	return obs
}

// TestCagehostChild is the child half of TestCagehostSeesTheCageAndNothingElse.
func TestCagehostChild(t *testing.T) {
	if os.Getenv("T12_CAGEHOST_CHILD") != "" {
		fmt.Printf("inside=%t\n", cagehost.Inside())
	}
}

// The tests that skip inside a cage rely on cagehost.Inside: it must say yes in the cage the runner
// builds, and no outside any cage. This process may itself be caged (the factory runs the tier in
// its own cage), so the "no" is checked only when a loopback connection of its own works.
func TestCagehostSeesTheCageAndNothingElse(t *testing.T) {
	t.Parallel()
	c := newSbxCage(t)
	env := map[string]string{"T12_CAGEHOST_CHILD": "1"}
	if out := c.self(t, "TestCagehostChild", env, true).Stdout; !strings.HasPrefix(out, "inside=true\n") {
		t.Errorf("inside the cage: %q, want inside=true", out)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("this process cannot listen on loopback: " + err.Error())
	}
	defer ln.Close()
	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Skip("this process is caged itself: " + err.Error())
	}
	conn.Close()
	if out := c.self(t, "TestCagehostChild", env, false).Stdout; !strings.HasPrefix(out, "inside=false\n") {
		t.Errorf("outside any cage: %q, want inside=false", out)
	}
}
