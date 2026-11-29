package cli

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
	"github.com/huyle-gradion/turbo-12f/internal/tools"
)

var (
	parsedBy   = []string{"raw", "schema", "extracted", "host-tool"}
	patchTools = []string{"green_ready", "refactor_done", "verification_done"}
)

// cmdAct takes a worker's output as a tool call (Factor 4): it records the output, checks it against
// the registry, then runs the step it maps to. A malformed output is a failed step that costs an
// operation, never a guess.
func cmdAct(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home")
	taskID := set.String("task-id", "", "task id")
	role := set.String("role", "", "a role of the run")
	session := set.String("session", "", "the host's id for the worker session that produced the output")
	input := set.String("input", "", "the worker's JSON output (stored as evidence)")
	runID := set.String("run-id", "", "the run the worker started on; output for any other run is rejected as superseded")
	raw := set.String("raw", "", "the model's whole reply, when --input was taken out of it (stored as evidence)")
	how := set.String("parsed-by", "raw", "how the host got --input from the reply: raw, schema, extracted or host-tool")
	patch := set.String("patch", "", "the blind worktree's diff, for green_ready and refactor_done, and the verifier's skill-folder diff for verification_done (required for those, refused for every other call)")
	unit := set.String("unit", "", "a lane of the run: the call is that lane's")
	if err := parse(set, args, "home", "task-id", "role", "session", "input"); err != nil {
		return err
	}
	if !slices.Contains(parsedBy, *how) {
		fmt.Fprintf(set.Output(), "t12: --parsed-by must be one of %v\n", parsedBy)
		set.Usage()
		return errUsage
	}
	homeDir, err := e.openHome(*home)
	if err != nil {
		return err
	}
	a := &actCall{env: e, home: homeDir, taskID: *taskID, role: *role, session: *session, input: *input,
		runID: *runID, raw: *raw, parsedBy: *how, patchPath: *patch, unit: *unit}
	if a.unit != "" {
		return withLaneActivity(homeDir, *taskID, a.unit, a.act)
	}
	return withHomeActivity(homeDir, func() error {
		if run, err := model.LoadRun(homeDir, *taskID); err == nil && integrationGreenPending(run) {
			return model.WithIntegrationLock(homeDir, *taskID, func() error {
				a.integrationLocked = true
				return a.act()
			})
		}
		return model.WithRunLock(homeDir, *taskID, a.act)
	})
}

type actCall struct {
	env
	home                                                                record.Home
	taskID, role, session, input, runID, raw, parsedBy, patchPath, unit string
	// integrationLocked: the call took the integration lock because the run was at the integration green.
	integrationLocked bool
	run               model.Run
	lane              map[string]any
	host              stepHost
	// prefix names a lane's evidence: its unit and a slash.
	prefix string
	detail map[string]any
}

// integrationGreenPending is true while the run waits for the green role to repair a merge.
func integrationGreenPending(run model.Run) bool {
	return run["phase"] == "tdd" && model.Str(model.Obj(run["tdd"])["step"]) == model.IntegrationGreen
}

// record saves the run (or the lane) and one event of this call; bind is applied to the run first.
func (a *actCall) record(event string, extra map[string]any, bind func(model.Run) error) error {
	detail := map[string]any{}
	maps.Copy(detail, a.detail)
	maps.Copy(detail, extra)
	return a.host.saveWith(bind, event, detail)
}

func (a *actCall) bumpOp() {
	if a.lane != nil {
		a.lane["ops_used"] = model.Int(a.lane["ops_used"]) + 1
		return
	}
	model.BumpOp(a.run)
}

func (a *actCall) act() error {
	run, err := model.LoadRun(a.home, a.taskID)
	if err != nil {
		return err
	}
	a.run = run
	if a.runID != "" && a.runID != model.Str(run["run_id"]) {
		return model.RejectSuperseded(a.home, a.taskID, a.runID)
	}
	if a.unit != "" {
		if a.lane, err = model.LoadLane(a.home, a.taskID, a.unit); err != nil {
			return err
		}
	}
	if phase := model.Str(run["phase"]); phase == "local-verified" || phase == "stopped" || phase == "paused" {
		return fmt.Errorf("run is %s; no worker output is accepted", phase)
	}
	integrating := a.lane == nil && integrationGreenPending(run)
	if integrating != a.integrationLocked {
		return errors.New("the run moved between locking and acting; retry the call")
	}
	a.host = stepHost{env: a.env, home: a.home, run: run}
	switch {
	case a.lane != nil:
		if status := model.Str(a.lane["status"]); status != "active" {
			return fmt.Errorf("lane %s is %s; no worker output is accepted", a.unit, status)
		}
		a.host.lane = a.lane
		budgets := model.Obj(run["budgets"])
		budgets["ops_used"] = model.Int(budgets["ops_used"]) + model.LaneOpsUsed(a.home, a.taskID)
	case integrating:
		a.host = integratingHost(a.env, a.home, run)
	}
	if err := model.CheckBudgets(run); err != nil {
		return err
	}
	kind, err := laneRole(run, a.role, a.unit)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(a.input)
	if err != nil {
		return err
	}
	var seq int
	if a.lane == nil {
		events, err := model.ReadEvents(a.home, a.taskID)
		if err != nil {
			return err
		}
		seq = len(events) + 1
	} else {
		a.lane["acts"] = model.Int(a.lane["acts"]) + 1
		seq, a.prefix = model.Int(a.lane["acts"]), a.unit+"/"
	}
	ref, err := evidence.Write(a.home, a.taskID, fmt.Sprintf("%sworker-output-%d.json", a.prefix, seq), data)
	if err != nil {
		return err
	}
	a.detail = map[string]any{"role": a.role, "output": ref, "parsed_by": a.parsedBy}
	if a.raw != "" {
		whole, err := os.ReadFile(a.raw)
		if err != nil {
			return err
		}
		if a.detail["raw"], err = evidence.Write(a.home, a.taskID, fmt.Sprintf("%sworker-raw-%d.txt", a.prefix, seq), whole); err != nil {
			return err
		}
	}
	tool, targs, patch, rejected, err := a.check(data, kind, seq, integrating)
	if err != nil {
		return err
	}
	if rejected != nil {
		a.bumpOp()
		if err := a.record("worker-output-rejected", map[string]any{"error": rejected.Error()}, nil); err != nil {
			return err
		}
		if a.lane != nil {
			_, _ = a.laneBudget()
		}
		return rejected
	}
	bind := func(target model.Run) error { return model.BindSession(target, a.role, a.session) }
	if err := a.record("worker-output", map[string]any{"tool": tool}, bind); err != nil {
		if a.lane != nil {
			a.bumpOp()
			_ = a.record("worker-output-rejected", map[string]any{"error": err.Error()}, nil)
		}
		return err
	}
	switch tool {
	case "review":
		return recordReview(a.env, a.home, a.taskID, a.role, a.session, reviewVerdicts[model.Str(targs["verdict"])], a.input)
	case "verification_done":
		patchRef, _ := a.detail["patch"].(evidence.Ref)
		return recordVerification(a.host, a.role, a.session, targs, patch, patchRef, ref)
	case "escalate":
		return a.escalate(model.Str(targs["question"]))
	}
	if err := requireProbes(run); err != nil {
		return err
	}
	worktree := model.Str(run["worktree"])
	if a.lane != nil {
		worktree = model.Str(a.lane["worktree"])
		err = checkLaneWorktree(a.env, a.lane)
	} else {
		err = checkWorktree(a.env, run)
	}
	if err != nil {
		return err
	}
	if tool == "test_list_ready" || tool == "no_cheat_left" || tool == "engineer_done" {
		a.bumpOp()
	}
	engine := tdd.Engine{Home: a.home, Run: run, Host: a.host, Repo: a.Trees(worktree), Lane: a.lane}
	var message string
	switch tool {
	case "test_list_ready":
		message, err = engine.Analyze(targs)
	case "red_test_ready":
		message, err = engine.Red(targs)
	case "no_cheat_left":
		message, err = engine.NoCheatLeft(targs)
	case "engineer_done":
		message, err = engine.EngineerDone(targs)
	case "mutant_equivalent":
		message, err = engine.MutantEquivalent(targs)
	case "green_ready":
		message, err = engine.Green(patch)
	case "refactor_done":
		message, err = engine.Refactor(targs, patch)
	}
	if err != nil {
		if a.lane != nil {
			if tool == "green_ready" && tdd.ScopeRefusedAfterIntegration(a.lane) {
				return a.toIntegrationGreen(err)
			}
			_, _ = a.laneBudget()
		}
		return err
	}
	if a.lane != nil {
		paused, err := a.laneBudget()
		if err != nil {
			return err
		}
		if paused != "" {
			message = paused
		}
	}
	fmt.Fprintln(a.stdout, message)
	return nil
}

// laneBudget pauses the lane when this call spent the last of its share of operations.
func (a *actCall) laneBudget() (string, error) {
	return tdd.Engine{Home: a.home, Run: a.run, Host: a.host, Lane: a.lane}.LaneBudgetPause()
}

// escalate asks the human a question: the run, the lane or the integration green pauses.
func (a *actCall) escalate(question string) error {
	if a.lane != nil {
		if err := escalateLane(a.host, a.lane, question); err != nil {
			return err
		}
		fmt.Fprintf(a.stdout, "escalated to human (lane %s paused): %s\n", a.unit, question)
		return nil
	}
	if err := model.Pause(a.run, question, ""); err != nil {
		return err
	}
	if err := a.host.Save("human-contact", map[string]any{"question": question}); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "escalated to human (run paused): %s\n", question)
	return nil
}

// toIntegrationGreen is for a reopened lane whose green wrote outside its owns: the lane merges
// again for the integration green, under the integration lock. cause is the refusal it got.
func (a *actCall) toIntegrationGreen(cause error) error {
	return model.WithIntegrationLock(a.home, a.taskID, func() error {
		fresh, err := model.LoadRun(a.home, a.taskID)
		if err != nil {
			return err
		}
		host := integratingHost(a.env, a.home, fresh)
		moved, err := tdd.Engine{Home: a.home, Run: fresh, Host: host, Repo: a.Trees(model.Str(fresh["worktree"]))}.ToIntegrationGreen(a.lane)
		if err != nil {
			return err
		}
		return fmt.Errorf("%v; %s", cause, moved)
	})
}

// check parses the output against the registry, checks the session and reads the patch. A problem
// with the worker's output is rejected (a failed step that costs an operation); any other error is returned.
func (a *actCall) check(data []byte, kind string, seq int, integrating bool) (tool string, args map[string]any, patch string, rejected, err error) {
	tool, args, rejected = tools.Parse(string(data), kind)
	if rejected != nil {
		return
	}
	if rejected = model.CheckSession(a.run, a.role, a.session); rejected != nil {
		return
	}
	if integrating && tool != "green_ready" && tool != "escalate" {
		rejected = fmt.Errorf("the run is at integration green: only the green role's green_ready or escalate is accepted, not %s", tool)
		return
	}
	var body []byte
	if !slices.Contains(patchTools, tool) {
		if a.patchPath != "" {
			rejected = fmt.Errorf("--patch applies only to green_ready, refactor_done and verification_done, not %s", tool)
		}
		return
	}
	if a.patchPath == "" {
		rejected = fmt.Errorf("%s needs --patch FILE: the diff of the blind worktree (an empty file when nothing changed)", tool)
		return
	}
	if body, err = os.ReadFile(a.patchPath); err != nil {
		rejected, err = fmt.Errorf("cannot read --patch %s: %v", a.patchPath, err), nil
		return
	}
	if a.detail["patch"], err = evidence.Write(a.home, a.taskID, fmt.Sprintf("%sworker-patch-%d.patch", a.prefix, seq), body); err != nil {
		return
	}
	if !utf8.Valid(body) {
		rejected = errors.New("the patch is not valid UTF-8")
		return
	}
	return tool, args, string(body), nil, nil
}
