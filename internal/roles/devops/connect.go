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
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var (
	ErrProjectExists = errors.New("project already exists")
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
	ProjectType   string
	Stack         string
}

type ConnectOptions struct {
	Ref           ghrepo.RepoRef
	Meta          ghrepo.Repo
	DefaultBranch string
	SlugOverride  string
	ProjectType   string
	Actor         string
	CloneOrSync   func(ref ghrepo.RepoRef, targetDir, defaultBranch string) error
}

type InitOptions struct {
	Slug        string
	ProjectType string
	Repository  string
	Actor       string
}

func ValidateSlug(slug string) error {
	if slug == "" {
		return fmt.Errorf("%w: project name is required", ErrBadInput)
	}
	if record.ReservedProjectNames[slug] {
		return fmt.Errorf("%w: project name %q is reserved or invalid", ErrBadInput, slug)
	}
	if !project.ValidSlug(slug) {
		return fmt.Errorf("%w: invalid project slug %q", ErrBadInput, slug)
	}
	return nil
}

func ValidateOptionalSlug(slug string) error {
	if slug == "" {
		return nil
	}
	return ValidateSlug(slug)
}

func ValidateProjectType(projectType string) error {
	if projectType != "" && !slices.Contains(project.ProjectTypes, projectType) {
		return fmt.Errorf("%w: unknown project type %q (expected one of %s)", ErrBadInput, projectType, strings.Join(project.ProjectTypes, ", "))
	}
	return nil
}

func checkFreshProjectDir(targetDir, slug string) error {
	info, err := os.Stat(targetDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: a file for project %q already exists", ErrProjectExists, slug)
	}
	if entries, rerr := os.ReadDir(targetDir); rerr == nil && len(entries) > 0 {
		return fmt.Errorf("%w: directory for project %q is not empty", ErrProjectExists, slug)
	}
	return nil
}

func ConnectRepo(h record.Home, opts ConnectOptions) (ConnectResult, error) {
	if err := ValidateOptionalSlug(opts.SlugOverride); err != nil {
		return ConnectResult{}, err
	}
	if err := ValidateProjectType(opts.ProjectType); err != nil {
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
	defaultBranch := cmp.Or(opts.DefaultBranch, strings.TrimSpace(opts.Meta.DefaultBranch), project.DefaultMainBranch)
	if err := ghrepo.ValidateBranchName(defaultBranch); err != nil {
		return ConnectResult{}, fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	cloneOrSync := opts.CloneOrSync
	if cloneOrSync == nil {
		cloneOrSync = ghrepo.CloneOrSync
	}

	var result ConnectResult
	err := h.WithProjectsLock(func(register func(record.ConnectedProject) error) error {
		connected, cerr := h.ConnectedProjects()
		if cerr != nil {
			return cerr
		}
		existingBySlug := make(map[string]string, len(connected))
		var existing *record.ConnectedProject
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
				return fmt.Errorf("%w: repository %s is already connected as project %q (cannot rename to %q)", ErrProjectExists, repoSlug, existing.Name, opts.SlugOverride)
			}
			slug = existing.Name
			targetDir = cmp.Or(existing.RepoDir, record.ProjectDir(h.Dir, slug))
		} else if opts.SlugOverride != "" {
			if ownerRepo, ok := existingBySlug[opts.SlugOverride]; ok && !strings.EqualFold(ownerRepo, repoSlug) {
				return fmt.Errorf("%w: project slug %q is already bound to %s", ErrProjectExists, opts.SlugOverride, ownerRepo)
			}
			slug = opts.SlugOverride
			targetDir = record.ProjectDir(h.Dir, slug)
		} else {
			reserved := maps.Clone(record.ReservedProjectNames)
			if entries, rerr := os.ReadDir(filepath.Dir(h.Dir)); rerr == nil {
				for _, ent := range entries {
					if _, known := existingBySlug[ent.Name()]; !known {
						reserved[ent.Name()] = true
					}
				}
			}
			slug = project.SlugForRepo(owner, name, existingBySlug, reserved)
			targetDir = record.ProjectDir(h.Dir, slug)
		}

		_, statErr := os.Stat(targetDir)
		freshDir := errors.Is(statErr, os.ErrNotExist)
		if existing == nil && opts.SlugOverride != "" {
			if ferr := checkFreshProjectDir(targetDir, slug); ferr != nil {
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
			ProjectType:   opts.ProjectType,
		})
		if err != nil {
			cleanupFresh()
			return err
		}
		if err := h.WithActivity(func() error {
			return register(record.ConnectedProject{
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
			ProjectType:   adopted.Project.Type,
			Stack:         adopted.Project.Stack,
		}
		return nil
	})
	if err != nil {
		return ConnectResult{}, err
	}
	return result, nil
}

func InitLocalProject(h record.Home, opts InitOptions) (ConnectResult, error) {
	slug := strings.TrimSpace(opts.Slug)
	if err := ValidateSlug(slug); err != nil {
		return ConnectResult{}, err
	}
	projectType := cmp.Or(strings.TrimSpace(opts.ProjectType), "web-app")
	if err := ValidateProjectType(projectType); err != nil {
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
	cat, err := project.Embedded(projectType)
	if err != nil {
		return ConnectResult{}, err
	}
	if err := cat.Buildable(); err != nil {
		return ConnectResult{}, err
	}

	var result ConnectResult
	err = h.WithProjectsLock(func(register func(record.ConnectedProject) error) error {
		connected, cerr := h.ConnectedProjects()
		if cerr != nil {
			return cerr
		}
		for _, cur := range connected {
			// The cloud registers a new project with the repository it just created and then asks a runner to
			// initialise it: that registration is this project's own, not a clash.
			ours := repoSlug != "" && strings.EqualFold(cur.Repository, repoSlug)
			if cur.Name == slug && !ours {
				return fmt.Errorf("%w: project %q is already registered", ErrProjectExists, slug)
			}
			if ours && cur.Name != slug {
				return fmt.Errorf("%w: repository %s is already registered as %q", ErrProjectExists, repoSlug, cur.Name)
			}
		}
		targetDir := record.ProjectDir(h.Dir, slug)
		if err := checkFreshProjectDir(targetDir, slug); err != nil {
			return err
		}

		boot, err := InitProject(targetDir, cat, slug, repoSlug)
		if err != nil {
			return err
		}
		cleanup := func() {
			if boot.Created {
				_ = os.RemoveAll(targetDir)
			}
		}
		if err := h.WithActivity(func() error {
			return register(record.ConnectedProject{
				Name:          boot.Project.Name,
				RepoDir:       boot.RepoDir,
				Repository:    boot.Project.Repository,
				DefaultBranch: boot.Project.Branches.Main,
				StagingBranch: boot.Project.Branches.Staging,
				ConnectedBy:   opts.Actor,
			})
		}); err != nil {
			cleanup()
			return err
		}
		result = ConnectResult{
			Slug:          boot.Project.Name,
			RepoDir:       boot.RepoDir,
			Repository:    boot.Project.Repository,
			DefaultBranch: boot.Project.Branches.Main,
			StagingBranch: boot.Project.Branches.Staging,
			StagingCommit: boot.MainCommit,
			Created:       boot.Created,
			ProjectType:   boot.Project.Type,
			Stack:         boot.Project.Stack,
		}
		return nil
	})
	if err != nil {
		return ConnectResult{}, err
	}
	return result, nil
}
