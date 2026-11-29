package cli

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// runCommand loads the run under its lock and hands it to fn with a host that saves it.
func runCommand(e env, set *flag.FlagSet, args []string, required []string, fn func(host stepHost) error) error {
	home, taskID, err := runFlags(e, set, args, required...)
	if err != nil {
		return err
	}
	return withRunHost(e, home, taskID, fn)
}

// withRunHost is runCommand for flags already parsed.
func withRunHost(e env, home record.Home, taskID string, fn func(host stepHost) error) error {
	return withRunActivity(home, taskID, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		return fn(stepHost{env: e, home: home, run: run})
	})
}

// cmdPause stops the run for a human, whatever it was doing; time spent paused is free.
func cmdPause(e env, set *flag.FlagSet, args []string) error {
	reason := set.String("reason", "", "why the run is paused")
	return runCommand(e, set, args, []string{"reason"}, func(host stepHost) error {
		run := host.run
		phase := model.Str(run["phase"])
		if slices.Contains([]string{"local-verified", "stopped", "paused"}, phase) {
			return fmt.Errorf("cannot pause from phase %s", profile.Repr(phase))
		}
		run["prior_phase"] = phase
		if err := model.Transition(run, "paused"); err != nil {
			return err
		}
		if err := host.Save("paused", map[string]any{"reason": *reason, "prior_phase": phase}); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "paused: task=%s (was %s) — %s\n", model.TaskID(run), phase, *reason)
		return nil
	})
}

// cmdStop ends a run for good and records what it used.
func cmdStop(e env, set *flag.FlagSet, args []string) error {
	reason := set.String("reason", "", "why the run is stopped")
	return runCommand(e, set, args, []string{"reason"}, func(host stepHost) error {
		run := host.run
		if phase := model.Str(run["phase"]); phase == "local-verified" || phase == "stopped" {
			return fmt.Errorf("cannot stop from phase %s", profile.Repr(phase))
		}
		run["stop_reason"] = *reason
		if err := model.Transition(run, "stopped"); err != nil {
			return err
		}
		model.RecordMeasurements(run)
		if err := host.Save("stopped", map[string]any{"reason": *reason}); err != nil {
			return err
		}
		host.dropTempDir(model.TaskID(run))
		fmt.Fprintf(e.stdout, "stopped: task=%s — %s\n", model.TaskID(run), *reason)
		return nil
	})
}

// cmdEscalate asks the human a question and pauses the run until the answer arrives.
func cmdEscalate(e env, set *flag.FlagSet, args []string) error {
	question := set.String("question", "", "what the human is asked")
	unit := set.String("unit", "", "pause this lane alone")
	home, taskID, err := runFlags(e, set, args, "question")
	if err != nil {
		return err
	}
	if *unit != "" {
		return cmdEscalateLane(e, home, taskID, *unit, *question)
	}
	return withRunHost(e, home, taskID, func(host stepHost) error {
		run := host.run
		if phase := model.Str(run["phase"]); slices.Contains([]string{"local-verified", "stopped", "paused"}, phase) {
			return fmt.Errorf("cannot escalate from phase %s", profile.Repr(phase))
		}
		if err := model.Pause(run, *question, ""); err != nil {
			return err
		}
		if err := host.Save("human-contact", map[string]any{"question": *question}); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "escalated to human (run paused): %s\n", *question)
		return nil
	})
}

// optionalInt is an integer flag that tells whether it was given.
type optionalInt struct {
	value int
	set   bool
}

func (o *optionalInt) String() string { return strconv.Itoa(o.value) }

func (o *optionalInt) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil {
		return errors.New("must be an integer")
	}
	o.value, o.set = n, true
	return nil
}

// cmdResume continues a paused run, after a human answer when one was asked for. It refuses when the
// worktree is not where the pause left it, a locked test changed, evidence changed, or the log fails.
func cmdResume(e env, set *flag.FlagSet, args []string) error {
	answer := set.String("answer", "", "the human's answer to an open escalation")
	var repairCap, cycleLimit optionalInt
	set.Var(&repairCap, "repair-cap", "raise the repair cap")
	set.Var(&cycleLimit, "cycle-limit", "raise the cycle limit")
	unit := set.String("unit", "", "resume one paused lane instead of the run")
	var opLimit optionalInt
	set.Var(&opLimit, "op-limit", "with --unit: raise the lane's operation share")
	home, taskID, err := runFlags(e, set, args)
	if err != nil {
		return err
	}
	if *unit != "" {
		return withLaneActivity(home, taskID, *unit, func() error {
			return resumeLane(e, home, taskID, *unit, strings.TrimSpace(*answer), repairCap, cycleLimit, opLimit)
		})
	}
	if opLimit.set {
		return errors.New("--op-limit belongs to a lane: resume with --unit")
	}
	return withRunHost(e, home, taskID, func(host stepHost) error {
		return resume(host, strings.TrimSpace(*answer), repairCap, cycleLimit)
	})
}

func resume(host stepHost, answer string, repairCapFlag, cycleLimitFlag optionalInt) error {
	run, home := host.run, host.home
	taskID := model.TaskID(run)
	if phase := model.Str(run["phase"]); phase != "paused" {
		return fmt.Errorf("resume requires phase 'paused', run is %s", profile.Repr(phase))
	}
	pending := model.OpenEscalation(run)
	if pending != nil && answer == "" {
		return fmt.Errorf("run is waiting on a human answer to: %s; resume with --answer", profile.Repr(pending["question"]))
	}
	if answer != "" && pending == nil {
		return errors.New("no open question to answer; resume without --answer")
	}
	b := model.Obj(run["budgets"])
	repairCap, cycleLimit := model.Int(b["repair_cap"]), model.Int(b["cycle_limit"])
	if repairCapFlag.set {
		repairCap = repairCapFlag.value
	}
	if cycleLimitFlag.set {
		cycleLimit = cycleLimitFlag.value
	}
	if repairCap < model.Int(b["repair_cap"]) || cycleLimit < model.Int(b["cycle_limit"]) {
		return fmt.Errorf("--repair-cap and --cycle-limit can only raise a limit (now %d and %d)", model.Int(b["repair_cap"]), model.Int(b["cycle_limit"]))
	}
	if used := model.Int(b["repairs_used"]); used > repairCap {
		return fmt.Errorf("refusing resume: %d repairs are used and the repair cap is %d, so every step would be refused again; "+
			"the operator decides whether the run may try more: resume --repair-cap N with N >= %d", used, repairCap, used)
	}
	record := model.Obj(run["tdd"])
	if pending != nil && pending["kind"] == "cycle-limit" && model.Int(record["cycle"]) >= cycleLimit {
		return fmt.Errorf("refusing resume: %d cycles are done and the cycle limit is %d; raise it: resume --cycle-limit N with N > %d",
			model.Int(record["cycle"]), cycleLimit, model.Int(record["cycle"]))
	}
	prior := model.Str(run["prior_phase"])
	if err := checkWorktree(host.env, run); err != nil {
		return err
	}
	repo := host.Trees(model.Str(run["worktree"]))
	if expected := expectedHead(run, prior); expected != "" {
		head, err := repo.Head()
		if err != nil {
			return err
		}
		if head != expected {
			return fmt.Errorf("refusing resume: HEAD moved while paused (expected %.12s, found %.12s)", expected, head)
		}
	}
	changed, err := lockedTestsProblem(repo, record)
	if err != nil {
		return err
	}
	if changed != "" {
		return fmt.Errorf("refusing resume: test files changed while paused: %s", changed)
	}
	var tampered error
	walkRefs("", run, func(_ string, ref evidence.Ref) {
		if err := evidence.VerifyRef(home, taskID, ref); err != nil && tampered == nil {
			tampered = err
		}
	})
	if tampered != nil {
		return tampered
	}
	if err := verifyChainOrError(home, run); err != nil {
		return err
	}
	b["repair_cap"], b["cycle_limit"] = repairCap, cycleLimit
	if pending != nil {
		pending["answer"], pending["answered_at"] = answer, model.NowS()
		if err := host.Save("human-response", map[string]any{"question": pending["question"], "answer": answer}); err != nil {
			return err
		}
		switch pending["kind"] {
		case "attempt-limit":
			attempts := map[string]any{}
			for step := range model.Obj(record["attempts"]) {
				attempts[step] = 0
			}
			record["attempts"] = attempts
		}
	}
	if err := model.Transition(run, prior); err != nil {
		return err
	}
	run["prior_phase"] = nil
	if err := host.Save("resumed", map[string]any{"phase": prior, "repair_cap": repairCap, "cycle_limit": cycleLimit}); err != nil {
		return err
	}
	fmt.Fprintf(host.stdout, "resumed: task=%s phase=%s\n", model.TaskID(run), prior)
	return nil
}
