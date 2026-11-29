package cli

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// verifyChainOrError refuses a run whose event log or record does not verify.
func verifyChainOrError(home record.Home, run model.Run) error {
	if problems := model.VerifyChain(home, run); len(problems) > 0 {
		return errors.New("event log failed verification: " + firstThree(problems))
	}
	return nil
}

// lockedTestsProblem names the test files that differ from the red commit's, "" when none does.
func lockedTestsProblem(repo tdd.Repo, record map[string]any) (string, error) {
	if record == nil || model.Str(record["red_commit"]) == "" {
		return "", nil
	}
	head, err := repo.Head()
	if err != nil {
		return "", err
	}
	patterns := tdd.TestGlobs(record)
	current, err := repo.BlobMap(head, func(p string) bool { return globs.Match(p, patterns) })
	if err != nil {
		return "", err
	}
	locked := model.Obj(record["locked"])
	var changed []string
	for p, blob := range current {
		if locked[p] != blob {
			changed = append(changed, p)
		}
	}
	for p := range locked {
		if _, ok := current[p]; !ok {
			changed = append(changed, p)
		}
	}
	slices.Sort(changed)
	return strings.Join(changed, ", "), nil
}

// expectedHead is the commit the worktree must be at in a phase, "" when no commit is pinned.
func expectedHead(run model.Run, phase string) string {
	switch phase {
	case "ready":
		return model.Str(run["base_commit"])
	case "tdd":
		return model.Str(model.Obj(run["tdd"])["last_good_commit"])
	case "qc", "local-verified":
		return candidateCommit(run)
	}
	return ""
}

// cmdCheck is certification: the whole evidence chain re-verified, then local-verified. It needs
// every QC step passed on the candidate (static, verification, both reviews), so a candidate is
// never certified on the fast tiers alone.
func cmdCheck(e env, set *flag.FlagSet, args []string) error {
	home, taskID, err := runFlags(e, set, args)
	if err != nil {
		return err
	}
	return withRunActivity(home, taskID, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		return certify(stepHost{env: e, home: home, run: run})
	})
}

func certify(host stepHost) error {
	run, home := host.run, host.home
	if phase := model.Str(run["phase"]); phase != "qc" {
		return fmt.Errorf("check requires phase 'qc', run is %s", profile.Repr(phase))
	}
	if step := model.QCStepOf(run); step != model.QCPassedStep {
		return fmt.Errorf("check requires every QC step passed on the candidate; QC is at %s", profile.Repr(step))
	}
	if err := model.CheckBudgets(run); err != nil {
		return err
	}
	if err := verifyChainOrError(home, run); err != nil {
		return err
	}
	if err := checkWorktree(host.env, run); err != nil {
		return err
	}
	repo := host.Trees(model.Str(run["worktree"]))
	clean, err := repo.IsClean()
	if err != nil {
		return err
	}
	if !clean {
		return errors.New("refusing check: worktree has uncommitted changes")
	}
	head, err := repo.Head()
	if err != nil {
		return err
	}
	candidate := candidateCommit(run)
	if head != candidate {
		return errors.New("refusing check: HEAD moved since the final step")
	}
	changed, err := lockedTestsProblem(repo, model.Obj(run["tdd"]))
	if err != nil {
		return err
	}
	if changed != "" {
		return fmt.Errorf("refusing check: test files changed since the red commit: %s", changed)
	}
	if err := evidence.VerifyCheck(home, run); err != nil {
		return err
	}
	if err := model.CheckReviews(run); err != nil {
		return err
	}
	model.BumpOp(run)
	if err := model.Transition(run, "local-verified"); err != nil {
		return err
	}
	model.RecordMeasurements(run)
	ref, err := evidence.Write(home, model.TaskID(run), "manifest.txt", []byte(manifestText(run)))
	if err != nil {
		return err
	}
	run["manifest"] = ref
	if err := host.Save("verified", map[string]any{"manifest_sha256": ref["sha256"]}); err != nil {
		return err
	}
	host.dropTempDir(model.TaskID(run))
	fmt.Fprintf(host.stdout, "local-verified: task=%s candidate=%s\n", model.TaskID(run), candidate[:12])
	return nil
}

// cmdManifest writes the manifest of a run waiting for certification, or a certified one.
func cmdManifest(e env, set *flag.FlagSet, args []string) error {
	out := set.String("out", "", "write the manifest here instead of into the evidence folder")
	home, taskID, err := runFlags(e, set, args)
	if err != nil {
		return err
	}
	return withRunActivity(home, taskID, func() error {
		run, err := model.LoadRun(home, taskID)
		if err != nil {
			return err
		}
		if phase := model.Str(run["phase"]); phase != "qc" && phase != "local-verified" {
			return fmt.Errorf("manifest requires phase 'qc' or 'local-verified', run is %s", profile.Repr(phase))
		}
		text := []byte(manifestText(run))
		host := stepHost{env: e, home: home, run: run}
		if *out != "" {
			path, err := filepath.Abs(*out)
			if err != nil {
				return err
			}
			if err := store.AtomicWrite(path, text, 0o600); err != nil {
				return err
			}
			if err := host.Save("manifest", map[string]any{"sha256": store.SHA256(text), "out": path}); err != nil {
				return err
			}
			fmt.Fprintf(e.stdout, "manifest written to %s\n", *out)
			return nil
		}
		ref, err := evidence.Write(home, taskID, "manifest.txt", text)
		if err != nil {
			return err
		}
		if err := host.Save("manifest", map[string]any{"sha256": ref["sha256"]}); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "manifest written: sha256=%.16s\n", ref["sha256"])
		return nil
	})
}

func manifestText(run model.Run) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("turbo-12f manifest — task %v: %v", run["task_id"], run["title"])
	line("phase: %v", run["phase"])
	line("repo: %v", run["repo"])
	line("base: %v  branch: %v", run["base"], run["branch"])
	line("config_digest: %v", run["config_digest"])
	line("")
	line("Acceptance criteria:")
	for _, c := range model.List(run["acceptance_criteria"]) {
		line("  - %v", c)
	}
	line("")
	if record := model.Obj(run["tdd"]); record != nil {
		summary := model.TDDSummary(run)
		line("tdd: %d cycles, %d/%d items done", summary["cycles"], summary["items_done"], summary["items_total"])
		for _, tier := range tdd.TierNames(record) {
			line("%s tier command: %s", tier, strings.Join(model.StringList(model.Obj(model.Obj(record["tiers"])[tier])["command"]), " "))
		}
		if lint := model.StringList(record["lint_command"]); len(lint) > 0 {
			line("lint command: %s", strings.Join(lint, " "))
		} else {
			line("lint command: not configured")
		}
		for _, i := range model.List(record["items"]) {
			item := model.Obj(i)
			built := ""
			if item["test_file"] != nil {
				built = fmt.Sprintf("  %v::%v", item["test_file"], item["test_name"])
			}
			line("  - %v [%v] %v%s", item["id"], item["status"], item["text"], built)
		}
		for _, h := range model.List(record["history"]) {
			if entry := model.Obj(h); entry["red"] != nil {
				line("red commit: %v  item: %v  output sha256=%.16s", model.Obj(entry["commits"])["red"], entry["item_id"], model.Obj(entry["red"])["sha256"])
			}
		}
		if final := model.Obj(record["final"]); final != nil {
			tests := model.Obj(final["tests"])
			line("final run: tests exit=%d on %.12s sha256=%.16s", model.Int(evidence.Observed(tests)["exit_code"]), final["commit"], tests["sha256"])
			if lint := model.Obj(final["lint"]); lint != nil {
				line("final lint: exit=%d sha256=%.16s", model.Int(evidence.Observed(lint)["exit_code"]), lint["sha256"])
			}
		}
		line("")
	}
	if skill := model.Obj(run["verify_skill"]); skill != nil {
		line("verify skill: %v  formal: %v", skill["path"], skill["formal"])
	}
	if c := candidateCommit(run); c != "" {
		line("candidate commit: %s", c)
		line("")
	}
	if qc := model.Obj(run["qc"]); qc != nil {
		line("QC on %.12s: step %v", qc["commit"], qc["step"])
		for _, s := range model.List(qc["static"]) {
			entry := model.Obj(s)
			extra := ""
			if ref := model.Obj(entry["observation"]); ref != nil {
				extra = fmt.Sprintf(" exit=%d sha256=%.16s", model.Int(evidence.Observed(ref)["exit_code"]), ref["sha256"])
			}
			line("  static %v: %v%s", entry["name"], entry["status"], extra)
		}
		if v := model.Obj(qc["verification"]); v != nil {
			switch v["status"] {
			case "passed":
				line("  verification: passed exit=%d sha256=%.16s", model.Int(evidence.Observed(v["observation"])["exit_code"]), model.Obj(v["observation"])["sha256"])
			default:
				line("  verification: %v — %v", v["status"], v["reason"])
			}
		}
		if v := model.Obj(qc["verifier"]); v != nil {
			formal := model.Obj(v["formal"])
			line("  verifier: %v on %d feature(s), formal ran=%v — %v", v["outcome"], len(model.List(v["features"])), formal["ran"], v["summary"])
		}
		for _, role := range model.StringList(run["required_reviews"]) {
			if review := model.LatestReview(run, role, model.Str(qc["commit"])); review != nil {
				line("  review %s: %v", role, review["verdict"])
			}
		}
		line("")
	}
	if final := model.Obj(model.Obj(run["tdd"])["final"]); final != nil {
		if m := model.Obj(final["mutation"]); m != nil {
			line("mutation check: %v", m["summary"])
			for _, c := range tdd.EquivalentClaims(model.Obj(run["tdd"])) {
				claim := model.Obj(c)
				line("  claimed equivalent by %v: %v — %v", claim["role"], claim["mutant"], claim["reason"])
			}
			line("")
		}
	}
	b0 := model.Obj(run["budgets"])
	line("")
	adapter := "unknown"
	if a := model.Str(run["sandbox_adapter"]); a != "" {
		adapter = a
	}
	image := ""
	if i := model.Str(run["sandbox_image"]); i != "" {
		image = fmt.Sprintf(" (image %s)", i)
	}
	line("Sandbox adapter: %s%s", adapter, image)
	line("Probes:")
	probes := model.List(run["probes"])
	for _, p := range probes {
		probe := model.Obj(p)
		verdict := "FAILED"
		if probe["passed"] == true {
			verdict = "passed"
		}
		line("  - %v: %s — %v", probe["name"], verdict, probe["detail"])
	}
	if len(probes) == 0 {
		line("  - (none recorded)")
	}
	line("budgets: time %ds, ops %d/%d, repairs %d/%d", model.Int(b0["time_limit_s"]), model.Int(b0["ops_used"]),
		model.Int(b0["op_limit"]), model.Int(b0["repairs_used"]), model.Int(b0["repair_cap"]))
	if m := model.Obj(run["measurements"]); m != nil {
		line("measured: wall %v s, ops %d, repairs %d, static checks %d", m["wall_used_s"], model.Int(m["ops_used"]), model.Int(m["repairs_used"]), model.Int(m["static"]))
	}
	if reason := run["stop_reason"]; reason != nil && reason != "" {
		line("stop reason: %v", reason)
	}
	line("")
	line("local-verified means the configured evidence chain was observed and is internally consistent. It is not acceptance and not permission to merge.")
	return b.String()
}
