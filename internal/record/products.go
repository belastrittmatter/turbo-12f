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

type ConnectedProduct struct {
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

func (h Home) productsPath() string {
	return filepath.Join(h.Dir, "products.json")
}

func (h Home) ConnectedProducts() ([]ConnectedProduct, error) {
	data, err := os.ReadFile(h.productsPath())
	if errors.Is(err, os.ErrNotExist) {
		return []ConnectedProduct{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return []ConnectedProduct{}, nil
	}
	var out []ConnectedProduct
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (h Home) WithProductsLock(fn func(register func(ConnectedProduct) error) error) error {
	return h.LockWait("products", func() error {
		return fn(h.registerProductLocked)
	})
}

func (h Home) RegisterProduct(p ConnectedProduct) error {
	return h.Lock("products", func() error {
		return h.registerProductLocked(p)
	})
}

func (h Home) registerProductLocked(p ConnectedProduct) error {
	list, err := h.ConnectedProducts()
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
		return fmt.Errorf("product %q is already registered to %s", p.Name, list[nameIdx].Repository)
	}
	if repoIdx >= 0 {
		cur := list[repoIdx]
		if cur.Name != "" && p.Name != "" && cur.Name != p.Name {
			return fmt.Errorf("repository %s is already registered as product %q (cannot rename to %q)", cur.Repository, cur.Name, p.Name)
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
	return h.writeProductsLocked(list)
}

func (h Home) writeProductsLocked(list []ConnectedProduct) error {
	slices.SortFunc(list, func(a, b ConnectedProduct) int { return strings.Compare(a.Name, b.Name) })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return store.AtomicWrite(h.productsPath(), append(data, '\n'), 0o600)
}

func (h Home) SetProductArchived(name, repoDir string, archived bool, by string) (ConnectedProduct, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ConnectedProduct{}, errors.New("product name is required")
	}
	var updated ConnectedProduct
	err := h.Lock("products", func() error {
		list, err := h.ConnectedProducts()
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
				return fmt.Errorf("product %q not found", name)
			}
			now := time.Now().UTC().Format(time.RFC3339)
			updated = ConnectedProduct{
				Name:        name,
				RepoDir:     repoDir,
				ConnectedAt: now,
				ConnectedBy: by,
				Archived:    true,
				ArchivedAt:  now,
				ArchivedBy:  by,
			}
			list = append(list, updated)
			return h.writeProductsLocked(list)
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
		return h.writeProductsLocked(list)
	})
	return updated, err
}

func (h Home) DeleteProduct(name string) (ConnectedProduct, bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ConnectedProduct{}, false, errors.New("product name is required")
	}
	var removed ConnectedProduct
	var found bool
	err := h.Lock("products", func() error {
		list, err := h.ConnectedProducts()
		if err != nil {
			return err
		}
		next := make([]ConnectedProduct, 0, len(list))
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
		return h.writeProductsLocked(next)
	})
	return removed, found, err
}

func (h Home) FindProductByRepo(repoSlug string) (ConnectedProduct, bool, error) {
	list, err := h.ConnectedProducts()
	if err != nil {
		return ConnectedProduct{}, false, err
	}
	for _, p := range list {
		if strings.EqualFold(p.Repository, strings.TrimSpace(repoSlug)) {
			return p, true, nil
		}
	}
	return ConnectedProduct{}, false, nil
}

func (h Home) FindProductByName(name string) (ConnectedProduct, bool, error) {
	list, err := h.ConnectedProducts()
	if err != nil {
		return ConnectedProduct{}, false, err
	}
	for _, p := range list {
		if p.Name == strings.TrimSpace(name) {
			return p, true, nil
		}
	}
	return ConnectedProduct{}, false, nil
}
