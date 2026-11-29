package model

import (
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// RejectSuperseded is for a worker that started on a run that has since been
// superseded. It logs the rejection on that run's archived event log, never on
// the live run, and returns the error to report.
func RejectSuperseded(h record.Home, taskID, runID string) error {
	message := fmt.Sprintf("run %s was superseded; its output is not accepted", runID)
	res, err := h.DB.Query(ctx(), `SELECT id, doc FROM runs WHERE starts_with(id, $1) ORDER BY id COLLATE "C"`, taskID+".superseded-")
	if err != nil {
		return err
	}
	type archived struct {
		name string
		run  Run
	}
	old, err := db.Collect(res, func(r db.Row) (archived, error) {
		var name string
		var raw []byte
		if err := r.Scan(&name, &raw); err != nil {
			return archived{}, err
		}
		doc, err := decodeRaw(raw)
		return archived{name, doc}, err
	})
	if err != nil {
		return err
	}
	for _, a := range old {
		if a.run["run_id"] == runID {
			detail := map[string]any{"run_id": runID, "error": message}
			if _, err := AppendEventTo(h, a.name, a.run, "worker-output-rejected", detail); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("%s", message)
}
