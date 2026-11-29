package record

import (
	"errors"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// ConfigKind is the documents kind of the home's binding: the repository and trunk `init` bound it to.
const ConfigKind = "home-config"

// Config is the home's binding written by `t12 init` ({version, repo, trunk, created_at}); nil, false when the
// home was never initialised. Numbers are kept as written.
func (h Home) Config() (map[string]any, bool, error) {
	doc, err := h.DB.GetDoc(h.ctx(), ConfigKind, "")
	if errors.Is(err, db.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var cfg map[string]any
	if err := store.Decode(doc.Data, &cfg); err != nil {
		return nil, false, err
	}
	return cfg, true, nil
}

// SaveConfig stores the home's binding, replacing the one there.
func (h Home) SaveConfig(cfg map[string]any) error {
	_, err := h.DB.PutDoc(h.ctx(), ConfigKind, "", cfg, db.Any)
	return err
}
