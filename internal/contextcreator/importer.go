package contextcreator

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() {
	importer.Register("context-creator", importer.OrderConversations+20, importConversations)
}

// importConversations loads context/<id>/ of an old home: the state, the transcript and the event log, and the
// converted inputs, the draft and the benchmark frame as files of the conversation. omp sessions and work/ were
// scratch and are left behind.
func importConversations(ctx context.Context, e *importer.Env) error {
	dirs, err := e.ReadDir("context")
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() || checkConversationID(d.Name()) != nil {
			continue
		}
		id, base := d.Name(), "context/"+d.Name()
		var doc any
		found, err := e.ReadJSON(base+"/state.json", &doc)
		if err != nil {
			e.Warnf("%s/state.json left out: %v", base, err)
			continue
		}
		if !found {
			continue
		}
		if err := e.PutDoc(ctx, StateKind, id, doc); err != nil {
			return err
		}
		if err := e.ImportLog(ctx, transcriptStream(id), base+"/transcript.jsonl"); err != nil {
			return err
		}
		if err := e.ImportLog(ctx, eventsStream(id), base+"/events.jsonl"); err != nil {
			return err
		}
		for _, sub := range []string{"inputs", "draft", "frame"} {
			root := e.Path(base, sub)
			err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
				if err != nil {
					if os.IsNotExist(err) {
						return nil
					}
					return err
				}
				if !de.Type().IsRegular() {
					return nil
				}
				rel, _ := filepath.Rel(e.Path(base), p)
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				return e.ImportFile(ctx, scopeOf(id), filepath.ToSlash(rel), data)
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}
