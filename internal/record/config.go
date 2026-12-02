package record

import (
	"errors"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const ConfigKind = "home-config"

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

func (h Home) SaveConfig(cfg map[string]any) error {
	_, err := h.DB.PutDoc(h.ctx(), ConfigKind, "", cfg, db.Any)
	return err
}
