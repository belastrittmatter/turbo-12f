package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/probe"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

var _ tdd.Repo = gitio.Tree{}

// TreeOf is the real worktree git; tests pass fakes through Deps.Trees.
func TreeOf(dir string) tdd.Repo { return gitio.Tree{Dir: dir} }

// stepHost is the engine's Host: it runs a tier or the lint command on a commit, in a
// fresh detached checkout of exactly that commit and inside the run's sandbox, and saves the run.
// With lane set it works for one lane: its checkouts are its own and it saves through the lane
// (the run only takes the event and the lane's row). With integrating set it is the one merging
// lanes into the run: it saves through a fresh copy of the run and follows phase.
type stepHost struct {
	env
	home record.Home
	run  model.Run
	lane map[string]any
	// integrating hosts (base set) save the lane records they name and refuse to record once the run left the phase they started in.
	base *integration
}

func (h stepHost) Save(event string, detail map[string]any) error {
	return h.SaveLanes(event, detail)
}

// checkout is a detached checkout of the commit with the declared dependencies linked in
// read-only, and everything a command in it needs.
type checkout struct {
	dir     string
	env     map[string]string
	sandbox *runner.Sandbox
	deps    []string
	remove  func()
}

func (h stepHost) checkout(commit string) (checkout, error) {
	if int(model.TimeLeftS(h.run)) <= 0 {
		return checkout{}, errors.New("time budget exhausted")
	}
	taskID := model.TaskID(h.run)
	worktree := model.Str(h.run["worktree"])
	repoDir, dir := worktree, model.VerifyCheckoutDir(h.home.Dir, taskID)
	if h.lane != nil {
		repoDir, dir = model.Str(h.lane["worktree"]), model.LaneCheckoutDir(h.home.Dir, taskID, model.Str(h.lane["unit"]))
	}
	remove, err := h.Git.DetachedCheckout(repoDir, dir, commit)
	if err != nil {
		return checkout{}, err
	}
	env, err := sandbox.VerificationEnv(h.home.Dir, taskID)
	if err != nil {
		remove()
		return checkout{}, err
	}
	readOnly, err := linkDeps(h.run, worktree, dir)
	if err != nil {
		remove()
		return checkout{}, err
	}
	return checkout{dir: dir, env: env, remove: remove, deps: model.StringList(h.run["verify_deps"]),
		sandbox: &runner.Sandbox{Worktree: dir, VerifyHome: env["HOME"], TempDir: env["TMPDIR"], Adapter: model.Str(h.run["sandbox_adapter"]),
			Image: model.Str(h.run["sandbox_image"]), ReadOnly: readOnly}}, nil
}

// dropTempDir removes the task's temp dir once its run can run no more verification commands.
// What is in it is scratch; failing to remove it is worth a warning, not a refusal.
func (h stepHost) dropTempDir(taskID string) {
	if err := sandbox.RemoveTempDir(h.home.Dir, taskID); err != nil {
		fmt.Fprintf(h.stderr, "warning: could not remove %s: %v\n", sandbox.TempDir(h.home.Dir, taskID), err)
	}
}

// linkDeps links each declared dependency of the worktree into the checkout, so a command in the
// checkout sees what the worktree has but git does not track. It returns the real paths, which
// the sandbox opens read-only. A dependency that resolves outside the worktree (a symlink the
// worker made to its own home) is refused: the sandbox would open that target to the tests.
func linkDeps(run model.Run, worktree, checkout string) ([]string, error) {
	realWorktree, err := filepath.EvalSymlinks(worktree)
	if err != nil {
		return nil, err
	}
	var real []string
	for _, dep := range model.StringList(run["verify_deps"]) {
		source, target := filepath.Join(worktree, dep), filepath.Join(checkout, dep)
		if _, err := os.Stat(source); err != nil {
			return nil, fmt.Errorf("declared dependency missing in the worktree: %s", dep)
		}
		if _, err := os.Lstat(target); err == nil {
			return nil, fmt.Errorf("declared dependency %s is tracked in the commit; verify_deps must name untracked paths", dep)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		realCheckout, err := filepath.EvalSymlinks(checkout)
		if err != nil {
			return nil, err
		}
		expected := filepath.Join(realCheckout, filepath.Dir(filepath.Clean(dep)))
		if parent, err := filepath.EvalSymlinks(filepath.Dir(target)); err != nil || parent != filepath.Clean(expected) {
			return nil, fmt.Errorf("declared dependency %s sits under a symlink in the commit; verify_deps must name plain paths", dep)
		}
		resolved, err := filepath.EvalSymlinks(source)
		if err != nil {
			return nil, err
		}
		if rel, err := filepath.Rel(realWorktree, resolved); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("declared dependency %s resolves outside the worktree (to %s); verify_deps must name paths inside the worktree", dep, resolved)
		}
		if err := os.Symlink(resolved, target); err != nil {
			return nil, err
		}
		real = append(real, resolved)
	}
	return real, nil
}

func evidenceBase(name string) string { return strings.TrimSuffix(name, ".txt") }

func outcomeOf(obs runner.Observation, ref evidence.Ref) tdd.Outcome {
	return tdd.Outcome{ExitCode: obs.ExitCode, Output: obs.Stdout + obs.Stderr, Ref: ref, TimedOut: obs.TimedOut, DurationS: obs.DurationS}
}

// observeTier runs the tier on the commit in a fresh checkout. What it saw is not stored yet.
func (h stepHost) observeTier(commit, tier string, argv []string) (runner.TierResult, []string, error) {
	c, err := h.checkout(commit)
	if err != nil {
		return runner.TierResult{}, nil, err
	}
	defer c.remove()
	result, err := h.tierIn(c, tier, argv)
	return result, c.deps, err
}

// tierIn runs the tier in a checkout that is already made.
func (h stepHost) tierIn(c checkout, tier string, argv []string) (runner.TierResult, error) {
	record := model.Obj(h.run["tdd"])
	build := model.StringList(record["test_build_command"])
	goCache, err := tierGoCache(h.home.Dir, model.Str(h.run["project"]), argv, build)
	if err != nil {
		return runner.TierResult{}, err
	}
	return h.Tiers.RunTier(runner.TierSpec{
		Tier: tier, Command: argv, BuildCommand: build,
		BuildTimeoutS: model.Int(record["build_timeout_s"]), Dir: c.dir, Env: c.env, Sandbox: c.sandbox, GoCache: goCache,
		Timeout: time.Duration(model.Int(record["qc_timeout_s"])) * time.Second,
		GoJSON:  tdd.GoJSONRun(model.Str(record["test_report"]), argv)})
}

// RunTierMutated runs the tier on a fresh checkout of the commit with one span of one file
// replaced, and stores what it saw as evidence `name`.
func (h stepHost) RunTierMutated(commit, tier string, argv []string, name string, m tdd.Mutation) (tdd.Outcome, error) {
	c, err := h.checkout(commit)
	if err != nil {
		return tdd.Outcome{}, err
	}
	defer c.remove()
	src, perm, err := readSource(c.dir, m.File)
	if err != nil {
		return tdd.Outcome{}, err
	}
	mutated, err := m.Apply(src)
	if err != nil {
		return tdd.Outcome{}, err
	}
	if err := os.WriteFile(filepath.Join(c.dir, m.File), mutated, perm); err != nil {
		return tdd.Outcome{}, err
	}
	result, err := h.tierIn(c, tier, argv)
	if err != nil {
		return tdd.Outcome{}, err
	}
	return h.storeTier(result, c.deps, tier, name)
}

// readSource is a regular file of a checkout, by its path in the repo. A path that leaves the
// checkout, or a symlink or other special file at it, is refused: a write there could reach
// outside the checkout.
func readSource(dir, rel string) ([]byte, os.FileMode, error) {
	if !profile.IsRelative(rel) {
		return nil, 0, fmt.Errorf("%s is not a path inside the checkout", rel)
	}
	path := filepath.Join(dir, rel)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%s is not a regular file", rel)
	}
	src, err := os.ReadFile(path)
	return src, info.Mode().Perm(), err
}

// tierGoCache is the shared Go build cache a tier's untimed build step gets: the project's, created
// on first use, or empty when the tier does not run Go.
func tierGoCache(home, project string, command, build []string) (string, error) {
	if !runner.RunsGo(command, build) {
		return "", nil
	}
	return sandbox.GoCache(home, project)
}

// storeTier saves what observeTier saw as evidence `name` (the build as `<name>-build`) and says what it was.
func (h stepHost) storeTier(result runner.TierResult, deps []string, tier, name string) (tdd.Outcome, error) {
	taskID := model.TaskID(h.run)
	if result.Build != nil {
		ref, err := evidence.WriteObservation(h.home, taskID, evidenceBase(name)+"-build.txt", *result.Build, deps)
		if err != nil {
			return tdd.Outcome{}, err
		}
		if result.BuildFailed() {
			out := outcomeOf(*result.Build, ref)
			out.BuildFailed = true
			return out, nil
		}
	}
	ref, err := evidence.WriteObservation(h.home, taskID, name, result.Test, deps)
	if err != nil {
		return tdd.Outcome{}, err
	}
	out := outcomeOf(result.Test, ref)
	out.Slow = result.Overran(tier)
	return out, nil
}

func (h stepHost) RunTier(commit, tier string, argv []string, name string) (tdd.Outcome, error) {
	result, deps, err := h.observeTier(commit, tier, argv)
	if err != nil {
		return tdd.Outcome{}, err
	}
	return h.storeTier(result, deps, tier, name)
}

// commandRun is what one command run on a commit needs beyond its argv.
type commandRun struct {
	stdin string
	// program is looked up on PATH and its folder made readable, so a tool installed outside the system dirs still runs in the cage.
	program bool
	env     map[string]string
	// readOnly paths are readable in the sandbox besides the checkout.
	readOnly []string
}

// observeCommand runs the command on the commit in a fresh checkout, under what is left of the
// time budget. What it saw is not stored yet.
func (h stepHost) observeCommand(commit string, argv []string, with commandRun) (runner.Observation, []string, error) {
	c, err := h.checkout(commit)
	if err != nil {
		return runner.Observation{}, nil, err
	}
	defer c.remove()
	sb := *c.sandbox
	sb.ReadOnly = append(append([]string{}, sb.ReadOnly...), with.readOnly...)
	if with.program {
		if path, err := exec.LookPath(argv[0]); err == nil {
			sb.ReadOnly = append(sb.ReadOnly, filepath.Dir(path))
		}
	}
	env := map[string]string{}
	for _, m := range []map[string]string{c.env, with.env} {
		maps.Copy(env, m)
	}
	obs, err := h.Run(runner.Spec{Argv: argv, Dir: c.dir, Env: env, Sandbox: &sb, Stdin: with.stdin,
		Timeout: time.Duration(model.TimeLeftS(h.run) * float64(time.Second))})
	return obs, c.deps, err
}

func (h stepHost) storeCommand(obs runner.Observation, deps []string, name string) (tdd.Outcome, error) {
	ref, err := evidence.WriteObservation(h.home, model.TaskID(h.run), name, obs, deps)
	if err != nil {
		return tdd.Outcome{}, err
	}
	return outcomeOf(obs, ref), nil
}

func (h stepHost) RunLint(commit string, argv []string, name string) (tdd.Outcome, error) {
	obs, deps, err := h.observeCommand(commit, argv, commandRun{})
	if err != nil {
		return tdd.Outcome{}, err
	}
	return h.storeCommand(obs, deps, name)
}

// requireProbes refuses a run that asks for safety probes that have not all passed.
func requireProbes(run model.Run) error {
	if required, _ := run["require_probes"].(bool); required && !probe.PassedRecorded(run["probes"]) {
		return errors.New("safety probes have not passed for this run; run `probe` and fix the environment first")
	}
	return nil
}
