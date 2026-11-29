package reports_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/retro"
)

func collectRetro(t *testing.T, home record.Home) retro.Data {
	t.Helper()
	data, err := retro.Collect(home)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRetroReportsTheMergeFailureRatePerProject(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeEvents(t, home, "demo",
		event{"tdd-integrated", map[string]any{"via": "merge", "unit": "U1"}},
		event{"tdd-integrated", map[string]any{"via": "merge", "unit": "U2"}},
		event{"tdd-integration-failed", map[string]any{"route": "own-tests", "unit": "U3"}},
		event{"tdd-integration-rerouted", map[string]any{"route": "scope-refused", "unit": "U3"}},
		event{"tdd-integrated", map[string]any{"via": "integration-green", "unit": "U3"}},
		event{"tdd-integration-conflict", map[string]any{"unit": "U4", "files": []any{"b.py"}}})
	data := collectRetro(t, home)
	want := map[string]int{"scope-refused": 1, "conflict": 1}
	got := data.Integration["/work/project"]
	if got == nil || got.Attempts != 4 || got.Failures != 2 || got.Rate != 0.5 || !reflect.DeepEqual(got.Routes, want) || len(data.Integration) != 1 {
		t.Fatalf("integration = %+v, want 2 of 4 by %v", data.Integration, want)
	}
	found := retro.Proposals(data, 3)
	kinds := 0
	for _, p := range found {
		if p.Kind == "integration" {
			kinds++
		}
	}
	if kinds != 1 {
		t.Errorf("proposals %v", found)
	}
	for _, p := range retro.Proposals(data, 5) {
		if p.Kind == "integration" {
			t.Errorf("a minimum of 5 still proposes %v", p)
		}
	}
	if text := retro.ReportText(home.Dir, data, found); !strings.Contains(text, "Lane merges in /work/project: 2 of 4 failed (50%)") {
		t.Errorf("retro:\n%s", text)
	}
}

func TestRetroWithoutLaneMergesHasNoIntegrationSection(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeEvents(t, home, "demo", event{"stopped", map[string]any{"reason": "x"}})
	data := collectRetro(t, home)
	if len(data.Integration) != 0 {
		t.Errorf("integration %v", data.Integration)
	}
	if text := retro.ReportText(home.Dir, data, nil); strings.Contains(text, "Lane merges") {
		t.Errorf("retro:\n%s", text)
	}
}

// reviewEvents are the events of a submitted review with these findings, its output stored as
// evidence under the hash the event names.
func reviewEvents(t *testing.T, home record.Home, task string, findings ...any) []event {
	t.Helper()
	output, _ := json.Marshal(map[string]any{"tool": "review", "args": map[string]any{"verdict": "blocked",
		"findings": findings}})
	ref, err := evidence.Write(home, task, "worker-output-5.json", output)
	if err != nil {
		t.Fatal(err)
	}
	return []event{
		{"worker-output", map[string]any{"role": "reviewer", "tool": "review", "output": ref}},
		{"reviewed", map[string]any{"role": "reviewer", "verdict": "changes-requested"}},
	}
}

// lessons writes the event logs of two runs that made the same mistakes.
func lessons(t *testing.T, home record.Home) {
	t.Helper()
	for _, task := range []string{"lesson-1", "lesson-2"} {
		events := []event{
			{"worker-output-rejected", map[string]any{"role": "reviewer-bugs", "error": "the review is missing its verification"}},
			{"human-contact", map[string]any{"question": "Which locale? "}},
			{"static-failed", map[string]any{"static": "unit", "duration_s": 1.5, "exit_code": 1}},
			{"static-passed", map[string]any{"static": "unit", "duration_s": 4.5}},
		}
		writeEvents(t, home, task, append(events, reviewEvents(t, home, task, map[string]any{"id": "R1", "class": "Verification miss"}, "not a finding")...)...)
	}
}

// snapshot is the content of every table of the home's schema (but its leases, which every command takes and frees).
func snapshot(t *testing.T, home record.Home) map[string]string {
	t.Helper()
	ctx := context.Background()
	res, err := home.DB.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = $1 AND table_type = 'BASE TABLE' AND table_name <> 'leases' ORDER BY 1`, home.DB.Schema())
	if err != nil {
		t.Fatal(err)
	}
	tables, err := db.Collect(res, func(r db.Row) (string, error) {
		var name string
		return name, r.Scan(&name)
	})
	if err != nil {
		t.Fatal(err)
	}
	content := map[string]string{}
	for _, table := range tables {
		row, err := home.DB.QueryRow(ctx, fmt.Sprintf(`SELECT coalesce(string_agg(x::text, E'\n' ORDER BY x::text), '') FROM %s x`, table))
		if err != nil {
			t.Fatal(err)
		}
		var text string
		if err := row.Scan(&text); err != nil {
			t.Fatal(err)
		}
		content[table] = text
	}
	return content
}

func TestRetroProposesACheckForEachRecurringLessonAndChangesNothing(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	lessons(t, home)
	before := snapshot(t, home)
	code, stdout, stderr := t12(home, "retro", "--home", home.Dir, "--json", "--min", "2")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !reflect.DeepEqual(snapshot(t, home), before) {
		t.Error("retro changed the state home")
	}
	var report struct {
		Static map[string]struct {
			FailedRuns int       `json:"failed_runs"`
			Durations  []float64 `json:"durations_s"`
		} `json:"static"`
		RunsWithFinding map[string]int `json:"runs_with_finding"`
		Proposals       []retro.Proposal
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatal(err)
	}
	if report.Static["unit"].FailedRuns != 2 || len(report.Static["unit"].Durations) != 4 {
		t.Errorf("static check unit = %+v", report.Static["unit"])
	}
	if want := map[string]int{"Verification miss": 2}; !reflect.DeepEqual(report.RunsWithFinding, want) {
		t.Errorf("runs with finding %v, want %v (a finding without a class is unclassified, a string is no finding)", report.RunsWithFinding, want)
	}
	kinds := map[string]string{}
	for _, p := range report.Proposals {
		kinds[p.Kind] = p.Evidence
	}
	if len(kinds) != 4 || !strings.Contains(kinds["static"], "static check unit failed in 2 of 2 runs") || !strings.Contains(kinds["finding"], "Verification miss in 2 of 2") ||
		!strings.Contains(kinds["escalation"], "Which locale?") || !strings.Contains(kinds["rejected-output"], "missing") {
		t.Errorf("proposals %v", kinds)
	}
	_, text, _ := t12(home, "retro", "--home", home.Dir, "--min", "2")
	for _, want := range []string{"Verification miss", "changes nothing", "Static checks:", "unit: failed in 2 of 2 runs  median 3.0s, max 4.5s"} {
		if !strings.Contains(text, want) {
			t.Errorf("retro lacks %q:\n%s", want, text)
		}
	}
}

func TestRetroProposesNothingBelowTheThreshold(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	lessons(t, home)
	if found := retro.Proposals(collectRetro(t, home), 3); len(found) != 0 {
		t.Errorf("proposals %v", found)
	}
	_, text, _ := t12(home, "retro", "--home", home.Dir)
	if !strings.Contains(text, "Proposals: none above the threshold") {
		t.Errorf("retro:\n%s", text)
	}
}

func TestRetroCountsRecurringRefusalsByStepAndCheck(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	for _, task := range []string{"refused-1", "refused-2"} {
		writeEvents(t, home, task, event{"red-failed", map[string]any{"step": "red", "check": "red-location"}})
	}
	_, stdout, _ := t12(home, "retro", "--home", home.Dir, "--json", "--min", "2")
	var report struct {
		Refusals  []retro.Refusal
		Proposals []retro.Proposal
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatal(err)
	}
	if want := []retro.Refusal{{Step: "red", Check: "red-location", Count: 2}}; !reflect.DeepEqual(report.Refusals, want) {
		t.Errorf("refusals %v, want %v", report.Refusals, want)
	}
	if len(report.Proposals) != 1 || report.Proposals[0].Kind != "tdd-refusal" || !strings.Contains(report.Proposals[0].Evidence, "red-location") {
		t.Errorf("proposals %v", report.Proposals)
	}
}

func TestAFindingWithoutAClassIsCountedUnclassified(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeEvents(t, home, "plain", reviewEvents(t, home, "plain", map[string]any{"id": "R1"}, map[string]any{"id": "R2", "class": []any{"Bug"}})...)
	data := collectRetro(t, home)
	if want := map[string]int{"unclassified": 1}; !reflect.DeepEqual(data.RunsWithFinding, want) || data.Reviews != 1 {
		t.Errorf("findings %v, reviews %d, want %v once per run", data.RunsWithFinding, data.Reviews, want)
	}
}

func TestAReviewWhoseStoredOutputChangedIsCountedUnreadable(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	events := reviewEvents(t, home, "edited", map[string]any{"id": "R1", "class": "Bug"})
	if _, err := home.WriteFile(model.RunScope("edited"), "worker-output-5.json", []byte(`{"tool": "review", "args": {"findings": []}}`)); err != nil {
		t.Fatal(err)
	}
	writeEvents(t, home, "edited", events...)
	data := collectRetro(t, home)
	if data.Reviews != 0 || data.UnreadableReviews != 1 || len(data.RunsWithFinding) != 0 {
		t.Errorf("reviews %d, unreadable %d, findings %v", data.Reviews, data.UnreadableReviews, data.RunsWithFinding)
	}
	if text := retro.ReportText(home.Dir, data, nil); !strings.Contains(text, "Structured reviews read: 0 (1 unreadable)") {
		t.Errorf("retro:\n%s", text)
	}
}

// A log with a line that is no JSON object (the database refuses to make one, so it is written around the writer) is
// unreadable and skipped as a whole; the other logs are still counted.
func TestALogWithADamagedEventLineIsSkipped(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeEvents(t, home, "x", event{"stopped", map[string]any{"reason": "first"}})
	if _, err := home.DB.Exec(context.Background(),
		`INSERT INTO events (stream, seq, prev_hash, hash, line, doc) VALUES ($1, 2, '', '', $2::bytea, '{}'::jsonb)`, model.RunStream("x"), []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	writeEvents(t, home, "y", event{"stopped", map[string]any{"reason": "second"}})
	if got, want := collectRetro(t, home).Stops, map[string]int{"second": 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("stops %v, want %v", got, want)
	}
}

func TestRetroRefusesADirectoryThatIsNoStateHome(t *testing.T) {
	t.Parallel()
	unbound := recordtest.New(t)
	code, _, stderr := t12(unbound, "retro", "--home", unbound.Dir)
	if code != 1 || !strings.Contains(stderr, "no turbo-12f state home") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}

func TestRetroShowsTheTierTimesAndCountsTheSlowRefusals(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeRun(t, home, "a.json", timedRun("a", new(1.0), nil))
	writeRun(t, home, "b.json", timedRun("b", new(3.0), nil))
	writeRun(t, home, "c.json", timedRun("c", new(9.0), nil))
	slow := func(check string) event { return event{"red-failed", map[string]any{"step": "red", "check": check}} }
	writeEvents(t, home, "a", slow("red-slow"), slow("red-slow"), slow("red-location"))
	writeEvents(t, home, "b", event{"tdd-refactor-failed", map[string]any{"step": "refactor", "check": "refactor-slow"}})
	_, text, _ := t12(home, "retro", "--home", home.Dir)
	for _, want := range []string{"Tiers:", "  unit tier: median 3.0s, max 9.0s over 3 runs (limit 10s)",
		"  -slow refusals: red-slow 2, refactor-slow 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("retro lacks %q:\n%s", want, text)
		}
	}
	_, stdout, _ := t12(home, "retro", "--home", home.Dir, "--json")
	var report struct {
		Tiers map[string]map[string]float64 `json:"tiers"`
		Slow  map[string]int                `json:"slow_refusals"`
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatal(err)
	}
	if report.Tiers["unit"]["median_s"] != 3 || report.Tiers["unit"]["max_s"] != 9 || report.Tiers["unit"]["limit_s"] != 10 ||
		len(report.Tiers) != 1 || report.Slow["red-slow"] != 2 || report.Slow["refactor-slow"] != 1 {
		t.Errorf("tiers %v, slow %v", report.Tiers, report.Slow)
	}
}

func TestTheSameQuestionAskedWithOtherWhitespaceIsOneLesson(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeEvents(t, home, "a", event{"human-contact", map[string]any{"question": "Which locale?\n"}})
	writeEvents(t, home, "b", event{"human-contact", map[string]any{"question": "  Which locale?"}})
	data := collectRetro(t, home)
	if len(data.Escalations) != 1 || !reflect.DeepEqual(data.Escalations[0].Runs, []string{"a", "b"}) || data.Escalations[0].Question != "Which locale?" {
		t.Errorf("escalations %+v", data.Escalations)
	}
}

func TestAReviewRecordedByTheReviewCommandCountsAsNoStructuredReview(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	writeEvents(t, home, "plain", event{"reviewed", map[string]any{"role": "reviewer", "verdict": "approve"}})
	if data := collectRetro(t, home); data.Reviews != 0 || data.UnreadableReviews != 0 || data.ReviewedRuns != 0 {
		t.Errorf("reviews %d, unreadable %d, reviewed runs %d", data.Reviews, data.UnreadableReviews, data.ReviewedRuns)
	}
}
