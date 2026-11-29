package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// ResolveProject names the project of a conversation the way the pages do, without relying on the conversation
// row's project column (an import leaves it empty): the row's own project when it has one; else the project at the
// repository the conversation was bound to (its .t12/config.json, then the connected project with that repository
// directory); else the project the context state names. "" when none of them says.
func ResolveProject(ctx context.Context, c *db.Client, conversation string) string {
	if conversation == "" {
		return ""
	}
	if name := queryText(ctx, c, `SELECT project FROM conversations WHERE request_id = $1 AND project <> ''`, conversation); name != "" {
		return name
	}
	repo := queryText(ctx, c, `SELECT doc -> 'detail' ->> 'repo' FROM events
WHERE stream = $1 AND doc ->> 'type' IN ('project-bound', 'product-bound') AND doc -> 'detail' ->> 'repo' IS NOT NULL
ORDER BY seq DESC LIMIT 1`, "request:"+conversation)
	if repo != "" {
		if name := configName(repo); name != "" {
			return name
		}
		if name := queryText(ctx, c, `SELECT name FROM projects WHERE repo_dir = $1 AND repo_dir <> '' LIMIT 1`, filepath.Clean(repo)); name != "" {
			return name
		}
	}
	return queryText(ctx, c, `SELECT doc -> 'project' ->> 'name' FROM documents WHERE kind = 'context-state' AND key = $1`, conversation)
}

func queryText(ctx context.Context, c *db.Client, sql string, args ...any) string {
	row, err := c.QueryRow(ctx, sql, args...)
	if err != nil {
		return ""
	}
	var s *string
	if row.Scan(&s) != nil || s == nil {
		return ""
	}
	return *s
}

// configName reads the project name from a checkout's .t12/config.json; a checkout that is gone or unreadable has none.
func configName(repo string) string {
	data, err := os.ReadFile(filepath.Join(repo, ".t12", "config.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ""
	}
	return cfg.Name
}

// projectFor resolves a conversation's project for a recorder write, remembering the answers that name one.
func (r *Recorder) projectFor(ctx context.Context, conversation string) string {
	r.mu.Lock()
	name, ok := r.projects[conversation]
	r.mu.Unlock()
	if ok {
		return name
	}
	name = ResolveProject(ctx, r.db, conversation)
	if name != "" {
		r.mu.Lock()
		if r.projects == nil {
			r.projects = map[string]string{}
		}
		r.projects[conversation] = name
		r.mu.Unlock()
	}
	return name
}
