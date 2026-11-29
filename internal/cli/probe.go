package cli

import (
	"flag"
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/probe"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// cmdProbe attempts the forbidden accesses from inside the cage and records
// whether each was denied. It exits 1 unless every probe was denied.
func cmdProbe(e env, set *flag.FlagSet, args []string) error {
	home, taskID, err := runFlags(e, set, args)
	if err != nil {
		return err
	}
	var results []probe.Result
	var adapter string
	err = withRunActivity(home, taskID, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		if err := checkWorktree(e, run); err != nil {
			return err
		}
		adapter, _ = run["sandbox_adapter"].(string)
		if adapter == "" {
			adapter = sandbox.DetectAdapter(e.Host)
			run["sandbox_adapter"] = adapter
		}
		image, _ := run["sandbox_image"].(string)
		exe, err := sandbox.Self()
		if err != nil {
			return err
		}
		if results, err = probe.Run(home, run, adapter, image, exe, e.Run); err != nil {
			return err
		}
		recorded := make([]any, len(results))
		events := make([]any, len(results))
		for i, r := range results {
			recorded[i] = map[string]any{"name": r.Name, "passed": r.Passed, "detail": r.Detail, "output": r.Output}
			events[i] = map[string]any{"name": r.Name, "passed": r.Passed}
		}
		run["probes"] = recorded
		if err := model.SaveRun(home, run); err != nil {
			return err
		}
		_, err = model.AppendEvent(home, run, "probed", map[string]any{"probes": events})
		return err
	})
	if err != nil {
		return err
	}
	for _, r := range results {
		verdict := "FAIL"
		if r.Passed {
			verdict = "PASS"
		}
		fmt.Fprintf(e.stdout, "%s %s: %s\n", verdict, r.Name, r.Detail)
	}
	fmt.Fprintf(e.stdout, "sandbox adapter: %s\n", adapter)
	if !probe.Passed(results) {
		return errFailed
	}
	return nil
}

// checkWorktree refuses a run whose worktree is gone or sits on another branch.
func checkWorktree(e env, run model.Run) error {
	worktree, _ := run["worktree"].(string)
	branch, _ := run["branch"].(string)
	return checkTree(e, worktree, branch)
}

// checkTree refuses a worktree that is gone or on another branch than the one it must be on.
func checkTree(e env, worktree, branch string) error {
	if !e.Git.IsRepo(worktree) {
		return fmt.Errorf("worktree missing or not a git repo: %s", worktree)
	}
	current, err := e.Git.CurrentBranch(worktree)
	if err != nil {
		return err
	}
	if current != branch {
		return fmt.Errorf("worktree is on %s, expected %s", profile.Repr(current), profile.Repr(branch))
	}
	return nil
}

// cmdProbeAttempt is the hidden `t12 _probe ...`: the program the cage runs for
// cmdProbe. Its arguments are positional, not flags.
func cmdProbeAttempt(e env, _ *flag.FlagSet, args []string) error {
	switch probe.Attempt(args, e.stdout) {
	case 0:
		return nil
	case 2:
		return errUsage
	}
	return errFailed
}
