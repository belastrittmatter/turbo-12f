package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// laneRole is the kind of a role of the run; in a lane only red, green and refactor work.
func laneRole(run model.Run, role, unit string) (string, error) {
	kind, err := model.RoleKind(run, role)
	if err != nil {
		return "", err
	}
	if unit != "" && !slices.Contains([]string{"red", "green", "refactor"}, kind) {
		return "", fmt.Errorf("the %s role does not work in a lane; only red, green and refactor do", kind)
	}
	return kind, nil
}

// checkLaneWorktree is checkWorktree for a lane: its worktree is on its branch.
func checkLaneWorktree(e env, lane map[string]any) error {
	return checkTree(e, model.Str(lane["worktree"]), model.Str(lane["branch"]))
}

// laneRunOf is the run as a lane command sees it: its budget counts the operations the unmerged
// lanes have spent. Nothing of it is saved.
func laneRunOf(home record.Home, run model.Run) model.Run {
	budgets := model.Obj(run["budgets"])
	budgets["ops_used"] = model.Int(budgets["ops_used"]) + model.LaneOpsUsed(home, model.TaskID(run))
	return run
}

// escalateLane asks the human a question and pauses the lane alone.
func escalateLane(host stepHost, lane map[string]any, question string) error {
	lane["escalations"] = append(model.List(lane["escalations"]), map[string]any{
		"question": question, "kind": "escalation", "asked_at": model.NowS(), "answer": nil, "answered_at": nil})
	lane["status"] = "paused"
	return host.Save("human-contact", map[string]any{"question": question})
}

// cmdEscalateLane is `escalate --unit`: it pauses that lane and nothing else.
func cmdEscalateLane(e env, home record.Home, taskID, unit, question string) error {
	return withLaneActivity(home, taskID, unit, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		if phase := model.Str(run["phase"]); slices.Contains([]string{"local-verified", "stopped", "paused"}, phase) {
			return fmt.Errorf("cannot escalate from phase %s", profile.Repr(phase))
		}
		lane, err := model.LoadLane(home, taskID, unit)
		if err != nil {
			return err
		}
		if err := escalateLane(stepHost{env: e, home: home, run: run, lane: lane}, lane, question); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "escalated to human (lane %s paused): %s\n", unit, question)
		return nil
	})
}

// integrateLane is `tdd-step --unit`: the lane's own checks on its tip under its lock, then the
// merge into the integration branch under the integration lock.
func integrateLane(e env, home record.Home, taskID, unit string) error {
	run, err := model.LoadRun(home, taskID)
	if err != nil {
		return err
	}
	lane, err := model.LoadLane(home, taskID, unit)
	if err != nil {
		return err
	}
	if err := model.CheckBudgets(laneRunOf(home, model.Clone(run))); err != nil {
		return err
	}
	if err := requireProbes(run); err != nil {
		return err
	}
	if err := checkLaneWorktree(e, lane); err != nil {
		return err
	}
	engine := tdd.Engine{Home: home, Run: run, Host: stepHost{env: e, home: home, run: run, lane: lane}, Repo: e.Trees(model.Str(lane["worktree"])), Lane: lane}
	paused, err := engine.LaneFinal()
	if err != nil {
		return err
	}
	if paused != "" {
		fmt.Fprintln(e.stdout, paused)
		return nil
	}
	return model.WithIntegrationLock(home, taskID, func() error {
		fresh, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		if err := checkWorktree(e, fresh); err != nil {
			return err
		}
		host := integratingHost(e, home, fresh)
		message, err := tdd.Engine{Home: home, Run: fresh, Host: host, Repo: e.Trees(model.Str(fresh["worktree"]))}.Integrate(lane)
		if err != nil {
			return err
		}
		fmt.Fprintln(e.stdout, message)
		return nil
	})
}

// resumeLane is `resume --unit`: a paused lane continues, after a human answer when one was asked for.
func resumeLane(e env, home record.Home, taskID, unit, answer string, repairCap, cycleLimitFlag, opLimitFlag optionalInt) error {
	run, err := model.LoadRun(home, taskID)
	if err != nil {
		return err
	}
	lane, err := model.LoadLane(home, taskID, unit)
	if err != nil {
		return err
	}
	if phase := model.Str(run["phase"]); phase != "tdd" {
		return fmt.Errorf("resume --unit needs the run in phase 'tdd', it is %s; resume the run first", profile.Repr(phase))
	}
	if status := model.Str(lane["status"]); status != "paused" {
		return fmt.Errorf("lane %s is %s, not paused", unit, profile.Repr(status))
	}
	if repairCap.set {
		return errors.New("--repair-cap belongs to the run: resume without --unit")
	}
	pending := model.OpenEscalation(lane)
	if pending != nil && answer == "" {
		return fmt.Errorf("lane %s is waiting on a human answer to: %s; resume with --answer", unit, profile.Repr(pending["question"]))
	}
	if answer != "" && pending == nil {
		return errors.New("no open question to answer; resume without --answer")
	}
	limit := tdd.CycleLimit(run, lane)
	cycleLimit := limit
	if cycleLimitFlag.set {
		cycleLimit = cycleLimitFlag.value
	}
	if cycleLimit < limit {
		return fmt.Errorf("--cycle-limit can only raise the limit (now %d)", limit)
	}
	kind, dimension := model.Str(pending["kind"]), model.Str(pending["dimension"])
	cycles := model.Int(lane["cycle"])
	if (kind == "cycle-limit" || (kind == tdd.LaneBudget && dimension == "cycles")) && cycles >= cycleLimit {
		return fmt.Errorf("refusing resume: %d cycles are done and the cycle limit is %d; raise it: resume --cycle-limit N with N > %d",
			cycles, cycleLimit, cycles)
	}
	shareOps, hasOps := model.Obj(lane["budget"])["op_limit"]
	ops := model.Int(shareOps)
	opLimit := ops
	if opLimitFlag.set {
		opLimit = opLimitFlag.value
		if !hasOps || opLimit <= ops {
			return fmt.Errorf("--op-limit can only raise the lane's operation share (now %s)", profile.Repr(shareOps))
		}
	}
	if used := model.Int(lane["ops_used"]); kind == tdd.LaneBudget && dimension == "ops" && used >= opLimit {
		return fmt.Errorf("refusing resume: %d operations are spent and the lane's share is %d; raise it: resume --op-limit N with N > %d",
			used, opLimit, used)
	}
	if err := checkLaneWorktree(e, lane); err != nil {
		return err
	}
	repo := e.Trees(model.Str(lane["worktree"]))
	head, err := repo.Head()
	if err != nil {
		return err
	}
	if lastGood := model.Str(lane["last_good_commit"]); head != lastGood {
		return fmt.Errorf("refusing resume: HEAD moved while paused (expected %.12s, found %.12s)", lastGood, head)
	}
	changed, err := lockedTestsProblem(repo, lane)
	if err != nil {
		return err
	}
	if changed != "" {
		return fmt.Errorf("refusing resume: test files changed while paused: %s", changed)
	}
	var tampered error
	walkRefs("", lane, func(_ string, ref evidence.Ref) {
		if err := evidence.VerifyRef(home, taskID, ref); err != nil && tampered == nil {
			tampered = err
		}
	})
	if tampered != nil {
		return tampered
	}
	if err := model.WithRunLock(home, taskID, func() error {
		fresh, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		return verifyChainOrError(home, fresh)
	}); err != nil {
		return err
	}
	budget := model.Obj(lane["budget"])
	if cycleLimit != limit {
		budget["cycle_limit"] = cycleLimit
	}
	if opLimitFlag.set {
		budget["op_limit"] = opLimit
	}
	host := stepHost{env: e, home: home, run: run, lane: lane}
	if pending != nil {
		pending["answer"], pending["answered_at"] = answer, model.NowS()
		if err := host.Save("human-response", map[string]any{"question": pending["question"], "answer": answer}); err != nil {
			return err
		}
		if kind == "attempt-limit" {
			attempts := map[string]any{}
			for step := range model.Obj(lane["attempts"]) {
				attempts[step] = 0
			}
			lane["attempts"] = attempts
		}
	}
	lane["status"] = "active"
	if lane["step"] == "final" {
		lane["status"] = "done"
	}
	if err := host.Save("resumed", map[string]any{"phase": run["phase"], "cycle_limit": cycleLimit}); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "resumed: task=%s lane=%s\n", taskID, unit)
	return nil
}

// laneStatus is one lane as `status --unit` shows it.
func laneStatus(home record.Home, run model.Run, lane map[string]any) (map[string]any, error) {
	lanes, err := model.ListLanes(home, model.TaskID(run))
	if err != nil {
		return nil, err
	}
	done := 0
	for _, i := range model.List(lane["items"]) {
		if model.Obj(i)["status"] == "done" {
			done++
		}
	}
	return map[string]any{
		"task_id": run["task_id"], "unit": lane["unit"], "status": lane["status"], "branch": lane["branch"],
		"worktree": lane["worktree"], "owns": lane["owns"], "tests": lane["tests"], "after": lane["after"],
		"fork_commit": lane["fork_commit"],
		"tdd": map[string]any{"step": lane["step"], "cycle": lane["cycle"], "items_done": done,
			"items_total": len(model.List(lane["items"])), "attempts": lane["attempts"],
			"red_commit": lane["red_commit"], "last_good_commit": lane["last_good_commit"]},
		"ops_used": lane["ops_used"], "budget": lane["budget"],
		"next": model.LaneNext(run, lane, lanes),
	}, nil
}
