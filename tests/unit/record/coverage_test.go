package record_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestRoleReportChecksValidateAndRecordCoverageInEventDetail(t *testing.T) {
	t.Parallel()
	home := newHome(t)

	if _, err := home.WriteReport(record.RoleReport{
		Role: "qc", Step: "static", Request: req, Verdict: record.Pass, Did: []string{"x"}, Next: "y",
	}); err != nil {
		t.Fatal(err)
	}
	events, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := events[len(events)-1].Detail["check_coverage"]; ok {
		t.Fatalf("expected legacy empty checks report to omit check_coverage, got %+v", events[len(events)-1].Detail)
	}

	checks := []record.CheckResult{
		{Name: "build", Status: "passed", Coverage: record.CoverageRan},
		{Name: "lint", Status: "passed", Coverage: record.CoverageNoopTrue, Detail: "command is a no-op (true)"},
		{Name: "e2e", Status: "skipped", Coverage: record.CoverageSkipped, Detail: "no e2e command configured"},
	}
	if _, err := home.WriteReport(record.RoleReport{
		Role: "qc", Step: "static", Request: req, Verdict: record.Pass,
		Did: []string{"ran checks"}, Checks: checks, Next: "deslop",
	}); err != nil {
		t.Fatal(err)
	}

	reports, err := home.Reports(req)
	if err != nil || len(reports) != 2 {
		t.Fatalf("reports = %d, err = %v", len(reports), err)
	}
	if !reflect.DeepEqual(reports[1].Checks, checks) {
		t.Fatalf("checks round-trip mismatch: got %+v, want %+v", reports[1].Checks, checks)
	}

	events, err = home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	gotCov, _ := events[len(events)-1].Detail["check_coverage"].(map[string]any)
	wantCov := map[string]any{"build": "ran", "lint": "noop-true", "e2e": "skipped"}
	if !reflect.DeepEqual(gotCov, wantCov) {
		t.Fatalf("event check_coverage = %+v, want %+v", gotCov, wantCov)
	}

	if problems := home.Verify(req); len(problems) != 0 {
		t.Fatalf("verify failed: %v", problems)
	}
}

func TestRoleReportRejectsInvalidCheckCoverageOrEmptyCheckName(t *testing.T) {
	t.Parallel()
	home := newHome(t)

	for _, tc := range []struct {
		name  string
		check record.CheckResult
		want  string
	}{
		{name: "empty check name", check: record.CheckResult{Coverage: record.CoverageRan}, want: "without name"},
		{name: "invalid coverage", check: record.CheckResult{Name: "unit", Coverage: "bogus"}, want: "coverage"},
		{name: "empty coverage", check: record.CheckResult{Name: "unit"}, want: "coverage"},
	} {
		_, err := home.WriteReport(record.RoleReport{
			Role: "qc", Step: "static", Request: req, Verdict: record.Pass,
			Did: []string{"x"}, Checks: []record.CheckResult{tc.check}, Next: "y",
		})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got err=%v, want substring %q", tc.name, err, tc.want)
		}
	}
}
