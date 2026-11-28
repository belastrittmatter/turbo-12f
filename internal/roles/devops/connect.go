package devops

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var (
	ErrProductExists = errors.New("product already exists")
	ErrBadInput      = errors.New("invalid input")
)

type ConnectResult struct {
	Slug          string
	RepoDir       string
	Repository    string
	DefaultBranch string
	StagingBranch string
	StagingCommit string
	Adopted       bool
	Created       bool
	ProductType   string
	Stack         string
}

type ConnectOptions struct {
	Ref           ghrepo.RepoRef
	Meta          ghrepo.Repo
	DefaultBranch string
	SlugOverride  string
	ProductType   string
	Actor         string
	CloneOrSync   func(ref ghrepo.RepoRef, targetDir, defaultBranch string) error
}

type InitOptions struct {
	Slug        string
	ProductType string
	Repository  string
	Actor       string
}

func ValidateSlug(slug string) error {
	if slug == "" {
		return fmt.Errorf("%w: product name is required", ErrBadInput)
	}
	if record.ReservedProductNames[slug] {
		return fmt.Errorf("%w: product name %q is reserved or invalid", ErrBadInput, slug)
	}
	if !product.ValidSlug(slug) {
		return fmt.Errorf("%w: invalid product slug %q", ErrBadInput, slug)
	}
	return nil
}

func ValidateOptionalSlug(slug string) error {
	if slug == "" {
		return nil
	}
	return ValidateSlug(slug)
}

func ValidateProductType(productType string) error {
	if productType != "" && !slices.Contains(product.ProductTypes, productType) {
		return fmt.Errorf("%w: unknown product type %q (expected one of %s)", ErrBadInput, productType, strings.Join(product.ProductTypes, ", "))
	}
	return nil
}

func checkFreshProductDir(targetDir, slug string) error {
	info, err := os.Stat(targetDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: a file for product %q already exists", ErrProductExists, slug)
	}
	if entries, rerr := os.ReadDir(targetDir); rerr == nil && len(entries) > 0 {
		return fmt.Errorf("%w: directory for product %q is not empty", ErrProductExists, slug)
	}
	return nil
}

func ConnectRepo(h record.Home, opts ConnectOptions) (ConnectResult, error) {
	if err := ValidateOptionalSlug(opts.SlugOverride); err != nil {
		return ConnectResult{}, err
	}
	if err := ValidateProductType(opts.ProductType); err != nil {
		return ConnectResult{}, err
	}
	ref := opts.Ref
	repoSlug := cmp.Or(strings.TrimSpace(opts.Meta.FullName), ref.Slug())
	if canon, perr := ghrepo.ParseRepoRef(repoSlug); perr == nil {
		ref = canon
		repoSlug = canon.Slug()
	}
	owner := cmp.Or(strings.TrimSpace(opts.Meta.Owner), ref.Owner)
	name := cmp.Or(strings.TrimSpace(opts.Meta.Name), ref.Name)
	defaultBranch := cmp.Or(opts.DefaultBranch, strings.TrimSpace(opts.Meta.DefaultBranch), product.DefaultMainBranch)
	if err := ghrepo.ValidateBranchName(defaultBranch); err != nil {
		return ConnectResult{}, fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	cloneOrSync := opts.CloneOrSync
	if cloneOrSync == nil {
		cloneOrSync = ghrepo.CloneOrSync
	}

	var result ConnectResult
	err := h.WithProductsLock(func(register func(record.ConnectedProduct) error) error {
		connected, cerr := h.ConnectedProducts()
		if cerr != nil {
			return cerr
		}
		existingBySlug := make(map[string]string, len(connected))
		var existing *record.ConnectedProduct
		for i := range connected {
			cur := connected[i]
			if cur.Name != "" {
				existingBySlug[cur.Name] = cur.Repository
			}
			if cur.Repository != "" && strings.EqualFold(cur.Repository, repoSlug) {
				existing = &connected[i]
			}
		}

		var slug, targetDir string
		if existing != nil {
			if opts.SlugOverride != "" && opts.SlugOverride != existing.Name {
				return fmt.Errorf("%w: repository %s is already connected as product %q (cannot rename to %q)", ErrProductExists, repoSlug, existing.Name, opts.SlugOverride)
			}
			slug = existing.Name
			targetDir = cmp.Or(existing.RepoDir, record.ProductDir(h.Dir, slug))
		} else if opts.SlugOverride != "" {
			if ownerRepo, ok := existingBySlug[opts.SlugOverride]; ok && !strings.EqualFold(ownerRepo, repoSlug) {
				return fmt.Errorf("%w: product slug %q is already bound to %s", ErrProductExists, opts.SlugOverride, ownerRepo)
			}
			slug = opts.SlugOverride
			targetDir = record.ProductDir(h.Dir, slug)
		} else {
			reserved := maps.Clone(record.ReservedProductNames)
			if entries, rerr := os.ReadDir(filepath.Dir(h.Dir)); rerr == nil {
				for _, ent := range entries {
					if _, known := existingBySlug[ent.Name()]; !known {
						reserved[ent.Name()] = true
					}
				}
			}
			slug = product.SlugForRepo(owner, name, existingBySlug, reserved)
			targetDir = record.ProductDir(h.Dir, slug)
		}

		_, statErr := os.Stat(targetDir)
		freshDir := errors.Is(statErr, os.ErrNotExist)
		if existing == nil && opts.SlugOverride != "" {
			if ferr := checkFreshProductDir(targetDir, slug); ferr != nil {
				return ferr
			}
		}
		cleanupFresh := func() {
			if freshDir {
				_ = os.RemoveAll(targetDir)
			}
		}

		if err := cloneOrSync(ref, targetDir, defaultBranch); err != nil {
			cleanupFresh()
			return err
		}
		adopted, err := Adopt(targetDir, AdoptOptions{
			Slug:          slug,
			Repository:    repoSlug,
			DefaultBranch: defaultBranch,
			ProductType:   opts.ProductType,
		})
		if err != nil {
			cleanupFresh()
			return err
		}
		if err := h.WithActivity(func() error {
			return register(record.ConnectedProduct{
				Name:          adopted.Slug,
				RepoDir:       adopted.RepoDir,
				Repository:    adopted.Repository,
				DefaultBranch: adopted.MainBranch,
				StagingBranch: adopted.StagingBranch,
				ConnectedBy:   opts.Actor,
			})
		}); err != nil {
			cleanupFresh()
			return err
		}
		result = ConnectResult{
			Slug:          adopted.Slug,
			RepoDir:       adopted.RepoDir,
			Repository:    adopted.Repository,
			DefaultBranch: adopted.MainBranch,
			StagingBranch: adopted.StagingBranch,
			StagingCommit: adopted.StagingCommit,
			Adopted:       adopted.Adopted,
			ProductType:   adopted.Product.Type,
			Stack:         adopted.Product.Stack,
		}
		return nil
	})
	if err != nil {
		return ConnectResult{}, err
	}
	return result, nil
}

func InitLocalProduct(h record.Home, opts InitOptions) (ConnectResult, error) {
	slug := strings.TrimSpace(opts.Slug)
	if err := ValidateSlug(slug); err != nil {
		return ConnectResult{}, err
	}
	productType := cmp.Or(strings.TrimSpace(opts.ProductType), "web-app")
	if err := ValidateProductType(productType); err != nil {
		return ConnectResult{}, err
	}
	var repoSlug string
	if raw := strings.TrimSpace(opts.Repository); raw != "" {
		ref, err := ghrepo.ParseRepoRef(raw)
		if err != nil {
			return ConnectResult{}, fmt.Errorf("%w: %v", ErrBadInput, err)
		}
		repoSlug = ref.Slug()
	}
	cat, err := product.Embedded(productType)
	if err != nil {
		return ConnectResult{}, err
	}
	if err := cat.Buildable(); err != nil {
		return ConnectResult{}, err
	}

	var result ConnectResult
	err = h.WithProductsLock(func(register func(record.ConnectedProduct) error) error {
		connected, cerr := h.ConnectedProducts()
		if cerr != nil {
			return cerr
		}
		for _, cur := range connected {
			if cur.Name == slug {
				return fmt.Errorf("%w: product %q is already registered", ErrProductExists, slug)
			}
			if repoSlug != "" && cur.Repository != "" && strings.EqualFold(cur.Repository, repoSlug) {
				return fmt.Errorf("%w: repository %s is already registered as %q", ErrProductExists, repoSlug, cur.Name)
			}
		}
		targetDir := record.ProductDir(h.Dir, slug)
		if err := checkFreshProductDir(targetDir, slug); err != nil {
			return err
		}

		boot, err := InitProduct(targetDir, cat, slug, repoSlug)
		if err != nil {
			return err
		}
		cleanup := func() {
			if boot.Created {
				_ = os.RemoveAll(targetDir)
			}
		}
		if err := h.WithActivity(func() error {
			return register(record.ConnectedProduct{
				Name:          boot.Product.Name,
				RepoDir:       boot.RepoDir,
				Repository:    boot.Product.Repository,
				DefaultBranch: boot.Product.Branches.Main,
				StagingBranch: boot.Product.Branches.Staging,
				ConnectedBy:   opts.Actor,
			})
		}); err != nil {
			cleanup()
			return err
		}
		result = ConnectResult{
			Slug:          boot.Product.Name,
			RepoDir:       boot.RepoDir,
			Repository:    boot.Product.Repository,
			DefaultBranch: boot.Product.Branches.Main,
			StagingBranch: boot.Product.Branches.Staging,
			StagingCommit: boot.MainCommit,
			Created:       boot.Created,
			ProductType:   boot.Product.Type,
			Stack:         boot.Product.Stack,
		}
		return nil
	})
	if err != nil {
		return ConnectResult{}, err
	}
	return result, nil
}
