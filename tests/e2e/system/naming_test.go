package system

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTheCoreAndTheCageProgramsLinkNoNetworkCode(t *testing.T) {
	t.Parallel()
	module, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"t12", "t12-cage", "t12-container"} {
		out, err := exec.Command("go", "-C", module, "list", "-buildvcs=false", "-deps", "./cmd/"+cmd).CombinedOutput()
		if err != nil {
			t.Fatalf("go list -deps ./cmd/%s: %v\n%s", cmd, err, out)
		}
		if deps := strings.Fields(string(out)); slices.Contains(deps, "net/http") {
			t.Errorf("cmd/%s links net/http; direct HTTP code belongs in a t12-<name> binary such as t12-ui or t12-adapter", cmd)
		}
	}
}
