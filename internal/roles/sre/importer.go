package sre

import (
	"context"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("sre", importer.OrderRelease+2, importFingerprints) }

// importFingerprints loads sre/<project>/fingerprints.json of an old home.
func importFingerprints(ctx context.Context, e *importer.Env) error {
	projects, err := e.ReadDir("sre")
	if err != nil {
		return err
	}
	for _, p := range projects {
		if !p.IsDir() {
			continue
		}
		var doc any
		found, err := e.ReadJSON("sre/"+p.Name()+"/fingerprints.json", &doc)
		if err != nil {
			e.Warnf("sre/%s/fingerprints.json left out: %v", p.Name(), err)
			continue
		}
		if found {
			if err := e.PutDoc(ctx, FingerprintsKind, p.Name(), doc); err != nil {
				return err
			}
		}
	}
	return nil
}
