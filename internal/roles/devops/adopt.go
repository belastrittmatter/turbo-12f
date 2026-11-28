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
	"github.com/huyle-gradion/turbo-12f/internal/product"
)

type AdoptOptions struct {
	Slug          string
	Repository    string
	DefaultBranch string
	ProductType   string
}

type AdoptResult struct {
	RepoDir       string
	Slug          string
	Repository    string
	MainBranch    string
	StagingBranch string
	StagingCommit string
	Adopted       bool
	Product       product.Product
	Preferences   product.Preferences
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
	if opts.ProductType != "" && !slices.Contains(product.ProductTypes, opts.ProductType) {
		return AdoptResult{}, fmt.Errorf("unknown product type %q (expected one of %s)", opts.ProductType, strings.Join(product.ProductTypes, ", "))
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
		if existing.product.Repository != "" && opts.Repository != "" && !strings.EqualFold(existing.product.Repository, opts.Repository) {
			return AdoptResult{}, fmt.Errorf("existing staging config binds %s to %q, not %q", repoDir, existing.product.Repository, opts.Repository)
		}
		if existing.product.Repository == "" && opts.Repository != "" {
			existing.product.Repository = opts.Repository
		}
		return AdoptResult{
			RepoDir:       repoDir,
			Slug:          existing.product.Name,
			Repository:    existing.product.Repository,
			MainBranch:    existing.product.Branches.Main,
			StagingBranch: existing.product.Branches.Staging,
			StagingCommit: existing.commit,
			Adopted:       false,
			Product:       existing.product,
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
		Product:       prod,
		Preferences:   prefs,
	}, nil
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
	for _, candidate := range []string{product.DefaultMainBranch, "master"} {
		if gitio.Exec.BranchExists(repoDir, candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("repository %s has no %s or master branch", repoDir, product.DefaultMainBranch)
}

func loadConfigAt(repoDir, rev string) (*bootstrapped, error) {
	pj, err := gitio.Exec.FileAt(repoDir, rev, product.ProductPath)
	if err != nil {
		return nil, err
	}
	if pj == nil {
		return nil, nil
	}
	prefs, err := gitio.Exec.FileAt(repoDir, rev, product.PreferencesPath)
	if err != nil {
		return nil, err
	}
	cfg, problems := product.Parse(pj, prefs)
	if len(problems) > 0 {
		return nil, fmt.Errorf("%s at %s: %s", product.ProductPath, rev, strings.Join(problems, "; "))
	}
	commit, err := gitio.Exec.RevParse(repoDir, rev)
	if err != nil {
		return nil, err
	}
	return &bootstrapped{commit: commit, product: cfg.Product, preferences: cfg.Preferences}, nil
}

func resolveStagingBranch(repoDir, mainBranch string) (string, *bootstrapped, error) {
	candidates := []string{product.DefaultStagingBranch, product.FallbackStagingBranch}
	for _, candidate := range candidates {
		if gitio.Exec.BranchExists(repoDir, candidate) {
			existing, err := loadConfigAt(repoDir, "refs/heads/"+candidate)
			if err != nil {
				return "", nil, err
			}
			if existing != nil {
				if existing.product.Branches.Staging == "" {
					existing.product.Branches.Staging = candidate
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
				if existing.product.Branches.Staging == "" {
					existing.product.Branches.Staging = candidate
				}
				return candidate, existing, nil
			}
		}
	}
	stagingBranch := product.DefaultStagingBranch
	_, originStagingErr := gitio.Exec.RevParse(repoDir, "refs/remotes/origin/"+product.DefaultStagingBranch)
	if mainBranch == product.DefaultStagingBranch ||
		gitio.Exec.BranchExists(repoDir, product.DefaultStagingBranch) ||
		originStagingErr == nil {
		stagingBranch = product.FallbackStagingBranch
	}
	if gitio.Exec.BranchExists(repoDir, stagingBranch) {
		return "", nil, fmt.Errorf("branch %s already exists in %s without %s", stagingBranch, repoDir, product.ProductPath)
	}
	return stagingBranch, nil, nil
}

func commitAdoptedConfig(repoDir, mainBranch, stagingBranch, baseCommit string, opts AdoptOptions) (string, product.Product, product.Preferences, error) {
	tmp, err := os.MkdirTemp("", "t12-adopt-")
	if err != nil {
		return "", product.Product{}, product.Preferences{}, err
	}
	defer os.RemoveAll(tmp)
	tree := filepath.Join(tmp, "tree")
	remove, err := gitio.Exec.DetachedCheckout(repoDir, tree, baseCommit)
	if err != nil {
		return "", product.Product{}, product.Preferences{}, err
	}
	defer remove()
	commit, prod, prefs, err := adoptInTree(repoDir, tree, mainBranch, stagingBranch, baseCommit, opts)
	if err != nil {
		return "", product.Product{}, product.Preferences{}, err
	}
	if _, err := gitio.Run(repoDir, "update-ref", "refs/heads/"+stagingBranch, commit, "0000000000000000000000000000000000000000"); err != nil {
		return "", product.Product{}, product.Preferences{}, fmt.Errorf("create %s branch for %s: %w", stagingBranch, prod.Name, err)
	}
	return commit, prod, prefs, nil
}

func adoptInTree(repoDir, tree, mainBranch, stagingBranch, baseCommit string, opts AdoptOptions) (string, product.Product, product.Preferences, error) {
	var prod product.Product
	var prefs product.Preferences
	_, statErr := os.Lstat(filepath.Join(tree, product.ProductPath))
	switch {
	case statErr == nil:
		var err error
		prod, prefs, err = product.Load(tree)
		if err != nil {
			return "", product.Product{}, product.Preferences{}, err
		}
		if prod.Repository != "" && opts.Repository != "" && !strings.EqualFold(prod.Repository, opts.Repository) {
			return "", product.Product{}, product.Preferences{}, fmt.Errorf("existing %s binds %s to %q, not %q", product.ProductPath, repoDir, prod.Repository, opts.Repository)
		}
		if prod.Repository == "" && opts.Repository != "" {
			prod.Repository = opts.Repository
		}
		prod.Branches = product.Branches{Main: mainBranch, Staging: stagingBranch}
		if opts.ProductType != "" {
			prod.Type = opts.ProductType
		}
	case errors.Is(statErr, os.ErrNotExist):
		var err error
		prod, err = product.Detect(tree, opts.Slug, cmp.Or(opts.Repository), mainBranch, stagingBranch)
		if err != nil {
			return "", product.Product{}, product.Preferences{}, err
		}
		if opts.ProductType != "" {
			prod.Type = opts.ProductType
		}
		prefs = product.DefaultPreferences()
	default:
		return "", product.Product{}, product.Preferences{}, statErr
	}
	if err := product.Write(tree, prod, prefs); err != nil {
		return "", product.Product{}, product.Preferences{}, err
	}
	if _, err := gitio.Run(tree, "add", "-f", "--", product.ProductPath, product.PreferencesPath); err != nil {
		return "", product.Product{}, product.Preferences{}, err
	}
	diffOut, err := gitio.Run(tree, "diff", "--cached", "--name-only", "--", product.ProductPath, product.PreferencesPath)
	if err != nil {
		return "", product.Product{}, product.Preferences{}, err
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
	args := append(append([]string{"-c", "commit.gpgsign=false"}, identity...), "commit", "-q", "-m", msg, "--", product.ProductPath, product.PreferencesPath)
	if _, err := gitio.Run(tree, args...); err != nil {
		return "", product.Product{}, product.Preferences{}, err
	}
	commit, err := gitio.Exec.RevParse(tree, "HEAD")
	if err != nil {
		return "", product.Product{}, product.Preferences{}, err
	}
	return commit, prod, prefs, nil
}
