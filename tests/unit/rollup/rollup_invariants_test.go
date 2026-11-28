package rollup_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func openHome(t *testing.T) record.Home {
	t.Helper()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestARuleIsProposedForMergingWithoutWaitingOnlyAfterTwentyDecisionsAndOverNinetyFivePercentApproved(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		approved, sentBack int
		proposed           bool
	}{
		{20, 0, true},
		{19, 0, false},
		{19, 1, false},
		{39, 1, true},
	} {
		h := openHome(t)
		events := []record.Event{{Lane: "t1", Type: mergepolicy.EvMatch, Detail: map[string]any{"rule": "auth"}}}
		for range tc.approved {
			events = append(events, record.Event{Lane: "t1", Type: mergepolicy.EvApproval, Detail: map[string]any{"rule": "auth"}})
		}
		for range tc.sentBack {
			events = append(events, record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{"from": orchestrator.Policy, "kind": "retry-token"}})
		}
		request(t, h, "r-1", "/p/bakery", events...)
		sc, err := rollup.ScoreView(h, 30*24*time.Hour, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if got := len(sc.Proposals) == 1 && sc.Proposals[0].Kind == "merge-policy-auth"; got != tc.proposed || (!tc.proposed && len(sc.Proposals) != 0) {
			t.Errorf("%d approved and %d sent back: proposals %+v, want proposed=%v", tc.approved, tc.sentBack, sc.Proposals, tc.proposed)
		}
	}
}

func TestOnlyTheLatestOutcomeOfADecisionCountsTowardsAProposal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		first, last string
		proposed    bool
		outcomes    int
	}{
		{rollup.Bad, rollup.Good, false, 0},
		{rollup.Good, rollup.Bad, true, 10},
	} {
		h := openHome(t)
		for i := range 10 {
			req := fmt.Sprintf("r-20261101-0000%02d-0001", i)
			var events []record.Event
			for _, v := range []string{tc.first, tc.last} {
				events = append(events, record.Event{Lane: "t1", Role: "outcomes", Type: rollup.EvOutcome,
					Detail: map[string]any{"decision": "d1", "kind": "route", "value": v, "why": "w"}})
			}
			request(t, h, req, "/p/bakery", events...)
		}
		sc, err := rollup.ScoreView(h, 30*24*time.Hour, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if got := len(sc.Proposals) == 1; got != tc.proposed || len(sc.Outcomes) != tc.outcomes {
			t.Errorf("%s then %s: proposals %+v outcomes %d", tc.first, tc.last, sc.Proposals, len(sc.Outcomes))
		}
	}
}

func TestTheSameStopCountsOnceWhateverFollowsItsFirstClause(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	request(t, h, "r-1", "/p/bakery",
		record.Event{Lane: "t1", Type: record.EvProblem, Detail: map[string]any{"reason": "the Engineer asked who approves comments: for the blog"}},
		record.Event{Lane: "t2", Type: record.EvProblem, Detail: map[string]any{"reason": "the Engineer asked who approves comments: for the shop"}},
		record.Event{Type: record.EvRequestBlocked, Detail: map[string]any{"reason": "the Engineer asked who approves comments: again"}})
	sc, err := rollup.ScoreView(h, 30*24*time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Escalated) != 1 || sc.Escalated["the Engineer asked who approves comments"] != 3 {
		t.Fatalf("escalations %v: want one cause counted three times", sc.Escalated)
	}
}

func TestAReportWithNoEndedAddsNoWorkTime(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	ended := time.Now().Add(-time.Hour)
	for _, r := range []record.RoleReport{
		{Role: "engineer", Lane: "a", Step: "engineer", Started: ended.Add(-100 * time.Second), Ended: ended, Cost: record.Cost{Seconds: 100}},
		{Role: "qc", Lane: "a", Step: "qc", Cost: record.Cost{Seconds: 500}},
	} {
		r.Request, r.Verdict, r.Next, r.Did = "r-1", record.Pass, "Merge", []string{"Worked."}
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}
	p, err := rollup.ProgressOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if p.Spend.Seconds != 100 {
		t.Errorf("work time %v s, want 100: a report with no end has no place on the clock", p.Spend.Seconds)
	}
}

func TestTheCatchRateIsMinusOneWhenNothingWasFoundOrReported(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	request(t, h, "r-1", "/p/bakery")
	q, err := rollup.QualityOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if q.CatchRate != -1 {
		t.Fatalf("catch rate %v with nothing found or reported", q.CatchRate)
	}
	detailed, err := rollup.Detailed(h, "r-1")
	if err != nil || !strings.Contains(detailed, "no bugs found or reported yet") {
		t.Fatalf("%v\n%s", err, detailed)
	}
}

func TestAcceptanceLeavesOutALaneThatIsNotPlannedYet(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(analyzer.Plan{Criteria: []analyzer.Mapping{{ID: "BLOG-SC-001", Name: "Newest first", Tier: "e2e", Test: "posts.spec"}}})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := h.Blob("r-1", "plans/t1.json", data)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Posts"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comments"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"by": "orchestrator", "plan": ref.Path, "plan_sha256": ref.SHA256}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := rollup.Acceptance(h, "r-1")
	if err != nil {
		t.Fatalf("a lane with no plan broke the trace: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != "BLOG-SC-001" || rows[0].Lane != "t1" {
		t.Fatalf("rows %+v: want only the planned lane's scenario", rows)
	}
}

func TestTheBugBashTallyCountsTheLatestResultOfEachStep(t *testing.T) {
	t.Parallel()
	uat := func(step float64, result string) record.Event {
		return record.Event{Type: record.EvUATResult, Detail: map[string]any{"step": step, "result": result}}
	}
	pass, fail, bugs := rollup.BugBashTally([]record.Event{
		uat(1, "fail"), uat(1, "pass"), uat(2, "fail"), uat(2, "pass"), uat(3, "pass"), uat(3, "fail"),
		{Type: record.EvBugReported, Detail: map[string]any{"request": "r-b"}},
	})
	if pass != 2 || fail != 1 || bugs != 1 {
		t.Fatalf("pass %d fail %d bugs %d, want 2, 1, 1", pass, fail, bugs)
	}
}

func TestAnEventRowShowsOnlyTheDetailsAPersonMaySee(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	if _, err := h.Append("r-1", record.Event{Lane: "t3", Type: orchestrator.EvSendBack, Detail: map[string]any{
		"from": "code-review", "kind": "retry-token", "resume": "INTERNAL-PROMPT-TEXT", "plan": "plans/secret.json"}}); err != nil {
		t.Fatal(err)
	}
	rows, _, err := rollup.EventRows(h, "r-1", "t3", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, r := range rows {
		if r.Type != orchestrator.EvSendBack {
			continue
		}
		seen = true
		if r.Detail != "kind=retry-token from=code-review" {
			t.Errorf("detail %q: want only the details the markdown views already show", r.Detail)
		}
	}
	if !seen {
		t.Fatal("the send-back is not listed")
	}
}

func TestALaneSummaryStepRowIsOneLineWhateverItsDidHolds(t *testing.T) {
	t.Parallel()
	h := openHome(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("r-1", record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Posts"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteReport(record.RoleReport{Role: "code-review", Request: "r-1", Lane: "t1", Step: "code-review", Verdict: record.Pass,
		Did: []string{"Read the diff.", "Checked the home page\nand the post page | both"}, Next: "Merge"}); err != nil {
		t.Fatal(err)
	}
	summary, err := rollup.LaneSummary(h, "r-1", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "| code-review/code-review | pass | 0 | Checked the home page and the post page / both |\n") {
		t.Fatalf("the step row is not one table row:\n%s", summary)
	}
}
