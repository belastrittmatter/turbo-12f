package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var verdicts = []string{"approve", "changes-requested", "human-gated"}

// reviewVerdicts maps what the reviewer's `review` tool call says to the verdict the core records.
var reviewVerdicts = map[string]string{"merge-ready": "approve", "blocked": "changes-requested",
	"unverified": "changes-requested", "human-gated": "human-gated"}

// cmdReview records a review role's verdict on the candidate, with its report as evidence.
func cmdReview(e env, set *flag.FlagSet, args []string) error {
	role := set.String("role", "", "a review role of the run")
	session := set.String("session", "", "the host's id for the reviewer's worker session")
	verdict := set.String("verdict", "", "approve, changes-requested or human-gated")
	report := set.String("report", "", "review report file (stored as evidence)")
	home := set.String("home", "", "state home")
	taskID := set.String("task-id", "", "task id")
	if err := parse(set, args, "home", "task-id", "role", "session", "verdict", "report"); err != nil {
		return err
	}
	if !slices.Contains(verdicts, *verdict) {
		fmt.Fprintf(set.Output(), "t12: --verdict must be one of %v\n", verdicts)
		set.Usage()
		return errUsage
	}
	homeDir, err := e.openHome(*home)
	if err != nil {
		return err
	}
	return withRunActivity(homeDir, *taskID, func() error {
		return recordReview(e, homeDir, *taskID, *role, *session, *verdict, *report)
	})
}

// recordReview is the review command under the run lock the caller holds (`act` calls it for a
// reviewer's `review` tool call).
func recordReview(e env, home record.Home, taskID, role, session, verdict, reportPath string) error {
	run, err := model.LoadRun(home, taskID)
	if err != nil {
		return err
	}
	kind, err := model.RoleKind(run, role)
	if err != nil {
		return err
	}
	if kind != "review" {
		return fmt.Errorf("%s is a %s role; only review roles record reviews", profile.Repr(role), kind)
	}
	if phase := model.Str(run["phase"]); phase != "qc" {
		return fmt.Errorf("review requires phase 'qc', run is %s", profile.Repr(phase))
	}
	if step := model.QCStepOf(run); step != model.QCReview {
		return fmt.Errorf("review requires the QC step 'review', QC is at %s: static and verification pass first", profile.Repr(step))
	}
	if err := model.CheckBudgets(run); err != nil {
		return err
	}
	if err := requireProbes(run); err != nil {
		return err
	}
	if err := model.CheckSession(run, role, session); err != nil {
		return err
	}
	if err := checkWorktree(e, run); err != nil {
		return err
	}
	commit := candidateCommit(run)
	head, err := e.Trees(model.Str(run["worktree"])).Head()
	if err != nil {
		return err
	}
	if head != commit {
		return errors.New("refusing review: HEAD moved since the final step")
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		return fmt.Errorf("review report not found: %s", reportPath)
	}
	if strings.TrimSpace(string(data)) == "" {
		return errors.New("review report is empty")
	}
	var prior map[string]any
	count := 0
	for _, r := range model.List(run["reviews"]) {
		if review := model.Obj(r); review["role"] == role {
			prior = review
			count++
		}
	}
	ref, err := evidence.Write(home, taskID, fmt.Sprintf("review-%s-%d.md", role, count+1), data)
	if err != nil {
		return err
	}
	if err := model.BindSession(run, role, session); err != nil {
		return err
	}
	model.BumpOp(run)
	var priorName any
	if prior != nil {
		priorName = model.Obj(prior["report"])["name"]
	}
	run["reviews"] = append(model.List(run["reviews"]), map[string]any{
		"role": role, "session": session, "verdict": verdict, "commit": commit, "report": ref,
		"prior_review": priorName, "voided": false, "voided_reason": nil, "at": model.NowS(),
	})
	host := stepHost{env: e, home: home, run: run}
	approvedAll := verdict == "approve" && model.CheckReviews(run) == nil
	if approvedAll {
		model.Obj(run["qc"])["step"] = model.QCPassedStep
	}
	if err := host.Save("reviewed", map[string]any{"role": role, "verdict": verdict, "commit": commit[:12]}); err != nil {
		return err
	}
	switch verdict {
	case "changes-requested":
		phase, err := sendBack(host, model.RepairFromReview, ref, map[string]any{"role": role})
		if err != nil {
			return err
		}
		if phase == "paused" {
			fmt.Fprintf(e.stdout, "review: %s requested changes on %s (%v); the repair cap (%d) is exceeded, run paused for a human\n",
				role, commit[:12], ref["name"], model.Int(model.Obj(run["budgets"])["repair_cap"]))
		} else {
			fmt.Fprintf(e.stdout, "review: %s requested changes on %s; back to tdd at %s\n", role, commit[:12], repairStepText(run))
		}
	case "human-gated":
		question := fmt.Sprintf("%s marked the candidate %s human-gated (%v): a human decision is needed before the review can continue. Answer with the decision.",
			role, commit[:12], ref["name"])
		run["prior_phase"] = run["phase"]
		run["escalations"] = append(model.List(run["escalations"]), map[string]any{
			"question": question, "kind": "human-gated", "asked_at": model.NowS(), "answer": nil, "answered_at": nil})
		if err := model.Transition(run, "paused"); err != nil {
			return err
		}
		if err := host.Save("human-contact", map[string]any{"question": question, "kind": "human-gated"}); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "review: %s human-gated on %s; run paused for a human\n", role, commit[:12])
	default:
		fmt.Fprintf(e.stdout, "review: %s %s on %s", role, verdict, commit[:12])
		if approvedAll {
			fmt.Fprint(e.stdout, " — every required review approves, check next")
		}
		fmt.Fprintln(e.stdout)
	}
	return nil
}
