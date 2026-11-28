package product

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type ConfigChange struct {
	Repo     string    `json:"repo,omitempty"`
	Key      string    `json:"key"`
	Value    string    `json:"value"`
	By       string    `json:"by"`
	Why      string    `json:"why"`
	Status   string    `json:"status"`
	Written  time.Time `json:"written"`
	Approver string    `json:"approver,omitempty"`
	Commit   string    `json:"commit,omitempty"`
}

func ConfigChanges(dir string) (map[string]ConfigChange, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]ConfigChange{}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "config-") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var c ConfigChange
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		out[e.Name()] = c
	}
	return out, nil
}

func SaveConfigChange(dir, name string, c ConfigChange) error {
	if err := store.MkdirPrivate(dir); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return store.AtomicWrite(filepath.Join(dir, name), append(data, '\n'), 0o600)
}
