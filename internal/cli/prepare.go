package cli

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func cmdPrepare(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home")
	taskFile := set.String("task", "", "task file (JSON)")
	supersede := set.Bool("supersede", false, "replace a stopped run of the same task")
	carry := set.Bool("carry", false, "with --supersede, hand the old run's unfinished work and answers to the new one")
	if err := parse(set, args, "home", "task"); err != nil {
		return err
	}
	homeDir, err := absHome(*home)
	if err != nil {
		return err
	}
	var config map[string]any
	if err := store.LoadJSON(filepath.Join(homeDir, "config.json"), &config); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("no turbo-12f state home at %s; run `init` first", homeDir)
		}
		return err
	}
	if *carry && !*supersede {
		return errors.New("--carry only applies with --supersede")
	}
	var task map[string]any
	if err := store.LoadJSON(*taskFile, &task); err != nil {
		return fmt.Errorf("task file %s: %v", *taskFile, err)
	}
	taskID, _ := task["id"].(string)
	trunk := "main"
	if t, ok := config["trunk"].(string); ok {
		trunk = t
	}
	repo, _ := config["repo"].(string)
	a := admission{env: e, home: homeDir, repo: repo, trunk: trunk, task: task, taskID: taskID, supersede: *supersede, carry: *carry}
	return withRunActivity(homeDir, taskID, a.admit)
}

type admission struct {
	env
	home, repo, trunk string
	task              map[string]any
	taskID            string
	supersede, carry  bool
}

func (a admission) admit() error {
	clean, err := a.Git.IsClean(a.repo)
	if err != nil {
		return err
	}
	if !clean {
		return fmt.Errorf("project repo has uncommitted changes: %s", a.repo)
	}
	// A task names no base when it comes from intake: it forks from the trunk this home follows.
	if _, ok := a.task["base"]; !ok {
		a.task["base"] = a.trunk
	}
	base, _ := a.task["base"].(string)
	baseCommit, err := a.Git.RevParse(a.repo, base)
	if err != nil {
		return err
	}
	trunkCommit, err := a.Git.RevParse(a.repo, "refs/heads/"+a.trunk)
	if err != nil {
		return err
	}
	if !a.Git.SharesHistory(a.repo, trunkCommit, baseCommit) {
		return fmt.Errorf("base %q shares no history with trunk %q", base, a.trunk)
	}
	if legacy, err := a.Git.FileAt(a.repo, trunkCommit, profile.LegacyPath); err != nil {
		return err
	} else if legacy != nil {
		return fmt.Errorf("%s is no longer read; move its security_review_paths into %s on %s", profile.LegacyPath, profile.Path, a.trunk)
	}
	text, err := a.Git.FileAt(a.repo, trunkCommit, profile.Path)
	if err != nil {
		return err
	}
	prof, err := profile.Parse(text)
	if err != nil {
		return err
	}
	// From here on prof is the profile as the task's project sees it: its tiers, static checks, test
	// build and report settings, and nothing of the other projects.
	if prof, err = prof.ForTask(a.task); err != nil {
		return err
	}
	merged, err := profile.Apply(prof, a.task)
	if err != nil {
		return err
	}
	if err := a.checkProjectPrompts(prof, trunkCommit); err != nil {
		return err
	}
	verifySkill, err := a.checkVerifySkill(prof, baseCommit)
	if err != nil {
		return err
	}
	if err := checkCommands(merged, prof); err != nil {
		return err
	}
	static, _ := merged["static"].([]any)
	for _, g := range static {
		entry, ok := g.(map[string]any)
		if !ok {
			return fmt.Errorf("static check %s must have a non-empty argv command", profile.Repr(nil))
		}
		if err := model.CheckStatic(entry); err != nil {
			return err
		}
	}
	old, err := a.supersededRun()
	if err != nil {
		return err
	}
	calibrated, err := limits.Load(a.home)
	if err != nil {
		return err
	}
	adapter, image, err := sandbox.ResolveAdapter(a.Host, str(merged["sandbox_adapter"]), str(merged["sandbox_image"]))
	if err != nil {
		return err
	}
	source := "builtin"
	if calibrated != nil {
		source = "calibrated"
	}
	run, err := model.NewRun(merged, a.repo, a.home, baseCommit, prof.Roles, model.NewRunOptions{
		Defaults: calibrated, DefaultsSource: source, SandboxAdapter: adapter, SandboxImage: image})
	if err != nil {
		return err
	}
	run["verify_skill"] = verifySkill
	run["protected_paths"] = prof.ProtectedPaths
	run["security_review_paths"] = prof.SecurityReviewPaths
	if prof.Project != "" {
		run["project"], run["project_paths"] = prof.Project, model.Anys(prof.ProjectPaths)
	}
	if prof.Delivery != nil {
		run["delivery_adapter"] = prof.Delivery.Adapter
	}
	run["trunk"], run["trunk_commit"] = a.trunk, trunkCommit
	maxLanes := model.DefaultMaxLanes
	if calibrated != nil && calibrated.MaxLanes != nil {
		maxLanes = *calibrated.MaxLanes
	}
	if run["tdd"], err = model.NewTDD(prof, merged, baseCommit, maxLanes); err != nil {
		return err
	}
	// Refuse a taken branch name before anything of the old run is archived or removed.
	if branch := str(run["branch"]); a.Git.BranchExists(a.repo, branch) && (old == nil || branch != str(old["branch"])) {
		return fmt.Errorf("branch already exists: %s", branch)
	}
	if run["prepare"], err = a.checkTierTimes(prof, merged, run, baseCommit, adapter, image); err != nil {
		return err
	}
	var carried map[string]any
	if old != nil {
		archive, err := model.ArchiveRun(a.home, old)
		if err != nil {
			return err
		}
		run["supersedes"] = archive
		if a.carry {
			if carried, err = a.carryFrom(old, archive); err != nil {
				return err
			}
		}
		if err := a.removeOldRun(old); err != nil {
			return err
		}
	}
	if carried != nil {
		run["carried"] = carried
	}
	branch := str(run["branch"])
	if a.Git.BranchExists(a.repo, branch) {
		return fmt.Errorf("branch already exists: %s", branch)
	}
	worktree := str(run["worktree"])
	if err := a.Git.AddWorktree(a.repo, worktree, branch, baseCommit); err != nil {
		return err
	}
	if err := model.Transition(run, "ready"); err != nil {
		return err
	}
	if err := model.SaveRun(a.home, run); err != nil {
		return err
	}
	if _, err := model.AppendEvent(a.home, run, "prepared", map[string]any{"branch": branch, "base": base, "supersedes": run["supersedes"],
		"verify_skill": verifySkill["path"], "formal": verifySkill["formal"], "engineer": model.EngineerMode(run)}); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "ready: task=%s worktree=%s branch=%s\n", a.taskID, worktree, branch)
	return nil
}

func str(v any) string { s, _ := v.(string); return s }

// checkProjectPrompts refuses a role whose project prompt is missing or is a folder on the trunk commit.
func (a admission) checkProjectPrompts(prof profile.Profile, trunkCommit string) error {
	for _, name := range sortedRoles(prof) {
		role := prof.Roles[name]
		if role.Prompt == "" {
			continue
		}
		path := ".t12/prompts/" + role.Prompt
		body, err := a.Git.FileAt(a.repo, trunkCommit, path)
		if err != nil {
			return err
		}
		if body == nil {
			return fmt.Errorf("the %s role's prompt %s is missing", name, path)
		}
	}
	return nil
}

// checkVerifySkill refuses a project that has not committed its verify skill on the base commit, and
// returns what the run records of it: the skill's folder and its formal skill folder ("none" without one).
func (a admission) checkVerifySkill(prof profile.Profile, baseCommit string) (map[string]any, error) {
	tracked, err := a.Git.Files(a.repo, baseCommit, path.Dir(prof.VerifySkillDir(prof.ProjectPaths)))
	if err != nil {
		return nil, err
	}
	verify, formal, err := verifySkills(prof, prof.ProjectPaths, tracked)
	if err != nil {
		return nil, err
	}
	return map[string]any{"path": verify, "formal": formal}, nil
}

func sortedRoles(prof profile.Profile) []string {
	names := make([]string, 0, len(prof.Roles))
	for name := range prof.Roles {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// checkCommands refuses a profile or task command that carries a permission-bypass flag.
func checkCommands(merged map[string]any, prof profile.Profile) error {
	check := func(key string, argv []string) error {
		if err := sandbox.CheckCommand(argv); err != nil {
			return fmt.Errorf("%s rejected at admission: %v", key, err)
		}
		return nil
	}
	tiers, _ := merged["tiers"].(map[string]any)
	for _, name := range []string{"unit", "e2e"} {
		tier, _ := tiers[name].(map[string]any)
		if err := check("tiers."+name+".command", model.Strings(tier["command"])); err != nil {
			return err
		}
	}
	if err := check("test_build_command", prof.TestBuildCommand); err != nil {
		return err
	}
	return check("lint_command", model.Strings(merged["lint_command"]))
}

// supersededRun is the stopped run this prepare replaces, nil when there is none. A run record
// of an older version cannot be continued by this factory, so it may be replaced in any phase.
func (a admission) supersededRun() (model.Run, error) {
	if _, err := os.Stat(model.RunPath(a.home, a.taskID)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if !a.supersede {
		return nil, fmt.Errorf("run already exists for task %q; refusing to overwrite — stop it, then re-run prepare with --supersede", a.taskID)
	}
	old, err := model.ReadRun(a.home, a.taskID)
	if err != nil {
		return nil, err
	}
	if fmt.Sprint(old["version"]) == fmt.Sprint(model.Version) && old["phase"] != "stopped" {
		return nil, fmt.Errorf("cannot supersede: run is %q; stop it first", str(old["phase"]))
	}
	for _, r := range model.List(old["lanes"]) {
		if unit := str(model.Obj(r)["unit"]); model.IsLaneBusy(a.home, a.taskID, unit) {
			return nil, fmt.Errorf("cannot supersede: lane %s is busy (a command holds its lock); wait for it to finish", unit)
		}
	}
	return old, nil
}

func (a admission) removeOldRun(old model.Run) error {
	if err := a.Git.RemoveWorktreeForce(a.repo, str(old["worktree"])); err != nil {
		return err
	}
	if branch := str(old["branch"]); a.Git.BranchExists(a.repo, branch) {
		if err := a.Git.DeleteBranch(a.repo, branch); err != nil {
			return err
		}
	}
	rows, _ := old["lanes"].([]any)
	for _, r := range rows {
		row, _ := r.(map[string]any)
		unit := str(row["unit"])
		if err := a.Git.RemoveWorktreeForce(a.repo, model.LaneWorktree(a.home, a.taskID, unit)); err != nil {
			return err
		}
		if branch := str(row["branch"]); a.Git.BranchExists(a.repo, branch) {
			if err := a.Git.DeleteBranch(a.repo, branch); err != nil {
				return err
			}
		}
	}
	if err := sandbox.RemoveTempDir(a.home, a.taskID); err != nil {
		fmt.Fprintf(a.stdout, "warning: could not remove %s: %v\n", sandbox.TempDir(a.home, a.taskID), err)
	}
	return nil
}

// carryFrom is what a superseded run hands to its successor: its unanswered questions, every
// answer so far, and its unfinished work outside the test files, as a patch kept as evidence.
func (a admission) carryFrom(old model.Run, archive string) (map[string]any, error) {
	carried := map[string]any{"from": archive, "patch": nil}
	answers := []any{}
	if prior, ok := old["carried"].(map[string]any); ok {
		if list, ok := prior["answers"].([]any); ok {
			answers = append(answers, list...)
		}
	}
	open := []any{}
	escalations, _ := old["escalations"].([]any)
	for _, x := range escalations {
		esc, _ := x.(map[string]any)
		if esc["answer"] == nil {
			open = append(open, esc["question"])
		} else {
			answers = append(answers, map[string]any{"question": esc["question"], "answer": esc["answer"]})
		}
	}
	carried["answers"], carried["open_questions"] = answers, open
	worktree := str(old["worktree"])
	if info, err := os.Stat(worktree); err == nil && info.IsDir() {
		testGlobs := oldTestGlobs(old)
		patch, err := a.Git.WorkDiff(worktree, str(old["base_commit"]), func(p string) bool { return globs.Match(p, testGlobs) })
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(patch) != "" {
			ref, err := evidence.Write(a.home, a.taskID, "carried-"+archive+".patch", []byte(patch))
			if err != nil {
				return nil, err
			}
			carried["patch"] = ref
		}
	}
	return carried, nil
}

// oldTestGlobs are the files that count as tests in an old run: every tier's globs, or a Python run's test_globs.
func oldTestGlobs(old model.Run) []string {
	tdd, _ := old["tdd"].(map[string]any)
	if tiers, ok := tdd["tiers"].(map[string]any); ok {
		var all []string
		for _, t := range tiers {
			tier, _ := t.(map[string]any)
			all = append(all, model.Strings(tier["globs"])...)
		}
		return all
	}
	return model.Strings(tdd["test_globs"])
}

// checkTierTimes runs the full unit tier on the base commit and refuses the profile when it
// overruns its limit. The run builds untimed first; only the test process is timed. The
// observation is kept as evidence.
func (a admission) checkTierTimes(prof profile.Profile, merged map[string]any, run model.Run, baseCommit, adapter, image string) (map[string]any, error) {
	verifyEnv, err := sandbox.VerificationEnv(a.home, a.taskID)
	if err != nil {
		return nil, err
	}
	checkout := model.VerifyCheckoutDir(a.home, a.taskID)
	remove, err := a.Git.DetachedCheckout(a.repo, checkout, baseCommit)
	if err != nil {
		return nil, err
	}
	defer remove()
	tiers, _ := merged["tiers"].(map[string]any)
	refs := map[string]any{"unit": nil}
	for _, name := range []string{"unit"} {
		tier, ok := tiers[name].(map[string]any)
		if !ok {
			continue
		}
		limit, _ := runner.Limit(name)
		command := model.Strings(tier["command"])
		goCache, err := tierGoCache(a.home, prof.Project, command, prof.TestBuildCommand)
		if err != nil {
			return nil, err
		}
		result, err := a.Tiers.RunTier(runner.TierSpec{
			Tier: name, Command: command,
			BuildCommand: prof.TestBuildCommand, BuildTimeoutS: prof.BuildTimeoutS,
			Dir: checkout, Env: verifyEnv, GoCache: goCache,
			Sandbox: &runner.Sandbox{Worktree: checkout, VerifyHome: verifyEnv["HOME"], TempDir: verifyEnv["TMPDIR"], Adapter: adapter, Image: image},
		})
		if err != nil {
			return nil, err
		}
		runID := str(run["run_id"])[:8]
		if result.Build != nil {
			if _, err := evidence.WriteObservation(a.home, a.taskID, "prepare-"+name+"-build-"+runID+".txt", *result.Build, nil); err != nil {
				return nil, err
			}
		}
		if result.BuildFailed() {
			return nil, fmt.Errorf("profile refused: test_build_command failed on the base commit (exit %d, timed_out %t), so the %s tier cannot be timed; see %s",
				result.Build.ExitCode, result.Build.TimedOut, name, evidence.Dir(a.home, a.taskID))
		}
		ref, err := evidence.WriteObservation(a.home, a.taskID, "prepare-"+name+"-"+runID+".txt", result.Test, nil)
		if err != nil {
			return nil, err
		}
		refs[name] = ref
		if result.Overran(name) {
			took := fmt.Sprintf("took %.2fs", result.Test.DurationS)
			if result.Test.TimedOut {
				took = "was killed at the limit"
			}
			return nil, fmt.Errorf("profile refused: the full %s tier %s on the base commit; its limit is %ds (%s)",
				name, took, int(limit/time.Second), strings.Join(result.Test.Argv, " "))
		}
		if result.Test.ExitCode != 0 {
			fmt.Fprintf(a.stdout, "warning: the %s tier exited %d on the base commit; its time (%.1fs) is recorded anyway\n", name, result.Test.ExitCode, result.Test.DurationS)
		}
	}
	return refs, nil
}
