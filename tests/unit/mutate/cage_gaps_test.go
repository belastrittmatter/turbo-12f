package mutate_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func gapCageDirs(t *testing.T) (worktree, verifyHome string) {
	t.Helper()
	if !sandbox.LandlockAvailable() {
		t.Skip("Landlock unavailable on this kernel")
	}
	root := t.TempDir()
	worktree, verifyHome = filepath.Join(root, "wt"), filepath.Join(root, "vh")
	for _, dir := range []string{worktree, verifyHome} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return worktree, verifyHome
}

func TestTheCageLetsACommandListTheDeviceDirectory(t *testing.T) {
	wt, vh := gapCageDirs(t)
	obs, err := runner.Run(runner.Spec{Argv: []string{"ls", "/dev"}, Dir: wt, Timeout: 10 * time.Second,
		Sandbox: &runner.Sandbox{Worktree: wt, VerifyHome: vh}})
	if err != nil {
		t.Fatal(err)
	}
	if obs.ExitCode != 0 || !strings.Contains(obs.Stdout, "null") || obs.Sandbox != "landlock" {
		t.Errorf("ls /dev in the cage: %+v", obs)
	}
}

// helper runs the cage helper the way the runner does: this test binary under
// the helper's name, the spec and the command as arguments, errors on fd 3.
func gapHelper(t *testing.T, edit func(argv []string)) (exit int, report string) {
	t.Helper()
	if !sandbox.LandlockAvailable() {
		t.Skip("Landlock unavailable on this kernel")
	}
	self, err := sandbox.Self()
	if err != nil {
		t.Fatal(err)
	}
	argv, err := sandbox.CagedArgv(sandbox.Policy{}, []string{"true"})
	if err != nil {
		t.Fatal(err)
	}
	edit(argv)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cmd := exec.Command(self)
	cmd.Args, cmd.ExtraFiles = argv, []*os.File{w}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	w.Close()
	var msg bytes.Buffer
	if _, err := msg.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	if exitErr, ok := runErr.(*exec.ExitError); ok {
		return exitErr.ExitCode(), msg.String()
	}
	if runErr != nil {
		t.Fatalf("%v: %s", runErr, stderr.String())
	}
	return 0, msg.String()
}

func TestTheCageHelperRunsTheCommandUnderAValidSpec(t *testing.T) {
	if exit, report := gapHelper(t, func([]string) {}); exit != 0 || report != "" {
		t.Errorf("exit %d, report %q", exit, report)
	}
}

func TestTheCageHelperRefusesASpecThatIsNotJSONAndRunsNothing(t *testing.T) {
	exit, report := gapHelper(t, func(argv []string) { argv[1] = "{not json" })
	if exit != 125 || !strings.Contains(report, "invalid character") {
		t.Errorf("exit %d, report %q; want 125 and the JSON error", exit, report)
	}
}

func TestTheCageHelperReportsACommandItCannotFind(t *testing.T) {
	exit, report := gapHelper(t, func(argv []string) { argv[2] = "no-such-command-in-the-cage" })
	if exit != 125 || !strings.Contains(report, "not found in $PATH") {
		t.Errorf("exit %d, report %q; want 125 and the lookup error", exit, report)
	}
}
