package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// cmdVerify re-checks a run from its record alone: the event chain, every evidence ref, that the
// recorded exit codes agree with the recorded statuses, that the worktree is where the phase says
// it is, and that an issued manifest is unchanged. It changes nothing.
func cmdVerify(e env, set *flag.FlagSet, args []string) error {
	home, taskID, err := runFlags(set, args)
	if err != nil {
		return err
	}
	var checks []check
	err = withRunActivity(home, taskID, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		problems := model.VerifyChain(home, run)
		checks = append(checks, check{"event-chain", len(problems) == 0, firstThree(problems)})
		var refProblems []string
		walkRefs("", run, func(label string, ref evidence.Ref) {
			if err := evidence.VerifyRef(home, ref); err != nil {
				refProblems = append(refProblems, label+": "+err.Error())
			}
		})
		checks = append(checks, check{"evidence-refs", len(refProblems) == 0, firstThree(refProblems)})
		exit := exitCodeProblems(run)
		checks = append(checks, check{"exit-codes", len(exit) == 0, firstThree(exit)})
		checks = append(checks, worktreeCheck(e, run), manifestCheck(home, run))
		return nil
	})
	if err != nil {
		return err
	}
	failed := false
	for _, c := range checks {
		line := "PASS " + c.name
		switch {
		case !c.ok:
			failed = true
			line = "FAIL " + c.name
			if c.detail != "" {
				line += ": " + c.detail
			}
		case c.detail != "":
			line += " (" + c.detail + ")"
		}
		fmt.Fprintln(e.stdout, line)
	}
	if failed {
		return errFailed
	}
	return nil
}

// cmdRepair is the operator's recovery from a kill that fell between a save and its event, or cut an
// event short. It is a command a person runs, never a step another command takes: it records the
// gap in a `recovered` event, and refuses every other break in the chain. See model.Repair.
func cmdRepair(e env, set *flag.FlagSet, args []string) error {
	home, taskID, err := runFlags(set, args)
	if err != nil {
		return err
	}
	return withRunActivity(home, taskID, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		got, err := model.Repair(home, run)
		if err != nil {
			return err
		}
		switch {
		case got.Event != nil:
			fmt.Fprintf(e.stdout, "repaired: task=%s recovered event %v after event %v (partial line dropped: %d bytes)\n",
				taskID, got.Event["seq"], model.Obj(got.Event["detail"])["last_seq"], got.TornBytes)
		case got.TornBytes > 0:
			fmt.Fprintf(e.stdout, "repaired: task=%s partial last line dropped (%d bytes)\n", taskID, got.TornBytes)
		default:
			fmt.Fprintf(e.stdout, "nothing to repair: task=%s\n", taskID)
		}
		return nil
	})
}

// exitCodeProblems are the places where a recorded status and the recorded exit code disagree:
// hashes alone do not prove a test passed.
func exitCodeProblems(run model.Run) []string {
	var problems []string
	record := model.Obj(run["tdd"])
	for _, h := range model.List(record["history"]) {
		entry := model.Obj(h)
		where := fmt.Sprintf("tdd cycle %v", entry["cycle"])
		if entry["red"] != nil {
			if obs := evidence.Observed(entry["red"]); (obs["exit_code"] != nil && model.Int(obs["exit_code"]) == 0) || obs["timed_out"] == true {
				problems = append(problems, where+": the red run did not fail")
			}
		}
		for _, key := range []string{"green_tests", "green_tier", "green_lint", "refactor_tests", "refactor_lint", "tier_fix"} {
			if entry[key] != nil && !evidence.Passing(entry[key]) {
				problems = append(problems, fmt.Sprintf("%s: %s did not pass", where, key))
			}
		}
	}
	for _, m := range model.List(record["merges"]) {
		merge := model.Obj(m)
		for _, key := range []string{"tests", "lint"} {
			if merge[key] != nil && !evidence.Passing(merge[key]) {
				problems = append(problems, fmt.Sprintf("merge of lane %v: %s did not pass", merge["unit"], key))
			}
		}
	}
	candidate := candidateCommit(run)
	if final := model.Obj(record["final"]); final != nil {
		for _, key := range []string{"tests", "lint"} {
			if final[key] != nil && !evidence.Passing(final[key]) {
				problems = append(problems, fmt.Sprintf("tdd final %s did not pass", key))
			}
		}
		if candidate != "" && final["commit"] != candidate {
			problems = append(problems, "tdd final run was not made on the candidate")
		}
	}
	if qc := model.Obj(run["qc"]); qc != nil && run["phase"] != "tdd" {
		for _, s := range model.List(qc["static"]) {
			entry := model.Obj(s)
			if entry["status"] != "passed" {
				continue
			}
			if !evidence.Passing(entry["observation"]) {
				problems = append(problems, fmt.Sprintf("static check '%v' passed but its observation failed or timed out", entry["name"]))
			}
			if candidate != "" && entry["commit"] != candidate {
				problems = append(problems, fmt.Sprintf("static check '%v' was not run on the candidate", entry["name"]))
			}
		}
		if v := model.Obj(qc["verification"]); v != nil && v["status"] == "passed" && !evidence.Passing(v["observation"]) {
			problems = append(problems, "verification passed but its observation failed or timed out")
		}
		if candidate != "" && qc["commit"] != candidate {
			problems = append(problems, "QC was not run on the candidate")
		}
	}
	return problems
}

func worktreeCheck(e env, run model.Run) check {
	if run["phase"] == "stopped" {
		return check{"worktree", true, "run stopped, HEAD not pinned"}
	}
	if err := checkWorktree(e, run); err != nil {
		return check{"worktree", false, err.Error()}
	}
	repo := e.Trees(model.Str(run["worktree"]))
	changed, err := lockedTestsProblem(repo, model.Obj(run["tdd"]))
	if err != nil {
		return check{"worktree", false, err.Error()}
	}
	detail := ""
	if changed != "" {
		detail = "test files changed since the red commit: " + changed
	}
	phase := model.Str(run["phase"])
	if phase == "paused" {
		phase = model.Str(run["prior_phase"])
	}
	if expected := expectedHead(run, phase); expected != "" {
		head, err := repo.Head()
		if err != nil {
			return check{"worktree", false, err.Error()}
		}
		if head != expected {
			detail = fmt.Sprintf("HEAD moved (expected %.12s)", expected)
		}
	}
	return check{"worktree", detail == "", detail}
}

func manifestCheck(home string, run model.Run) check {
	taskID := model.TaskID(run)
	events, err := model.ReadEvents(model.EventsPath(home, taskID), taskID)
	if err != nil {
		return check{"manifest", false, err.Error()}
	}
	var last model.Event
	for _, event := range events {
		detail := model.Obj(event["detail"])
		if event["type"] == "manifest" || (event["type"] == "verified" && detail["manifest_sha256"] != nil) {
			last = event
		}
	}
	if last == nil {
		return check{"manifest", true, "not issued yet"}
	}
	detail := model.Obj(last["detail"])
	if out := model.Str(detail["out"]); out != "" {
		return check{"manifest", true, fmt.Sprintf("issued to %s (outside state home, not re-hashed)", out)}
	}
	recorded := model.Str(detail["manifest_sha256"])
	if recorded == "" {
		recorded = model.Str(detail["sha256"])
	}
	if recorded == "" {
		return check{"manifest", false, "issued event has no sha256"}
	}
	path := filepath.Join(evidence.Dir(home, taskID), "manifest.txt")
	actual, err := store.SHA256File(path)
	switch {
	case os.IsNotExist(err):
		return check{"manifest", false, "manifest.txt missing"}
	case err != nil:
		return check{"manifest", false, err.Error()}
	case actual != recorded:
		return check{"manifest", false, "manifest.txt changed since issue"}
	}
	return check{"manifest", true, "matches issued sha256 " + strings.TrimSpace(recorded[:12])}
}
