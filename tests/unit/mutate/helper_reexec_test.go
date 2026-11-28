package mutate_test

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	_ "github.com/huyle-gradion/turbo-12f/internal/cage"
)

// A process started under a helper's argv[0] with the wrong arguments must exit with an error.
// Before the guard it fell through to main, so a test binary reran its own tests and started more
// helpers without end. Each argv puts -test.run=^$ before any other argument, so a fall-through
// runs no test and exits 0, which this test reports, instead of recursing.
func TestAHelperStartedWithTheWrongArgumentsExitsInsteadOfRunningTheTests(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("the t12-landlock-exec and t12-cage-init re-exec hooks exist only in the Linux build")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{
		{"t12-landlock-exec", "-test.run=^$"},
		{"t12-cage-init", "-test.run=^$", "extra"},
	} {
		cmd := exec.Command(self)
		cmd.Args = argv
		cmd.ExtraFiles = []*os.File{os.Stderr}
		start := time.Now()
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Errorf("%q exited 0 (ran as the test binary); output %q", argv, out)
		}
		if time.Since(start) > 5*time.Second {
			t.Errorf("%q took %v", argv, time.Since(start))
		}
	}
}
