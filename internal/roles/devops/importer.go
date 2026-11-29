package devops

import (
	"context"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("artifacts", importer.OrderRelease+1, importArtifacts) }

// importArtifacts loads artifacts/<project>/<tree>/artifact.json and promotions.jsonl of an old home. The built
// files (dist/) stay where they are: they are the cache LoadArtifact finds on the host that built them.
func importArtifacts(ctx context.Context, e *importer.Env) error {
	projects, err := e.ReadDir("artifacts")
	if err != nil {
		return err
	}
	for _, p := range projects {
		if !p.IsDir() {
			continue
		}
		base := "artifacts/" + p.Name()
		if err := e.ImportLog(ctx, promotionsStream(p.Name()), base+"/promotions.jsonl"); err != nil {
			return err
		}
		trees, err := e.ReadDir(base)
		if err != nil {
			return err
		}
		for _, t := range trees {
			if !t.IsDir() {
				continue
			}
			var doc any
			found, err := e.ReadJSON(base+"/"+t.Name()+"/artifact.json", &doc)
			if err != nil {
				e.Warnf("%s/%s/artifact.json left out: %v", base, t.Name(), err)
				continue
			}
			if !found {
				continue
			}
			if err := e.PutDoc(ctx, ArtifactKind, artifactKey(p.Name(), t.Name()), doc); err != nil {
				return err
			}
		}
	}
	return nil
}
