package cli

import (
	"flag"
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// cmdTddStep is the deterministic end of the tdd loop: the unit tier and lint on the tip commit,
// in the sandbox, then the tip is pinned as the candidate. With --unit it integrates that lane
// into the run instead.
func cmdTddStep(e env, set *flag.FlagSet, args []string) error {
	unit := set.String("unit", "", "integrate this lane")
	home, taskID, err := runFlags(e, set, args)
	if err != nil {
		return err
	}
	if *unit != "" {
		return withLaneActivity(home, taskID, *unit, func() error {
			return integrateLane(e, home, taskID, *unit)
		})
	}
	return withRunActivity(home, taskID, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		if err := model.CheckBudgets(run); err != nil {
			return err
		}
		if err := requireProbes(run); err != nil {
			return err
		}
		if err := checkWorktree(e, run); err != nil {
			return err
		}
		engine := tdd.Engine{Home: home, Run: run, Host: stepHost{env: e, home: home, run: run}, Repo: e.Trees(model.Str(run["worktree"]))}
		message, err := engine.Final()
		if err != nil {
			return err
		}
		fmt.Fprintln(e.stdout, message)
		return nil
	})
}
