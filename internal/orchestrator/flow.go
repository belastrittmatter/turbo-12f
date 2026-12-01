package orchestrator

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// QA is the team flow's one check step: the tests, the screens and one reviewer, in that order.
const QA = "qa"

// EvFlowChosen records which flow a request's lanes run. It is written once, before the first lane starts, so a
// request keeps its flow when the project's preference changes later.
const EvFlowChosen = "flow-chosen"

// A Flow is the steps every lane of a request runs, in order. Both flows end with the merge policy, the merge and the
// deploy dry run, and the step right before the merge policy is the lane's last check (Review).
//
// To add a step to a flow: a step constant above, its StepFunc in cli.runSession.steps, the step in Steps (and an
// Owner for the team), a found_by rule in assets/strategist/rules.json, and its label in the web's lib/steps.ts.
// TestEveryFlowStepIsWiredAndOwned fails until the first three are done.
type Flow struct {
	Name  string
	Steps []string
	// Owners names the team member who does each step, for flows that are a team.
	Owners map[string]string
}

// The team's members. The Product Owner is the Context creator, who talks with the person before any part exists,
// so owns no lane step; the Tech Lead also splits the conversation into parts and files one GitHub issue for each.
const (
	ProductOwner = "Product Owner"
	TechLead     = "Tech Lead"
	Developer    = "Developer"
	QATester     = "QA"
	DevOps       = "DevOps"
)

var (
	// Classic is the full line: a separate session for each check.
	Classic = Flow{Name: "classic", Steps: []string{Analyze, Engineer, QC, UICheck, Deslop, RedTeam, CodeReview, Policy, Merge, DeployDryRun, SRE}}
	// Team is a small development team: the Tech Lead plans, the Developer builds, QA checks, DevOps ships. Each part
	// costs three agent sessions (plan, build, review) where Classic spends five, and a failed check goes straight
	// back to the Developer without a Strategist session.
	Team = Flow{Name: "team", Steps: []string{Analyze, Engineer, QA, Policy, Merge, DeployDryRun}, Owners: map[string]string{
		Analyze: TechLead, Engineer: Developer, QA: QATester, Policy: DevOps, Merge: DevOps, DeployDryRun: DevOps,
	}}

	// Flows are the flows a project may choose; the first, Team, is the default. On the same request and model it cost
	// half of Classic and used one extra try where Classic used eight (docs/adr/0006).
	Flows = []Flow{Team, Classic}
)

func FlowNamed(name string) (Flow, error) {
	for _, f := range Flows {
		if f.Name == cmp.Or(name, Flows[0].Name) {
			return f, nil
		}
	}
	return Flow{}, fmt.Errorf("no flow %q; the flows are %v", name, project.FlowNames)
}

// FlowOf is the flow a request's log chose; a log that never chose one ran before flows existed, so it ran Classic.
func FlowOf(events []record.Event) Flow {
	for _, e := range slices.Backward(events) {
		if e.Type == EvFlowChosen {
			name, _ := e.Detail["flow"].(string)
			if f, err := FlowNamed(name); err == nil {
				return f
			}
		}
	}
	return Classic
}

// ChooseFlow records name as the request's flow unless the request already chose one, and returns the flow it runs. A
// request whose parts already ran before flows existed keeps Classic, so a resumed build never changes its steps.
func ChooseFlow(h record.Home, req, name string) (Flow, error) {
	events, err := h.Events(req)
	if err != nil {
		return Flow{}, err
	}
	if slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == EvFlowChosen }) {
		return FlowOf(events), nil
	}
	f, err := FlowNamed(name)
	if err != nil {
		return Flow{}, err
	}
	if slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvStepStarted && e.Lane != "" }) {
		f = Classic
	}
	_, err = h.Append(req, record.Event{Type: EvFlowChosen, Detail: map[string]any{"flow": f.Name, "steps": f.Steps}})
	return f, err
}

func (f Flow) Index(step string) int { return slices.Index(f.Steps, step) }

// Review is the lane's last check: a lane past it waits in the merge queue.
func (f Flow) Review() string { return f.Steps[f.Index(Policy)-1] }

// SendBackTarget is the step a send-back event restarts the lane from.
func (f Flow) SendBackTarget(e record.Event) string {
	to, _ := e.Detail["to"].(string)
	to = cmp.Or(e.Step, to)
	if f.Index(to) >= 0 {
		return to
	}
	return Engineer
}
