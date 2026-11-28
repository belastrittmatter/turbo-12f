package qc_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
)

func TestQCRecordsCoverageForRanCachedAndSkippedSteps(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")

	first, err := qc.Run(f.input(t))
	if err != nil || !first.Passed() {
		t.Fatalf("first run: err=%v res=%+v", err, first)
	}
	second, err := qc.Run(f.input(t))
	if err != nil || !second.Passed() {
		t.Fatalf("second run: err=%v res=%+v", err, second)
	}

	for _, name := range []string{"build", "typecheck", "lint", "comment-ban", "test-guard", "scenario-text", "unit"} {
		if got := step(t, first, name).Coverage; got != record.CoverageRan {
			t.Errorf("first %s coverage = %q, want %q", name, got, record.CoverageRan)
		}
		if got := step(t, second, name).Coverage; got != record.CoverageRan {
			t.Errorf("second %s coverage = %q, want %q", name, got, record.CoverageRan)
		}
	}
	for _, name := range []string{"e2e", "mutation"} {
		if got := step(t, first, name).Coverage; got != record.CoverageSkipped {
			t.Errorf("first %s coverage = %q, want %q", name, got, record.CoverageSkipped)
		}
	}

	reports, err := f.home.Reports(req)
	if err != nil || len(reports) != 2 {
		t.Fatalf("reports = %d, err=%v", len(reports), err)
	}
	if len(reports[1].Checks) != len(second.Steps) {
		t.Fatalf("checks count %d, want %d", len(reports[1].Checks), len(second.Steps))
	}
	for _, c := range reports[1].Checks {
		if c.Name == "lint" && c.Coverage != record.CoverageRan {
			t.Fatalf("expected lint with real echo before '; true' to have CoverageRan, got %+v", c)
		}
	}
}

func TestQCDetectsNoopCommandsAcrossCommandE2EAndMutationWithoutCachingOrInflatingDone(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	write(t, f.dir, "e2e/features/home.feature", "Feature: home\n")
	commit(t, f.dir, "feature")

	in := f.input(t)
	in.Features = map[string]string{"e2e/features/home.feature": "Feature: home\n"}
	in.Commands.Lint = []string{"true"}
	in.Commands.Typecheck = []string{"sh", "-c", ":"}
	in.Commands.Unit = []string{"env", "CI=1", "/usr/bin/true"}
	in.Commands.E2E = []string{"bash", "-lc", "true; exit 0"}
	in.Commands.Mutate = []string{"sh", "-ec", ": && true", "{mutate}"}

	first, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}

	if !first.Passed() || first.Verdict != record.Pass {
		t.Fatalf("expected noop steps to remain non-blocking pass, got verdict=%s findings=%+v", first.Verdict, first.Findings)
	}
	if len(first.Blocking()) != 0 {
		t.Fatalf("expected zero blocking findings, got %+v", first.Blocking())
	}

	noopSteps := []string{qc.StepLint, qc.StepTypecheck, qc.StepUnit, qc.StepE2E, qc.StepMutation}
	for _, name := range noopSteps {
		s1 := step(t, first, name)
		s2 := step(t, second, name)
		if s1.Coverage != record.CoverageNoopTrue || s1.Status != qc.StatusPassed || s1.Evidence.Path == "" {
			t.Errorf("first %s = %+v, want passed/noop-true with evidence", name, s1)
		}
		if s2.Coverage != record.CoverageNoopTrue || s2.Cached {
			t.Errorf("second %s = %+v, want noop-true and never cached", name, s2)
		}
	}
	if got := step(t, first, qc.StepBuild).Coverage; got != record.CoverageRan {
		t.Fatalf("build coverage = %q, want ran", got)
	}

	var unitNotes []record.Finding
	for _, fd := range first.Findings {
		if fd.Rule == "qc-noop-unit" {
			unitNotes = append(unitNotes, fd)
		}
	}
	if len(unitNotes) != 1 || unitNotes[0].Severity != record.Note {
		t.Fatalf("expected one non-blocking qc-noop-unit note finding, got %+v", first.Findings)
	}

	reports, err := f.home.Reports(req)
	if err != nil || len(reports) != 2 {
		t.Fatalf("reports = %d, err=%v", len(reports), err)
	}
	rep := reports[0]
	if len(rep.Evidence) != 9 {
		t.Fatalf("expected 9 evidence blobs (including noop steps), got %d", len(rep.Evidence))
	}
	for _, name := range noopSteps {
		if slices.Contains(rep.Done, name+" passed") {
			t.Errorf("rep.Done must not contain unqualified %q: %v", name+" passed", rep.Done)
		}
		if !slices.ContainsFunc(rep.NotDone, func(line string) bool {
			return strings.Contains(line, name) && strings.Contains(line, "no-op")
		}) {
			t.Errorf("rep.NotDone missing explicit warning for %s: %v", name, rep.NotDone)
		}
	}
	if !slices.Contains(rep.Done, "build passed") {
		t.Errorf("rep.Done missing real build passed: %v", rep.Done)
	}

	events, err := f.home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	var covMap map[string]any
	for _, ev := range events {
		if ev.Type == record.EvRoleReport {
			covMap, _ = ev.Detail["check_coverage"].(map[string]any)
		}
	}
	if covMap["unit"] != string(record.CoverageNoopTrue) || covMap["build"] != string(record.CoverageRan) {
		t.Fatalf("unexpected event check_coverage: %+v", covMap)
	}
	if problems := f.home.Verify(req); len(problems) != 0 {
		t.Fatalf("record verify failed: %v", problems)
	}
}

func TestQCSkippedUnitOmitsLimitAndMarksCoverageSkipped(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 2\n")
	commit(t, f.dir, "feature")

	in := f.input(t)
	in.Commands.Unit = nil
	res, err := qc.Run(in)
	if err != nil || !res.Passed() {
		t.Fatalf("qc.Run: err=%v res=%+v", err, res)
	}
	u := step(t, res, qc.StepUnit)
	if u.Status != qc.StatusSkipped || u.Coverage != record.CoverageSkipped {
		t.Fatalf("expected skipped unit step, got %+v", u)
	}
	reports, err := f.home.Reports(req)
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports = %d, err=%v", len(reports), err)
	}
	for _, line := range reports[0].Did {
		if strings.HasPrefix(line, "unit:") && strings.Contains(line, "(limit ") {
			t.Fatalf("skipped unit step must not include unit limit in Did: %q", line)
		}
	}
}
