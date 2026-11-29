package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

var (
	goRootOnce sync.Once
	goRoot     string
)

// toolchainDir is the install dir of the go that runs the tests. Real `go` runs inside the
// Landlock cage, which can read only the system dirs and what T12_TOOLCHAIN_DIRS names.
func toolchainDir(t *testing.T) string {
	t.Helper()
	goRootOnce.Do(func() {
		out, err := exec.Command("go", "env", "GOROOT").Output()
		if err != nil {
			t.Fatalf("go env GOROOT: %v", err)
		}
		goRoot = strings.TrimSpace(string(out))
	})
	return goRoot
}

// warmTest imports what the test files of these tests import, so the untimed build at prepare
// fills the task's build cache with it. Without it the first red pays for compiling those
// packages in its build step, and the time a killed tier took could not be told from the build's.
const warmTest = "package toy\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestWarm(t *testing.T) {\n\t_, _ = os.Stat(filepath.Join(\"a\", \"b\"))\n\t_ = time.Second\n}\n"

// flowRepo is a toy repo whose commands run the built t12 with this repo's own timed-run
// lock and the toolchain the cage may read. The default Go toy also carries warmTest.
func flowRepo(t *testing.T, o toyrepo.Options) *toyrepo.Repo {
	t.Helper()
	lock := filepath.Join(t.TempDir(), "timed.lock")
	toolchain := toolchainDir(t)
	if o.Home.DB == nil {
		o.Home = recordtest.New(t)
	}
	dbEnv := recordtest.Env(o.Home)
	run := func(args ...string) (int, string, string) {
		cmd := exec.Command(t12Bin, args...)
		cmd.Env = append(append(os.Environ(), dbEnv...), "T12_TIMED_LOCK="+lock, "T12_TOOLCHAIN_DIRS="+toolchain)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		code := 0
		if err := cmd.Run(); err != nil {
			exit, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("t12 %v: %v", args, err)
			}
			code = exit.ExitCode()
		}
		return code, stdout.String(), stderr.String()
	}
	if o.Files == nil && o.Extra == nil {
		o.Extra = map[string]string{"warm_test.go": warmTest}
	}
	return toyrepo.New(t, run, o)
}

// addTest is a Go test file of the toy module; the failing assertion is on line 8.
const addTest = `package toy

import "testing"

func TestAddSumsTwoNumbers(t *testing.T) {
	got := Add(2, 3)
	if got != 5 {
		t.Errorf("Add(2, 3) = %d, want 5", got)
	}
}
`

const addTestLine = 8

const addFixed = "package toy\n\n// Add returns the sum of a and b.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"

// toRed prepares the run and takes the analyzer's one-item list.
func toRed(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	if res := r.Analyze(toyrepo.Item("Add sums two numbers", "unit", 0, 1)); res.Code != 0 {
		t.Fatalf("analyzer refused:\n%s", res.Out())
	}
}

// mustAct fails the test unless the result is a success.
func mustAct(t *testing.T, res toyrepo.Result) toyrepo.Result {
	t.Helper()
	if res.Code != 0 {
		t.Fatalf("act exited %d:\n%s", res.Code, res.Out())
	}
	return res
}
