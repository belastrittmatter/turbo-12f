package benchreport_test

import (
	"reflect"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/benchreport"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestRoleReportMapsCheckCoverageVerifiedAndSortedNoopChecks(t *testing.T) {
	t.Parallel()
	opened := record.Event{Seq: 1, Type: record.EvRequestOpened, Detail: map[string]any{"source": map[string]any{"ref": "acme/shop#1"}}}
	events := []record.Event{
		opened,
		{
			Seq: 2, Type: record.EvRoleReport, Role: "qc", Lane: "t1",
			Detail: map[string]any{
				"verdict": "pass",
				"check_coverage": map[string]any{
					"build":     "ran",
					"lint":      "noop-true",
					"unit":      "noop-true",
					"typecheck": "ran",
					"e2e":       "skipped",
					"bogus":     123,
				},
			},
		},
		{
			Seq: 3, Type: record.EvRoleReport, Role: "devops", Step: "project-gate",
			Detail: map[string]any{
				"verdict": "pass",
				"check_coverage": map[string]string{
					"build": "ran",
					"unit":  "ran",
				},
			},
		},
		{
			Seq: 4, Type: record.EvRoleReport, Role: "code-review", Lane: "t1",
			Detail: map[string]any{"verdict": "pass"},
		},
	}

	got := benchreport.Map(events, "v")
	if len(got) != 4 {
		t.Fatalf("got %d events, want 4: %+v", len(got), got)
	}

	noopGate := got[1].Payload
	if noopGate["verified"] != false || noopGate["passed"] != true {
		t.Fatalf("expected passed=true and verified=false, got %+v", noopGate)
	}
	if !reflect.DeepEqual(noopGate["noop_checks"], []string{"lint", "unit"}) {
		t.Fatalf("expected sorted noop_checks [lint unit], got %+v", noopGate["noop_checks"])
	}
	wantCov := map[string]string{"build": "ran", "lint": "noop-true", "unit": "noop-true", "typecheck": "ran", "e2e": "skipped"}
	if !reflect.DeepEqual(noopGate["check_coverage"], wantCov) {
		t.Fatalf("check_coverage = %+v, want %+v", noopGate["check_coverage"], wantCov)
	}

	verifiedGate := got[2].Payload
	if verifiedGate["verified"] != true {
		t.Fatalf("expected verified=true when no noop checks, got %+v", verifiedGate)
	}
	if _, exists := verifiedGate["noop_checks"]; exists {
		t.Fatalf("expected noop_checks omitted when empty, got %+v", verifiedGate)
	}

	legacyGate := got[3].Payload
	for _, key := range []string{"check_coverage", "noop_checks", "verified"} {
		if _, exists := legacyGate[key]; exists {
			t.Fatalf("legacy gate must omit %q: %+v", key, legacyGate)
		}
	}
}
