package strategist_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func TestTheAgentRecordsItsRouteAndTheSameChoiceTwiceBecomesOneRuleProposal(t *testing.T) {
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	answer := map[string]any{"route": "engineer", "guidance": "Escape the comment body before it is stored.", "reason": "a missed case on a sound plan"}
	session := func(s omprpc.Spec) omprpc.Outcome {
		prompts = append(prompts, s.Prompt)
		if ok, _, _ := s.OnCall(strategist.AgentTool, map[string]any{"route": "chore", "guidance": "g", "reason": "r"}); ok {
			t.Error("a route that is not a lane route was accepted")
		}
		s.OnCall(strategist.AgentTool, answer)
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	decideAt := func(req string, now time.Time) strategist.AgentDecision {
		t.Helper()
		if _, err := h.Create(req, map[string]any{"title": "t"}); err != nil {
			t.Fatal(err)
		}
		d, err := strategist.Decide(strategist.AgentInput{Home: h, Request: req, Lane: "t1", Worktree: t.TempDir(), TaskTitle: "Comments",
			Step: "ui-review", Findings: []record.Finding{{ID: "f", Severity: record.Blocking, Rule: "x", Message: "a comment runs as script"}},
			Rules: rules, Agent: readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"}, Now: now})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	decide := func(req string) strategist.AgentDecision { return decideAt(req, time.Now()) }
	first := decide("r-20261101-000000-0001")
	if first.Route != "engineer" || first.Proposal != nil || !strings.Contains(prompts[0], `"step":"ui-review"`) || !strings.Contains(prompts[0], "code-review/blocking -> analyzer") {
		t.Fatalf("first decision %+v; prompt:\n%s", first, prompts[0])
	}
	ds, err := h.Decisions("r-20261101-000000-0001")
	if err != nil || len(ds) != 1 || ds[0].Kind != strategist.DecisionKind || ds[0].Choice != "engineer" || ds[0].By != "factory:strategist" {
		t.Fatalf("decisions %+v %v", ds, err)
	}
	reports, err := h.Reports("r-20261101-000000-0001")
	if err != nil || len(reports) != 1 || reports[0].Verdict != record.Pass || len(reports[0].Context) != 2 {
		t.Fatalf("report %+v %v", reports, err)
	}
	second := decide("r-20261102-000000-0001")
	if second.Proposal == nil || second.Proposal.Rule != "ui-review/blocking=engineer" || second.Proposal.Count != 2 || second.Proposal.Status != "proposed" {
		t.Fatalf("the second same choice must propose the rule: %+v", second.Proposal)
	}
	if third := decide("r-20261103-000000-0001"); third.Proposal != nil {
		t.Fatalf("a third choice in the window proposed again: %+v", third.Proposal)
	}
	if next := decideAt("r-20261104-000000-0001", time.Now().Add(24*time.Hour)); next.Proposal != nil {
		t.Fatalf("the next day proposed the same rule again: %+v", next.Proposal)
	}
	proposals, err := strategist.Proposals(h)
	if err != nil || len(proposals) != 1 {
		t.Fatalf("proposals %+v %v", proposals, err)
	}
	if _, err := rules.WithProject([]string{second.Proposal.Rule}); err != nil {
		t.Fatalf("the proposed rule does not parse as a project rule: %v", err)
	}
}

func TestProjectRulesWinOverTheBaseTableAndTiesAreRefused(t *testing.T) {
	base, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	rules, err := base.WithProject([]string{"code-review/blocking=engineer"})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := rules.Match("code-review", record.Blocking); !ok || r.Route != "engineer" {
		t.Fatalf("code-review routes to %+v, want the project's engineer", r)
	}
	if r, _ := rules.Match("qc", record.Blocking); r.Route != "engineer" || r.Why == "project rule" {
		t.Fatalf("an unrelated base rule changed: %+v", r)
	}
	for _, bad := range [][]string{{"code-review/blocking=engineer", "code-review/blocking=analyzer"}, {"code-review=engineer"}, {"qc/blocking=nowhere"}} {
		if _, err := base.WithProject(bad); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
