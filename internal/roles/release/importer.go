package release

import (
	"context"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("release", importer.OrderRelease, importLedgers) }

// importLedgers loads release/<project>/ of an old home: the sign-off and hold logs and the checks of each tree.
func importLedgers(ctx context.Context, e *importer.Env) error {
	projects, err := e.ReadDir("release")
	if err != nil {
		return err
	}
	for _, p := range projects {
		if !p.IsDir() {
			continue
		}
		l := Ledger{project: p.Name()}
		base := "release/" + p.Name()
		for _, name := range []string{"signoffs", "holds"} {
			if err := e.ImportLog(ctx, l.stream(name), base+"/"+name+".jsonl"); err != nil {
				return err
			}
		}
		checks, err := e.ReadDir(base + "/checks")
		if err != nil {
			return err
		}
		for _, c := range checks {
			tree, ok := strings.CutSuffix(c.Name(), ".json")
			if !ok || c.IsDir() {
				continue
			}
			var doc any
			if _, err := e.ReadJSON(base+"/checks/"+c.Name(), &doc); err != nil {
				e.Warnf("%s/checks/%s left out: %v", base, c.Name(), err)
				continue
			}
			if err := e.PutDoc(ctx, ChecksKind, l.checksKey(tree), doc); err != nil {
				return err
			}
		}
	}
	return nil
}
