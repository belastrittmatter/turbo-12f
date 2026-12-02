package model

import (
	"context"
	"fmt"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var legacyRunKeys = map[string]string{"product": "project", "product_paths": "project_paths"}

func init() {
	importer.Register("run-upgrade", importer.OrderRuns+1, func(ctx context.Context, e *importer.Env) error {
		if e.DryRun {
			return nil
		}
		upgraded, err := UpgradeRuns(record.Home{DB: e.DB, Dir: e.Home})
		e.Count("runs upgraded to version 8", len(upgraded))
		return err
	})
}

func UpgradeRuns(h record.Home) ([]string, error) {
	res, err := h.DB.Query(ctx(), `SELECT id FROM runs WHERE version = 7 AND position('.superseded-' in id) = 0 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	ids, err := db.Collect(res, func(r db.Row) (string, error) {
		var id string
		return id, r.Scan(&id)
	})
	if err != nil {
		return nil, err
	}
	var upgraded []string
	for _, name := range ids {
		if CheckID("task", name) != nil {
			continue
		}
		did, err := upgradeRun(h, name)
		if err != nil {
			return upgraded, fmt.Errorf("run %s: %w", name, err)
		}
		if did {
			upgraded = append(upgraded, name)
		}
	}
	return upgraded, nil
}

func upgradeRun(h record.Home, taskID string) (bool, error) {
	var did bool
	err := WithRunLock(h, taskID, func() error {
		run, err := ReadRun(h, taskID)
		if err != nil {
			return nil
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
		head, err := h.DB.EventHead(ctx(), RunStream(taskID))
		if err != nil {
			return err
		}
		if head.Seq > 0 {
			detail := map[string]any{"from_version": 7, "to_version": Version, "renamed": Anys(renamed)}
			if _, err := AppendEvent(h, run, "migrated", detail); err != nil {
				return err
			}
		}
		did = true
		return SaveRun(h, run)
	})
	return did, err
}
