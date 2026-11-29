package system

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The database is the one network client the core and the cage programs carry (ADR 0005: Neon over its HTTPS SQL
// API, package internal/db). Any other package of the module that imports net/http in these binaries is direct HTTP
// code that belongs in a t12-<name> binary such as t12-ui or t12-adapter.
const dbPackage = "github.com/huyle-gradion/turbo-12f/internal/db"

func TestTheCoreAndTheCageProgramsLinkNoNetworkCodeButTheDatabaseClient(t *testing.T) {
	t.Parallel()
	module, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"t12", "t12-cage", "t12-container"} {
		out, err := exec.Command("go", "-C", module, "list", "-buildvcs=false", "-deps",
			"-f", "{{.ImportPath}}|{{join .Imports \" \"}}", "./cmd/"+cmd).CombinedOutput()
		if err != nil {
			t.Fatalf("go list -deps ./cmd/%s: %v\n%s", cmd, err, out)
		}
		for line := range strings.SplitSeq(string(out), "\n") {
			pkg, imports, _ := strings.Cut(line, "|")
			if pkg == "" || pkg == dbPackage || !strings.HasPrefix(pkg, "github.com/huyle-gradion/turbo-12f/") {
				continue
			}
			if slices.Contains(strings.Fields(imports), "net/http") {
				t.Errorf("cmd/%s links %s, which imports net/http; direct HTTP code belongs in a t12-<name> binary such as t12-ui or t12-adapter; the core reaches the network only through internal/db", cmd, pkg)
			}
		}
	}
}
