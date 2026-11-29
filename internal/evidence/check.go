package evidence

import (
	"fmt"
	"github.com/huyle-gradion/turbo-12f/internal/record"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// Observed is the observation a ref carries (empty when it has none).
func Observed(ref any) map[string]any {
	return model.Obj(model.Obj(ref)["observation"])
}

// Passing says the observation exited 0 and was not killed by a timeout.
func Passing(ref any) bool {
	obs := Observed(ref)
	return model.Int(obs["exit_code"]) == 0 && obs["exit_code"] != nil && obs["timed_out"] != true
}

// expectExit re-hashes the ref and checks its exit code says a passing or failing run.
func expectExit(h record.Home, scope string, ref any, label string, passing bool) error {
	if err := VerifyRef(h, scope, model.Obj(ref)); err != nil {
		return err
	}
	obs := Observed(ref)
	if obs["timed_out"] == true {
		return fmt.Errorf("%s evidence is a timeout, not a result", label)
	}
	if (model.Int(obs["exit_code"]) == 0) != passing {
		want := "failing"
		if passing {
			want = "passing"
		}
		return fmt.Errorf("%s evidence does not show a %s run", label, want)
	}
	return nil
}

// VerifyTDD re-hashes and re-reads every artifact of the tdd loop: each red failed, each green
// and refactor check passed, the final run on the candidate passed. Hashes alone do not prove a
// test passed, so the recorded exit codes must agree with the statuses.
func VerifyTDD(h record.Home, run model.Run) error {
	scope := model.TaskID(run)
	tdd := model.Obj(run["tdd"])
	final := model.Obj(tdd["final"])
	if final == nil {
		return fmt.Errorf("check requires the tdd final run")
	}
	if final["commit"] != model.Obj(run["candidate"])["commit"] {
		return fmt.Errorf("the tdd final run was not made on the candidate")
	}
	if err := expectExit(h, scope, final["tests"], "final test", true); err != nil {
		return err
	}
	lint := len(model.StringList(tdd["lint_command"])) > 0
	if lint {
		if final["lint"] == nil {
			return fmt.Errorf("lint is configured but the final run has no lint evidence")
		}
		if err := expectExit(h, scope, final["lint"], "final lint", true); err != nil {
			return err
		}
	}
	for _, item := range model.List(tdd["history"]) {
		entry := model.Obj(item)
		where := fmt.Sprintf("cycle %v", entry["cycle"])
		cycle := entry["kind"] == "cycle"
		if cycle || entry["kind"] == "mutation-kill" {
			if err := expectExit(h, scope, entry["red"], where+" red", false); err != nil {
				return err
			}
		}
		for _, key := range []string{"green_tests", "green_tier", "green_lint", "refactor_tests", "refactor_lint"} {
			if entry[key] != nil {
				if err := expectExit(h, scope, entry[key], where+" "+key, true); err != nil {
					return err
				}
			}
		}
		if cycle && lint && entry["green_lint"] == nil {
			return fmt.Errorf("%s has no green lint evidence", where)
		}
	}
	return nil
}

// VerifyCheck re-validates the whole chain before certifying: the tdd loop, the mutation check
// of final, and every QC step on the candidate. The run must be in phase qc with all steps passed.
func VerifyCheck(h record.Home, run model.Run) error {
	scope := model.TaskID(run)
	if run["phase"] != "qc" {
		return fmt.Errorf("check requires phase 'qc', run is '%v'", run["phase"])
	}
	if model.Obj(run["candidate"]) == nil {
		return fmt.Errorf("check requires a pinned candidate")
	}
	if err := VerifyTDD(h, run); err != nil {
		return err
	}
	candidate := model.Obj(run["candidate"])["commit"]
	if !model.QCPassed(run) {
		return fmt.Errorf("check requires every QC step passed on the candidate %.12s", candidate)
	}
	if mutation := model.Obj(model.Obj(model.Obj(run["tdd"])["final"])["mutation"]); mutation != nil && mutation["evidence"] != nil {
		if err := VerifyRef(h, scope, model.Obj(mutation["evidence"])); err != nil {
			return err
		}
	}
	qc := model.Obj(run["qc"])
	for _, s := range model.List(qc["static"]) {
		entry := model.Obj(s)
		if entry["status"] != "passed" || entry["observation"] == nil {
			return fmt.Errorf("static check '%v' has not passed on this candidate", entry["name"])
		}
		if entry["commit"] != candidate {
			return fmt.Errorf("static check '%v' was not run on the candidate", entry["name"])
		}
		if err := VerifyRef(h, scope, model.Obj(entry["observation"])); err != nil {
			return err
		}
		if !Passing(entry["observation"]) {
			return fmt.Errorf("static check '%v' is marked passed but its observation failed or timed out", entry["name"])
		}
	}
	verification := model.Obj(qc["verification"])
	switch verification["status"] {
	case "skipped":
	case "passed":
		if err := VerifyRef(h, scope, model.Obj(verification["observation"])); err != nil {
			return err
		}
		if !Passing(verification["observation"]) {
			return fmt.Errorf("the verification observation failed or timed out, yet verification is marked passed")
		}
	default:
		return fmt.Errorf("check requires verification passed or skipped on the candidate %.12s", candidate)
	}
	verifier := model.Obj(qc["verifier"])
	if verifier == nil || verifier["status"] != "passed" || verifier["commit"] != candidate {
		return fmt.Errorf("check requires a passing verifier run on the candidate %.12s", candidate)
	}
	if err := VerifyRef(h, scope, model.Obj(verifier["call"])); err != nil {
		return err
	}
	return nil
}
