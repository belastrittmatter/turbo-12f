package bencheval

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/served"
)

type GradeSpec struct {
	HomeDir    string
	Request    string
	RepoDir    string
	MainSHA    string
	ScriptPath string
	Workdir    string
	Exec       func(runner.Spec) (runner.Observation, error)
}

type GradeResult struct {
	Passed  bool
	Branch  string
	Commit  string
	MainSHA string
	Output  string
	Failure string
}

func Grade(spec GradeSpec) (GradeResult, error) {
	if err := validateCheckScript(spec.ScriptPath); err != nil {
		return GradeResult{}, err
	}
	if strings.TrimSpace(spec.HomeDir) == "" {
		return GradeResult{}, errors.New("home directory is required")
	}
	if strings.TrimSpace(spec.Request) == "" {
		return GradeResult{}, errors.New("request id is required")
	}
	if strings.TrimSpace(spec.RepoDir) == "" {
		return GradeResult{}, errors.New("repository directory is required")
	}
	homeAbs, err := filepath.Abs(spec.HomeDir)
	if err != nil {
		return GradeResult{}, err
	}
	repoAbs, err := filepath.Abs(spec.RepoDir)
	if err != nil {
		return GradeResult{}, err
	}
	if scriptAbs, err := filepath.Abs(spec.ScriptPath); err == nil && inside(scriptAbs, repoAbs) {
		return GradeResult{}, fmt.Errorf("hidden check script %s must stay outside project repo %s", scriptAbs, repoAbs)
	}
	if !gitio.Exec.IsRepo(repoAbs) {
		return GradeResult{}, fmt.Errorf("%s is not a git repository", repoAbs)
	}
	h, err := record.Open(homeAbs)
	if err != nil {
		return GradeResult{}, err
	}

	prod, _, err := project.LoadRepo(repoAbs)
	if err != nil {
		return GradeResult{}, fmt.Errorf("load project config from %s: %w", repoAbs, err)
	}
	if len(prod.Commands.Serve) == 0 {
		return GradeResult{}, fmt.Errorf("project %s has no commands.serve configured", prod.Name)
	}
	if strings.TrimSpace(prod.ServeURL) == "" {
		return GradeResult{}, fmt.Errorf("project %s has no serve_url configured", prod.Name)
	}

	mainBranch := cmp.Or(prod.Branches.Main, project.DefaultMainBranch)
	currentMain, mainErr := gitio.Exec.RevParse(repoAbs, "refs/heads/"+mainBranch)
	if spec.MainSHA != "" {
		if mainErr != nil {
			return GradeResult{}, fmt.Errorf("resolve refs/heads/%s in %s: %w", mainBranch, repoAbs, mainErr)
		}
		if currentMain != spec.MainSHA {
			return GradeResult{}, fmt.Errorf("main branch %s moved: expected %s, got %s", mainBranch, spec.MainSHA, currentMain)
		}
	}

	branch := project.StagingBranchOf(repoAbs)
	commit, err := gitio.Exec.RevParse(repoAbs, "refs/heads/"+branch)
	if err != nil {
		commit, err = gitio.Exec.RevParse(repoAbs, branch)
		if err != nil {
			return GradeResult{}, fmt.Errorf("resolve staging branch %q in %s: %w", branch, repoAbs, err)
		}
	}

	scriptBody, err := os.ReadFile(spec.ScriptPath)
	if err != nil {
		return GradeResult{}, fmt.Errorf("read hidden check %s: %w", spec.ScriptPath, err)
	}

	evalDir, cleanup, err := prepareEvalWorktree(repoAbs, commit, spec.Workdir)
	if err != nil {
		return GradeResult{}, err
	}
	defer cleanup()

	if spec.Exec == nil {
		if err := ensureDependencies(homeAbs, spec.Request, evalDir, prod); err != nil {
			return GradeResult{}, err
		}
	}

	app := served.App{
		Home:     h,
		Worktree: evalDir,
		Serve:    prod.Commands.Serve,
		URL:      prod.ServeURL,
		Image:    prod.CageImage,
		Exec:     spec.Exec,
	}
	obs, runErr := app.Fresh("hidden-check", wrapBashScript(prod.ServeURL, string(scriptBody)))
	combined := combineOutput(obs.Stdout, obs.Stderr)
	if runErr != nil || obs.TimedOut || obs.ExitCode != 0 {
		failure := extractFailure(obs, runErr)
		res := GradeResult{
			Passed:  false,
			Branch:  branch,
			Commit:  commit,
			MainSHA: currentMain,
			Output:  combined,
			Failure: failure,
		}
		return res, fmt.Errorf("hidden check failed: %s", failure)
	}
	return GradeResult{
		Passed:  true,
		Branch:  branch,
		Commit:  commit,
		MainSHA: currentMain,
		Output:  combined,
	}, nil
}

func validateCheckScript(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("hidden check script path is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("hidden check script %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("hidden check script %q is not a regular file", path)
	}
	if info.Mode()&0o111 == 0 {
		return fmt.Errorf("hidden check script %q is not executable", path)
	}
	return nil
}

func prepareEvalWorktree(repoAbs, commit, workdir string) (string, func(), error) {
	base := ""
	if strings.TrimSpace(workdir) != "" {
		wdAbs, err := filepath.Abs(workdir)
		if err != nil {
			return "", nil, err
		}
		if inside(wdAbs, repoAbs) {
			return "", nil, fmt.Errorf("evaluation workdir %s must stay outside project repo %s", wdAbs, repoAbs)
		}
		if err := os.MkdirAll(wdAbs, 0o700); err != nil {
			return "", nil, err
		}
		base = wdAbs
	}
	tmpRoot, err := os.MkdirTemp(base, "t12-bench-eval-")
	if err != nil {
		return "", nil, err
	}
	evalDir := filepath.Join(tmpRoot, "worktree")
	remove, err := gitio.Exec.DetachedCheckout(repoAbs, evalDir, commit)
	if err != nil {
		_ = os.RemoveAll(tmpRoot)
		return "", nil, fmt.Errorf("create detached evaluation worktree: %w", err)
	}
	if resolved, rerr := filepath.EvalSymlinks(evalDir); rerr == nil {
		evalDir = resolved
	}
	return evalDir, func() {
		remove()
		_ = os.RemoveAll(tmpRoot)
	}, nil
}

func ensureDependencies(homeDir, req, evalDir string, prod project.Project) error {
	if len(prod.Commands.Install) == 0 || prod.Commands.Install[0] == "true" {
		return nil
	}
	targetModules := filepath.Join(evalDir, "node_modules")
	if _, err := os.Stat(targetModules); err == nil {
		return nil
	}
	releaseModules := filepath.Join(homeDir, "worktrees", req+"@release", "node_modules")
	if info, err := os.Stat(releaseModules); err == nil && info.IsDir() {
		if err := exec.Command("cp", "-Rp", releaseModules, targetModules).Run(); err == nil {
			return nil
		}
		_ = os.RemoveAll(targetModules)
	}
	env, err := sandbox.VerificationEnv(homeDir, "hidden-check-install")
	if err != nil {
		return err
	}
	obs, err := runner.Run(runner.Spec{
		Argv:    prod.Commands.Install,
		Dir:     evalDir,
		Env:     env,
		Timeout: 10 * time.Minute,
		Sandbox: &runner.Sandbox{
			Worktree:   evalDir,
			VerifyHome: env["HOME"],
			TempDir:    env["TMPDIR"],
			Adapter:    "docker",
			Image:      prod.CageImage,
			Network:    true,
		},
	})
	if err != nil {
		return fmt.Errorf("install dependencies in evaluation worktree: %w", err)
	}
	if obs.TimedOut || obs.ExitCode != 0 {
		return fmt.Errorf("install dependencies in evaluation worktree failed (exit %d): %s", obs.ExitCode, strings.TrimSpace(combineOutput(obs.Stdout, obs.Stderr)))
	}
	return nil
}

func wrapBashScript(serveURL, body string) string {
	marker := "__T12_HIDDEN_CHECK_EOF__"
	for strings.Contains(body, marker) {
		marker += "_X"
	}
	return fmt.Sprintf("export APP=%s\nbash -s <<'%s'\n%s\n%s\n",
		served.ShellJoin([]string{serveURL}), marker, strings.TrimRight(body, "\n"), marker)
}

func inside(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func combineOutput(stdout, stderr string) string {
	out := strings.TrimSpace(stdout)
	errOut := strings.TrimSpace(stderr)
	switch {
	case out == "":
		return errOut
	case errOut == "":
		return out
	default:
		return out + "\n" + errOut
	}
}

func extractFailure(obs runner.Observation, runErr error) string {
	if obs.TimedOut {
		if combined := combineOutput(obs.Stdout, obs.Stderr); combined != "" {
			return "timed out: " + combined
		}
		return "hidden check timed out"
	}
	if combined := combineOutput(obs.Stdout, obs.Stderr); combined != "" {
		return combined
	}
	if runErr != nil {
		return runErr.Error()
	}
	return fmt.Sprintf("exit %d", obs.ExitCode)
}
