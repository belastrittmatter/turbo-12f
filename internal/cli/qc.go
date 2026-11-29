package cli

import (
	"flag"
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

const e2eTier = "e2e"

// checkCandidateTree refuses to act on a worktree that is not exactly the pinned candidate: it
// must be on its branch, clean, and at the candidate commit. It returns the worktree's git.
func checkCandidateTree(e env, run model.Run, action string) (tdd.Repo, error) {
	if err := checkWorktree(e, run); err != nil {
		return nil, err
	}
	repo := e.Trees(model.Str(run["worktree"]))
	clean, err := repo.IsClean()
	if err != nil {
		return nil, err
	}
	if !clean {
		return nil, fmt.Errorf("refusing %s: worktree has uncommitted changes", action)
	}
	head, err := repo.Head()
	if err != nil {
		return nil, err
	}
	if head != candidateCommit(run) {
		return nil, fmt.Errorf("refusing %s: HEAD moved since the final step", action)
	}
	return repo, nil
}

// repairStepText names the tdd step a repair put the run at, for the message that says so.
func repairStepText(run model.Run) string {
	step := model.Str(model.Obj(run["tdd"])["step"])
	if step == "analyzer" {
		return "the analyzer"
	}
	return step
}

func candidateCommit(run model.Run) string { return model.Str(model.Obj(run["candidate"])["commit"]) }

// sendBack records a repair: a failed QC step, a changes-requested review or a surviving mutant
// sends the run back into the tdd loop, or past the repair cap pauses it. It returns the new phase.
func sendBack(host stepHost, source string, ref map[string]any, detail map[string]any) (string, error) {
	run := host.run
	phase, err := model.RepairOrPause(run, source, ref)
	if err != nil {
		return "", err
	}
	b := model.Obj(run["budgets"])
	merged := map[string]any{"source": source, "report": ref["name"],
		"repairs_used": model.Int(b["repairs_used"]), "repair_cap": model.Int(b["repair_cap"])}
	maps.Copy(merged, detail)
	if phase == "tdd" {
		tdd := model.Obj(run["tdd"])
		merged["step"], merged["mode"] = tdd["step"], tdd["mode"]
		return phase, host.Save("tdd-repair", merged)
	}
	return phase, host.Save("repair-cap", merged)
}

// cmdQC runs the next deterministic QC step of the candidate in the sandbox: static, then
// verification. The review step is the reviewers' (`review`). It is its own command, not part of
// `check`, so `check` stays a quick re-verification that never starts a long run.
func cmdQC(e env, set *flag.FlagSet, args []string) error {
	home, taskID, err := runFlags(e, set, args)
	if err != nil {
		return err
	}
	return withRunActivity(home, taskID, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		return runQC(stepHost{env: e, home: home, run: run})
	})
}

func runQC(host stepHost) error {
	run := host.run
	if phase := model.Str(run["phase"]); phase != "qc" {
		return fmt.Errorf("qc requires phase 'qc', run is %s", profile.Repr(phase))
	}
	if err := model.CheckBudgets(run); err != nil {
		return err
	}
	if err := requireProbes(run); err != nil {
		return err
	}
	repo, err := checkCandidateTree(host.env, run, "qc")
	if err != nil {
		return err
	}
	switch model.QCStepOf(run) {
	case model.QCStatic:
		return runStatic(host, repo)
	case model.QCVerification:
		return runVerification(host)
	case model.QCVerifier:
		return fmt.Errorf("QC is at its verifier step on %.12s: the verifier acts next (%s)", candidateCommit(run), model.NextStep(run))
	case model.QCReview:
		return fmt.Errorf("QC is at its review step on %.12s: the reviewers act next (%s)", candidateCommit(run), model.NextStep(run))
	}
	return fmt.Errorf("QC already passed on the candidate %.12s; run check", candidateCommit(run))
}

// runStatic runs the static checks that have not passed on the candidate, in order, each in a fresh
// checkout. The first failure ends the step: a failure that names a test file goes back to red, any
// other is a repair for green.
func runStatic(host stepHost, repo tdd.Repo) error {
	run := host.run
	commit := candidateCommit(run)
	qc := model.Obj(run["qc"])
	for model.NextStatic(run) != nil {
		entry := model.NextStatic(run)
		name := model.Str(entry["name"])
		obs, deps, err := host.observeCommand(commit, model.StringList(entry["command"]), commandRun{})
		if err != nil {
			return err
		}
		failed := obs.TimedOut || obs.ExitCode != 0
		file := fmt.Sprintf("static-%s-output.txt", name)
		if failed {
			file = fmt.Sprintf("static-%s-failed-%d.txt", name, model.Int(model.Obj(run["budgets"])["repairs_used"])+1)
		}
		out, err := host.storeCommand(obs, deps, file)
		if err != nil {
			return err
		}
		model.BumpOp(run)
		entry["commit"], entry["observation"] = commit, out.Ref
		if !failed {
			entry["status"] = "passed"
			if err := host.Save("static-passed", map[string]any{"static": name, "duration_s": out.DurationS}); err != nil {
				return err
			}
			fmt.Fprintf(host.stdout, "static %s: passed\n", name)
			continue
		}
		entry["status"] = "failed"
		if err := host.Save("static-failed", map[string]any{"step": name, "static": name, "exit_code": out.ExitCode,
			"duration_s": out.DurationS, "output": lastChars(out.Output, reportTailChars)}); err != nil {
			return err
		}
		source, where, err := routeStatic(repo, model.Obj(run["tdd"]), out.Output)
		if err != nil {
			return err
		}
		if model.IsDeep(run) {
			source, where = model.RepairFromStatic, tdd.EngineerStep
		}
		phase, err := sendBack(host, source, out.Ref, map[string]any{"static": name})
		if err != nil {
			return err
		}
		b := model.Obj(run["budgets"])
		why := fmt.Sprintf("exit=%d", out.ExitCode)
		if out.TimedOut {
			why += ", killed at the run's time limit"
		}
		if phase == "paused" {
			return fmt.Errorf("static check %s failed (%s) and the repair cap (%d) is exceeded; run paused for a human — the failing output is %v",
				profile.Repr(name), why, model.Int(b["repair_cap"]), out.Ref["name"])
		}
		return fmt.Errorf("static check %s failed (%s); back to tdd at %s, repairs used %d/%d",
			profile.Repr(name), why, where, model.Int(b["repairs_used"]), model.Int(b["repair_cap"]))
	}
	qc["step"] = model.QCVerification
	if err := host.Save("static-cleared", map[string]any{"commit": commit[:12], "checks": len(model.List(qc["static"]))}); err != nil {
		return err
	}
	fmt.Fprintf(host.stdout, "static: every check passed on %s; verification next\n", commit[:12])
	return nil
}

// pathLike is a word of a command's output that could be a file path.
var pathLike = regexp.MustCompile(`[A-Za-z0-9_@+./-]+\.[A-Za-z0-9]+`)

// routeStatic says where a static failure goes: a failure whose output names a tracked test file (one
// that matches a tier's test globs) goes back to the analyzer's tier-fix mode, where red edits the test,
// because green cannot see tests; any other goes to green. Paths in the output may be relative to a subfolder (`go vet` prints `./x_test.go`), so a
// word that is the tail of a test file's path names it. It returns the repair source and the step.
func routeStatic(repo tdd.Repo, record map[string]any, output string) (source, where string, err error) {
	patterns := tdd.TestGlobs(record)
	if len(patterns) == 0 {
		return model.RepairFromStatic, "green", nil
	}
	tracked, err := repo.TrackedFiles()
	if err != nil {
		return "", "", err
	}
	words := map[string]bool{}
	for _, w := range pathLike.FindAllString(output, -1) {
		words[strings.TrimPrefix(w, "./")] = true
	}
	for _, file := range tracked {
		if !globs.Match(file, patterns) {
			continue
		}
		if strings.Contains(output, file) {
			return model.RepairFromStaticTest, "analyzer", nil
		}
		for w := range words {
			if file == w || strings.HasSuffix(file, "/"+w) {
				return model.RepairFromStaticTest, "analyzer", nil
			}
		}
	}
	return model.RepairFromStatic, "green", nil
}

// runVerification is the e2e part of the second QC step: the e2e tier on the candidate. A profile with
// no e2e tier has nothing to run and records the skip. Passed or skipped, the verifier worker runs
// next (live feature checks and formal models, `verification_done`). A failure is a repair for green.
func runVerification(host stepHost) error {
	run := host.run
	commit := candidateCommit(run)
	qc := model.Obj(run["qc"])
	tier := model.Obj(model.Obj(model.Obj(run["tdd"])["tiers"])[e2eTier])
	if tier == nil {
		qc["verification"] = map[string]any{"status": "skipped", "reason": "the profile has no e2e tier", "at": model.NowS()}
		qc["step"] = model.QCVerifier
		if err := host.Save("verification-skipped", map[string]any{"commit": commit[:12], "reason": "the profile has no e2e tier"}); err != nil {
			return err
		}
		fmt.Fprintf(host.stdout, "verification: skipped on %s — the profile has no e2e tier; the verifier next\n", commit[:12])
		return nil
	}
	result, deps, err := host.observeTier(commit, e2eTier, model.StringList(tier["command"]))
	if err != nil {
		return err
	}
	failed := result.BuildFailed() || result.Test.TimedOut || result.Test.ExitCode != 0
	name := "verification-output.txt"
	if failed {
		name = fmt.Sprintf("verification-failed-%d.txt", model.Int(model.Obj(run["budgets"])["repairs_used"])+1)
	}
	out, err := host.storeTier(result, deps, e2eTier, name)
	if err != nil {
		return err
	}
	model.BumpOp(run)
	if !failed {
		qc["verification"] = map[string]any{"status": "passed", "observation": out.Ref, "at": model.NowS()}
		qc["step"] = model.QCVerifier
		if err := host.Save("verification-passed", map[string]any{"commit": commit[:12], "duration_s": out.DurationS}); err != nil {
			return err
		}
		fmt.Fprintf(host.stdout, "verification: passed on %s in %.1fs; the verifier next\n", commit[:12], out.DurationS)
		return nil
	}
	qc["verification"] = map[string]any{"status": "failed", "observation": out.Ref, "at": model.NowS()}
	if err := host.Save("verification-failed", map[string]any{"step": "verification", "exit_code": out.ExitCode, "duration_s": out.DurationS,
		"output": lastChars(out.Output, reportTailChars)}); err != nil {
		return err
	}
	phase, err := sendBack(host, model.RepairFromVerification, out.Ref, nil)
	if err != nil {
		return err
	}
	b := model.Obj(run["budgets"])
	why := fmt.Sprintf("exit=%d", out.ExitCode)
	switch {
	case out.BuildFailed:
		why += ", the test build failed"
	case out.TimedOut:
		why += fmt.Sprintf(", killed at the QC timeout of %ds", model.Int(model.Obj(run["tdd"])["qc_timeout_s"]))
	}
	if phase == "paused" {
		return fmt.Errorf("verification failed (%s) and the repair cap (%d) is exceeded; run paused for a human — the failing output is %v",
			why, model.Int(b["repair_cap"]), out.Ref["name"])
	}
	return fmt.Errorf("verification failed (%s); back to tdd at %s, repairs used %d/%d",
		why, repairStepText(run), model.Int(b["repairs_used"]), model.Int(b["repair_cap"]))
}
