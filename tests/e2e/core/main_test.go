// Package core holds the end-to-end tests of the core: the built t12 binary, real git, a toy Go
// module, the real sandbox and a fake docker client on PATH.
package core

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/fakedocker"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

var (
	t12Bin  string
	fakeBin string // the folder whose `docker` is the fake client
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-e2e-core-")
	if err != nil {
		panic(err)
	}
	t12Bin = filepath.Join(dir, "t12")
	if out, err := exec.Command("go", "build", "-o", t12Bin, "../../../cmd/t12").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("building t12: %v\n%s", err, out))
	}
	fakeBin = filepath.Join(dir, "fakebin")
	if err := os.Mkdir(fakeBin, 0o755); err != nil {
		panic(err)
	}
	if err := fakedocker.Build(fakeBin); err != nil {
		panic(err)
	}
	code := privatetmp.Run(m)
	os.RemoveAll(dir)
	os.Exit(code)
}
