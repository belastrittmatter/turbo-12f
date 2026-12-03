package rollup

import (
	"context"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestAggregateTeamRoles(t *testing.T) {
	if got := AggregateTeamRoles(nil); len(got) != 0 {
		t.Fatalf("empty reports should yield empty slice, got %v", got)
	}
	reports := []record.RoleReport{
		{
			Role:     "engineer",
			Verdict:  record.Pass,
			Findings: []record.Finding{{Severity: record.Note, Message: "clean"}},
			Cost:     record.Cost{Tokens: 1000, USD: 0.10, Seconds: 12},
		},
		{
			Role:    "engineer",
			Verdict: record.Pass,
			Cost:    record.Cost{Tokens: 500, USD: 0.05, Seconds: 8},
		},
		{
			Role:     "qc",
			Verdict:  record.Fail,
			Findings: []record.Finding{{Severity: record.Blocking, Message: "test failed"}},
			Cost:     record.Cost{Tokens: 600, USD: 0.04, Seconds: 6},
		},
		{
			Role:    "ui-check",
			Verdict: record.Blocked,
			Cost:    record.Cost{Tokens: 300, USD: 0.02, Seconds: 4},
		},
	}
	stats := AggregateTeamRoles(reports)
	if len(stats) != 3 {
		t.Fatalf("expected 3 role stats, got %d", len(stats))
	}
	eng := stats[0]
	if eng.Role != "engineer" || eng.Title != "Software Engineer" {
		t.Fatalf("top role = %+v, want Software Engineer", eng)
	}
	if eng.Effectiveness != 100 || eng.PassRate != 1 || eng.ContributionShare != 0.5 {
		t.Fatalf("engineer metrics unexpected: %+v", eng)
	}
	var qcFound, uiFound bool
	for _, st := range stats {
		if st.Role == "qc" {
			qcFound = true
			if st.Title != "QA Engineer" || st.Findings != 1 || st.Failed != 1 {
				t.Fatalf("qc metrics unexpected: %+v", st)
			}
		}
		if st.Role == "ui-check" {
			uiFound = true
			if st.Title != "UI QA Engineer" || st.Blocked != 1 || st.Effectiveness != 0 {
				t.Fatalf("ui-check metrics unexpected: %+v", st)
			}
		}
	}
	if !qcFound || !uiFound {
		t.Fatalf("missing expected roles: %+v", stats)
	}
}

func TestAggregateContributorsAndMilestones(t *testing.T) {
	home := recordtest.New(t)
	now := time.Now().Add(-1 * time.Hour)
	req1 := "r-20261128-100000-aa01"
	if _, err := home.Create(req1, map[string]any{"title": "Sprint 1 login", "opened_by": "person:alice@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvConfirmed, Detail: map[string]any{"by": "alice@example.com"}},
		{Type: orchestrator.EvTaskAdded, Lane: "t1", Detail: map[string]any{"title": "Login UI", "sprint": 1}},
		{Type: record.EvStepDone, Lane: "t1", Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		{Type: "decision-issue-resolved", Detail: map[string]any{"by": "github:bob"}},
		{Type: record.EvDelivered, Detail: map[string]any{"by": "alice@example.com", "promotion": "merged"}},
	} {
		if _, err := home.Append(req1, ev); err != nil {
			t.Fatal(err)
		}
	}

	req2 := "r-20261128-100500-bb02"
	if _, err := home.Create(req2, map[string]any{"title": "Sprint 2 billing", "opened_by": "person:carol@example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: orchestrator.EvTaskAdded, Lane: "t1", Detail: map[string]any{"title": "Billing API", "sprint": 2}},
		{Type: record.EvInput, Detail: map[string]any{"by": "observer", "text": "auto"}},
	} {
		if _, err := home.Append(req2, ev); err != nil {
			t.Fatal(err)
		}
	}

	contribs := AggregateContributors(home, []string{req1, req2})
	if len(contribs) != 3 {
		t.Fatalf("expected 3 human contributors (alice, bob, carol), got %+v", contribs)
	}
	if contribs[0].Actor != "alice@example.com" || contribs[0].Released != 1 || contribs[0].Score < 90 {
		t.Fatalf("expected alice top contributor, got %+v", contribs[0])
	}
	if len(contribs[0].Tags) == 0 {
		t.Fatalf("expected quantitative badges on top contributor, got %+v", contribs[0])
	}

	milestones := AggregateMilestones(home, []string{req1, req2})
	if len(milestones) != 2 {
		t.Fatalf("expected 2 sprint milestones, got %+v", milestones)
	}
	if milestones[0].Name != "Sprint 1" || milestones[0].TasksDone != 1 || milestones[0].TasksTotal != 1 {
		t.Fatalf("milestone[0] unexpected: %+v", milestones[0])
	}
	if milestones[1].Name != "Sprint 2" || milestones[1].TasksActive != 1 {
		t.Fatalf("milestone[1] unexpected: %+v", milestones[1])
	}
	_ = now
}

func TestNormalizeActor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"person:Alice@Example.com", "alice@example.com"},
		{"Person:alice@example.com", "alice@example.com"},
		{"github:Alice-GH", "alice-gh"},
		{"GitHub:External-Bob", "external-bob"},
		{"  Unknown-User  ", "unknown-user"},
		{"observer", ""},
		{"factory:context-creator", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeActor(tc.in); got != tc.want {
			t.Errorf("NormalizeActor(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAggregateContributorsMergesCaseAndAliases(t *testing.T) {
	home := recordtest.New(t)
	if _, err := home.DB.Exec(context.Background(),
		`INSERT INTO users (email, handle, github_login) VALUES ($1, $2, $3)`,
		"alice@example.com", "alice-h", "alice-gh",
	); err != nil {
		t.Fatal(err)
	}

	req := "r-20261203-110000-aa12"
	if _, err := home.Create(req, map[string]any{"title": "Alias test", "opened_by": "person:Alice@Example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"by": "person:alice@example.com", "text": "hello"}},
		{Type: record.EvConfirmed, Detail: map[string]any{"by": "person:Alice@Example.com"}},
		{Type: "decision-issue-resolved", Detail: map[string]any{"by": "github:alice-gh"}},
		{Type: record.EvAnswer, Detail: map[string]any{"by": "alice-h", "text": "yes"}},
		{Type: "decision-issue-resolved", Detail: map[string]any{"by": "github:External-Bob"}},
	} {
		if _, err := home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}

	contribs := AggregateContributors(home, []string{req})
	if len(contribs) != 2 {
		t.Fatalf("expected 2 merged contributors (alice@example.com, external-bob), got %+v", contribs)
	}
	var alice, bob *ContributorStat
	for i := range contribs {
		switch contribs[i].Actor {
		case "alice@example.com":
			alice = &contribs[i]
		case "external-bob":
			bob = &contribs[i]
		}
	}
	if alice == nil {
		t.Fatalf("missing canonical alice@example.com row in %+v", contribs)
	}
	if alice.RequestsOpened != 1 || alice.PlansConfirmed != 1 || alice.DecisionsAnswered != 2 || alice.Actions != 5 {
		t.Fatalf("alice merged counts unexpected: %+v", alice)
	}
	if bob == nil || bob.DecisionsAnswered != 1 || bob.Actions != 1 {
		t.Fatalf("unknown actor external-bob should be preserved with normalized case: %+v", contribs)
	}
}

func TestActorAliasesDoesNotCollapseAmbiguousLocalParts(t *testing.T) {
	home := recordtest.New(t)
	for _, email := range []string{"sam@alpha.example", "sam@beta.example"} {
		if _, err := home.DB.Exec(context.Background(),
			`INSERT INTO users (email, handle, github_login) VALUES ($1, '', '')`, email,
		); err != nil {
			t.Fatal(err)
		}
	}
	aliases := actorAliases(home, []string{"sam", "sam@alpha.example"})
	if _, ambiguous := aliases["sam"]; ambiguous {
		t.Fatalf("ambiguous local part 'sam' should not map to one user: %+v", aliases)
	}
	if got := aliases["sam@alpha.example"]; got != "sam@alpha.example" {
		t.Fatalf("exact email alias = %q, want sam@alpha.example", got)
	}
}
