package rollup_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func TestScorecardForegroundsOutcomesAndCreatesGuardrailOnRecurringEscapedDefects(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	for i, reqID := range []string{"r-esc-1", "r-esc-2"} {
		if _, err := h.Create(reqID, map[string]any{"title": "Bug fix " + reqID}); err != nil {
			t.Fatal(err)
		}
		for _, ev := range []record.Event{
			{Type: record.EvProjectBound, Detail: map[string]any{"repo": "/p/app"}},
			{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
				"id": "t1", "title": "Fix null body", "type": "bug", "parent": "",
				"severity": "sev-2", "criteria": []any{reqID + "-REQ-001"},
			}},
			{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
			{Lane: orchestrator.ReleaseLane, Type: record.EvStepDone, Step: orchestrator.Release, Detail: map[string]any{"by": "orchestrator"}},
		} {
			if _, err := h.Append(reqID, ev); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := h.WriteDecision(record.Decision{
			Request: reqID, Lane: "t1", Kind: "cause-class",
			Question: "Why did this escape?", Options: []string{"missing-validation", "other"},
			Choice: "missing-validation", Reason: "Boundary guard omitted.", By: "factory:analyzer",
		}); err != nil {
			t.Fatal(err)
		}
		_ = i
	}

	now := time.Now()
	view, err := rollup.ScoreView(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.Dir, "proposals")); !os.IsNotExist(err) {
		t.Fatalf("ScoreView must remain read-only, proposals err=%v", err)
	}
	if view.EscapedDefects != 2 || len(view.Proposals) != 1 || view.Proposals[0].Kind != "guardrail-escaped-defect" {
		t.Fatalf("expected 1 in-memory escaped defect proposal from ScoreView, got %+v", view)
	}

	rendered := view.Render()
	outIdx := strings.Index(rendered, "Outcomes (Manifesto #19):")
	volIdx := strings.Index(rendered, "Model use (volume):")
	if outIdx < 0 || volIdx < 0 || outIdx > volIdx {
		t.Fatalf("outcomes must precede model volume in Scorecard.Render():\n%s", rendered)
	}

	saved, err := rollup.Score(h, 30*24*time.Hour, now)
	if err != nil || len(saved.Proposals) != 1 {
		t.Fatalf("Score failed or dropped escaped proposal: %v %+v", err, saved)
	}
	gProps, gErrs, err := deslop.GuardrailProposals(h)
	if err != nil || len(gErrs) != 0 || len(gProps) != 1 {
		t.Fatalf("expected persisted escaped-defect guardrail proposal, got props=%+v errs=%v err=%v", gProps, gErrs, err)
	}

	if err := os.WriteFile(filepath.Join(h.Dir, "proposals", "guardrail-bad.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := rollup.ScoreDataOf(h, 30*24*time.Hour, now)
	if err != nil || len(data.ProposalErrors) == 0 {
		t.Fatalf("expected ScoreDataOf to expose proposalErrors on corrupt proposal JSON, got %+v err=%v", data.ProposalErrors, err)
	}
}

func TestBriefAndScorecardPreserveCodeReviewOverMergePolicyAndExcludeSplitLanes(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const reqID = "r-f1"
	if _, err := h.Create(reqID, map[string]any{"title": "Policy vs code review"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Split parent"}},
		{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{"into": []string{"t1-1", "t1-2"}}},
		{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1-1", "title": "Part 1", "parent": "t1"}},
		{Lane: "t1-2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1-2", "title": "Part 2", "parent": "t1"}},
	} {
		if _, err := h.Append(reqID, ev); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	for _, r := range []record.RoleReport{
		{
			Role: "code-review", Request: reqID, Lane: "t1", Step: orchestrator.CodeReview, Verdict: record.Fail,
			Findings: []record.Finding{{ID: "stale-split", Severity: record.ShouldFix, Rule: "lean-dead-code", Path: "src/split.ts", Message: "stale split finding"}},
			Started:  now.Add(-4 * time.Minute), Ended: now.Add(-3 * time.Minute),
		},
		{
			Role: "code-review", Request: reqID, Lane: "t1-1", Step: orchestrator.CodeReview, Verdict: record.Pass,
			Findings: []record.Finding{{ID: "cr-lean", Severity: record.ShouldFix, Rule: "lean-speculative", Path: "src/app.ts", Message: "speculative abstraction"}},
			Started:  now.Add(-3 * time.Minute), Ended: now.Add(-2 * time.Minute),
		},
		{
			Role: "code-review", Request: reqID, Lane: "t1-1", Step: orchestrator.Policy, Verdict: record.Pass,
			Started: now.Add(-2 * time.Minute), Ended: now.Add(-time.Minute),
		},
		{
			Role: "code-review", Request: reqID, Lane: "t1-2", Step: orchestrator.CodeReview, Verdict: record.Fail,
			Findings: []record.Finding{{ID: "cr-block", Severity: record.Blocking, Rule: "correctness", Path: "src/b.ts", Message: "missing check"}},
			Started:  now.Add(-2 * time.Minute), Ended: now.Add(-time.Minute),
		},
		{
			Role: "code-review", Request: reqID, Lane: "t1-2", Step: orchestrator.Policy, Verdict: record.Pass,
			Started: now.Add(-time.Minute), Ended: now,
		},
		{
			Role: "devops", Request: reqID, Lane: "t1-1", Step: orchestrator.DeployDryRun, Verdict: record.Pass,
			Started: now.Add(-time.Minute), Ended: now,
		},
		{
			Role: "devops", Request: reqID, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Verdict: record.Blocked,
			Started: now.Add(-time.Minute), Ended: now,
		},
	} {
		r.Did = []string{"Ran step"}
		r.Next = "Next"
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}

	brief, err := rollup.BriefOf(h, reqID)
	if err != nil {
		t.Fatal(err)
	}
	if brief.Outcomes.AdvisorySlopCount != 1 || brief.Focus.SlopTotal != 1 || len(brief.Focus.Slop) != 1 || brief.Focus.Slop[0].Rule != "lean-speculative" {
		t.Fatalf("expected lean-speculative preserved and split finding excluded, got outcomes=%+v focus=%+v", brief.Outcomes, brief.Focus)
	}
	gateStatus := map[string]string{}
	for _, g := range brief.Gates {
		gateStatus[g.Name] = g.Status
	}
	if gateStatus["Code review"] != "failed" {
		t.Fatalf("expected Code review gate failed from code-review step, got %+v", brief.Gates)
	}
	if gateStatus["Release checks"] != "blocked" {
		t.Fatalf("expected Release checks gate blocked from release step, got %+v", brief.Gates)
	}

	sc, err := rollup.ScoreView(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if sc.AdvisorySlop != 1 {
		t.Fatalf("expected ScoreView AdvisorySlop=1, got %d", sc.AdvisorySlop)
	}
}

func TestScoreDoesNotOverwriteSlopPromotionOrDemotionProposalActions(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	promoteName := deslop.GuardrailName("recurring", "DS-A3-swallowed-error")
	demoteName := deslop.GuardrailName(deslop.ActionDemote, "DS-A1-placeholder")
	if err := deslop.SaveGuardrailProposal(h, promoteName, deslop.GuardrailProposal{
		Name: promoteName, Kind: "guardrail-slop", Rule: "DS-A3-swallowed-error", Action: deslop.ActionPromote,
		Manifesto: []string{"#21", "#6"}, Hits: 4, Runs: 3, Propose: "Promote DS-A3", Status: deslop.StatusProposed,
		Written: now, Evidence: []string{"r-1", "r-2", "r-3"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := deslop.SaveGuardrailProposal(h, demoteName, deslop.GuardrailProposal{
		Name: demoteName, Kind: "guardrail-slop", Rule: "DS-A1-placeholder", Action: deslop.ActionDemote,
		Manifesto: []string{"#21"}, Hits: 10, Runs: 3, Propose: "Demote DS-A1", Status: deslop.StatusProposed,
		Written: now, Evidence: []string{"r-1", "r-2", "r-3"},
	}); err != nil {
		t.Fatal(err)
	}

	for _, reqID := range []string{"r-esc-a", "r-esc-b"} {
		if _, err := h.Create(reqID, map[string]any{"title": "Bug " + reqID}); err != nil {
			t.Fatal(err)
		}
		for _, ev := range []record.Event{
			{Type: record.EvProjectBound, Detail: map[string]any{"repo": "/p/app"}},
			{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Fix bug", "type": "bug", "parent": "", "severity": "sev-2"}},
		} {
			if _, err := h.Append(reqID, ev); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := h.WriteDecision(record.Decision{
			Request: reqID, Lane: "t1", Kind: "cause-class", Question: "Why?", Options: []string{"missing-validation"},
			Choice: "missing-validation", Reason: "Missing check", By: "factory:analyzer",
		}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := rollup.Score(h, 30*24*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	props, errs, err := deslop.GuardrailProposals(h)
	if err != nil || len(errs) != 0 {
		t.Fatalf("GuardrailProposals err=%v errs=%v", err, errs)
	}
	if props[promoteName].Action != deslop.ActionPromote {
		t.Fatalf("expected %s to keep action %q, got %q", promoteName, deslop.ActionPromote, props[promoteName].Action)
	}
	if props[demoteName].Action != deslop.ActionDemote {
		t.Fatalf("expected %s to keep action %q, got %q", demoteName, deslop.ActionDemote, props[demoteName].Action)
	}
	escapedName := deslop.GuardrailName("escaped", "missing-validation")
	if props[escapedName].Action != deslop.ActionAddGuard {
		t.Fatalf("expected %s persisted with %q, got %+v", escapedName, deslop.ActionAddGuard, props[escapedName])
	}
}

func TestPlainChecksAllActiveLanesForDeslopCompletionAndOpenFindings(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		reports     []record.RoleReport
		splitLane   string
		wantCaution bool
		wantZero    bool
	}{
		{
			name: "earlier lane incomplete masked by later clean lane",
			reports: []record.RoleReport{
				{Role: "deslop", Lane: "t1", Step: "deslop", Verdict: record.Pass, NotDone: []string{"The five-minute agent pass ended without an answer (timeout); its patterns went unchecked this time (Manifesto #15)."}},
				{Role: "deslop", Lane: "t2", Step: "deslop", Verdict: record.Pass},
			},
			wantCaution: true,
		},
		{
			name: "earlier lane open findings masked by later clean lane",
			reports: []record.RoleReport{
				{Role: "deslop", Lane: "t1", Step: "deslop", Verdict: record.Pass, Findings: []record.Finding{{ID: "f1", Severity: record.ShouldFix, Rule: "DS-A4-additive-workaround", Message: "workaround"}}},
				{Role: "deslop", Lane: "t2", Step: "deslop", Verdict: record.Pass},
			},
		},
		{
			name: "earlier lane failed masked by later clean lane",
			reports: []record.RoleReport{
				{Role: "deslop", Lane: "t1", Step: "deslop", Verdict: record.Fail, Findings: []record.Finding{{ID: "f1", Severity: record.Blocking, Rule: "DS-A3-swallowed-error", Message: "empty catch"}}},
				{Role: "deslop", Lane: "t2", Step: "deslop", Verdict: record.Pass},
			},
			wantCaution: true,
		},
		{
			name:      "split lane ignored and retried lane clean",
			splitLane: "t1",
			reports: []record.RoleReport{
				{Role: "deslop", Lane: "t1-1", Step: "deslop", Verdict: record.Blocked, NotDone: []string{"The five-minute agent pass failed to run (boom)."}},
				{Role: "deslop", Lane: "t1-1", Step: "deslop", Verdict: record.Pass},
				{Role: "deslop", Lane: "t2", Step: "deslop", Verdict: record.Pass},
				{Role: "deslop", Lane: "t1", Step: "deslop", Verdict: record.Pass, NotDone: []string{"The five-minute agent pass ended without an answer (timeout)."}},
			},
			wantZero: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, err := record.Open(filepath.Join(t.TempDir(), "home"))
			if err != nil {
				t.Fatal(err)
			}
			const reqID = "r-plain"
			if _, err := h.Create(reqID, map[string]any{"title": "Multi lane"}); err != nil {
				t.Fatal(err)
			}
			if tc.splitLane != "" {
				if _, err := h.Append(reqID, record.Event{Lane: tc.splitLane, Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": tc.splitLane, "title": "Split"}}); err != nil {
					t.Fatal(err)
				}
				if _, err := h.Append(reqID, record.Event{Lane: tc.splitLane, Type: orchestrator.EvLaneSplit, Detail: map[string]any{"into": []string{"t1-1"}}}); err != nil {
					t.Fatal(err)
				}
			}
			for _, r := range tc.reports {
				r.Request = reqID
				r.Did = []string{"Ran deslop"}
				r.Next = "Code review"
				if _, err := h.WriteReport(r); err != nil {
					t.Fatal(err)
				}
			}
			plain, err := rollup.Plain(h, reqID)
			if err != nil {
				t.Fatal(err)
			}
			hasCaution := strings.Contains(plain, "- Caution: part of the slop check did not finish this time.")
			hasZero := strings.Contains(plain, "- The slop check finished with zero open findings.")
			if hasCaution != tc.wantCaution || hasZero != tc.wantZero {
				t.Fatalf("%s: caution=%v (want %v), zero=%v (want %v)\n%s", tc.name, hasCaution, tc.wantCaution, hasZero, tc.wantZero, plain)
			}
		})
	}
}

func TestBriefAndScorecardClearSupersededWarningsAndSeparateProposalErrors(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const reqID = "r-f7"
	if _, err := h.Create(reqID, map[string]any{"title": "Warnings"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Split"}},
		{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{"into": []string{"t1-1"}}},
		{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1-1", "title": "Retried", "parent": "t1"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t2", "title": "Active warning"}},
	} {
		if _, err := h.Append(reqID, ev); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	for _, r := range []record.RoleReport{
		{Role: "deslop", Request: reqID, Lane: "t1", Step: "deslop", Verdict: record.Pass,
			NotDone: []string{"The five-minute agent pass ended without an answer (split timeout).", "Guardrail proposal record problem: stale split"},
			Started: now.Add(-5 * time.Minute), Ended: now.Add(-4 * time.Minute)},
		{Role: "deslop", Request: reqID, Lane: "t1-1", Step: "deslop", Verdict: record.Pass,
			NotDone: []string{"The five-minute agent pass failed to run (attempt 1); its patterns went unchecked this time (Manifesto #15).", "Guardrail proposal record problem: attempt 1"},
			Started: now.Add(-4 * time.Minute), Ended: now.Add(-3 * time.Minute)},
		{Role: "deslop", Request: reqID, Lane: "t1-1", Step: "deslop", Verdict: record.Pass,
			Did:     []string{"Attempt 2 succeeded"},
			Started: now.Add(-3 * time.Minute), Ended: now.Add(-2 * time.Minute)},
		{Role: "deslop", Request: reqID, Lane: "t2", Step: "deslop", Verdict: record.Pass,
			NotDone: []string{"The five-minute agent pass ended without an answer (t2 timeout); its patterns went unchecked this time (Manifesto #15)."},
			Started: now.Add(-2 * time.Minute), Ended: now.Add(-time.Minute)},
		{Role: "devops", Request: reqID, Lane: orchestrator.ReleaseLane, Step: orchestrator.Release, Verdict: record.Pass,
			NotDone: []string{
				"The five-minute agent pass ended without an answer (t2 timeout); its patterns went unchecked this time (Manifesto #15).",
				"Guardrail proposal warning: parse guardrail-bad.json: invalid",
			},
			Started: now.Add(-time.Minute), Ended: now},
	} {
		r.Did = []string{"Ran step"}
		r.Next = "Next"
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}

	brief, err := rollup.BriefOf(h, reqID)
	if err != nil {
		t.Fatal(err)
	}
	if len(brief.Warnings) != 1 || !strings.Contains(brief.Warnings[0], "t2 timeout") {
		t.Fatalf("expected only active t2 timeout warning, got %+v", brief.Warnings)
	}
	if len(brief.ProposalErrors) != 0 {
		t.Fatalf("expected echoed release/superseded proposal errors excluded, got %+v", brief.ProposalErrors)
	}
	sc, err := rollup.ScoreView(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.ProposalErrors) != 0 {
		t.Fatalf("expected ScoreView ProposalErrors empty, got %+v", sc.ProposalErrors)
	}
}

func TestScoreDataMarksUnpersistedEscapedGuardrailProposalsAsPreview(t *testing.T) {
	t.Parallel()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	for _, reqID := range []string{"r-prev-1", "r-prev-2"} {
		if _, err := h.Create(reqID, map[string]any{"title": "Bug " + reqID}); err != nil {
			t.Fatal(err)
		}
		for _, ev := range []record.Event{
			{Type: record.EvProjectBound, Detail: map[string]any{"repo": "/p/app"}},
			{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Fix bug", "type": "bug", "parent": "", "severity": "sev-2"}},
		} {
			if _, err := h.Append(reqID, ev); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := h.WriteDecision(record.Decision{
			Request: reqID, Lane: "t1", Kind: "cause-class", Question: "Why?", Options: []string{"missing-validation"},
			Choice: "missing-validation", Reason: "Missing check", By: "factory:analyzer",
		}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	data, err := rollup.ScoreDataOf(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Proposals []struct {
			Name    string `json:"name"`
			Preview bool   `json:"preview"`
		} `json:"proposals"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Proposals) != 1 || !decoded.Proposals[0].Preview {
		t.Fatalf("expected unpersisted proposal marked preview=true, got %+v", decoded.Proposals)
	}

	if _, err := rollup.Score(h, 30*24*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	after, err := rollup.ScoreDataOf(h, 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	rawAfter, err := json.Marshal(after)
	if err != nil {
		t.Fatal(err)
	}
	decoded.Proposals = nil
	if err := json.Unmarshal(rawAfter, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Proposals) != 1 || decoded.Proposals[0].Preview {
		t.Fatalf("expected persisted proposal marked preview=false, got %+v", decoded.Proposals)
	}
}
