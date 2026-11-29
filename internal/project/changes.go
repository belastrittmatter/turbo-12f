package project

import (
	"context"
	"fmt"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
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

// ProposalKind is the documents kind of every proposal waiting for a person (config changes, guardrails, rules);
// the key is the proposal's name, which a config change starts with "config-".
const ProposalKind = "proposal"

// ConfigChanges are the config changes waiting for, or decided by, an Operator, by proposal name.
func ConfigChanges(h record.Home) (map[string]ConfigChange, error) {
	docs, err := h.DB.ListDocs(context.Background(), ProposalKind, "config-")
	if err != nil {
		return nil, err
	}
	out := map[string]ConfigChange{}
	for _, d := range docs {
		var c ConfigChange
		if err := d.Decode(&c); err != nil {
			return nil, fmt.Errorf("%s: %w", d.Key, err)
		}
		out[d.Key] = c
	}
	return out, nil
}

// SaveConfigChange stores the change as the proposal called name, replacing the one there.
func SaveConfigChange(h record.Home, name string, c ConfigChange) error {
	_, err := h.DB.PutDoc(context.Background(), ProposalKind, name, c, db.Any)
	return err
}
