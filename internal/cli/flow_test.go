package cli

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

// A flow a project can choose must run end to end: every step has a role wired, every team step has an owner, and a
// failed check has a rule that says where it goes back to.
func TestEveryFlowStepIsWiredAndOwned(t *testing.T) {
	t.Parallel()
	steps := (&runSession{}).steps()
	rules, err := strategist.BaseRules()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range orchestrator.Flows {
		names = append(names, f.Name)
		for _, step := range append(slices.Clone(f.Steps), orchestrator.Release) {
			if steps[step] == nil {
				t.Errorf("flow %s: no role wired for step %q", f.Name, step)
			}
		}
		for _, step := range f.Steps {
			if f.Owners != nil && f.Owners[step] == "" {
				t.Errorf("flow %s: nobody on the team owns step %q", f.Name, step)
			}
		}
	}
	if !slices.Equal(names, project.FlowNames) {
		t.Errorf("the flows a project may choose %v are not the flows that run %v", project.FlowNames, names)
	}
	if r, ok := rules.Match(orchestrator.QA, record.Blocking); !ok || r.Route != strategist.ToEngineer {
		t.Errorf("a blocking QA finding routes to %+v (matched %v), want the Developer", r, ok)
	}
}
