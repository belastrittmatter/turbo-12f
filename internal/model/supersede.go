package model

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// RejectSuperseded is for a worker that started on a run that has since been
// superseded. It logs the rejection on that run's archived event log, never on
// the live run, and returns the error to report.
func RejectSuperseded(home, taskID, runID string) error {
	message := fmt.Sprintf("run %s was superseded; its output is not accepted", runID)
	runs := filepath.Join(home, "runs")
	entries, err := os.ReadDir(runs)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	for _, name := range names {
		if !strings.HasPrefix(name, taskID+".superseded-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		var old Run
		if err := store.LoadJSON(filepath.Join(runs, name), &old); err != nil {
			return err
		}
		if old["run_id"] == runID {
			log := filepath.Join(runs, strings.TrimSuffix(name, ".json")+".events.jsonl")
			detail := map[string]any{"run_id": runID, "error": message}
			if _, err := AppendEventTo(log, old, "worker-output-rejected", detail); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("%s", message)
}
