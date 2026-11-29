package observer

import (
	"bytes"
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// The observer's session reads the evidence of an item as files. The evidence lives in the database, so before
// the session starts the loop writes the files it names into a scratch folder (stage) and removes it afterwards.
// An item names its evidence relative to that folder: "events.jsonl", "reports", "evidence", "lanes/<lane>.json",
// "context/draft/plain.md" are the request's records as they are named in the database (a name that is a folder
// stands for the files under it); names in Item.Extra carry their own text.

// eventsFile is the request's event log as a JSON-lines file.
const eventsFile = "events.jsonl"

type stagedItem struct {
	root  string
	files []stagedFile
}

type stagedFile struct {
	name string // as the item names it
	path string // where it is staged
}

func (s *stagedItem) paths() []string {
	out := make([]string, len(s.files))
	for i, f := range s.files {
		out[i] = f.path
	}
	return out
}

// names maps staged paths back to the names the item uses; a path it does not know stays as it is.
func (s *stagedItem) names(in []string) []string {
	out := make([]string, len(in))
	for i, p := range in {
		out[i] = p
		for _, f := range s.files {
			if f.path == p {
				out[i] = f.name
				break
			}
		}
	}
	return out
}

func (s *stagedItem) remove() { _ = os.RemoveAll(s.root) }

func (l *Loop) stage(it Item) (*stagedItem, error) {
	parent := filepath.Join(l.Home.Dir, "observer")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp(parent, "item-")
	if err != nil {
		return nil, err
	}
	s := &stagedItem{root: root}
	if err := l.fill(s, it); err != nil {
		s.remove()
		return nil, err
	}
	return s, nil
}

func (l *Loop) fill(s *stagedItem, it Item) error {
	ctx := context.Background()
	scope := "request:" + it.Request
	put := func(name string, data []byte) error {
		p := filepath.Join(s.root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		return os.WriteFile(p, data, 0o600)
	}
	for _, name := range it.Evidence {
		p := filepath.Join(s.root, filepath.FromSlash(name))
		switch text, extra := it.Extra[name]; {
		case extra:
			if err := put(name, []byte(text)); err != nil {
				return err
			}
		case name == eventsFile:
			rows, err := l.Home.DB.ReadEvents(ctx, "request:"+it.Request, 0, 0)
			if err != nil {
				return err
			}
			var buf bytes.Buffer
			for _, r := range rows {
				buf.Write(bytes.TrimRight(r.Line, "\n"))
				buf.WriteByte('\n')
			}
			if err := put(name, buf.Bytes()); err != nil {
				return err
			}
		default:
			names, err := l.Home.ListFiles(scope, name)
			if err != nil {
				return err
			}
			if exact, err := l.Home.FileSum(scope, name); err == nil && exact != "" {
				names = append(names, name)
			}
			if len(names) == 0 && !isFolder(name) {
				continue
			}
			if len(names) > 0 {
				data, err := l.Home.ReadFiles(scope, names)
				if err != nil {
					return err
				}
				for _, n := range names {
					if err := put(n, data[n]); err != nil {
						return err
					}
				}
			}
			if isFolder(name) {
				if err := os.MkdirAll(p, 0o700); err != nil {
					return err
				}
			}
		}
		if _, err := os.Stat(p); err != nil {
			continue
		}
		s.files = append(s.files, stagedFile{name: name, path: p})
	}
	return nil
}

// isFolder is true for the names an item uses for a folder of the request's files.
func isFolder(name string) bool {
	return !strings.Contains(path.Base(name), ".")
}
