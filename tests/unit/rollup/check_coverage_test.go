package rollup_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func TestRollupOmitsCheckCoverageOnLegacyReportsWithoutExtraWarnings(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const reqID = "r-legacy"
	if _, err := h.Create(reqID, map[string]any{"title": "Legacy"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := h.WriteReport(record.RoleReport{
		Role: "qc", Request: reqID, Lane: "t1", Step: "static", Verdict: record.Pass,
		Did: []string{"Ran qc"}, Next: "Deslop", Started: now.Add(-time.Minute), Ended: now,
	}); err != nil {
		t.Fatal(err)
	}

	brief, err := rollup.BriefOf(h, reqID)
	if err != nil {
		t.Fatal(err)
	}
	if brief.CheckCoverage != nil || len(brief.Warnings) != 0 {
		t.Fatalf("legacy brief must omit CheckCoverage and extra warnings: %+v", brief)
	}
	rawBrief, err := json.Marshal(brief)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawBrief), "checkCoverage") {
		t.Fatalf("legacy brief JSON must omit checkCoverage: %s", rawBrief)
	}

	sc, err := rollup.ScoreView(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if sc.CheckCoverage != nil || len(sc.CoverageWarnings) != 0 {
		t.Fatalf("legacy scorecard must omit CheckCoverage and CoverageWarnings: %+v", sc)
	}
	if strings.Contains(sc.Render(), "Check coverage") {
		t.Fatalf("legacy Scorecard.Render must not mention Check coverage:\n%s", sc.Render())
	}

	data, err := rollup.ScoreDataOf(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	rawData, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawData), "checkCoverage") || strings.Contains(string(rawData), "coverageWarnings") {
		t.Fatalf("legacy ScoreData JSON must omit coverage fields: %s", rawData)
	}
}

func TestRollupShowsCleanFullCoverageWithZeroWarnings(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const reqID = "r-full-cov"
	if _, err := h.Create(reqID, map[string]any{"title": "Full coverage"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, rep := range []record.RoleReport{
		{
			Role: "devops", Request: reqID, Step: "project-gate", Verdict: record.Pass,
			Did:     []string{"Ran gate"},
			Checks:  []record.CheckResult{{Name: "build", Status: "passed", Coverage: record.CoverageRan}, {Name: "unit", Status: "passed", Coverage: record.CoverageRan}},
			Next:    "Run",
			Started: now.Add(-2 * time.Minute), Ended: now.Add(-time.Minute),
		},
		{
			Role: "qc", Request: reqID, Lane: "t1", Step: "static", Verdict: record.Pass,
			Did:     []string{"Ran qc"},
			Checks:  []record.CheckResult{{Name: "build", Status: "passed", Coverage: record.CoverageRan}, {Name: "unit", Status: "passed", Coverage: record.CoverageRan}, {Name: "e2e", Status: "passed", Coverage: record.CoverageRan}},
			Next:    "Deslop",
			Started: now.Add(-time.Minute), Ended: now,
		},
	} {
		if _, err := h.WriteReport(rep); err != nil {
			t.Fatal(err)
		}
	}

	brief, err := rollup.BriefOf(h, reqID)
	if err != nil {
		t.Fatal(err)
	}
	if brief.CheckCoverage == nil || brief.CheckCoverage.Ran != 5 || brief.CheckCoverage.NoopTrue != 0 || brief.CheckCoverage.Skipped != 0 || brief.CheckCoverage.UnitNoop {
		t.Fatalf("unexpected CheckCoverage: %+v", brief.CheckCoverage)
	}
	if len(brief.Warnings) != 0 {
		t.Fatalf("expected zero warnings for 100%% coverage, got %v", brief.Warnings)
	}
	rendered := rollup.RenderReviewBrief(brief)
	if !strings.Contains(rendered, "Check coverage: 100% (5 of 5 checks ran)") {
		t.Fatalf("rendered brief missing clean 100%% coverage line:\n%s", rendered)
	}
	if hits, perr := deslop.CheckProse("release-pr-body.md", rendered); perr != nil || len(hits) != 0 {
		t.Fatalf("RenderReviewBrief triggered prose hits %+v (err=%v):\n%s", hits, perr, rendered)
	}

	sc, err := rollup.ScoreView(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if sc.CheckCoverage == nil || sc.CheckCoverage.Ran != 5 || len(sc.CoverageWarnings) != 0 {
		t.Fatalf("unexpected scorecard coverage: %+v warnings=%v", sc.CheckCoverage, sc.CoverageWarnings)
	}
	scText := sc.Render()
	if !strings.Contains(scText, "Check coverage: 100% (5 of 5 checks ran).") || strings.Contains(scText, "Check coverage warnings") {
		t.Fatalf("unexpected Scorecard.Render output:\n%s", scText)
	}
}

func TestRollupQualifiesNoopChecksExcludesSplitAndEchoedReleaseWarnings(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const reqID = "r-noop-cov"
	if _, err := h.Create(reqID, map[string]any{"title": "Adopted repo"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Split"}},
		{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{"into": []string{"t1-1"}}},
		{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1-1", "title": "Feature", "parent": "t1"}},
	} {
		if _, err := h.Append(reqID, ev); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	for _, rep := range []record.RoleReport{
		{
			Role: "qc", Request: reqID, Lane: "t1", Step: "static", Verdict: record.Pass,
			Did:    []string{"Stale split"},
			Checks: []record.CheckResult{{Name: "build", Status: "skipped", Coverage: record.CoverageSkipped}},
			Next:   "Deslop", Started: now.Add(-4 * time.Minute), Ended: now.Add(-3 * time.Minute),
		},
		{
			Role: "devops", Request: reqID, Step: "project-gate", Verdict: record.Pass,
			Did:     []string{"Ran gate"},
			NotDone: []string{"Project gate unit check is a no-op (true): no unit tests ran on the base commit."},
			Checks: []record.CheckResult{
				{Name: "build", Status: "passed", Coverage: record.CoverageRan},
				{Name: "unit", Status: "passed", Coverage: record.CoverageNoopTrue},
			},
			Next: "Run", Started: now.Add(-3 * time.Minute), Ended: now.Add(-2 * time.Minute),
		},
		{
			Role: "qc", Request: reqID, Lane: "t1-1", Step: "static", Verdict: record.Pass,
			Did: []string{"Ran qc"},
			Checks: []record.CheckResult{
				{Name: "build", Status: "passed", Coverage: record.CoverageRan},
				{Name: "lint", Status: "passed", Coverage: record.CoverageNoopTrue},
				{Name: "unit", Status: "passed", Coverage: record.CoverageNoopTrue},
				{Name: "e2e", Status: "skipped", Coverage: record.CoverageSkipped},
			},
			Next: "Deslop", Started: now.Add(-2 * time.Minute), Ended: now.Add(-time.Minute),
		},
		{
			Role: "devops", Request: reqID, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Verdict: record.Pass,
			Did:     []string{"Opened PR body"},
			NotDone: []string{"Project gate unit check is a no-op (true): no unit tests ran on the base commit."},
			Next:    "Merge", Started: now.Add(-time.Minute), Ended: now,
		},
	} {
		if _, err := h.WriteReport(rep); err != nil {
			t.Fatal(err)
		}
	}

	brief, err := rollup.BriefOf(h, reqID)
	if err != nil {
		t.Fatal(err)
	}
	if brief.CheckCoverage == nil || brief.CheckCoverage.Ran != 2 || brief.CheckCoverage.NoopTrue != 3 || brief.CheckCoverage.Skipped != 1 || !brief.CheckCoverage.UnitNoop {
		t.Fatalf("unexpected CheckCoverage: %+v", brief.CheckCoverage)
	}
	if !slices.Equal(brief.CheckCoverage.NoopSteps, []string{"lint", "unit"}) || !slices.Equal(brief.CheckCoverage.SkippedSteps, []string{"e2e"}) {
		t.Fatalf("unexpected step lists: %+v", brief.CheckCoverage)
	}
	var qcGate rollup.GateSummary
	for _, g := range brief.Gates {
		if g.Name == "QC checks" {
			qcGate = g
		}
	}
	if qcGate.Status != "incomplete" || !strings.Contains(qcGate.Detail, "no-op checks (lint, unit)") {
		t.Fatalf("expected QC gate incomplete with noop detail, got %+v", qcGate)
	}
	if len(brief.Warnings) != 1 || !strings.Contains(brief.Warnings[0], "Unit check uses a no-op command") {
		t.Fatalf("expected 1 deduplicated structured unit-noop warning (no duplicate prose scraping or release echo), got %+v", brief.Warnings)
	}
	rendered := rollup.RenderReviewBrief(brief)
	if hits, perr := deslop.CheckProse("release-pr-body.md", rendered); perr != nil || len(hits) != 0 {
		t.Fatalf("RenderReviewBrief triggered prose hits %+v (err=%v):\n%s", hits, perr, rendered)
	}

	sc, err := rollup.ScoreView(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if sc.CheckCoverage == nil || sc.CheckCoverage.NoopTrue != 3 || len(sc.CoverageWarnings) != 1 {
		t.Fatalf("unexpected scorecard coverage: %+v warnings=%v", sc.CheckCoverage, sc.CoverageWarnings)
	}
	if !strings.Contains(sc.Render(), "### Check coverage warnings") {
		t.Fatalf("Scorecard.Render missing coverage warnings section:\n%s", sc.Render())
	}

	data, err := rollup.ScoreDataOf(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if data.CheckCoverage == nil || !data.CheckCoverage.UnitNoop || len(data.CoverageWarnings) != 1 {
		t.Fatalf("unexpected ScoreData coverage: %+v warnings=%v", data.CheckCoverage, data.CoverageWarnings)
	}
}

func TestRollupNonUnitNoopAndRequiredSkippedWarnings(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const reqID = "r-lint-noop"
	if _, err := h.Create(reqID, map[string]any{"title": "Lint noop and unit skipped"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := h.WriteReport(record.RoleReport{
		Role: "qc", Request: reqID, Lane: "t1", Step: "static", Verdict: record.Pass,
		Did: []string{"Ran qc"},
		Checks: []record.CheckResult{
			{Name: "build", Status: "passed", Coverage: record.CoverageRan},
			{Name: "lint", Status: "passed", Coverage: record.CoverageNoopTrue},
			{Name: "unit", Status: "skipped", Coverage: record.CoverageSkipped},
			{Name: "e2e", Status: "skipped", Coverage: record.CoverageSkipped},
		},
		Next: "Deslop", Started: now.Add(-time.Minute), Ended: now,
	}); err != nil {
		t.Fatal(err)
	}

	brief, err := rollup.BriefOf(h, reqID)
	if err != nil {
		t.Fatal(err)
	}
	var qcGate rollup.GateSummary
	for _, g := range brief.Gates {
		if g.Name == "QC checks" {
			qcGate = g
		}
	}
	if qcGate.Status != "passed" || qcGate.Detail != "passed (1 run(s)) with no-op checks (lint)" {
		t.Fatalf("expected passed with qualified noop detail when unit not noop, got %+v", qcGate)
	}
	joined := strings.Join(brief.Warnings, "\n")
	if !strings.Contains(joined, "lint") || !strings.Contains(joined, "Required check(s) skipped: unit.") || strings.Contains(joined, "e2e") {
		t.Fatalf("unexpected warnings for lint-noop + required unit-skipped + optional e2e-skipped: %v", brief.Warnings)
	}
}
