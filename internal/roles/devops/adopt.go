package devops

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
)

type AdoptOptions struct {
	Slug          string
	Repository    string
	DefaultBranch string
	ProjectType   string
}

type AdoptResult struct {
	RepoDir       string
	Slug          string
	Repository    string
	MainBranch    string
	StagingBranch string
	StagingCommit string
	Adopted       bool
	Project       project.Project
	Preferences   project.Preferences
}

func Adopt(repoDir string, opts AdoptOptions) (AdoptResult, error) {
	if !filepath.IsAbs(repoDir) {
		return AdoptResult{}, fmt.Errorf("target dir must be an absolute path, got %q", repoDir)
	}
	if opts.DefaultBranch != "" {
		if err := ghrepo.ValidateBranchName(opts.DefaultBranch); err != nil {
			return AdoptResult{}, err
		}
	}
	if opts.ProjectType != "" && !slices.Contains(project.ProjectTypes, opts.ProjectType) {
		return AdoptResult{}, fmt.Errorf("unknown project type %q (expected one of %s)", opts.ProjectType, strings.Join(project.ProjectTypes, ", "))
	}
	if !gitio.Exec.IsRepo(repoDir) {
		return AdoptResult{}, fmt.Errorf("%s is not a git repository", repoDir)
	}
	mainBranch, err := resolveMainBranch(repoDir, opts.DefaultBranch)
	if err != nil {
		return AdoptResult{}, err
	}
	stagingBranch, existing, err := resolveStagingBranch(repoDir, mainBranch)
	if err != nil {
		return AdoptResult{}, err
	}
	if existing != nil {
		if err := migrateLegacyConfig(repoDir, stagingBranch, existing); err != nil {
			return AdoptResult{}, err
		}
		if existing.project.Repository != "" && opts.Repository != "" && !strings.EqualFold(existing.project.Repository, opts.Repository) {
			return AdoptResult{}, fmt.Errorf("existing staging config binds %s to %q, not %q", repoDir, existing.project.Repository, opts.Repository)
		}
		if existing.project.Repository == "" && opts.Repository != "" {
			existing.project.Repository = opts.Repository
		}
		return AdoptResult{
			RepoDir:       repoDir,
			Slug:          existing.project.Name,
			Repository:    existing.project.Repository,
			MainBranch:    existing.project.Branches.Main,
			StagingBranch: existing.project.Branches.Staging,
			StagingCommit: existing.commit,
			Adopted:       false,
			Project:       existing.project,
			Preferences:   existing.preferences,
		}, nil
	}

	baseCommit, err := gitio.Exec.RevParse(repoDir, "refs/heads/"+mainBranch)
	if err != nil {
		return AdoptResult{}, err
	}
	commit, prod, prefs, err := commitAdoptedConfig(repoDir, mainBranch, stagingBranch, baseCommit, opts)
	if err != nil {
		return AdoptResult{}, err
	}
	return AdoptResult{
		RepoDir:       repoDir,
		Slug:          prod.Name,
		Repository:    prod.Repository,
		MainBranch:    prod.Branches.Main,
		StagingBranch: prod.Branches.Staging,
		StagingCommit: commit,
		Adopted:       true,
		Project:       prod,
		Preferences:   prefs,
	}, nil
}

// migrateLegacyConfig moves .t12/product.json to .t12/config.json on the staging branch in one commit: the
// project rename's migration for a repository that was opened before it. It does nothing when the branch has
// the new file already or no legacy one, and when the branch is checked out in repoDir (a commit under the
// person's working tree would leave it dirty; the readers fall back to the legacy path meanwhile).
func migrateLegacyConfig(repoDir, stagingBranch string, existing *bootstrapped) error {
	rev := "refs/heads/" + stagingBranch
	if cur, err := gitio.Exec.FileAt(repoDir, rev, project.ConfigPath); err != nil || cur != nil {
		return err
	}
	if legacy, err := gitio.Exec.FileAt(repoDir, rev, project.LegacyConfigPath); err != nil || legacy == nil {
		return err
	}
	if cur, err := gitio.Exec.CurrentBranch(repoDir); err == nil && cur == stagingBranch {
		return nil
	}
	tmp, err := os.MkdirTemp("", "t12-config-migrate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	tree := filepath.Join(tmp, "tree")
	remove, err := gitio.Exec.DetachedCheckout(repoDir, tree, existing.commit)
	if err != nil {
		return err
	}
	defer remove()
	if _, err := gitio.Run(tree, "mv", "--", project.LegacyConfigPath, project.ConfigPath); err != nil {
		return err
	}
	identity := []string{}
	if _, err := gitio.Run(repoDir, "config", "user.email"); err != nil {
		identity = []string{"-c", "user.name=" + gitName, "-c", "user.email=" + gitEmail}
	}
	args := append(append([]string{"-c", "commit.gpgsign=false"}, identity...), "commit", "-q", "-m",
		"chore(t12): rename "+project.LegacyConfigPath+" to "+project.ConfigPath)
	if _, err := gitio.Run(tree, args...); err != nil {
		return err
	}
	commit, err := gitio.Exec.RevParse(tree, "HEAD")
	if err != nil {
		return err
	}
	if _, err := gitio.Run(repoDir, "update-ref", rev, commit, existing.commit); err != nil {
		return err
	}
	existing.commit = commit
	return nil
}

func resolveMainBranch(repoDir, requested string) (string, error) {
	if requested != "" {
		if gitio.Exec.BranchExists(repoDir, requested) {
			return requested, nil
		}
		if _, err := gitio.Exec.RevParse(repoDir, "refs/remotes/origin/"+requested); err == nil {
			if _, berr := gitio.Run(repoDir, "branch", "--", requested, "refs/remotes/origin/"+requested); berr != nil {
				return "", berr
			}
			return requested, nil
		}
		return "", fmt.Errorf("repository %s has no %s branch", repoDir, requested)
	}
	if cur, err := gitio.Exec.CurrentBranch(repoDir); err == nil && cur != "" {
		return cur, nil
	}
	for _, candidate := range []string{project.DefaultMainBranch, "master"} {
		if gitio.Exec.BranchExists(repoDir, candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("repository %s has no %s or master branch", repoDir, project.DefaultMainBranch)
}

func loadConfigAt(repoDir, rev string) (*bootstrapped, error) {
	pj, err := project.ConfigAt(repoDir, rev)
	if err != nil {
		return nil, err
	}
	if pj == nil {
		return nil, nil
	}
	prefs, err := gitio.Exec.FileAt(repoDir, rev, project.PreferencesPath)
	if err != nil {
		return nil, err
	}
	cfg, problems := project.Parse(pj, prefs)
	if len(problems) > 0 {
		return nil, fmt.Errorf("%s at %s: %s", project.ConfigPath, rev, strings.Join(problems, "; "))
	}
	commit, err := gitio.Exec.RevParse(repoDir, rev)
	if err != nil {
		return nil, err
	}
	return &bootstrapped{commit: commit, project: cfg.Project, preferences: cfg.Preferences}, nil
}

func resolveStagingBranch(repoDir, mainBranch string) (string, *bootstrapped, error) {
	candidates := []string{project.DefaultStagingBranch, project.FallbackStagingBranch}
	for _, candidate := range candidates {
		if gitio.Exec.BranchExists(repoDir, candidate) {
			existing, err := loadConfigAt(repoDir, "refs/heads/"+candidate)
			if err != nil {
				return "", nil, err
			}
			if existing != nil {
				if existing.project.Branches.Staging == "" {
					existing.project.Branches.Staging = candidate
				}
				return candidate, existing, nil
			}
			continue
		}
		if _, err := gitio.Exec.RevParse(repoDir, "refs/remotes/origin/"+candidate); err == nil {
			existing, lerr := loadConfigAt(repoDir, "refs/remotes/origin/"+candidate)
			if lerr != nil {
				return "", nil, lerr
			}
			if existing != nil {
				if _, berr := gitio.Run(repoDir, "branch", "--", candidate, "refs/remotes/origin/"+candidate); berr != nil {
					return "", nil, fmt.Errorf("create %s branch from origin/%s: %w", candidate, candidate, berr)
				}
				if existing.project.Branches.Staging == "" {
					existing.project.Branches.Staging = candidate
				}
				return candidate, existing, nil
			}
		}
	}
	stagingBranch := project.DefaultStagingBranch
	_, originStagingErr := gitio.Exec.RevParse(repoDir, "refs/remotes/origin/"+project.DefaultStagingBranch)
	if mainBranch == project.DefaultStagingBranch ||
		gitio.Exec.BranchExists(repoDir, project.DefaultStagingBranch) ||
		originStagingErr == nil {
		stagingBranch = project.FallbackStagingBranch
	}
	if gitio.Exec.BranchExists(repoDir, stagingBranch) {
		return "", nil, fmt.Errorf("branch %s already exists in %s without %s", stagingBranch, repoDir, project.ConfigPath)
	}
	return stagingBranch, nil, nil
}

func commitAdoptedConfig(repoDir, mainBranch, stagingBranch, baseCommit string, opts AdoptOptions) (string, project.Project, project.Preferences, error) {
	tmp, err := os.MkdirTemp("", "t12-adopt-")
	if err != nil {
		return "", project.Project{}, project.Preferences{}, err
	}
	defer os.RemoveAll(tmp)
	tree := filepath.Join(tmp, "tree")
	remove, err := gitio.Exec.DetachedCheckout(repoDir, tree, baseCommit)
	if err != nil {
		return "", project.Project{}, project.Preferences{}, err
	}
	defer remove()
	commit, prod, prefs, err := adoptInTree(repoDir, tree, mainBranch, stagingBranch, baseCommit, opts)
	if err != nil {
		return "", project.Project{}, project.Preferences{}, err
	}
	if _, err := gitio.Run(repoDir, "update-ref", "refs/heads/"+stagingBranch, commit, "0000000000000000000000000000000000000000"); err != nil {
		return "", project.Project{}, project.Preferences{}, fmt.Errorf("create %s branch for %s: %w", stagingBranch, prod.Name, err)
	}
	return commit, prod, prefs, nil
}

func adoptInTree(repoDir, tree, mainBranch, stagingBranch, baseCommit string, opts AdoptOptions) (string, project.Project, project.Preferences, error) {
	var prod project.Project
	var prefs project.Preferences
	_, statErr := os.Lstat(project.ConfigPathIn(tree))
	switch {
	case statErr == nil:
		var err error
		prod, prefs, err = project.Load(tree)
		if err != nil {
			return "", project.Project{}, project.Preferences{}, err
		}
		if prod.Repository != "" && opts.Repository != "" && !strings.EqualFold(prod.Repository, opts.Repository) {
			return "", project.Project{}, project.Preferences{}, fmt.Errorf("existing %s binds %s to %q, not %q", project.ConfigPath, repoDir, prod.Repository, opts.Repository)
		}
		if prod.Repository == "" && opts.Repository != "" {
			prod.Repository = opts.Repository
		}
		prod.Branches = project.Branches{Main: mainBranch, Staging: stagingBranch}
		if opts.ProjectType != "" {
			prod.Type = opts.ProjectType
		}
	case errors.Is(statErr, os.ErrNotExist):
		var err error
		prod, err = project.Detect(tree, opts.Slug, cmp.Or(opts.Repository), mainBranch, stagingBranch)
		if err != nil {
			return "", project.Project{}, project.Preferences{}, err
		}
		if opts.ProjectType != "" {
			prod.Type = opts.ProjectType
		}
		prefs = project.DefaultPreferences()
	default:
		return "", project.Project{}, project.Preferences{}, statErr
	}
	if err := project.Write(tree, prod, prefs); err != nil {
		return "", project.Project{}, project.Preferences{}, err
	}
	paths := []string{project.ConfigPath, project.PreferencesPath}
	if _, err := os.Lstat(filepath.Join(tree, project.LegacyConfigPath)); err == nil {
		if _, err := gitio.Run(tree, "rm", "-q", "-f", "--", project.LegacyConfigPath); err != nil {
			return "", project.Project{}, project.Preferences{}, err
		}
		paths = append(paths, project.LegacyConfigPath)
	}
	if _, err := gitio.Run(tree, append([]string{"add", "-f", "--"}, paths...)...); err != nil {
		return "", project.Project{}, project.Preferences{}, err
	}
	diffOut, err := gitio.Run(tree, append([]string{"diff", "--cached", "--name-only", "--"}, paths...)...)
	if err != nil {
		return "", project.Project{}, project.Preferences{}, err
	}
	if strings.TrimSpace(diffOut) == "" {
		return baseCommit, prod, prefs, nil
	}
	identity := []string{}
	if _, err := gitio.Run(repoDir, "config", "user.email"); err != nil {
		identity = []string{"-c", "user.name=" + gitName, "-c", "user.email=" + gitEmail}
	}
	msg := fmt.Sprintf("Adopt %s into turbo-12f", prod.Name)
	if prod.Repository != "" {
		msg = fmt.Sprintf("Adopt %s (%s) into turbo-12f", prod.Name, prod.Repository)
	}
	args := append(append([]string{"-c", "commit.gpgsign=false"}, identity...), "commit", "-q", "-m", msg, "--")
	args = append(args, paths...)
	if _, err := gitio.Run(tree, args...); err != nil {
		return "", project.Project{}, project.Preferences{}, err
	}
	commit, err := gitio.Exec.RevParse(tree, "HEAD")
	if err != nil {
		return "", project.Project{}, project.Preferences{}, err
	}
	return commit, prod, prefs, nil
}
