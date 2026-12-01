// Package cli is the t12 command line. Each command is one deterministic
// step: load the run record, validate, act, persist atomically.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/procgroup"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// TierRunner runs a test tier under its time limit; tests pass a fake.
type TierRunner interface {
	RunTier(spec runner.TierSpec) (runner.TierResult, error)
}

// Deps are the boundaries the commands cross; a test passes in-memory fakes.
type Deps struct {
	// DB is the database every record lives in; nil opens DATABASE_URL (and migrates) when a command starts.
	DB    *db.Client
	Git   gitio.Git
	Host  sandbox.Host
	Tiers TierRunner
	// Run runs one command (lint, a probe); tests pass a fake.
	Run func(runner.Spec) (runner.Observation, error)
	// Trees is a worktree's git for the TDD engine.
	Trees func(dir string) tdd.Repo
	// Factory holds the role prompts and skills; nil means the ones built into this binary.
	Factory fs.FS
	Stdin   io.Reader
	// ReadIssue fetches one GitHub issue by reference or URL; tests pass a fake.
	ReadIssue        func(ref string) (ghissue.Issue, error)
	ListGitHubIssues func(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error)
	CheckGitHubAuth  func() (ghrepo.AuthStatus, error)
	ListGitHubRepos  func(query string, limit int) ([]ghrepo.Repo, error)
	GetGitHubRepo    func(ref string) (ghrepo.Repo, error)
	CloneOrSyncRepo  func(ref ghrepo.RepoRef, targetDir, defaultBranch string) error
	// AskSession overrides the Context creator model session; nil uses the configured harness.
	AskSession func(omprpc.Spec) omprpc.Outcome
	// EvalSession overrides the role eval model session when non-nil.
	EvalSession func(omprpc.Spec) omprpc.Outcome
}

func (d Deps) factory() fs.FS {
	if d.Factory != nil {
		return d.Factory
	}
	return factory.Files
}

func (d Deps) readIssue(ref string) (ghissue.Issue, error) {
	if d.ReadIssue != nil {
		return d.ReadIssue(ref)
	}
	return ghissue.Read(ref)
}

func (d Deps) listGitHubIssues(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error) {
	if d.ListGitHubIssues != nil {
		return d.ListGitHubIssues(repoSlug, state, query, limit)
	}
	return ghissue.ListIssues(repoSlug, state, query, limit)
}

func (d Deps) checkGitHubAuth() (ghrepo.AuthStatus, error) {
	if d.CheckGitHubAuth != nil {
		return d.CheckGitHubAuth()
	}
	return ghrepo.CheckAuth()
}

func (d Deps) listGitHubRepos(query string, limit int) ([]ghrepo.Repo, error) {
	if d.ListGitHubRepos != nil {
		return d.ListGitHubRepos(query, limit)
	}
	return ghrepo.ListRepos(query, limit)
}

func (d Deps) getGitHubRepo(ref string) (ghrepo.Repo, error) {
	if d.GetGitHubRepo != nil {
		return d.GetGitHubRepo(ref)
	}
	return ghrepo.GetRepo(ref)
}

func (d Deps) cloneOrSyncRepo(ref ghrepo.RepoRef, targetDir, defaultBranch string) error {
	if d.CloneOrSyncRepo != nil {
		return d.CloneOrSyncRepo(ref, targetDir, defaultBranch)
	}
	return ghrepo.CloneOrSync(ref, targetDir, defaultBranch)
}

// Real is git, the machine and the timed runner behind the machine-wide lock.
func Real() Deps {
	return Deps{
		Git:              gitio.Exec,
		Host:             sandbox.OSHost,
		Tiers:            runner.Tiers{Lock: runner.DefaultLock()},
		Run:              runner.Run,
		Trees:            TreeOf,
		ReadIssue:        ghissue.Read,
		ListGitHubIssues: ghissue.ListIssues,
		CheckGitHubAuth:  ghrepo.CheckAuth,
		ListGitHubRepos:  ghrepo.ListRepos,
		GetGitHubRepo:    ghrepo.GetRepo,
		CloneOrSyncRepo:  ghrepo.CloneOrSync,
	}
}

type env struct {
	stdout io.Writer
	stderr io.Writer
	Deps
}

type command struct {
	usage string
	run   func(e env, fs *flag.FlagSet, args []string) error
}

var commands = map[string]command{
	"init":          {"--repo DIR --home DIR [--trunk BRANCH]", cmdInit},
	"profile-check": {"--repo DIR", cmdProfileCheck},
	"prepare":       {"--home DIR --task FILE [--supersede [--carry]]", cmdPrepare},
	"status":        {"[--home DIR] [--request ID [--detailed]]  (old flow: --home DIR --task-id ID [--unit UNIT])", cmdStatus},
	"verify":        {"--home DIR --task-id ID", cmdVerify},
	"repair":        {"--home DIR --task-id ID", cmdRepair},
	"probe":         {"--home DIR --task-id ID", cmdProbe},
	"act":           {"--home DIR --task-id ID --role ROLE --session ID --input FILE [--patch FILE] [--raw FILE] [--parsed-by HOW] [--run-id ID] [--unit UNIT]", cmdAct},
	"context":       {"--home DIR --task-id ID --role ROLE --phase PHASE [--unit UNIT]", cmdContext},
	"tool-schema":   {"--home DIR --task-id ID --role ROLE [--host-tools] [--unit UNIT]", cmdToolSchema},
	"tdd-step":      {"--home DIR --task-id ID [--unit UNIT]", cmdTddStep},
	"review":        {"--home DIR --task-id ID --role ROLE --session ID --verdict approve|changes-requested|human-gated --report FILE", cmdReview},
	"qc":            {"--home DIR --task-id ID", cmdQC},
	"check":         {"--home DIR --task-id ID", cmdCheck},
	"manifest":      {"--home DIR --task-id ID [--out FILE]", cmdManifest},
	"deliver":       {"--home DIR --task-id ID --adapter github|gitlab|bitbucket|asana --report FILE [--resolves]", cmdDeliver},
	"pause":         {"--home DIR --task-id ID --reason TEXT", cmdPause},
	"resume":        {"--home DIR --task-id ID [--answer TEXT] [--repair-cap N] [--cycle-limit N] [--unit UNIT [--op-limit N]]", cmdResume},
	"stop":          {"--home DIR --task-id ID --reason TEXT", cmdStop},
	"escalate":      {"--home DIR --task-id ID --question TEXT [--unit UNIT]", cmdEscalate},
	"report":        {"[--home DIR] --request ID [--detailed | --lane L]  (old flow: --home DIR [--json])", cmdReport},
	"board":         {"--home DIR [--json]", cmdBoard},
	"retro":         {"--home DIR [--json] [--min N]", cmdRetro},
	"calibrate":     {"--home DIR [--apply]", cmdCalibrate},
	// The in-cage half of `probe`: the t12 binary run as the probe program. Not listed in usage.
	"_probe": {"credential SENTINEL | external OUTSIDE [SOCKET...]", cmdProbeAttempt},
}

// Main runs one t12 command and returns its exit code: 0 ok, 1 refused or failed, 2 usage.
func Main(args []string, stdout, stderr io.Writer, deps Deps) int {
	if len(args) == 0 || commands[args[0]].run == nil {
		names := make([]string, 0, len(commands))
		for name := range commands {
			if !strings.HasPrefix(name, "_") {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		fmt.Fprintf(stderr, "usage: t12 {%s} ...\n", strings.Join(names, ","))
		return 2
	}
	cmd := commands[args[0]]
	flush := func() {}
	if deps.DB == nil && !noDatabase[args[0]] {
		c, err := schema.Open(context.Background())
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		deps.DB = c
		var stop func()
		flush, stop = meterDB(c)
		defer stop()
	}
	if !ownSignals[args[0]] {
		defer procgroup.ExitOnSignal(2*time.Second, flush)()
	}
	set := flag.NewFlagSet("t12 "+args[0], flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() { fmt.Fprintf(stderr, "usage: t12 %s %s\n", args[0], cmd.usage) }
	if err := cmd.run(env{stdout, stderr, deps}, set, args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) || errors.Is(err, errUsage) {
			return 2
		}
		var ce exitCodeError
		if errors.As(err, &ce) {
			return ce.code
		}
		if !errors.Is(err, errFailed) {
			fmt.Fprintf(stderr, "error: %v\n", err)
		}
		return 1
	}
	return 0
}

type exitCodeError struct{ code int }

func (e exitCodeError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

func withHomeActivity(h record.Home, fn func() error) error {
	return h.WithActivity(fn)
}

func withRunActivity(h record.Home, taskID string, fn func() error) error {
	return withHomeActivity(h, func() error {
		return model.WithRunLock(h, taskID, fn)
	})
}

func withLaneActivity(h record.Home, taskID, unit string, fn func() error) error {
	return withHomeActivity(h, func() error {
		return model.WithLaneLock(h, taskID, unit, fn)
	})
}

// ownSignals are the commands that handle SIGINT and SIGTERM themselves; every other command ends the agent
// sessions it started when a signal ends it.
var ownSignals = map[string]bool{"preview": true, "ui": true}

var errUsage = errors.New("usage")

func parse(set *flag.FlagSet, args []string, required ...string) error {
	if err := set.Parse(args); err != nil {
		// the flag package has already printed the problem and the usage line
		return errUsage
	}
	if err := requireArgs(set, required...); err != nil {
		return err
	}
	return nil
}

func usageError(set *flag.FlagSet, format string, args ...any) error {
	fmt.Fprintf(set.Output(), "t12: "+format+"\n", args...)
	set.Usage()
	return errUsage
}

func requireArgs(set *flag.FlagSet, required ...string) error {
	for _, name := range required {
		if set.Lookup(name).Value.String() == "" {
			return usageError(set, "--%s is required", name)
		}
	}
	return nil
}

// noDatabase are the commands that never touch the database.
var noDatabase = map[string]bool{"profile-check": true, "_probe": true, "db": true}

// openHome binds the database to the scratch root the --home flag names. A candidate never certifies itself:
// a t12 that runs from inside the scratch root is refused. The home keeps what the command reads of a log and starts
// from the log's stored snapshot (record.WithLogCache): a command reads the same log many times, and a `t12` the
// cloud worker starts is cold every time.
func (e env) openHome(raw string) (record.Home, error) {
	resolved, err := record.ResolveHome(raw)
	if err != nil {
		return record.Home{}, err
	}
	dir := filepath.Clean(resolved)
	if exe, err := os.Executable(); err == nil && inside(exe, dir) {
		return record.Home{}, fmt.Errorf("refusing: this t12 (%s) runs from inside the state home; run the installed factory instead", exe)
	}
	h, err := record.Open(e.DB, dir)
	return h.WithLogCache(), err
}

func cmdInit(e env, set *flag.FlagSet, args []string) error {
	repo := set.String("repo", "", "project repository")
	home := set.String("home", "", "state home, outside the repository")
	trunk := set.String("trunk", "main", "branch whose .t12/project.json every run follows")
	if err := parse(set, args, "repo", "home"); err != nil {
		return err
	}
	repoDir, err := filepath.Abs(*repo)
	if err != nil {
		return err
	}
	home2, err := e.openHome(*home)
	if err != nil {
		return err
	}
	homeDir := home2.Dir
	if !e.Git.IsRepo(repoDir) {
		return fmt.Errorf("not a git repository: %s", repoDir)
	}
	if inside(homeDir, repoDir) || inside(repoDir, homeDir) {
		return errors.New("state home must live outside the project repo")
	}
	if _, err := e.Git.RevParse(repoDir, "refs/heads/"+*trunk); err != nil {
		return err
	}
	return withHomeActivity(home2, func() error {
		existing, bound, err := home2.Config()
		if err != nil {
			return err
		}
		if bound {
			if existing["repo"] != repoDir {
				return fmt.Errorf("state home already bound to %v, not %s", existing["repo"], repoDir)
			}
			if t, ok := existing["trunk"]; ok && t != *trunk {
				return fmt.Errorf("state home already follows trunk %q, not %q; use a new state home to change it", t, *trunk)
			}
		}
		if err := store.MkdirPrivate(filepath.Join(homeDir, "worktrees")); err != nil {
			return err
		}
		config := map[string]any{"version": model.Version, "repo": repoDir, "trunk": *trunk,
			"created_at": float64(time.Now().UnixMicro()) / 1e6}
		if err := home2.SaveConfig(config); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "init: repo=%s trunk=%s home=%s\n", repoDir, *trunk, homeDir)
		return nil
	})
}

// cmdProfileCheck reads and validates a repo's .t12/project.json without a state home or a run, so
// CI can refuse a broken profile before the factory ever runs on the repo.
func cmdProfileCheck(e env, set *flag.FlagSet, args []string) error {
	repo := set.String("repo", "", "project repository")
	if err := parse(set, args, "repo"); err != nil {
		return err
	}
	text, err := os.ReadFile(filepath.Join(*repo, profile.Path))
	if err != nil {
		return err
	}
	prof, err := profile.Parse(text)
	if err != nil {
		return err
	}
	if err := checkAbsolutePrograms(text); err != nil {
		return err
	}
	projects := "none"
	if names := prof.ProjectNames(); len(names) > 0 {
		projects = strings.Join(names, ", ")
	}
	lines, err := checkRepoVerifySkills(e.Git, *repo, prof)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "profile-check: %s is valid; projects: %s\n", profile.Path, projects)
	for _, line := range lines {
		fmt.Fprintln(e.stdout, line)
	}
	return nil
}

// checkAbsolutePrograms refuses a profile command whose program is an absolute path that does not
// exist: such a path is one machine's install, and bare names are resolved on PATH at run time.
func checkAbsolutePrograms(text []byte) error {
	var doc any
	if err := json.Unmarshal(text, &doc); err != nil {
		return err
	}
	var missing []string
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for key, val := range v {
				if argv, ok := val.([]any); ok && (key == "command" || key == "test_build_command" || key == "lint_command") && len(argv) > 0 {
					if prog, ok := argv[0].(string); ok && filepath.IsAbs(prog) {
						if _, err := os.Stat(prog); err != nil {
							missing = append(missing, prog)
						}
					}
				}
				walk(val)
			}
		case []any:
			for _, val := range v {
				walk(val)
			}
		}
	}
	walk(doc)
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("%s: program %s does not exist; name it without a directory so PATH finds it", profile.Path, strings.Join(missing, ", "))
	}
	return nil
}

func inside(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// runFlags defines and reads --home and --task-id, which every run command takes; the flags a
// command defined before calling it are required too when named.
func runFlags(e env, set *flag.FlagSet, args []string, required ...string) (home record.Home, taskID string, err error) {
	h := set.String("home", "", "state home")
	id := set.String("task-id", "", "task id")
	if err := parse(set, args, append([]string{"home", "task-id"}, required...)...); err != nil {
		return record.Home{}, "", err
	}
	home, err = e.openHome(*h)
	return home, *id, err
}

func runTaskStatus(e env, home record.Home, taskID, unit string) error {
	run, err := model.LoadRun(home, taskID)
	if err != nil {
		return err
	}
	if unit != "" {
		lane, err := model.LoadLane(home, taskID, unit)
		if err != nil {
			return err
		}
		status, err := laneStatus(home, run, lane)
		if err != nil {
			return err
		}
		return writeJSON(e, status)
	}
	status := map[string]any{"task_id": run["task_id"], "phase": run["phase"]}
	for _, key := range []string{"title", "branch", "worktree", "base_commit", "budgets", "sandbox_adapter", "sandbox_image", "require_probes", "stop_reason"} {
		status[key] = run[key]
	}
	status["tdd"] = tddStatus(run)
	status["lanes"] = append([]any{}, model.List(run["lanes"])...)
	static := []any{}
	status["qc"], status["verification"] = nil, nil
	if qc := model.Obj(run["qc"]); qc != nil {
		for _, s := range model.List(qc["static"]) {
			static = append(static, pickFields(model.Obj(s), "name", "status"))
		}
		status["qc"] = qc["step"]
		status["verification"] = model.Obj(qc["verification"])["status"]
	}
	status["static"] = static
	status["deliveries"] = append([]any{}, model.List(run["deliveries"])...)
	status["candidate"] = nil
	if candidate := model.Obj(run["candidate"]); candidate != nil {
		status["candidate"] = candidate["commit"]
	}
	probes := []any{}
	for _, p := range model.List(run["probes"]) {
		probes = append(probes, pickFields(model.Obj(p), "name", "passed"))
	}
	status["probes"] = probes
	status["tier_seconds"] = baseTierSeconds(run)
	return writeJSON(e, status)
}

// tddStatus is the tdd loop in a few numbers: where it is and what it has done.
func tddStatus(run model.Run) any {
	record := model.Obj(run["tdd"])
	if record == nil {
		return nil
	}
	summary := model.TDDSummary(run)
	return map[string]any{
		"step": record["step"], "mode": record["mode"], "cycle": record["cycle"],
		"items_done": summary["items_done"], "items_total": summary["items_total"], "attempts": record["attempts"],
		"red_commit": record["red_commit"], "last_good_commit": record["last_good_commit"],
		"unit_suite_s": tdd.SuiteSeconds(run), "tiers": tdd.TierNames(record),
		"max_lanes": record["max_lanes"], "pool": record["pool"], "reserve": record["reserve"],
		"pending_merge": record["pending_merge"], "integrations": record["integrations"],
		"integration_failures": record["integration_failures"],
	}
}

type check struct {
	name   string
	ok     bool
	detail string
}

// errFailed makes verify exit 1 after printing its checks, without an extra error line.
var errFailed = errors.New("verification failed")

func firstThree(items []string) string {
	return strings.Join(items[:min(3, len(items))], "; ")
}

// walkRefs visits every evidence ref anywhere in the record, so a new kind of ref is verified without a list to update.
func walkRefs(label string, value any, visit func(string, evidence.Ref)) {
	switch v := value.(type) {
	case map[string]any:
		if _, hasPath := v["path"]; hasPath {
			if _, hasSHA := v["sha256"]; hasSHA {
				visit(label, v)
				return
			}
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			walkRefs(strings.TrimPrefix(label+"."+k, "."), v[k], visit)
		}
	case []any:
		for i, item := range v {
			walkRefs(fmt.Sprintf("%s[%d]", label, i), item, visit)
		}
	}
}

// baseTierSeconds is how long each fast tier took on the base commit when the run was prepared.
func baseTierSeconds(run model.Run) map[string]any {
	seconds := map[string]any{}
	prepared, _ := run["prepare"].(map[string]any)
	for name, ref := range prepared {
		if r, ok := ref.(map[string]any); ok {
			if obs, ok := r["observation"].(map[string]any); ok {
				seconds[name] = obs["duration_s"]
			}
		}
	}
	return seconds
}
