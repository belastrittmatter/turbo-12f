package ui

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestPlanViewSplitsTheDraftIntoScopeTimelineRisksAndChecks(t *testing.T) {
	c := spec.Change{
		Title: "Bakery shop",
		Why:   "Sell bread online.",
		Decisions: []spec.Decision{
			{Question: "Which fonts?", Choice: "Inter", Reason: "Readable.", Source: spec.DecidedForYou, Changeable: true},
			{Question: "Said", Choice: "x", Source: spec.Said},
		},
		Capabilities: []spec.Capability{
			{Name: "layout", Story: "As a shopper, I want a frame.", Requirements: []spec.Requirement{{ID: "BK-REQ-001", Text: "The page SHALL show a header.", Priority: spec.Must, Scenarios: []spec.Scenario{{Name: "Header shows"}}}}},
			{Name: "cart-page", Story: "As a shopper, I want a cart.", DependsOn: []string{"layout"}, Requirements: []spec.Requirement{{ID: "BK-REQ-002", Text: "The cart SHALL total prices.", Priority: spec.Must, Keeps: true}, {ID: "BK-REQ-003", Text: "x", Priority: spec.Could}}},
			{Name: "quality", Story: "As a shopper, I want speed.", Requirements: []spec.Requirement{{ID: "BK-REQ-004", Text: "Pages SHALL load in 800 ms.", Priority: spec.Should}}},
		},
	}
	c.MustHaves.OutOfScope.Text = "Online payments; Native apps"
	p := planViewOf(c)

	var in, out []string
	for _, r := range p.Scope {
		if r.In {
			in = append(in, r.Name)
		} else {
			out = append(out, r.Name)
		}
	}
	if len(in) != 2 || in[1] != "Cart page" || len(out) != 2 || out[0] != "Online payments" {
		t.Fatalf("scope in=%v out=%v", in, out)
	}
	var builds []string
	for _, s := range p.Steps {
		if s.Role == "Engineer" {
			builds = append(builds, s.Title)
		}
	}
	if len(builds) != 2 || builds[0] != "Build Layout" || builds[1] != "Build Cart page" {
		t.Fatalf("the dependent part builds after the one it needs: %v", builds)
	}
	if len(p.Assumptions) != 1 || p.Assumptions[0].Choice != "Inter" {
		t.Fatalf("assumptions = %+v", p.Assumptions)
	}
	if len(p.Risks) != 2 {
		t.Fatalf("risks = %v", p.Risks)
	}
	if len(p.Acceptance) != 3 || p.Acceptance[0].Items[0].Text != "The page will show a header." || len(p.Acceptance[1].Items) != 1 {
		t.Fatalf("acceptance = %+v", p.Acceptance)
	}
}
