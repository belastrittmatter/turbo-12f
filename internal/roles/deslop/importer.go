package deslop

import (
	"context"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("deslop", importer.OrderRelease+3, importStats) }

// importStats loads deslop/stats.json of an old home.
func importStats(ctx context.Context, e *importer.Env) error {
	var doc any
	found, err := e.ReadJSON("deslop/stats.json", &doc)
	if err != nil || !found {
		return err
	}
	return e.PutDoc(ctx, StatsKind, "", doc)
}
