package unit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestARetiredCommandIsAUsageError(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"red", "stage", "replay", "green", "no-such"} {
		code, _, stderr := t12(record.Home{}, newFakeGit(""), command, "--home", "x", "--task-id", "demo-1")
		if code != 2 || !strings.Contains(stderr, "usage: t12 {") {
			t.Errorf("t12 %s: exit %d, stderr %q; want exit 2 and the usage line", command, code, stderr)
		}
	}
}

func TestTheUsageLineListsTheWorkerCommandsAndNotTheHiddenProbe(t *testing.T) {
	t.Parallel()
	_, _, stderr := t12(record.Home{}, newFakeGit(""))
	for _, name := range []string{"act", "context", "tool-schema", "tdd-step", "probe", "prepare", "status", "verify"} {
		if !strings.Contains(stderr, name) {
			t.Errorf("usage %q does not list %s", stderr, name)
		}
	}
	if strings.Contains(stderr, "_probe") {
		t.Errorf("usage %q lists the hidden _probe command", stderr)
	}
}

func TestAProjectCannotChangeABuiltInRoleKind(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"roles": map[string]any{"reviewer-bugs": map[string]any{"kind": "green"}}})
	e.refuses("cannot change its kind")
	e.untouched("demo-1")
}

func TestStatusShowsTheTddLoopTheCandidateAndTheProbes(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.mustPrepare()
	code, stdout, stderr := t12deps(e.deps(), "status", "--home", e.home, "--task-id", "demo-1")
	if code != 0 {
		t.Fatalf("status exited %d: %s", code, stderr)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(stdout), &status); err != nil {
		t.Fatal(err)
	}
	loop, _ := status["tdd"].(map[string]any)
	if loop["step"] != "analyzer" || loop["mode"] != "initial" || loop["cycle"] != float64(0) || loop["items_total"] != float64(0) {
		t.Errorf("tdd = %v, want the loop at the analyzer, no items", loop)
	}
	if tiers, _ := loop["tiers"].([]any); len(tiers) != 1 || tiers[0] != "unit" {
		t.Errorf("tdd.tiers = %v, want [unit]", loop["tiers"])
	}
	if loop["unit_suite_s"] != 0.2 {
		t.Errorf("tdd.unit_suite_s = %v, want prepare's 0.2", loop["unit_suite_s"])
	}
	if status["candidate"] != nil || status["title"] != "Add greet()" || status["require_probes"] != false {
		t.Errorf("candidate %v, title %v, require_probes %v", status["candidate"], status["title"], status["require_probes"])
	}
	if probes, ok := status["probes"].([]any); !ok || len(probes) != 0 {
		t.Errorf("probes = %v, want []", status["probes"])
	}
}
