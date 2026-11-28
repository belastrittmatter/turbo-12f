// Package lanes holds the end-to-end tests of parallel lanes: the built t12 binary, a toy Go
// module, real git and the real timed runner.
package lanes

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

var t12Bin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-e2e-lanes-")
	if err != nil {
		panic(err)
	}
	t12Bin = filepath.Join(dir, "t12")
	if out, err := exec.Command("go", "build", "-o", t12Bin, "../../../cmd/t12").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := privatetmp.Run(m)
	os.RemoveAll(dir)
	os.Exit(code)
}
