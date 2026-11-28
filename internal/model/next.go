package model

import (
	"errors"
	"os"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// NextStep says who acts next on the run, and on what, as one short line. The runner routes on
// it: `tdd-step`, `qc` and `check` are scripted steps, `<role>: <verb>` is a worker,
// `human: ...` waits.
func NextStep(run Run) string {
	switch phase := Str(run["phase"]); phase {
	case "ready":
		if IsDeep(run) {
			return "engineer: engineer"
		}
		return "analyzer: analyze"
	case "tdd":
		tdd := Obj(run["tdd"])
		step := "analyzer"
		if s, ok := tdd["step"]; ok {
			step = Str(s)
		}
		switch step {
		case "analyzer":
			return "analyzer: analyze"
		case "lanes":
			rows := List(run["lanes"])
			merged := len(rows) > 0
			for _, row := range rows {
				merged = merged && Obj(row)["status"] == "merged"
			}
			if merged {
				return "tdd-step"
			}
			return "lanes: in flight"
		case "red", "green", "refactor":
			return step + ": " + step
		case "integration-green":
			return "green: green"
		case "engineer":
			return "engineer: engineer"
		}
		return "tdd-step"
	case "qc":
		switch QCStepOf(run) {
		case QCPassedStep:
			return "check"
		case QCVerifier:
			return "verifier: verify"
		case QCReview:
			if pending := PendingReviews(run); len(pending) > 0 {
				return pending[0]
			}
		}
		return "qc"
	case "local-verified":
		return "human: merge"
	case "paused":
		if pending := OpenEscalation(run); pending != nil {
			return "human: answer " + profile.Repr(pending["question"])
		}
		return "human: resume (was " + Str(run["prior_phase"]) + ")"
	case "stopped":
		return "stopped: " + Str(run["stop_reason"])
	}
	return "prepare"
}

// PendingReviews are the review steps (`<role>: review`) the candidate still lacks an approval
// for, in the order of the run's required reviews. It is empty unless QC is at its review step.
// The reviews are independent, so a runner may take them at once; NextStep names the first.
func PendingReviews(run Run) []string {
	if Str(run["phase"]) != "qc" || QCStepOf(run) != QCReview {
		return nil
	}
	commit := Str(Obj(run["candidate"])["commit"])
	var pending []string
	for _, role := range StringList(run["required_reviews"]) {
		if review := LatestReview(run, role, commit); review == nil || review["verdict"] != "approve" {
			pending = append(pending, role+": review")
		}
	}
	return pending
}

// IsBusy says another command holds the run's lock.
func IsBusy(home, taskID string) bool { return lockHeld(LockPath(home, taskID)) }

// lockHeld probes a lock file without creating it or keeping it: held means another process has it.
func lockHeld(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	// Same as withFlock: a forked child's copy of f would keep the probe's lock after Close.
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}
