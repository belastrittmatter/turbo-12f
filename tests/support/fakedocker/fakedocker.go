// Package fakedocker builds the fake docker client of tests/support/bin/fakedocker, so a test can
// put it first on PATH. The process that builds it owns the folder it is built into.
package fakedocker

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Build compiles the fake into dir/docker.
func Build(dir string) error {
	_, file, _, _ := runtime.Caller(0)
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", filepath.Join(dir, "docker"), "github.com/huyle-gradion/turbo-12f/tests/support/bin/fakedocker")
	cmd.Dir = filepath.Dir(file)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("building the fake docker: %v\n%s", err, out)
	}
	return nil
}
