package rolecontext

import (
	"context"
	"regexp"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("context-state", importer.OrderConversations+10, importState) }

var requestDir = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// importState loads requests/<req>/context/state.json of an old home as the conversation's state document. The
// draft and the other files under the request folder are imported by the core "files" step.
func importState(ctx context.Context, e *importer.Env) error {
	dirs, err := e.ReadDir("requests")
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() || !requestDir.MatchString(d.Name()) {
			continue
		}
		var doc any
		found, err := e.ReadJSON("requests/"+d.Name()+"/context/state.json", &doc)
		if err != nil {
			e.Warnf("requests/%s/context/state.json left out: %v", d.Name(), err)
			continue
		}
		if !found {
			continue
		}
		if err := e.PutDoc(ctx, StateKind, d.Name(), doc); err != nil {
			return err
		}
	}
	return nil
}
