package release

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

type Bound struct {
	Repo, GitHub, Change string
	Project              project.Project
}

func BoundOf(h record.Home, req string) (Bound, error) {
	events, err := h.Events(req)
	if err != nil {
		return Bound{}, err
	}
	var b Bound
	for _, ev := range events {
		if ev.Type == record.EvProjectBound {
			b.Repo, _ = ev.Detail["repo"].(string)
			b.GitHub, _ = ev.Detail["github"].(string)
			b.Change, _ = ev.Detail["change"].(string)
		}
	}
	if b.Repo == "" {
		return b, fmt.Errorf("request %s is not confirmed yet: it has no project", req)
	}
	b.Project, _, err = project.LoadRepo(b.Repo)
	return b, err
}

var scenarioRe = regexp.MustCompile(`\b[A-Z][A-Z0-9]*-SC-\d+\b`)

func ScenarioIDs(fs []record.Finding) []string {
	var out []string
	for _, f := range fs {
		if f.Severity != record.Blocking {
			continue
		}
		for _, id := range scenarioRe.FindAllString(f.Message, -1) {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

func MergedCriteria(h record.Home, req string) (map[string]bool, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	criteria := map[string][]any{}
	out := map[string]bool{}
	for _, e := range events {
		switch {
		case e.Type == orchestrator.EvTaskAdded:
			criteria[e.Lane], _ = e.Detail["criteria"].([]any)
		case e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Detail["by"] == "orchestrator":
			for _, id := range criteria[e.Lane] {
				if s, ok := id.(string); ok {
					out[s] = true
				}
			}
		}
	}
	return out, nil
}

func CarriedBy(h record.Home, repo string) ([]Carried, []ScreenChange, error) {
	out, changes, _, err := carriedBy(h, repo)
	return out, changes, err
}

func carriedBy(h record.Home, repo string) ([]Carried, []ScreenChange, map[string][]record.Event, error) {
	ids, err := h.Requests()
	if err != nil {
		return nil, nil, nil, err
	}
	var out []Carried
	var changes []ScreenChange
	byID := make(map[string][]record.Event, len(ids))
	for _, id := range ids {
		events, err := h.Events(id)
		if err != nil {
			return nil, nil, nil, err
		}
		byID[id] = events
		bound := false
		for _, e := range events {
			if e.Type == record.EvProjectBound {
				r, _ := e.Detail["repo"].(string)
				bound = r == repo
			}
		}
		if !bound {
			continue
		}
		unpredicted, err := unpredictedScreens(h, id, events)
		if err != nil {
			return nil, nil, nil, err
		}
		changes = append(changes, unpredicted...)
		merged := allPartsMerged(events)
		delivered := slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvDelivered })
		if !merged || delivered {
			continue
		}
		c := Carried{Request: id}
		for _, t := range rollup.TasksFromEvents(events) {
			plan, err := rollup.PlanFromEvents(h, id, events, t.Lane)
			if err != nil {
				continue
			}
			for _, m := range plan.Criteria {
				c.Scenarios = append(c.Scenarios, m.ID)
			}
			for _, s := range plan.Screens {
				if !slices.Contains(c.Screens, s) {
					c.Screens = append(c.Screens, s)
				}
			}
		}
		out = append(out, c)
	}
	return out, changes, byID, nil
}

// allPartsMerged is true once every part of the request is merged: a request with one part merged and another blocked,
// stuck or still building is not on staging as a whole, so there is nothing to sign off yet. A lane that fixes a bug
// reported on the release is gated on its own as an open bug and is not a part of the request.
func allPartsMerged(events []record.Event) bool {
	required := 0
	for _, e := range events {
		parent, _ := e.Detail["parent"].(string)
		if e.Type != orchestrator.EvTaskAdded || parent != "" || e.Detail["type"] == "bug" {
			continue
		}
		required++
		if !laneMerged(events, e.Lane) {
			return false
		}
	}
	return required > 0 || slices.ContainsFunc(events, func(e record.Event) bool {
		return e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Detail["by"] == "orchestrator"
	})
}

func unpredictedScreens(h record.Home, req string, events []record.Event) ([]ScreenChange, error) {
	hasUICheck := slices.ContainsFunc(events, func(e record.Event) bool {
		return e.Type == record.EvRoleReport && (e.Role == "" || e.Role == "ui-check") && laneMerged(events, e.Lane)
	})
	if !hasUICheck {
		return nil, nil
	}
	reports, err := h.Reports(req)
	if err != nil {
		return nil, err
	}
	var out []ScreenChange
	for _, r := range reports {
		if r.Role != "ui-check" || !laneMerged(events, r.Lane) {
			continue
		}
		for _, f := range r.Findings {
			if f.Rule == "ui-unpredicted" {
				out = append(out, ScreenChange{Screen: f.Screen, At: r.Ended})
			}
		}
	}
	return out, nil
}

func GateFor(h record.Home, req string) (GateResult, []Carried, Bound, error) {
	b, err := BoundOf(h, req)
	if err != nil {
		return GateResult{}, nil, b, err
	}
	tree, err := gitio.Exec.RevParse(b.Repo, b.Project.Branches.Staging+"^{tree}")
	if err != nil {
		return GateResult{}, nil, b, err
	}
	cs, changes, byID, err := carriedBy(h, b.Repo)
	if err != nil {
		return GateResult{}, nil, b, err
	}
	var ids []string
	for _, c := range cs {
		ids = append(ids, c.Request)
		for _, ev := range byID[c.Request] {
			bug, _ := ev.Detail["request"].(string)
			if ev.Type != record.EvBugReported || bug == "" {
				continue
			}
			bugEvents, ok := byID[bug]
			if !ok {
				bugEvents, err = h.Events(bug)
				if err != nil {
					return GateResult{}, nil, b, err
				}
				byID[bug] = bugEvents
			}
			if !slices.ContainsFunc(bugEvents, func(e record.Event) bool { return e.Type == record.EvDelivered }) {
				ids = append(ids, bug)
			}
		}
	}
	q, err := rollup.QualityFromEvents(h, req, b.Repo, byID)
	if err != nil {
		return GateResult{}, nil, b, err
	}
	var severe []string
	for _, bug := range q.Escaped {
		sev := strings.ToLower(bug.Severity)
		if (sev != "sev-1" && sev != "sev-2") || !slices.Contains(ids, bug.Request) {
			continue
		}
		events, ok := byID[bug.Request]
		if !ok {
			events, err = h.Events(bug.Request)
			if err != nil {
				return GateResult{}, nil, b, err
			}
		}
		if !laneMerged(events, bug.Task) {
			severe = append(severe, fmt.Sprintf("%s %s (%s)", bug.Severity, bug.Title, bug.Request))
		}
	}
	g, err := Gate(GateInput{Ledger: LedgerOf(h, b.Project.Name), Tree: tree, Carried: cs, ScreenChanges: changes, OpenSevere: severe})
	if err != nil {
		return g, cs, b, err
	}
	verifyReqs := []string{req}
	for _, c := range cs {
		if c.Request != "" && !slices.Contains(verifyReqs, c.Request) {
			verifyReqs = append(verifyReqs, c.Request)
		}
	}
	for _, id := range ids {
		if id != "" && !slices.Contains(verifyReqs, id) {
			verifyReqs = append(verifyReqs, id)
		}
	}
	for _, id := range verifyReqs {
		if problems := h.Verify(id); len(problems) > 0 {
			g.Reasons = append(g.Reasons, fmt.Sprintf("record integrity check failed for %s: %s", id, strings.Join(problems, "; ")))
			g.Green = false
		}
	}
	return g, cs, b, nil
}

func laneMerged(events []record.Event, lane string) bool {
	var parts []string
	for _, e := range events {
		switch {
		case e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Lane == lane && e.Detail["by"] == "orchestrator":
			return true
		case e.Type == orchestrator.EvTaskAdded && e.Detail["parent"] == lane && e.Lane != lane:
			parts = append(parts, e.Lane)
		}
	}
	if len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if !laneMerged(events, p) {
			return false
		}
	}
	return true
}
