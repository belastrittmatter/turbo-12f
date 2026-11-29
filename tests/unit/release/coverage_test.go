package release_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

func TestReleaseGateTextSurfacesIncompleteCheckCoverageAndPassesProseCheck(t *testing.T) {
	t.Parallel()
	l := release.LedgerOf(recordtest.New(t), "bakery-blog")
	checks := release.Checks{
		Tree:   tree,
		Commit: "deadbeef1234",
		Checks: []release.Check{
			{
				Name:    "full E2E and the build",
				Verdict: string(record.Pass),
				Checks: []record.CheckResult{
					{Name: "build", Status: "passed", Coverage: record.CoverageRan},
					{Name: "unit", Status: "passed", Coverage: record.CoverageNoopTrue},
					{Name: "lint", Status: "passed", Coverage: record.CoverageNoopTrue},
					{Name: "unit", Status: "passed", Coverage: record.CoverageNoopTrue},
					{Name: "e2e", Status: "skipped", Coverage: record.CoverageSkipped},
				},
			},
			{
				Name:    "deploy dry-run",
				Verdict: string(record.Pass),
				Checks: []record.CheckResult{
					{Name: "deploy-dry-run", Status: "passed", Coverage: record.CoverageNoopTrue},
				},
			},
		},
	}
	if !checks.Pass() {
		t.Fatal("Checks.Pass() must remain unchanged when verdicts pass")
	}
	if err := l.SaveChecks(checks); err != nil {
		t.Fatal(err)
	}
	loaded, ok, err := l.LoadChecks(tree)
	if err != nil || !ok || len(loaded.Checks[0].Checks) != 5 {
		t.Fatalf("LoadChecks ok=%v err=%v loaded=%+v", ok, err, loaded)
	}

	text := release.GateText(release.GateResult{Green: true, Tree: tree}, &loaded)
	for _, want := range []string{
		"check coverage: 1 of 5 ran, 3 noop-true (lint, unit), 1 skipped (e2e)",
		"Warning: unit check is a no-op, so unit tests did not verify behavior.",
		"check coverage: 0 of 1 ran, 1 noop-true (deploy-dry-run)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("GateText missing %q:\n%s", want, text)
		}
	}
	if hits, err := deslop.CheckProse("release-pr-body.md", text); err != nil || len(hits) != 0 {
		t.Fatalf("GateText triggered prose hits %+v (err=%v):\n%s", hits, err, text)
	}

	clean := release.Checks{
		Tree: tree,
		Checks: []release.Check{{
			Name:    "full E2E and the build",
			Verdict: string(record.Pass),
			Checks: []record.CheckResult{
				{Name: "build", Status: "passed", Coverage: record.CoverageRan},
				{Name: "unit", Status: "passed", Coverage: record.CoverageRan},
			},
		}},
	}
	cleanText := release.GateText(release.GateResult{Green: true, Tree: tree}, &clean)
	if strings.Contains(cleanText, "check coverage:") || strings.Contains(cleanText, "Warning:") {
		t.Fatalf("100%% coverage should not emit coverage warnings:\n%s", cleanText)
	}
}
