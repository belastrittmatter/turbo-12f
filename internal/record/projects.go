package record

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

type ConnectedProject struct {
	Name          string `json:"name"`
	Team          string `json:"team,omitempty"`
	RepoDir       string `json:"repo_dir"`
	Repository    string `json:"repository"`
	DefaultBranch string `json:"default_branch"`
	StagingBranch string `json:"staging_branch"`
	ConnectedAt   string `json:"connected_at"`
	ConnectedBy   string `json:"connected_by,omitempty"`
	Archived      bool   `json:"archived,omitempty"`
	ArchivedAt    string `json:"archived_at,omitempty"`
	ArchivedBy    string `json:"archived_by,omitempty"`
}

const projectCols = `name, team, repo_dir, repository, default_branch, staging_branch, connected_at, connected_by, archived, archived_at, archived_by`

func scanProject(r db.Row) (ConnectedProject, error) {
	var p ConnectedProject
	var at time.Time
	var archivedAt *time.Time
	if err := r.Scan(&p.Name, &p.Team, &p.RepoDir, &p.Repository, &p.DefaultBranch, &p.StagingBranch, &at,
		&p.ConnectedBy, &p.Archived, &archivedAt, &p.ArchivedBy); err != nil {
		return p, err
	}
	p.ConnectedAt = at.UTC().Format(time.RFC3339)
	if archivedAt != nil {
		p.ArchivedAt = archivedAt.UTC().Format(time.RFC3339)
	}
	return p, nil
}

func ProjectUpsert(p ConnectedProject) db.Stmt {
	return db.Idem(`
INSERT INTO projects (`+projectCols+`)
VALUES ($1, $2, $3, $4, $5, $6, COALESCE($7::timestamptz, now()), $8, $9, $10::timestamptz, $11)
ON CONFLICT (name) DO UPDATE SET team = EXCLUDED.team, repo_dir = EXCLUDED.repo_dir, repository = EXCLUDED.repository,
  default_branch = EXCLUDED.default_branch, staging_branch = EXCLUDED.staging_branch, connected_at = EXCLUDED.connected_at,
  connected_by = EXCLUDED.connected_by, archived = EXCLUDED.archived, archived_at = EXCLUDED.archived_at,
  archived_by = EXCLUDED.archived_by`,
		p.Name, p.Team, p.RepoDir, p.Repository, p.DefaultBranch, p.StagingBranch, nilIfEmpty(p.ConnectedAt),
		p.ConnectedBy, p.Archived, nilIfEmpty(p.ArchivedAt), p.ArchivedBy)
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

const projectsReadTTL = 2 * time.Second

func (h Home) projectsCache() *db.ReadCache[[]ConnectedProject] {
	return db.CacheOf[[]ConnectedProject](h.DB, "record.projects")
}

func (h Home) readProjects() ([]ConnectedProject, error) {
	res, err := h.DB.Query(h.ctx(), `SELECT `+projectCols+` FROM projects ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanProject)
}

// ConnectedProjects are the projects as this process read them up to projectsReadTTL ago: a page render looks projects
// up by name or repository a dozen times. This process's own writes drop the answer at once.
func (h Home) ConnectedProjects() ([]ConnectedProject, error) {
	list, _, err := h.projectsCache().Load("all", projectsReadTTL, func() ([]ConnectedProject, bool, error) {
		list, err := h.readProjects()
		return list, true, err
	})
	return slices.Clone(list), err
}

func (h Home) WithProjectsLock(fn func(register func(ConnectedProject) error) error) error {
	return h.LockWait("projects", func() error {
		return fn(h.registerProjectLocked)
	})
}

func (h Home) RegisterProject(p ConnectedProject) error {
	return h.Lock("projects", func() error {
		return h.registerProjectLocked(p)
	})
}

func (h Home) registerProjectLocked(p ConnectedProject) error {
	defer h.projectsCache().Drop("all")
	list, err := h.readProjects()
	if err != nil {
		return err
	}
	repoIdx, nameIdx := -1, -1
	for i, cur := range list {
		if p.Repository != "" && cur.Repository != "" && strings.EqualFold(cur.Repository, p.Repository) {
			repoIdx = i
		}
		if p.Name != "" && cur.Name == p.Name {
			nameIdx = i
		}
	}
	if nameIdx >= 0 && nameIdx != repoIdx {
		return fmt.Errorf("project %q is already registered to %s", p.Name, list[nameIdx].Repository)
	}
	if repoIdx >= 0 {
		cur := list[repoIdx]
		if cur.Name != "" && p.Name != "" && cur.Name != p.Name {
			return fmt.Errorf("repository %s is already registered as project %q (cannot rename to %q)", cur.Repository, cur.Name, p.Name)
		}
		if cur.ConnectedAt != "" {
			p.ConnectedAt = cur.ConnectedAt
		} else if p.ConnectedAt == "" {
			p.ConnectedAt = time.Now().UTC().Format(time.RFC3339)
		}
		if p.ConnectedBy == "" {
			p.ConnectedBy = cur.ConnectedBy
		}
		if cur.Archived && !p.Archived {
			p.Archived = cur.Archived
			p.ArchivedAt = cur.ArchivedAt
			p.ArchivedBy = cur.ArchivedBy
		}
	} else if p.ConnectedAt == "" {
		p.ConnectedAt = time.Now().UTC().Format(time.RFC3339)
	}
	_, err = h.DB.Do(h.ctx(), ProjectUpsert(p))
	return err
}

func (h Home) SetProjectArchived(name, repoDir string, archived bool, by string) (ConnectedProject, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ConnectedProject{}, errors.New("project name is required")
	}
	var updated ConnectedProject
	err := h.Lock("projects", func() error {
		defer h.projectsCache().Drop("all")
		list, err := h.readProjects()
		if err != nil {
			return err
		}
		idx := -1
		for i, cur := range list {
			if cur.Name == name {
				idx = i
				break
			}
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if idx < 0 {
			if !archived {
				return fmt.Errorf("project %q not found", name)
			}
			updated = ConnectedProject{
				Name:        name,
				RepoDir:     repoDir,
				ConnectedAt: now,
				ConnectedBy: by,
				Archived:    true,
				ArchivedAt:  now,
				ArchivedBy:  by,
			}
		} else {
			updated = list[idx]
			updated.Archived = archived
			if archived {
				updated.ArchivedAt = now
				updated.ArchivedBy = by
			} else {
				updated.ArchivedAt = ""
				updated.ArchivedBy = ""
			}
		}
		_, err = h.DB.Do(h.ctx(), ProjectUpsert(updated))
		return err
	})
	return updated, err
}

func (h Home) DeleteProject(name string) (ConnectedProject, bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ConnectedProject{}, false, errors.New("project name is required")
	}
	var removed ConnectedProject
	var found bool
	err := h.Lock("projects", func() error {
		defer h.projectsCache().Drop("all")
		res, err := h.DB.ExecIdem(h.ctx(), `DELETE FROM projects WHERE name = $1 RETURNING `+projectCols, name)
		if err != nil || res.Len() == 0 {
			return err
		}
		found = true
		removed, err = scanProject(res.Row(0))
		return err
	})
	return removed, found, err
}

func (h Home) FindProjectByRepo(repoSlug string) (ConnectedProject, bool, error) {
	repoSlug = strings.TrimSpace(repoSlug)
	list, err := h.ConnectedProjects()
	if err != nil {
		return ConnectedProject{}, false, err
	}
	for _, p := range list {
		if strings.EqualFold(p.Repository, repoSlug) {
			return p, true, nil
		}
	}
	return ConnectedProject{}, false, nil
}

func (h Home) FindProjectByName(name string) (ConnectedProject, bool, error) {
	name = strings.TrimSpace(name)
	list, err := h.ConnectedProjects()
	if err != nil {
		return ConnectedProject{}, false, err
	}
	for _, p := range list {
		if p.Name == name {
			return p, true, nil
		}
	}
	return ConnectedProject{}, false, nil
}
