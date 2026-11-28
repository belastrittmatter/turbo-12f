package system

import (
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

func TestSbxCageDeniesUnixSocketsOutsideButNotWithoutSandbox(t *testing.T) {
	t.Parallel()
	cagehost.SkipInside(t, "its control run connects without a cage, and a socket path under a cage's temp dir is too long to bind")
	sbxPython(t)
	c := newSbxCage(t)
	cagehost.SkipUnlessUnixSocketsDenied(t)
	for name, address := range map[string]string{
		"pathname": filepath.Join(c.root, "s"),
		"abstract": "@t12-test-" + strconv.Itoa(os.Getpid()) + "-" + filepath.Base(c.root),
	} {
		ln, err := net.Listen("unix", address)
		if err != nil {
			t.Fatalf("%s listen: %v", name, err)
		}
		defer ln.Close()
		code := "import socket,sys; a=sys.argv[1]; a='\\0'+a[1:] if a[0]=='@' else a; " +
			"socket.socket(socket.AF_UNIX).connect(a); print('CONNECTED')"
		denied := c.run(t, "python3", "-c", code, address)
		if denied.ExitCode == 0 || strings.Contains(denied.Stdout, "CONNECTED") || !strings.Contains(denied.Stderr, "PermissionError") {
			t.Errorf("%s socket outside the cage: %+v", name, denied)
		}
		if allowed := c.loose(t, "python3", "-c", code, address); !strings.Contains(allowed.Stdout, "CONNECTED") {
			t.Errorf("%s socket, control run without a sandbox: %+v", name, allowed)
		}
	}
}
