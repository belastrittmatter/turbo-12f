package observer

import (
	"context"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("observer", importer.OrderObserver, importObserver) }

// importObserver loads access/observer.json, observer/log.jsonl and observer/inflight.json of an old home.
func importObserver(ctx context.Context, e *importer.Env) error {
	for _, d := range []struct{ rel, kind string }{{"access/observer.json", SettingKind}, {"observer/inflight.json", InflightKind}} {
		var doc any
		found, err := e.ReadJSON(d.rel, &doc)
		if err != nil {
			e.Warnf("%s left out: %v", d.rel, err)
			continue
		}
		if found {
			if err := e.PutDoc(ctx, d.kind, "", doc); err != nil {
				return err
			}
		}
	}
	return e.ImportLog(ctx, LogStream, "observer/log.jsonl")
}
