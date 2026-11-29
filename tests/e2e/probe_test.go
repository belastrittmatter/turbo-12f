package e2e

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/probe"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagefix"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
)

// Port of test_t12.CliCase.test_probe_command_passes: the built binary starts
// itself as the probe inside the cage, and the run record keeps the result.
func TestProbeCommandPassesUnderLandlock(t *testing.T) {
	t.Parallel()
	if !sandbox.LandlockAvailable() {
		t.Skip("Landlock unavailable; probes measure the gap")
	}
	cagehost.SkipUnlessUnixSocketsDenied(t)
	f := cagefix.New(t)
	out := t12(t, f.H, 0, "probe", "--home", f.Home, "--task-id", cagefix.TaskID)
	for _, want := range []string{"PASS forbidden_credential_access: DENIED", "PASS external_effect_restriction: DENIED", "sandbox adapter: landlock"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	run, err := model.LoadRun(f.H, cagefix.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if run["sandbox_adapter"] != "landlock" || !probe.PassedRecorded(run["probes"]) {
		t.Errorf("run record: adapter %v, probes %v", run["sandbox_adapter"], run["probes"])
	}
	t12(t, f.H, 0, "verify", "--home", f.Home, "--task-id", cagefix.TaskID)
}
