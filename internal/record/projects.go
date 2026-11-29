package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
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

func (h Home) projectsPath() string {
	return filepath.Join(h.Dir, "projects.json")
}

func (h Home) ConnectedProjects() ([]ConnectedProject, error) {
	data, err := os.ReadFile(h.projectsPath())
	if errors.Is(err, os.ErrNotExist) {
		return []ConnectedProject{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return []ConnectedProject{}, nil
	}
	var out []ConnectedProject
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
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
	list, err := h.ConnectedProjects()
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
		list[repoIdx] = p
	} else {
		if p.ConnectedAt == "" {
			p.ConnectedAt = time.Now().UTC().Format(time.RFC3339)
		}
		list = append(list, p)
	}
	return h.writeProjectsLocked(list)
}

func (h Home) writeProjectsLocked(list []ConnectedProject) error {
	slices.SortFunc(list, func(a, b ConnectedProject) int { return strings.Compare(a.Name, b.Name) })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return store.AtomicWrite(h.projectsPath(), append(data, '\n'), 0o600)
}

func (h Home) SetProjectArchived(name, repoDir string, archived bool, by string) (ConnectedProject, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ConnectedProject{}, errors.New("project name is required")
	}
	var updated ConnectedProject
	err := h.Lock("projects", func() error {
		list, err := h.ConnectedProjects()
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
		if idx < 0 {
			if !archived {
				return fmt.Errorf("project %q not found", name)
			}
			now := time.Now().UTC().Format(time.RFC3339)
			updated = ConnectedProject{
				Name:        name,
				RepoDir:     repoDir,
				ConnectedAt: now,
				ConnectedBy: by,
				Archived:    true,
				ArchivedAt:  now,
				ArchivedBy:  by,
			}
			list = append(list, updated)
			return h.writeProjectsLocked(list)
		}
		cur := list[idx]
		cur.Archived = archived
		if archived {
			cur.ArchivedAt = time.Now().UTC().Format(time.RFC3339)
			cur.ArchivedBy = by
		} else {
			cur.ArchivedAt = ""
			cur.ArchivedBy = ""
		}
		list[idx] = cur
		updated = cur
		return h.writeProjectsLocked(list)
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
		list, err := h.ConnectedProjects()
		if err != nil {
			return err
		}
		next := make([]ConnectedProject, 0, len(list))
		for _, cur := range list {
			if cur.Name == name {
				removed = cur
				found = true
				continue
			}
			next = append(next, cur)
		}
		if !found {
			return nil
		}
		return h.writeProjectsLocked(next)
	})
	return removed, found, err
}

func (h Home) FindProjectByRepo(repoSlug string) (ConnectedProject, bool, error) {
	list, err := h.ConnectedProjects()
	if err != nil {
		return ConnectedProject{}, false, err
	}
	for _, p := range list {
		if strings.EqualFold(p.Repository, strings.TrimSpace(repoSlug)) {
			return p, true, nil
		}
	}
	return ConnectedProject{}, false, nil
}

func (h Home) FindProjectByName(name string) (ConnectedProject, bool, error) {
	list, err := h.ConnectedProjects()
	if err != nil {
		return ConnectedProject{}, false, err
	}
	for _, p := range list {
		if p.Name == strings.TrimSpace(name) {
			return p, true, nil
		}
	}
	return ConnectedProject{}, false, nil
}
