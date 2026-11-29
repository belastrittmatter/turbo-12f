package model

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// legacyRunKeys are the run record keys version 7 and earlier used for the project: the domain noun was
// `product` then.
var legacyRunKeys = map[string]string{"product": "project", "product_paths": "project_paths"}

// UpgradeRuns moves every live version 7 run in the state home to the current version, so the rename of the
// project keys never refuses a run that was in flight. It is idempotent and takes each run's lock, so it is safe
// next to a running command. The event log is append-only and hash-chained: it is never rewritten; each
// upgraded run gets one `migrated` event that records the new state digest, so `verify` still finds the record
// equal to what the last event recorded. Archived (superseded) runs are history and stay as they are.
func UpgradeRuns(home string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(home, "runs"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var upgraded []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || strings.Contains(name, ".superseded-") || CheckID("task", name) != nil {
			continue
		}
		did, err := upgradeRun(home, name)
		if err != nil {
			return upgraded, fmt.Errorf("run %s: %w", name, err)
		}
		if did {
			upgraded = append(upgraded, name)
		}
	}
	return upgraded, nil
}

func upgradeRun(home, taskID string) (bool, error) {
	var did bool
	err := WithRunLock(home, taskID, func() error {
		run, err := ReadRun(home, taskID)
		if err != nil {
			return nil // a record that cannot be read cannot be upgraded; the commands that read it report it
		}
		if fmt.Sprint(run["version"]) != "7" {
			return nil
		}
		var renamed []string
		for from, to := range legacyRunKeys {
			if v, has := run[from]; has {
				if _, taken := run[to]; !taken {
					run[to] = v
				}
				delete(run, from)
				renamed = append(renamed, from)
			}
		}
		slices.Sort(renamed)
		run["version"] = Version
		// The event goes first: a kill between the event and the save leaves a v7 record, which the next
		// run upgrades again to the digest the log already records. Save first and a kill would leave a
		// record the log does not know, which only `t12 repair` clears.
		if _, err := os.Stat(EventsPath(home, taskID)); err == nil {
			detail := map[string]any{"from_version": 7, "to_version": Version, "renamed": Anys(renamed)}
			if _, err := AppendEvent(home, run, "migrated", detail); err != nil {
				return err
			}
		}
		did = true
		return SaveRun(home, run)
	})
	return did, err
}
