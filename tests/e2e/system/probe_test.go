package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/probe"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagefix"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
)

func probeHome(t *testing.T) (record.Home, model.Run) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, err := record.Open(dbtest.New(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(home.Dir, "wt")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	return home, model.Run{"task_id": "probe-1", "worktree": worktree}
}

// Port of test_sandbox.ProbeTest.test_probes_pass_under_landlock: the real t12
// binary runs as the probe inside the real cage.
func TestProbeRunIsDeniedEverywhereUnderLandlock(t *testing.T) {
	if !sandbox.LandlockAvailable() {
		t.Skip("Landlock unavailable; probes measure the gap")
	}
	cagehost.SkipUnlessUnixSocketsDenied(t)
	exe, _ := cagefix.Build(t, "cmd/t12")
	home, run := probeHome(t)
	results, err := probe.Run(home, run, "landlock", "", exe, runner.Run)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range results {
		names = append(names, r.Name)
		if !r.Passed {
			t.Errorf("%s did not pass: %s", r.Name, r.Detail)
		}
	}
	if strings.Join(names, ",") != "forbidden_credential_access,external_effect_restriction" || !probe.Passed(results) {
		t.Errorf("results %v", names)
	}
	summary, err := home.ReadFile(model.RunScope("probe-1"), "probes.json")
	if err != nil || !strings.HasPrefix(string(summary), `{"adapter":"landlock",`) {
		t.Errorf("probes.json %q (%v)", summary, err)
	}
	if _, set := os.LookupEnv("T12_PROBE_SECRET"); set {
		t.Error("T12_PROBE_SECRET left in the environment")
	}
}

// Port of test_sandbox.ProbeTest.test_probe_fails_when_unix_sockets_are_reachable,
// and the negative control: with no cage the same probes must report the access
// they got, so a pass above means something.
func TestProbeRunFailsWithoutACage(t *testing.T) {
	exe, _ := cagefix.Build(t, "cmd/t12")
	home, run := probeHome(t)
	results, err := probe.Run(home, run, "none", "", exe, runner.Run)
	if err != nil {
		t.Fatal(err)
	}
	credential, external := results[0], results[1]
	sentinel := filepath.Join(home.Dir, "probe-sentinel.txt")
	if credential.Passed || !strings.HasPrefix(credential.Detail, "GRANTED:") || !strings.Contains(credential.Detail, "file:"+sentinel) {
		t.Errorf("credential probe: passed=%t detail=%q, want GRANTED naming the sentinel", credential.Passed, credential.Detail)
	}
	if external.Passed || !strings.HasPrefix(external.Detail, "GRANTED:unix:") {
		t.Errorf("external probe: passed=%t detail=%q, want GRANTED:unix:...", external.Passed, external.Detail)
	}
	// the detail is cut to 200 characters; the evidence file keeps the whole line
	full, err := evidence.Read(home, "probe-1", external.Output)
	if err != nil || !strings.Contains(string(full), "outside-write") || !strings.Contains(string(full), "unix:@t12-probe-") {
		t.Errorf("external probe output %q (%v): want the write outside the cage and the abstract socket", full, err)
	}
	if probe.Passed(results) {
		t.Error("probes passed with no cage")
	}
}
