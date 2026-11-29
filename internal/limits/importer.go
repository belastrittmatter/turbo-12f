package limits

import (
	"context"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("limits", importer.OrderRelease+4, importLimits) }

// importLimits loads limits.json of an old home.
func importLimits(ctx context.Context, e *importer.Env) error {
	var doc any
	found, err := e.ReadJSON("limits.json", &doc)
	if err != nil || !found {
		return err
	}
	return e.PutDoc(ctx, Kind, Key, doc)
}
